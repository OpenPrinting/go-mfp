// MFP - Miulti-Function Printers and scanners toolkit
// Abstract definition for printer and scanner interfaces
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// Filter tests

package abstract

import (
	"testing"

	"github.com/OpenPrinting/go-mfp/imgconv"
	"github.com/OpenPrinting/go-mfp/internal/testutils"
)

// spyReader wraps an imgconv.Reader and records whether Close was called.
type spyReader struct {
	imgconv.Reader
	closed bool
}

func (s *spyReader) Close() {
	s.closed = true
	s.Reader.Close()
}

// TestFilterClosesCurfile tests that Filter closes the active
// filterDocumentFile's pipeline on subsequent Next() and Close() calls.
func TestFilterClosesCurfile(t *testing.T) {
	doc := NewVirtualDocument(
		Resolution{200, 200},
		testutils.Images.PNG100x75rgb8,
		testutils.Images.PNG100x75rgb8,
	)

	filter := NewFilter(doc, FilterOptions{
		OutputFormat: imgconv.MIMETypePNG,
	})
	defer filter.Close()

	// First Next()
	f1, err := filter.Next()
	if err != nil {
		t.Fatalf("first Next() failed: %v", err)
	}

	df1 := f1.(*filterDocumentFile)
	spy1 := &spyReader{Reader: df1.pipeline}
	df1.pipeline = spy1

	// Second Next() should close the first file's pipeline
	f2, err := filter.Next()
	if err != nil {
		t.Fatalf("second Next() failed: %v", err)
	}

	if !spy1.closed {
		t.Errorf("expected first file's pipeline to be closed on second Next()")
	}

	// Close() should close the second file's pipeline
	df2 := f2.(*filterDocumentFile)
	spy2 := &spyReader{Reader: df2.pipeline}
	df2.pipeline = spy2

	if err := filter.Close(); err != nil {
		t.Fatalf("Close() failed: %v", err)
	}

	if !spy2.closed {
		t.Errorf("expected second file's pipeline to be closed on Close()")
	}
}