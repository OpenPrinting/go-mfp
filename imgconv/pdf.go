// MFP - Miulti-Function Printers and scanners toolkit
// Abstract definition for printer and scanner interfaces
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// PDF Writer

package imgconv

import (
	"compress/zlib"
	"errors"
	"fmt"
	"image/color"
	"io"

	"github.com/OpenPrinting/go-mfp/util/generic"
)

// pdfDefaultDPI is used when the image resolution is not known.
// It maps one image pixel to one PDF point.
const pdfDefaultDPI = 72

// Object numbers of the PDF document-level objects.
const (
	pdfObjCatalog = 1 + iota
	pdfObjPages
	pdfObjFirstPage
)

// PDFWriter writes multi-page PDF documents. Each page contains
// a single image that fills the entire page.
//
// Pages are written one by one. Use [PDFWriter.NewPage] to obtain
// the [Encoder] for the next page.
//
// The image data is written out as it comes, so neither pages nor
// images are buffered in memory.
type PDFWriter struct {
	output  io.Writer // Underlying io.Writer
	err     error     // Sticky error
	offset  int64     // Current output offset
	offsets []int64   // Object offsets, indexed by object number
	pages   []int     // Object numbers of pages
	page    *pdfPage  // Current page, nil if none
	closed  bool      // PDFWriter is closed
}

// NewPDFWriter creates a new [PDFWriter].
func NewPDFWriter(output io.Writer) *PDFWriter {
	return &PDFWriter{
		output:  output,
		offsets: make([]int64, pdfObjFirstPage),
	}
}

// NewPage starts a new page and returns [Encoder] for the page image.
//
// The xdpi and ydpi parameters specify the image resolution, which
// defines the physical page size. If resolution is not known, use 0.
//
// Supported color models are following:
//   - color.GrayModel
//   - color.Gray16Model
//   - color.RGBAModel
//   - color.RGBA64Model
//
// Images are always written with 8 bits per channel.
//
// The returned Encoder must be closed before the next call to the
// NewPage or [PDFWriter.Close].
func (pdf *PDFWriter) NewPage(wid, hei, xdpi, ydpi int,
	model color.Model) (Encoder, error) {

	// Check state and parameters
	switch {
	case pdf.err != nil:
		return nil, pdf.err
	case pdf.closed:
		return nil, errors.New("PDF: writer is closed")
	case pdf.page != nil:
		return nil, errors.New("PDF: previous page is not closed")
	case wid <= 0 || hei <= 0:
		return nil, errors.New("PDF: invalid image size")
	}

	var colorSpace string
	var bytesPerPixel int

	switch model {
	case color.GrayModel, color.Gray16Model:
		colorSpace = "/DeviceGray"
		bytesPerPixel = 1
	case color.RGBAModel, color.RGBA64Model:
		colorSpace = "/DeviceRGB"
		bytesPerPixel = 3
	default:
		return nil, errors.New("PDF: unsupported color model")
	}

	if xdpi <= 0 || ydpi <= 0 {
		xdpi, ydpi = pdfDefaultDPI, pdfDefaultDPI
	}

	// Write file header before the first page
	if len(pdf.pages) == 0 {
		pdf.writeHeader()
	}

	// Allocate objects
	objPage := len(pdf.offsets)
	objContent := objPage + 1
	objImage := objPage + 2
	objLength := objPage + 3

	pdf.offsets = append(pdf.offsets, 0, 0, 0, 0)
	pdf.pages = append(pdf.pages, objPage)

	// Write page and its content. PDF uses 1/72 inch units.
	pageWid := float64(wid) * 72 / float64(xdpi)
	pageHei := float64(hei) * 72 / float64(ydpi)

	pdf.beginObject(objPage)
	pdf.printf("<< /Type /Page /Parent %d 0 R\n", pdfObjPages)
	pdf.printf("/MediaBox [0 0 %.4f %.4f]\n", pageWid, pageHei)
	pdf.printf("/Resources << /XObject << /Im0 %d 0 R >> >>\n", objImage)
	pdf.printf("/Contents %d 0 R >>\n", objContent)
	pdf.endObject()

	content := fmt.Sprintf("q %.4f 0 0 %.4f 0 0 cm /Im0 Do Q",
		pageWid, pageHei)

	pdf.beginObject(objContent)
	pdf.printf("<< /Length %d >>\n", len(content))
	pdf.printf("stream\n%s\nendstream\n", content)
	pdf.endObject()

	// Begin the image. Its compressed length is not known yet,
	// so it is written later, as a separate object.
	pdf.beginObject(objImage)
	pdf.printf("<< /Type /XObject /Subtype /Image\n")
	pdf.printf("/Width %d /Height %d\n", wid, hei)
	pdf.printf("/ColorSpace %s /BitsPerComponent 8\n", colorSpace)
	pdf.printf("/Filter /FlateDecode /Length %d 0 R >>\n", objLength)
	pdf.printf("stream\n")

	if pdf.err != nil {
		return nil, pdf.err
	}

	pdf.page = &pdfPage{
		pdf:           pdf,
		wid:           wid,
		hei:           hei,
		model:         model,
		bytesPerPixel: bytesPerPixel,
		rowBytes:      make([]byte, wid*bytesPerPixel),
		objLength:     objLength,
		start:         pdf.offset,
		compressor:    zlib.NewWriter(pdfOutput{pdf}),
	}

	return pdf.page, nil
}

