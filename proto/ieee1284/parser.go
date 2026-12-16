// MFP - Miulti-Function Printers and scanners toolkit
// IEEE 1284 definitions
//
// Copyright (C) 2024 and up by Mohammad Arman(officialmdarman@gmail.com)
// See LICENSE for license terms and conditions
//
// Print job stream parser

package ieee1284

import (
	"bytes"
	"strings"

	"github.com/OpenPrinting/go-mfp/abstract"
	"github.com/OpenPrinting/go-mfp/log"
)

// UEL is the Universal Exit Language escape sequence.
const uel = "\x1b%-12345X"

// JobParams holds print job parameters negotiated via PJL
// commands before a document is sent.
//
// The Variables map contains @PJL SET key=value pairs.
// CUPS emits these from PPD *cupsPJL attributes, so the
// set of variables is printer-model-specific (e.g.,
// SMOOTHING, ECONOMODE, USERNAME).
type JobParams struct {
	// JobName is the value from @PJL JOB NAME = "...".
	JobName string

	// Variables holds @PJL SET key=value pairs.
	// Keys are stored in uppercase.
	Variables map[string]string
}


// parserState represents the current state of the stream parser.
type parserState int

const (
	stateIdle     parserState = iota // Between jobs or at start
	statePJL                         // Inside PJL command block
	stateDocument                    // Inside document content
)

// feed processes incoming data through the parser state machine.
// It is called from Printer.Write() with each chunk of data.
func (p *Printer) feed(data []byte) {
	p.buf = append(p.buf, data...)

	for len(p.buf) > 0 {
		switch p.state {
		case stateIdle:
			if !p.feedIdle() {
				return
			}
		case statePJL:
			if !p.feedPJL() {
				return
			}
		case stateDocument:
			if !p.feedDocument() {
				return
			}
		}
	}
}

// feedIdle handles the idle state.
// Returns true if a transition occurred and parsing should continue.
func (p *Printer) feedIdle() bool {
	// Check for UEL prefix
	if hasOrWillHavePrefix(p.buf, []byte(uel)) {
		if len(p.buf) < len(uel) {
			// Partial UEL — wait for more data
			return false
		}

		// Full UEL found. Check what follows.
		after := p.buf[len(uel):]
		if hasOrWillHavePrefix(after, []byte("@PJL")) {
			if len(after) < 4 {
				// Partial "@PJL" — wait for more data
				return false
			}
			// UEL + @PJL → transition to PJL state
			p.buf = after
			p.state = statePJL
			p.lineBuf = nil
			return true
		}

		// UEL without @PJL — discard the UEL and stay idle
		p.buf = after
		return len(after) > 0
	}

	// No UEL — try magic byte detection for raw documents
	format := detectFormatByMagic(p.buf)
	if format != DocFormatUnknown {
		p.state = stateDocument
		p.format = format
		p.docBuf = nil
		return true
	}

	// If it looks like printable text, treat it as a plain
	// text document. Most printers print unrecognized ASCII
	// input as plain text.
	if isPrintableText(p.buf[0]) {
		p.state = stateDocument
		p.format = DocFormatPlainText
		p.docBuf = nil
		return true
	}

	// Unrecognized binary data — discard it
	p.buf = nil
	return false
}

// feedPJL handles the PJL state, parsing PJL commands line by line.
// Returns true if a transition occurred and parsing should continue.
func (p *Printer) feedPJL() bool {
	for {
		// Find the next line ending (\r\n or \n)
		idx := bytes.IndexByte(p.buf, '\n')
		if idx < 0 {
			// No complete line yet — wait for more data
			return false
		}

		// Extract line (strip trailing \r\n)
		line := string(p.buf[:idx])
		line = strings.TrimRight(line, "\r")
		p.buf = p.buf[idx+1:]

		// Parse PJL command
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)

		// Strip "@PJL" prefix
		const pjlPrefix = "@PJL"
		if !strings.HasPrefix(upper, pjlPrefix) {
			continue
		}
		after := trimmed[len(pjlPrefix):]

		// Parse and dispatch the PJL command.
		// handlePJL returns true for ENTER LANGUAGE,
		// which triggers the transition to document state.
		cmd := parsePJLCommand(after)
		if p.handlePJL(cmd) {
			return true
		}
	}
}

