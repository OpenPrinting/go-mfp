// MFP - Miulti-Function Printers and scanners toolkit
// IEEE 1284 definitions
//
// Copyright (C) 2024 and up by Mohammad Arman(officialmdarman@gmail.com)
// See LICENSE for license terms and conditions
//
// Document format detection

package ieee1284

import (
	"strings"

	"github.com/OpenPrinting/go-mfp/imgconv"
)

// detectFormatByMagic detects format of the document, sent without
// the PJL header, by its few starting bytes and returns its MIME type.
//
// Only formats that printers accept as a raw stream are recognized.
// Other formats known to [imgconv.MIMETypeDetect] are ignored: their
// signatures may be too weak for that purpose (for example, any text
// that starts with "BM" looks like the BMP image).
//
// If format cannot be guessed, "" is returned.
func detectFormatByMagic(data []byte) string {
	switch mime := imgconv.MIMETypeDetect(data); mime {
	case imgconv.MIMETypePostScript,
		imgconv.MIMETypePDF,
		imgconv.MIMETypePCLXL,
		imgconv.MIMETypePWGRaster,
		imgconv.MIMETypeURF:
		return mime
	}

	// PCL 5: starts with ESC followed by a PCL command character.
	// PCL commands use characters in the range 0x21-0x7e after ESC,
	// but not '%' (which would be UEL).
	if len(data) >= 2 && data[0] == 0x1b && data[1] != '%' {
		return imgconv.MIMETypePCL
	}

	return ""
}

// detectFormatByLanguage maps a PJL ENTER LANGUAGE value to the
// MIME type. The comparison is case-insensitive.
//
// If language is not known, "" is returned.
func detectFormatByLanguage(lang string) string {
	switch strings.ToUpper(lang) {
	case "POSTSCRIPT":
		return imgconv.MIMETypePostScript
	case "PDF":
		return imgconv.MIMETypePDF
	case "PCL":
		return imgconv.MIMETypePCL
	case "PCLXL":
		return imgconv.MIMETypePCLXL
	}

	return ""
}

// isPrintableText reports whether b is a byte commonly found in
// plain text: printable ASCII (0x20-0x7E) or whitespace
// characters (tab, newline, carriage return, form feed).
func isPrintableText(b byte) bool {
	if b >= 0x20 && b <= 0x7E {
		return true
	}
	switch b {
	case '\t', '\n', '\r', '\f':
		return true
	}
	return false
}
