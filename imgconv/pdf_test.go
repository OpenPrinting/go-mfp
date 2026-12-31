// MFP - Miulti-Function Printers and scanners toolkit
// Abstract definition for printer and scanner interfaces
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// Test for PDF Writer

package imgconv

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"image/color"
	"io"
	"regexp"
	"strconv"
	"testing"

	"github.com/OpenPrinting/go-mfp/internal/testutils"
)

// pdfObjects returns PDF objects, using the cross-reference table.
// It checks that all offsets in the table are correct.
func pdfObjects(t *testing.T, data []byte) [][]byte {
	t.Helper()

	m := regexp.MustCompile(`startxref\n(\d+)\n%%EOF\n$`).FindSubmatch(data)
	if m == nil {
		t.Fatal("startxref not found")
	}

	off, _ := strconv.Atoi(string(m[1]))
	var count int
	_, err := fmt.Sscanf(string(data[off:]), "xref\n0 %d\n", &count)
	if err != nil {
		t.Fatalf("invalid xref: %s", err)
	}

	table := data[off+len(fmt.Sprintf("xref\n0 %d\n", count)):]
	objects := make([][]byte, count)
	for i := 1; i < count; i++ {
		off, _ := strconv.Atoi(string(table[i*20 : i*20+10]))
		body, found := bytes.CutPrefix(data[off:],
			[]byte(fmt.Sprintf("%d 0 obj\n", i)))
		if !found {
			t.Fatalf("object %d: invalid offset", i)
		}
		objects[i] = body
	}

	return objects
}

// TestPDFWriter tests the multi-page PDF output
func TestPDFWriter(t *testing.T) {
	type testData struct {
		data       []byte      // Source image
		model      color.Model // Expected model of decoded pixels
		xdpi, ydpi int         // Image resolution
		mediabox   string      // Expected page size
		colorspace string      // Expected color space
	}

	tests := []testData{
		{testutils.Images.PNG100x75rgb8, color.RGBAModel,
			300, 300, "[0 0 24.0000 18.0000]", "/DeviceRGB"},
		{testutils.Images.PNG100x75gray8, color.GrayModel,
			200, 100, "[0 0 36.0000 54.0000]", "/DeviceGray"},
		{testutils.Images.PNG100x75rgb16, color.RGBAModel,
			0, 0, "[0 0 100.0000 75.0000]", "/DeviceRGB"},
		{testutils.Images.PNG100x75gray16, color.GrayModel,
			600, 600, "[0 0 12.0000 9.0000]", "/DeviceGray"},
	}

	// Encode all images into the single document
	out := &bytes.Buffer{}
	pdf := NewPDFWriter(out)
	var images [][]Row

	for _, test := range tests {
		reader, err := NewPNGReader(bytes.NewReader(test.data))
		if err != nil {
			t.Fatal(err)
		}

		wid, hei := reader.Size()
		rows := mustDecodeImageRows(reader)
		images = append(images, rows)

		page, err := pdf.NewPage(wid, hei, test.xdpi, test.ydpi,
			reader.ColorModel())
		if err != nil {
			t.Fatal(err)
		}

		mustEncodeImageRows(page, rows)
		if err := page.Close(); err != nil {
			t.Fatal(err)
		}
		reader.Close()
	}

	if err := pdf.Close(); err != nil {
		t.Fatal(err)
	}

	// Verify output
	objects := pdfObjects(t, out.Bytes())
	if n := pdfObjFirstPage + 4*len(tests); len(objects) != n {
		t.Fatalf("objects count: expected %d, present %d", n, len(objects))
	}

	count := fmt.Sprintf("/Count %d\n", len(tests))
	if !bytes.Contains(objects[pdfObjPages], []byte(count)) {
		t.Errorf("%q not found", count)
	}

	for i, test := range tests {
		obj := pdfObjFirstPage + 4*i
		page, image := objects[obj], objects[obj+2]

		page, _, _ = bytes.Cut(page, []byte("endobj"))
		if !bytes.Contains(page, []byte("/MediaBox "+test.mediabox)) {
			t.Errorf("page %d: wrong MediaBox:\n%s", i, page)
		}

		// Extract image, using the /Length object
		hdr, body, _ := bytes.Cut(image, []byte("stream\n"))
		if !bytes.Contains(hdr, []byte(test.colorspace)) {
			t.Errorf("page %d: wrong color space:\n%s", i, hdr)
		}

		var length int
		fmt.Sscanf(string(objects[obj+3]), "%d\nendobj", &length)
		if !bytes.HasPrefix(body[length:], []byte("\nendstream\n")) {
			t.Fatalf("page %d: wrong stream length", i)
		}

		z, err := zlib.NewReader(bytes.NewReader(body[:length]))
		if err != nil {
			t.Fatalf("page %d: %s", i, err)
		}

		pixels, err := io.ReadAll(z)
		if err != nil {
			t.Fatalf("page %d: %s", i, err)
		}

		// Compare pixels
		var expected []byte
		for _, row := range images[i] {
			for x := 0; x < row.Width(); x++ {
				switch c := test.model.Convert(row.At(x)).(type) {
				case color.Gray:
					expected = append(expected, c.Y)
				case color.RGBA:
					expected = append(expected, c.R, c.G, c.B)
				}
			}
		}

		if !bytes.Equal(pixels, expected) {
			t.Errorf("page %d: image data mismatch", i)
		}
	}
}

