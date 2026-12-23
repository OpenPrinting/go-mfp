// MFP - Multi-Function Printers and scanners toolkit
// Abstract definition for printer and scanner interfaces
//
// Copyright (C) 2026 Mohammad Arman (officialmdarman@gmail.com)
// See LICENSE for license terms and conditions
//
// Document capture tests

package abstract

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
)

// isClosed reports if channel is closed
func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// TestDocumentCapture tests basic DocumentCapture operations
func TestDocumentCapture(t *testing.T) {
	dc := NewDocumentCapture()

	if docs := dc.Docs(); len(docs) != 0 {
		t.Fatalf("new capture: %d documents, expected 0", len(docs))
	}

	if isClosed(dc.OnDocument()) {
		t.Fatalf("new capture: OnDocument channel is closed")
	}

	expected := []CapturedDocument{
		{
			Params: PrinterRequest{
				Format:    "application/pdf",
				JobName:   "first",
				Copies:    2,
				Sides:     SidesTwoSidedLongEdge,
				ColorMode: ColorModeMono,
			},
			Data: []byte("%PDF-1.4 first"),
		},
		{
			Params: PrinterRequest{
				Format:  "application/postscript",
				JobName: "second",
			},
			Data: []byte("%!PS second"),
		},
	}

	for i, doc := range expected {
		err := dc.PrintDocument(doc.Params,
			strings.NewReader(string(doc.Data)))
		if err != nil {
			t.Fatalf("PrintDocument #%d: %s", i, err)
		}

		if !isClosed(dc.OnDocument()) {
			t.Fatalf("PrintDocument #%d: OnDocument "+
				"channel is not closed", i)
		}
	}

	docs := dc.Docs()
	if !reflect.DeepEqual(docs, expected) {
		t.Errorf("Docs mismatch:\n"+
			"expected: %#v\n"+
			"present:  %#v", expected, docs)
	}

	// Docs must return a snapshot, not affected by
	// subsequent PrintDocument calls
	dc.PrintDocument(PrinterRequest{}, strings.NewReader("third"))
	if len(docs) != len(expected) {
		t.Errorf("Docs snapshot changed: %d documents, expected %d",
			len(docs), len(expected))
	}

	if n := len(dc.Docs()); n != len(expected)+1 {
		t.Errorf("Docs: %d documents, expected %d",
			n, len(expected)+1)
	}

	// Reset must clear documents and re-arm OnDocument
	old := dc.OnDocument()
	dc.Reset()

	if docs := dc.Docs(); len(docs) != 0 {
		t.Errorf("Reset: %d documents, expected 0", len(docs))
	}

	if isClosed(dc.OnDocument()) {
		t.Errorf("Reset: OnDocument channel is closed")
	}

	if !isClosed(old) {
		t.Errorf("Reset: previous OnDocument channel is not closed")
	}

	dc.PrintDocument(PrinterRequest{}, strings.NewReader("after reset"))
	if !isClosed(dc.OnDocument()) {
		t.Errorf("after Reset: OnDocument channel is not closed")
	}
}

// TestDocumentCaptureError tests DocumentCapture with failing body
func TestDocumentCaptureError(t *testing.T) {
	dc := NewDocumentCapture()
	readErr := errors.New("read error")

	err := dc.PrintDocument(PrinterRequest{},
		iotest.ErrReader(readErr))

	if err != readErr {
		t.Errorf("PrintDocument error mismatch:\n"+
			"expected: %v\n"+
			"present:  %v", readErr, err)
	}

	if docs := dc.Docs(); len(docs) != 0 {
		t.Errorf("failed document captured: %d documents", len(docs))
	}

	if isClosed(dc.OnDocument()) {
		t.Errorf("failed document: OnDocument channel is closed")
	}
}

// TestDocumentCaptureConcurrent tests concurrent use of DocumentCapture
func TestDocumentCaptureConcurrent(t *testing.T) {
	const writers = 8
	const perWriter = 50

	dc := NewDocumentCapture()

	var wg sync.WaitGroup
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				data := fmt.Sprintf("%d-%d", w, i)
				dc.PrintDocument(PrinterRequest{JobName: data},
					strings.NewReader(data))
				dc.OnDocument()
				dc.Docs()
			}
		}(w)
	}

	wg.Wait()

	docs := dc.Docs()
	if len(docs) != writers*perWriter {
		t.Fatalf("%d documents, expected %d",
			len(docs), writers*perWriter)
	}

	seen := make(map[string]bool)
	for _, doc := range docs {
		if doc.Params.JobName != string(doc.Data) {
			t.Errorf("params/data mismatch: %q vs %q",
				doc.Params.JobName, doc.Data)
		}
		seen[string(doc.Data)] = true
	}

	if len(seen) != writers*perWriter {
		t.Errorf("%d unique documents, expected %d",
			len(seen), writers*perWriter)
	}
}
