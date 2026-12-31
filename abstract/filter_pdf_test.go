// MFP - Miulti-Function Printers and scanners toolkit
// Abstract definition for printer and scanner interfaces
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// Test for PDF output of the Filter

package abstract

import (
	"bytes"
	"io"
	"testing"

	"github.com/OpenPrinting/go-mfp/imgconv"
	"github.com/OpenPrinting/go-mfp/internal/testutils"
)

// TestFilterPDF tests that Filter combines all input files into the
// single PDF file.
func TestFilterPDF(t *testing.T) {
	doc := NewVirtualDocument(Resolution{300, 300},
		testutils.Images.PNG100x75rgb8,
		testutils.Images.JPEG100x75gray8,
		testutils.Images.PNG100x75gray16,
	)

	filter := NewFilter(doc, FilterOptions{
		OutputFormat: imgconv.MIMETypePDF,
		Res:          Resolution{600, 600},
	})
	defer filter.Close()

	file, err := filter.Next()
	if err != nil {
		t.Fatal(err)
	}

	if file.Format() != imgconv.MIMETypePDF {
		t.Errorf("unexpected format: %s", file.Format())
	}

	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}

	if mime := imgconv.MIMETypeDetect(data); mime != imgconv.MIMETypePDF {
		t.Errorf("unexpected output type: %q", mime)
	}

	// Resampling must not affect the physical size
	for _, s := range []string{
		"/MediaBox [0 0 24.0000 18.0000]", "/Width 200 /Height 150"} {
		if n := bytes.Count(data, []byte(s)); n != 3 {
			t.Errorf("%q: expected 3 times, present %d", s, n)
		}
	}

	if _, err = filter.Next(); err != io.EOF {
		t.Errorf("second Next: expected io.EOF, present %v", err)
	}
}

// TestFilterPDFErrors tests handling of the empty and damaged input.
func TestFilterPDFErrors(t *testing.T) {
	good := testutils.Images.PNG100x75rgb8
	bad := bytes.Repeat([]byte("bad image "), 10)
	opt := FilterOptions{OutputFormat: imgconv.MIMETypePDF}

	// Problems with the first page must be reported by the Next
	filter := NewFilter(NewVirtualDocument(Resolution{300, 300}), opt)
	if _, err := filter.Next(); err != io.EOF {
		t.Errorf("empty document: expected io.EOF, present %v", err)
	}
	filter.Close()

	filter = NewFilter(NewVirtualDocument(Resolution{300, 300}, bad), opt)
	if _, err := filter.Next(); err == nil || err == io.EOF {
		t.Errorf("bad first page: unexpected error: %v", err)
	}
	filter.Close()

	// Problems with following pages must be reported by the Read
	truncated := testutils.Images.JPEG100x75rgb8[:32]
	for _, page := range [][]byte{bad, good[:len(good)/2], truncated} {
		doc := NewVirtualDocument(Resolution{300, 300}, good, page)
		filter = NewFilter(doc, opt)
		file, err := filter.Next()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.ReadAll(file); err == nil {
			t.Error("bad second page: error expected")
		}
		filter.Close()
	}
}
