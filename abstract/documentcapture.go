// MFP - Multi-Function Printers and scanners toolkit
// Abstract definition for printer and scanner interfaces
//
// Copyright (C) 2026 Mohammad Arman (officialmdarman@gmail.com)
// See LICENSE for license terms and conditions
//
// Document capture

package abstract

import (
	"io"
	"sync"
)

// CapturedDocument holds a single captured print document
// with its negotiated job parameters and raw bytes.
type CapturedDocument struct {
	Params PrinterRequest
	Data   []byte
}

// DocumentCapture implements Printer and collects
// all incoming print documents for later inspection.
// It is safe for concurrent use.
type DocumentCapture struct {
	mu       sync.Mutex
	captured []CapturedDocument
	done     chan struct{}
}

// NewDocumentCapture creates a new DocumentCapture.
func NewDocumentCapture() *DocumentCapture {
	return &DocumentCapture{
		done: make(chan struct{}),
	}
}

// PrintDocument implements Printer.
// It reads the full document body and stores it along with params.
func (dc *DocumentCapture) PrintDocument(
	params PrinterRequest, body io.Reader) error {

	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}

	dc.mu.Lock()
	dc.captured = append(dc.captured, CapturedDocument{
		Params: params,
		Data:   data,
	})

	// Signal that at least one document has arrived.
	select {
	case <-dc.done:
	default:
		close(dc.done)
	}
	dc.mu.Unlock()

	return nil
}

// OnDocument returns a channel that is closed when the first
// document is received. Useful for waiting without polling.
func (dc *DocumentCapture) OnDocument() <-chan struct{} {
	dc.mu.Lock()
	defer dc.mu.Unlock()

	return dc.done
}

// Docs returns a snapshot of all captured documents so far.
func (dc *DocumentCapture) Docs() []CapturedDocument {
	dc.mu.Lock()
	defer dc.mu.Unlock()

	out := make([]CapturedDocument, len(dc.captured))
	copy(out, dc.captured)
	return out
}

// Reset clears all captured documents and resets the OnDocument
// signal so the capture can be reused for the next test run.
func (dc *DocumentCapture) Reset() {
	dc.mu.Lock()
	defer dc.mu.Unlock()

	dc.captured = nil
	dc.done = make(chan struct{})
}
