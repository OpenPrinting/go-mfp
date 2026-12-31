// MFP - Miulti-Function Printers and scanners toolkit
// eSCL core protocol
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// eSCL Client test

package escl

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/OpenPrinting/go-mfp/abstract"
	"github.com/OpenPrinting/go-mfp/imgconv"
	"github.com/OpenPrinting/go-mfp/internal/assert"
	"github.com/OpenPrinting/go-mfp/internal/testutils"
	"github.com/OpenPrinting/go-mfp/transport"
	"github.com/OpenPrinting/go-mfp/util/optional"
	"github.com/OpenPrinting/go-mfp/util/xmldoc"
)

// TestClient tests the basic functionality of the eSCL Client
func TestClient(t *testing.T) {
	// Create ScannerCapabilities
	xml, err := xmldoc.Decode(
		NsMap,
		bytes.NewReader(testutils.
			Kyocera.ECOSYS.M2040dn.ESCL.ScannerCapabilities))
	assert.NoError(err)

	caps, err := DecodeScannerCapabilities(xml)
	assert.NoError(err)

	// Create loopback transport
	tr, loopback := transport.NewLoopback()

	// Start virtual scanner
	s := &abstract.VirtualScanner{
		ScanCaps: caps.ToAbstract(),
		Resolution: abstract.Resolution{
			XResolution: 600,
			YResolution: 600,
		},
		PlatenImage: testutils.Images.PNG5100x7016,
		ADFImages: [][]byte{
			testutils.Images.PNG100x75rgb8,
			testutils.Images.PNG100x75rgb8,
			testutils.Images.PNG100x75rgb8,
		},
	}

	base := transport.MustParseURL("http://localhost/eSCL")
	options := AbstractServerOptions{
		Version:  caps.Version,
		Scanner:  s,
		BasePath: base.Path,
	}

	handler := NewAbstractServer(options)
	server := transport.NewServer(context.Background(), nil, handler)

	go server.Serve(loopback)
	defer server.Close()

	// Create a client
	clnt := NewClient(base, tr)

	// Test Client.GetScannerCapabilities
	caps2, _, err := clnt.GetScannerCapabilities(context.TODO())
	if err != nil {
		t.Errorf("Client.GetScannerCapabilities: %s", err)
		return
	}

	capsExpected := FromAbstractScannerCapabilities(caps.Version, s.ScanCaps)
	diff := testutils.Diff(caps2, capsExpected)
	if diff != "" {
		t.Errorf("Client.GetScannerCapabilities:\n%s", diff)
		return
	}

	// Test Client.GetScannerStatus
	status, _, err := clnt.GetScannerStatus(context.TODO())
	if err != nil {
		t.Errorf("Client.GetScannerStatus: %s", err)
		return
	}

	if status.State != ScannerIdle {
		t.Errorf("Client.GetScannerStatus: state mismatch:\n"+
			"expected: %s\n"+
			"present:  %s\n",
			ScannerIdle, status.State)
	}

	// Test Client.Scan with different document formats
	job := testClientScan(t, clnt, s, "image/jpeg", len(s.ADFImages))
	if job == "" {
		return
	}

	// PDF combines all pages into the single file
	job = testClientScan(t, clnt, s, "application/pdf", 1)
	if job == "" {
		return
	}

	// Test Client.Cancel
	_, err = clnt.Cancel(context.TODO(), job)
	if err != nil && err != io.EOF {
		t.Errorf("Client.Scan: %s", err)
		return
	}
}

// testClientScan scans from ADF in the specified format and verifies
// count of returned files and their format.
//
// It returns the JobUri or "" in a case of error.
func testClientScan(t *testing.T, clnt *Client, s *abstract.VirtualScanner,
	format string, expected int) string {

	t.Helper()

	rq := ScanSettings{
		Version:        DefaultVersion,
		InputSource:    optional.New(InputFeeder),
		XResolution:    optional.New(200),
		YResolution:    optional.New(200),
		DocumentFormat: optional.New(format),
	}

	job, _, err := clnt.Scan(context.TODO(), rq)
	if err != nil {
		t.Errorf("Client.Scan: %s", err)
		return ""
	}

	// Fetch scanned files
	files := 0
	for err == nil {
		var doc io.ReadCloser
		doc, _, err = clnt.NextDocument(context.TODO(), job)
		if doc != nil {
			files++

			data, err := io.ReadAll(doc)
			doc.Close()
			if err != nil {
				t.Errorf("Client.NextDocument: %s", err)
				return ""
			}

			mime := imgconv.MIMETypeDetect(data)
			if mime != format {
				t.Errorf("Client.NextDocument:\n"+
					"format expected: %s\n"+
					"format present:  %s\n",
					format, mime)
			}
		}

		if err != nil && err != io.EOF {
			t.Errorf("Client.NextDocument: %s", err)
			return ""
		}
	}

	if files != expected {
		t.Errorf("Client.NextDocument: %s:\n"+
			"files expected: %d\n"+
			"files present:  %d\n",
			format, expected, files)
	}

	return job
}