// TestPDFWriterPadding tests that missed rows and pixels are white and
// excessive rows are ignored.
func TestPDFWriterPadding(t *testing.T) {
	for rows := 0; rows < 4; rows++ {
		out := &bytes.Buffer{}
		pdf := NewPDFWriter(out)
		page, err := pdf.NewPage(3, 2, 0, 0, color.GrayModel)
		if err != nil {
			t.Fatal(err)
		}

		expected := bytes.Repeat([]byte{0xff}, 6)
		for y := 0; y < rows; y++ {
			if err := page.Write(RowGray8{{Y: 1}, {Y: 2}}); err != nil {
				t.Fatal(err)
			}
			if y < 2 {
				copy(expected[y*3:], []byte{1, 2})
			}
		}

		page.Close()
		if err := pdf.Close(); err != nil {
			t.Fatal(err)
		}

		image := pdfObjects(t, out.Bytes())[pdfObjFirstPage+2]
		_, body, _ := bytes.Cut(image, []byte("stream\n"))
		z, err := zlib.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}

		pixels, err := io.ReadAll(z)
		if err != nil || !bytes.Equal(pixels, expected) {
			t.Errorf("%d rows: expected %v, present %v (%v)",
				rows, expected, pixels, err)
		}
	}
}

// pdfLimitedWriter fails with the err after the limit is reached.
type pdfLimitedWriter struct {
	limit int
	err   error
}

// Write implements the [io.Writer] interface.
func (w *pdfLimitedWriter) Write(data []byte) (int, error) {
	if len(data) > w.limit {
		n := w.limit
		w.limit = 0
		return n, w.err
	}
	w.limit -= len(data)
	return len(data), nil
}

// TestPDFWriterErrors tests PDFWriter errors handling
func TestPDFWriterErrors(t *testing.T) {
	// write creates a one-page document
	write := func(w io.Writer) error {
		pdf := NewPDFWriter(w)
		page, err := pdf.NewPage(3, 2, 0, 0, color.GrayModel)
		if err != nil {
			return err
		}
		page.Write(RowGray8{{Y: 1}, {Y: 2}, {Y: 3}})
		page.Close()
		return pdf.Close()
	}

	// I/O error at any position must be reported
	out := &bytes.Buffer{}
	if err := write(out); err != nil {
		t.Fatal(err)
	}

	expected := errors.New("I/O error, for testing")
	for limit := 0; limit < out.Len(); limit++ {
		err := write(&pdfLimitedWriter{limit, expected})
		if err != expected {
			t.Fatalf("limit %d: error expected: %v, present: %v",
				limit, expected, err)
		}
	}

	// Test invalid usage
	pdf := NewPDFWriter(io.Discard)
	if pdf.Close() == nil {
		t.Error("Close without pages must fail")
	}
	if _, err := pdf.NewPage(0, 1, 0, 0, color.GrayModel); err == nil {
		t.Error("NewPage with invalid size must fail")
	}
	if _, err := pdf.NewPage(1, 1, 0, 0, color.CMYKModel); err == nil {
		t.Error("NewPage with unsupported color model must fail")
	}

	page, err := pdf.NewPage(1, 1, 0, 0, color.GrayModel)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pdf.NewPage(1, 1, 0, 0, color.GrayModel); err == nil {
		t.Error("NewPage with unfinished page must fail")
	}
	if pdf.Close() == nil {
		t.Error("Close with unfinished page must fail")
	}

	page.Close()
	if err := page.Close(); err != nil {
		t.Errorf("second page.Close: %s", err)
	}
	if page.Write(RowEmpty{}) == nil {
		t.Error("Write into the closed page must fail")
	}
	if err := pdf.Close(); err != nil {
		t.Error(err)
	}
	if _, err := pdf.NewPage(1, 1, 0, 0, color.GrayModel); err == nil {
		t.Error("NewPage after Close must fail")
	}
}
