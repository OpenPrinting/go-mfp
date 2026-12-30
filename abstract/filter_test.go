// MFP - Miulti-Function Printers and scanners toolkit
// Abstract definition for printer and scanner interfaces
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// Filter tests

package abstract

import (
	"bytes"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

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

// testFilterPipeline is a minimal mock for imgconv.Reader.
type testFilterPipeline struct {
	imgconv.Reader
	readFunc  func(imgconv.Row) (int, error)
	closeFunc func()
}

func (p *testFilterPipeline) Read(row imgconv.Row) (int, error) {
	return p.readFunc(row)
}

func (p *testFilterPipeline) Close() {
	if p.closeFunc != nil {
		p.closeFunc()
	}
}

// testFilterEncoder is a minimal mock for imgconv.Writer.
type testFilterEncoder struct {
	imgconv.Writer
}

func (e *testFilterEncoder) Write(imgconv.Row) error { return nil }
func (e *testFilterEncoder) Close() error            { return nil }

// waitForTestSignal waits for a test goroutine to signal completion.
func waitForTestSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for test signal")
	}
}

// TestFilterDocumentFileCloseWaitsForRead tests that close waits for an
// in-progress Read before closing the pipeline and encoder.
func TestFilterDocumentFileCloseWaitsForRead(t *testing.T) {
	readStarted := make(chan struct{})
	allowRead := make(chan struct{})
	var pipelineCloses atomic.Int32

	pipeline := &testFilterPipeline{
		readFunc: func(imgconv.Row) (int, error) {
			close(readStarted)
			<-allowRead
			return 0, io.EOF
		},
		closeFunc: func() {
			pipelineCloses.Add(1)
		},
	}

	file := &filterDocumentFile{
		pipeline: pipeline,
		encoder:  &testFilterEncoder{},
		row:      imgconv.RowEmpty{},
		output:   &bytes.Buffer{},
	}

	readDone := make(chan struct{})
	go func() {
		file.Read(make([]byte, 16))
		close(readDone)
	}()

	waitForTestSignal(t, readStarted)

	closeDone := make(chan struct{})
	go func() {
		file.close()
		close(closeDone)
	}()

	select {
	case <-closeDone:
		t.Fatal("close returned while Read was in progress")
	case <-time.After(50 * time.Millisecond):
	}

	close(allowRead)
	waitForTestSignal(t, readDone)
	waitForTestSignal(t, closeDone)

	if pipelineCloses.Load() != 1 {
		t.Errorf("pipeline closed %d times, want 1", pipelineCloses.Load())
	}
}

// blockingDocumentFile blocks while reading until its pipe is closed.
type blockingDocumentFile struct {
	reader      *io.PipeReader
	readStarted chan struct{}
	readOnce    sync.Once
}

func (f *blockingDocumentFile) Format() string {
	return imgconv.MIMETypePNG
}

func (f *blockingDocumentFile) Read(p []byte) (int, error) {
	f.readOnce.Do(func() {
		close(f.readStarted)
	})
	return f.reader.Read(p)
}

// blockingDocument provides a document whose Close interrupts a blocked read.
type blockingDocument struct {
	file   *blockingDocumentFile
	writer *io.PipeWriter
}

func (d *blockingDocument) Resolution() Resolution {
	return Resolution{200, 200}
}

func (d *blockingDocument) Next() (DocumentFile, error) {
	return d.file, nil
}

func (d *blockingDocument) Close() error {
	return d.writer.Close()
}

type pipeReader struct {
	imgconv.Reader
	reader      *io.PipeReader
	readStarted chan struct{}
	readOnce    sync.Once
}

func (p *pipeReader) Read(imgconv.Row) (int, error) {
	p.readOnce.Do(func() {
		close(p.readStarted)
	})

	var buf [1]byte
	_, err := p.reader.Read(buf[:])
	return 0, err
}

func (p *pipeReader) Close() {
	_ = p.reader.Close()
}

// TestFilterCloseInterruptsBlockedOperations tests that Close interrupts
// both a blocked Next() and a blocked Read().
func TestFilterCloseInterruptsBlockedOperations(t *testing.T) {
	t.Run("Next", func(t *testing.T) {
		reader, writer := io.Pipe()
		defer reader.Close()
		defer writer.Close()

		doc := &blockingDocument{
			file: &blockingDocumentFile{
				reader:      reader,
				readStarted: make(chan struct{}),
			},
			writer: writer,
		}

		filter := NewFilter(doc, FilterOptions{})

		nextDone := make(chan error, 1)
		go func() {
			_, err := filter.Next()
			nextDone <- err
		}()

		waitForTestSignal(t, doc.file.readStarted)

		closeDone := make(chan error, 1)
		go func() {
			closeDone <- filter.Close()
		}()

		select {
		case err := <-nextDone:
			if err == nil {
				t.Fatal("Next() unexpectedly succeeded")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Next() remained blocked after Close()")
		}

		select {
		case err := <-closeDone:
			if err != nil {
				t.Fatalf("Close() failed: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Close() remained blocked")
		}
	})

	t.Run("Read", func(t *testing.T) {
		reader, writer := io.Pipe()
		defer reader.Close()
		defer writer.Close()

		doc := &blockingDocument{
			writer: writer,
		}
		filter := NewFilter(doc, FilterOptions{})

		pipeline := &pipeReader{
			reader:      reader,
			readStarted: make(chan struct{}),
		}

		file := &filterDocumentFile{
			filter:   filter,
			pipeline: pipeline,
			encoder:  &testFilterEncoder{},
			row:      imgconv.RowEmpty{},
			output:   &bytes.Buffer{},
		}

		filter.curfile = file

		readDone := make(chan error, 1)
		go func() {
			_, err := file.Read(make([]byte, 16))
			readDone <- err
		}()

		waitForTestSignal(t, pipeline.readStarted)

		closeDone := make(chan error, 1)
		go func() {
			closeDone <- filter.Close()
		}()

		select {
		case err := <-readDone:
			if err == nil {
				t.Fatal("Read() unexpectedly succeeded")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Read() remained blocked after Close()")
		}

		select {
		case err := <-closeDone:
			if err != nil {
				t.Fatalf("Close() failed: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Close() remained blocked")
		}
	})
}
