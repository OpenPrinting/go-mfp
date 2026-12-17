// MFP - Multi-Function Printers and scanners toolkit
// WS-Scan core protocol
//
// Copyright (C) 2024 and up by go-mfp authors.
// See LICENSE for license terms and conditions
//
// AbstractServer tests

package wsscan

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/OpenPrinting/go-mfp/abstract"
	"github.com/OpenPrinting/go-mfp/transport"
)

func TestCancelUnknownJobDeadlock(t *testing.T) {
	srv := NewAbstractServer(AbstractServerOptions{
		Scanner: &abstract.VirtualScanner{
			ScanCaps: &abstract.ScannerCapabilities{},
		},
		BasePath: "/wsscan",
	})

	ts := httptest.NewServer(transport.NewServer(t.Context(), nil, srv))
	defer ts.Close()

	// Send CancelJobRequest for a nonexistent JobID.
	reqMsg := Message{
		Header: Header{
			Action:    ActCancelJobRequest,
			MessageID: "urn:uuid:00000000-0000-0000-0000-000000000001",
		},
		Body: &CancelJobRequest{JobID: 999},
	}

	resp, err := http.Post(
		ts.URL+"/wsscan",
		"application/soap+xml",
		bytes.NewReader(reqMsg.Encode()),
	)
	if err != nil {
		t.Fatalf("CancelJobRequest failed: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, resp.StatusCode)
	}

	// Subsequent GetScannerElements(Status) must not deadlock on srv.lock.
	done := make(chan struct{})
	var statusCode int
	var statusErr error

	go func() {
		defer close(done)
		statusReq := Message{
			Header: Header{
				Action:    ActGetScannerElementsRequest,
				MessageID: "urn:uuid:00000000-0000-0000-0000-000000000002",
			},
			Body: &GetScannerElementsRequest{
				RequestedElements: []ScannerElemName{ScannerElemStatus},
			},
		}
		var r *http.Response
		r, statusErr = http.Post(
			ts.URL+"/wsscan",
			"application/soap+xml",
			bytes.NewReader(statusReq.Encode()),
		)
		if statusErr == nil {
			statusCode = r.StatusCode
			r.Body.Close()
		}
	}()

	select {
	case <-done:
		if statusErr != nil {
			t.Fatalf("GetScannerElementsRequest failed: %v", statusErr)
		}
		if statusCode != http.StatusOK {
			t.Fatalf("expected status %d, got %d", http.StatusOK, statusCode)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server deadlocked on srv.lock after CancelJobRequest for unknown JobID")
	}
}
