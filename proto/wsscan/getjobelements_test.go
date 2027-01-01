// MFP - Multi-Function Printers and scanners toolkit
// WS-Scan core protocol
//
// Copyright (C) 2027 and up by Anshu Aman
// See LICENSE for license terms and conditions
//
// Test for the GetJobElements operation

package wsscan

import (
	"bytes"
	"context"
	"testing"

	"github.com/OpenPrinting/go-mfp/abstract"
	"github.com/OpenPrinting/go-mfp/internal/assert"
	"github.com/OpenPrinting/go-mfp/internal/testutils"
	"github.com/OpenPrinting/go-mfp/transport"
	"github.com/OpenPrinting/go-mfp/util/xmldoc"
)

// TestGetJobElements tests the GetJobElements operation between
// the Client and the AbstractServer.
func TestGetJobElements(t *testing.T) {
	// Load scanner capabilities
	xml, err := xmldoc.Decode(NsMap, bytes.NewReader(testutils.
		Kyocera.ECOSYS.M2040dn.WSD.GetScannerElementsResponse))
	assert.NoError(err)

	msg, err := DecodeMessage(xml)
	assert.NoError(err)

	// Start the virtual scanner
	base := transport.MustParseURL("http://localhost/WSScan")
	handler := NewAbstractServer(AbstractServerOptions{
		Scanner: &abstract.VirtualScanner{
			ScanCaps: msg.Body.(*GetScannerElementsResponse).ToAbstract(),
			Resolution: abstract.Resolution{
				XResolution: 200,
				YResolution: 200,
			},
			PlatenImage: testutils.Images.PNG100x75rgb8,
		},
		BasePath: base.Path,
	})

	ctx := context.Background()
	tr, loopback := transport.NewLoopback()
	server := transport.NewServer(ctx, nil, handler)
	go server.Serve(loopback)
	defer server.Close()

	// Create a job
	clnt := NewClient(base, tr)
	job, err := clnt.CreateScanJob(ctx, &CreateScanJobRequest{
		ScanTicket: ScanTicket{
			JobDescription: JobDescription{
				JobName:                "test job",
				JobOriginatingUserName: "test user",
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateScanJob: %s", err)
	}

	// Request all job elements
	requested := []JobElemName{
		JobElemStatus,
		JobElemScanTicket,
		JobElemDocuments,
	}

	rsp, err := clnt.GetJobElements(ctx, job.JobID, requested...)
	if err != nil {
		t.Fatalf("GetJobElements: %s", err)
	}

	// Check the response
	if len(rsp.JobElements) != len(requested) {
		t.Fatalf("GetJobElements: expected %d elements, present %d",
			len(requested), len(rsp.JobElements))
	}

	for i, elem := range rsp.JobElements {
		if elem.Name != requested[i] {
			t.Errorf("element %d: expected %s, present %s",
				i, requested[i], elem.Name)
		}
	}

	status := rsp.JobElements[0].JobStatus
	if status == nil || status.JobID != job.JobID ||
		status.JobState != JobStateProcessing {
		t.Errorf("JobStatus mismatch: %v", status)
	}

	ticket := rsp.JobElements[1].ScanTicket
	if ticket == nil || ticket.JobDescription.JobName != "test job" {
		t.Errorf("ScanTicket mismatch: %v", ticket)
	}

	if rsp.JobElements[2].Documents == nil {
		t.Errorf("Documents missed")
	}
}
