// MFP - Multi-Function Printers and scanners toolkit
// WS-Scan core protocol
//
// Copyright (C) 2027 and up by Anshu Aman
// See LICENSE for license terms and conditions
//
// Test for handling of the ImagesToTransfer by the AbstractServer

package wsscan

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/OpenPrinting/go-mfp/abstract"
	"github.com/OpenPrinting/go-mfp/internal/assert"
	"github.com/OpenPrinting/go-mfp/internal/testutils"
	"github.com/OpenPrinting/go-mfp/transport"
	"github.com/OpenPrinting/go-mfp/util/optional"
	"github.com/OpenPrinting/go-mfp/util/xmldoc"
)

// TestImagesToTransfer tests that AbstractServer finishes the job when
// the requested number of images is transferred.
func TestImagesToTransfer(t *testing.T) {
	type testData struct {
		name   string                 // Test name
		input  InputSourceValue       // Image source
		limit  int                    // ImagesToTransfer, -1 if not set
		images int                    // How many images client retrieves
		state  optional.Val[JobState] // Expected state, nil if active
	}

	completed := optional.New(JobStateCompleted)

	tests := []testData{
		{name: "platen", input: InputSourcePlaten, limit: 1, images: 1, state: completed},
		{name: "platen, no limit", input: InputSourcePlaten, limit: 0, images: 1},
		{name: "platen, not set", input: InputSourcePlaten, limit: -1, images: 1},
		{name: "ADF, one of two", input: InputSourceADF, limit: 2, images: 1},
		{name: "ADF, two of two", input: InputSourceADF, limit: 2, images: 2, state: completed},
		{name: "ADF, no limit", input: InputSourceADF, limit: 0, images: 3},
	}

	// Load scanner capabilities
	xml, err := xmldoc.Decode(NsMap, bytes.NewReader(testutils.
		Kyocera.ECOSYS.M2040dn.WSD.GetScannerElementsResponse))
	assert.NoError(err)

	msg, err := DecodeMessage(xml)
	assert.NoError(err)

	caps := msg.Body.(*GetScannerElementsResponse).ToAbstract()

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Start the virtual scanner
			image := testutils.Images.PNG100x75rgb8
			base := transport.MustParseURL("http://localhost/WSScan")
			handler := NewAbstractServer(AbstractServerOptions{
				Scanner: &abstract.VirtualScanner{
					ScanCaps: caps,
					Resolution: abstract.Resolution{
						XResolution: 200,
						YResolution: 200,
					},
					PlatenImage: image,
					ADFImages:   [][]byte{image, image, image},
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
			dp := DocumentParameters{
				InputSource: optional.New(
					ValWithOptions[InputSourceValue]{Val: test.input}),
			}
			if test.limit >= 0 {
				dp.ImagesToTransfer = optional.New(
					ValWithOptions[int]{Val: test.limit})
			}

			rq := &CreateScanJobRequest{ScanTicket: ScanTicket{
				DocumentParameters: optional.New(dp),
				JobDescription: JobDescription{
					JobName:                "test",
					JobOriginatingUserName: "test",
				},
			}}

			job, err := clnt.CreateScanJob(ctx, rq)
			if err != nil {
				t.Fatalf("CreateScanJob: %s", err)
			}

			// Retrieve images
			for i := 0; i < test.images; i++ {
				rsp, err := clnt.RetrieveImage(ctx, &RetrieveImageRequest{
					DocumentDescription: DocumentDescription{
						DocumentName: "test"},
					JobID:    job.JobID,
					JobToken: job.JobToken,
				})
				if err != nil {
					t.Fatalf("RetrieveImage: %s", err)
				}

				_, err = io.Copy(io.Discard, rsp.Image)
				rsp.Image.Close()
				if err != nil {
					t.Fatalf("RetrieveImage: %s", err)
				}
			}

			// Check the job state
			_, err = clnt.CreateScanJob(ctx, rq)
			history, err2 := clnt.GetJobHistory(ctx)
			assert.NoError(err2)

			if test.state == nil {
				if err == nil || len(history.JobHistory) != 0 {
					t.Errorf("job finished too early")
				}
				return
			}

			if err != nil {
				t.Errorf("new job rejected: %s", err)
			}

			if len(history.JobHistory) != 1 ||
				history.JobHistory[0].JobState != *test.state {
				t.Errorf("unexpected job history: %v", history.JobHistory)
			}
		})
	}
}

// TestLastImage tests that the last image finishes its job exactly once
// and doesn't affect the next job.
func TestLastImage(t *testing.T) {
	// newServer creates a server with the single active job
	newServer := func() (*AbstractServer, *lastImage) {
		srv := NewAbstractServer(AbstractServerOptions{
			Scanner: &abstract.VirtualScanner{
				ScanCaps: &abstract.ScannerCapabilities{},
			},
		})
		srv.jobs.put(jobInfo{jobID: 1, state: JobStateProcessing})

		image := &lastImage{
			Reader: bytes.NewReader([]byte("image")),
			finish: func(state JobState) { srv.finish(1, state) },
		}
		return srv, image
	}

	// Image is not completely read
	srv, image := newServer()
	image.Close()
	if state := srv.jobs.get(1).state; state != JobStateAborted {
		t.Errorf("interrupted image: unexpected state %s", state)
	}

	// Image is completely read, then closed
	srv, image = newServer()
	io.Copy(io.Discard, image)
	image.Close()
	if state := srv.jobs.get(1).state; state != JobStateCompleted {
		t.Errorf("complete image: unexpected state %s", state)
	}

	// Job is canceled and the new job is started,
	// while image is still being sent
	srv, image = newServer()
	srv.finish(1, JobStateCanceled)
	srv.jobs.put(jobInfo{jobID: 2, state: JobStateProcessing})
	srv.status.ScannerState = Processing
	io.Copy(io.Discard, image)
	if state := srv.jobs.get(1).state; state != JobStateCanceled {
		t.Errorf("canceled job: unexpected state %s", state)
	}
	if srv.status.ScannerState != Processing {
		t.Errorf("canceled job affects the next one")
	}
}
