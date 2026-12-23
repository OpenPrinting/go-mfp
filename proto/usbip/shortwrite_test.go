// MFP - Multi-Function Printers and scanners toolkit
// Virtual USB/IP device emulator for testing and fuzzing
//
// Copyright (C) 2025 and up by GO-MFP authors.
// See LICENSE for license terms and conditions
//
// Tests for responses that don't fit into a single bulk-IN URB

package usbip

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/OpenPrinting/go-mfp/proto/usb"
)

// usbHostConn reads and writes the IPP-over-USB byte stream, using
// one URB per call.
//
// Read rounds the URB size down to 1024 bytes and limits it to 16K,
// exactly as usbConn.Read and UsbInterface.Recv of ipp-usb do
// (all releases up to and including 0.9.34).
type usbHostConn struct {
	h    *wireHost
	urbs []int // Sizes of submitted bulk-IN URBs
}

func (c *usbHostConn) Read(b []byte) (int, error) {
	if n := len(b); n >= 1024 {
		b = b[:n&^1023]
	}
	if len(b) > 16384 {
		b = b[:16384]
	}

	c.urbs = append(c.urbs, len(b))
	c.h.submit(true, 1, nil, uint32(len(b)), nil)

	// There is only one outstanding URB, so the next RET is for it.
	select {
	case r, ok := <-c.h.rets:
		if !ok {
			return 0, io.ErrUnexpectedEOF
		}
		if r.status != 0 {
			return 0, r.status
		}
		return copy(b, r.data), nil
	case <-time.After(2 * time.Second):
		return 0, errors.New("bulk-IN URB never completed")
	}
}

func (c *usbHostConn) Write(b []byte) (int, error) {
	r := c.h.wait(c.h.submit(false, 1, nil, uint32(len(b)), b))
	if r.status != 0 {
		return 0, r.status
	}
	return len(b), nil
}

// newIppUsbDevice creates a printer with the single 7/1/4 interface.
func newIppUsbDevice(t *testing.T, handler http.Handler) *Device {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	desc := usb.DeviceDescriptor{
		BCDUSB: 0x0200, Speed: usb.SpeedHigh, BMaxPacketSize: 64,
		Configurations: []usb.ConfigurationDescriptor{{
			BConfigurationValue: 1,
			Interfaces: []usb.Interface{{AltSettings: []usb.InterfaceDescriptor{{
				BInterfaceClass: 7, BInterfaceSubClass: 1, BInterfaceProtocol: 4,
				Endpoints: []usb.EndpointDescriptor{
					{Type: usb.EndpointIn, BMAttributes: usb.XferBulk, WMaxPacketSize: 512},
					{Type: usb.EndpointOut, BMAttributes: usb.XferBulk, WMaxPacketSize: 512},
				},
			}}}},
		}},
	}

	dev, err := NewPrinter(ctx, desc, handler, nil)
	if err != nil {
		t.Fatal(err)
	}
	return dev
}

// TestServerChunkedResponse: the host downloads a large response of
// unknown length (a scanned page). It must arrive unmodified.
//
// The response is chunked. When chunk header happens to be split between
// two bulk-IN URBs, bufio.Reader at the host side asks for less than
// 4096 bytes, while http.Server still flushes its 4096-byte buffer.
func TestServerChunkedResponse(t *testing.T) {
	page := make([]byte, 1024*1024)
	for i := range page {
		page[i] = byte(i>>8) ^ byte(i)
	}

	dev := newIppUsbDevice(t, http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/jpeg")
			for data := page; len(data) > 0; {
				n, err := w.Write(data[:min(5000, len(data))])
				if err != nil {
					t.Logf("device: ResponseWriter.Write: %v", err)
					return
				}
				data = data[n:]
			}
		}))

	conn := &usbHostConn{h: newWireHost(t, dev)}
	io.WriteString(conn, "GET /eSCL/ScanJobs/1/NextDocument HTTP/1.1\r\n"+
		"Host: localhost\r\n\r\n")

	// Receive and decode the response, like ipp-usb does
	rsp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("http.ReadResponse: %v", err)
	}

	got := make([]byte, 0, len(page))
	buf := make([]byte, 32768)
	for err == nil {
		var n int
		n, err = rsp.Body.Read(buf)
		got = append(got, buf[:n]...)
	}

	if err != io.EOF || !bytes.Equal(got, page) {
		last := conn.urbs[max(0, len(conn.urbs)-4):]
		t.Fatalf("host: received %d of %d bytes, err=%v, last IN URBs: %d",
			len(got), len(page), err, last)
	}
}

// TestServerResponseLargerThanURB: the response header and body don't
// fit into the bulk-IN URB, so the host needs several of them.
func TestServerResponseLargerThanURB(t *testing.T) {
	body := bytes.Repeat([]byte("0123456789abcdef"), 192) // 3072 bytes
	dev := newIppUsbDevice(t, http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "3072")
			w.Write(body)
		}))

	conn := &usbHostConn{h: newWireHost(t, dev)}
	io.WriteString(conn, "GET / HTTP/1.1\r\nHost: localhost\r\n\r\n")

	var raw []byte
	buf := make([]byte, 1024)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			t.Fatalf("host: received %d bytes, then %v", len(raw), err)
		}

		raw = append(raw, buf[:n]...)
		_, got, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
		if len(got) >= len(body) {
			if !bytes.Equal(got, body) {
				t.Fatal("body corrupted")
			}
			return
		}
	}
}