// Close finishes the document. It doesn't close the underlying [io.Writer].
//
// It returns an error if document has no pages or if the last page
// is not closed.
func (pdf *PDFWriter) Close() error {
	switch {
	case pdf.err != nil || pdf.closed:
		return pdf.err
	case pdf.page != nil:
		return errors.New("PDF: last page is not closed")
	case len(pdf.pages) == 0:
		return errors.New("PDF: document has no pages")
	}

	pdf.closed = true

	// Write document-level objects
	pdf.beginObject(pdfObjCatalog)
	pdf.printf("<< /Type /Catalog /Pages %d 0 R >>\n", pdfObjPages)
	pdf.endObject()

	pdf.beginObject(pdfObjPages)
	pdf.printf("<< /Type /Pages /Count %d\n/Kids [\n", len(pdf.pages))
	for _, obj := range pdf.pages {
		pdf.printf("%d 0 R\n", obj)
	}
	pdf.printf("] >>\n")
	pdf.endObject()

	// Write cross-reference table. Each entry must be exactly 20 bytes.
	xref := pdf.offset
	pdf.printf("xref\n0 %d\n", len(pdf.offsets))
	pdf.printf("0000000000 65535 f \n")
	for _, off := range pdf.offsets[1:] {
		pdf.printf("%010d 00000 n \n", off)
	}

	// Write trailer
	pdf.printf("trailer\n<< /Size %d /Root %d 0 R >>\n",
		len(pdf.offsets), pdfObjCatalog)
	pdf.printf("startxref\n%d\n%%%%EOF\n", xref)

	return pdf.err
}

// writeHeader writes the file header. The comment with the non-ASCII
// characters marks the file as binary.
func (pdf *PDFWriter) writeHeader() {
	pdf.printf("%%PDF-1.4\n%%\xe2\xe3\xcf\xd3\n")
}

// beginObject begins the PDF object with the specified number.
func (pdf *PDFWriter) beginObject(obj int) {
	pdf.offsets[obj] = pdf.offset
	pdf.printf("%d 0 obj\n", obj)
}

// endObject ends the current PDF object.
func (pdf *PDFWriter) endObject() {
	pdf.printf("endobj\n")
}

// printf writes the formatted output.
func (pdf *PDFWriter) printf(format string, args ...any) {
	fmt.Fprintf(pdfOutput{pdf}, format, args...)
}

// pdfOutput implements [io.Writer] on a top of the [PDFWriter].
// It keeps track of the output offset and errors.
type pdfOutput struct {
	pdf *PDFWriter
}

// Write writes data into the PDFWriter.output.
func (out pdfOutput) Write(data []byte) (int, error) {
	pdf := out.pdf
	if pdf.err != nil {
		return 0, pdf.err
	}

	n, err := pdf.output.Write(data)
	if err == nil && n < len(data) {
		err = io.ErrShortWrite
	}

	pdf.offset += int64(n)
	pdf.err = err

	return n, err
}

// pdfPage implements the [Encoder] interface for the page image.
type pdfPage struct {
	pdf           *PDFWriter   // Owning PDFWriter
	wid, hei      int          // Image size
	model         color.Model  // Color model
	bytesPerPixel int          // Output bytes per pixel
	rowBytes      []byte       // Row encoding buffer
	y             int          // Current y-coordinate
	objLength     int          // Object number of the stream length
	start         int64        // Stream starting offset
	compressor    *zlib.Writer // Image data compressor
	closed        bool         // Page is closed
}

// MIMEType returns the MIME type of the image being encoded.
func (*pdfPage) MIMEType() string {
	return MIMETypePDF
}

// Size returns the image size.
func (page *pdfPage) Size() (wid, hei int) {
	return page.wid, page.hei
}

// ColorModel returns the [color.Model] of image being written.
func (page *pdfPage) ColorModel() color.Model {
	return page.model
}

// Write writes the next image [Row].
func (page *pdfPage) Write(row Row) error {
	// Check state
	switch {
	case page.pdf.err != nil:
		return page.pdf.err
	case page.closed:
		return errors.New("PDF: page is closed")
	}

	// Silently ignore excessive rows
	if page.y == page.hei {
		return nil
	}

	// Encode the row
	if page.bytesPerPixel == 1 {
		bytesGray8fromRow(page.rowBytes, row)
	} else {
		bytesRGB8fromRow(page.rowBytes, row)
	}

	// Fill the tail
	wid := generic.Min(row.Width(), page.wid)
	for x := wid * page.bytesPerPixel; x < len(page.rowBytes); x++ {
		page.rowBytes[x] = 0xff
	}

	// Write the row
	_, err := page.compressor.Write(page.rowBytes)
	if err == nil {
		page.y++
	}

	return err
}

// Close flushes the buffered data and finishes the page.
func (page *pdfPage) Close() error {
	pdf := page.pdf
	if page.closed {
		return pdf.err
	}

	// Write missed lines
	for pdf.err == nil && page.y < page.hei {
		page.Write(RowEmpty{})
	}

	page.compressor.Close()
	page.closed = true
	pdf.page = nil

	// Finish the image and write its length
	length := pdf.offset - page.start
	pdf.printf("\nendstream\n")
	pdf.endObject()

	pdf.beginObject(page.objLength)
	pdf.printf("%d\n", length)
	pdf.endObject()

	return pdf.err
}