// feedDocument handles the document state, scanning for end markers.
// Returns true if a transition occurred and parsing should continue.
func (p *Printer) feedDocument() bool {
	for i := 0; i < len(p.buf); i++ {
		b := p.buf[i]

		// Check for UEL start (ESC)
		if b == 0x1b {
			remaining := p.buf[i:]
			if hasOrWillHavePrefix(remaining, []byte(uel)) {
				if len(remaining) < len(uel) {
					// Partial UEL at end of buffer.
					// Keep doc data before it, hold
					// the partial UEL.
					p.docBuf = append(p.docBuf,
						p.buf[:i]...)
					p.buf = remaining
					return false
				}

				// Full UEL found — document ends here
				p.docBuf = append(p.docBuf, p.buf[:i]...)
				p.emitDocument()
				p.buf = p.buf[i:]
				p.state = stateIdle
				return true
			}
		}

		// Check for Ctrl-D (EOT, 0x04) as end-of-job marker.
		// PostScript interpreters treat Ctrl-D as
		// end-of-file when received over a communication
		// channel.
		if b == 0x04 {
			switch p.format {
			case DocFormatPostScript, DocFormatPDF,
				DocFormatPlainText, DocFormatUnknown:
				p.docBuf = append(p.docBuf, p.buf[:i]...)
				p.emitDocument()
				p.buf = p.buf[i+1:] // skip Ctrl-D
				p.state = stateIdle
				return true
			}
		}

		// Check for PCL reset (ESC E) as end marker for PCL 5.
		if b == 0x1b && p.format == DocFormatPCL {
			if i+1 < len(p.buf) {
				// PCL jobs begin with ESC E, so it
				// ends the document only if there is
				// something besides resets before it.
				if p.buf[i+1] == 'E' &&
					(!onlyPCLResets(p.docBuf) ||
						!onlyPCLResets(p.buf[:i])) {
					p.docBuf = append(p.docBuf,
						p.buf[:i]...)
					p.emitDocument()
					p.buf = p.buf[i+2:] // skip ESC E
					p.state = stateIdle
					return true
				}
			} else {
				// ESC at end of buffer — could be
				// ESC E or start of UEL. Wait for
				// more data.
				p.docBuf = append(p.docBuf, p.buf[:i]...)
				p.buf = p.buf[i:]
				return false
			}
		}
	}

	// No end marker found — accumulate everything and wait
	p.docBuf = append(p.docBuf, p.buf...)
	p.buf = nil
	return false
}

// emitDocument calls the backend with the completed document.
func (p *Printer) emitDocument() {
	// A PCL document made only of resets has nothing to print
	empty := len(p.docBuf) == 0 ||
		p.format == DocFormatPCL && onlyPCLResets(p.docBuf)

	if p.backend != nil && !empty {
		params := abstract.PrinterRequest{
			Format:  p.format.MIME(),
			JobName: p.params.JobName,
		}

		// Map PJL SET variables to typed PrinterRequest fields.
		// Keys are stored uppercase by the PJL parser.
		if v, ok := p.params.Variables["DUPLEX"]; ok {
			switch strings.ToUpper(v) {
			case "ON":
				params.Sides = abstract.SidesTwoSidedLongEdge
			case "OFF":
				params.Sides = abstract.SidesOneSided
			}
		}
		if v, ok := p.params.Variables["COLORMODE"]; ok {
			switch strings.ToUpper(v) {
			case "COLOR":
				params.ColorMode = abstract.ColorModeColor
			case "MONO", "MONOCHROME", "GRAYSCALE":
				params.ColorMode = abstract.ColorModeMono
			}
		}

		body := bytes.NewReader(p.docBuf)
		if err := p.backend.PrintDocument(params, body); err != nil {
			log.Error(p.ctx, "ieee1284: PrintDocument: %s", err)
		}
	}
	p.docBuf = nil
	p.format = DocFormatUnknown
}

// Flush should be called when the stream ends to emit any
// remaining document data that wasn't terminated by an explicit
// end marker.
func (p *Printer) Flush() {
	if p.state == stateDocument && len(p.docBuf)+len(p.buf) > 0 {
		p.docBuf = append(p.docBuf, p.buf...)
		p.buf = nil
		p.emitDocument()
	}
	p.state = stateIdle
}

// onlyPCLResets reports whether data consists of zero or more
// PCL reset sequences (ESC E) and nothing else.
func onlyPCLResets(data []byte) bool {
	for len(data) >= 2 && data[0] == 0x1b && data[1] == 'E' {
		data = data[2:]
	}
	return len(data) == 0
}

// hasOrWillHavePrefix checks whether data starts with a prefix,
// or could start with it once more data arrives. This handles
// the case where a multi-byte sequence (like UEL) is split across
// Write() calls.
func hasOrWillHavePrefix(data, prefix []byte) bool {
	if len(data) >= len(prefix) {
		return bytes.HasPrefix(data, prefix)
	}
	return bytes.HasPrefix(prefix, data)
}
