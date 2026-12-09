// MFP - Multi-Function Printers and scanners toolkit
// Virtual USB/IP device emulator for testing and fuzzing
//
// Copyright (C) 2025 and up by GO-MFP authors.
// See LICENSE for license terms and conditions
//
// Tests for interfaces with non-standard Class/SubClass/Protocol

package usbip

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/OpenPrinting/go-mfp/proto/usb"
)

// vendorIPPUsbPrinter creates a printer with one vendor-specific
// 255/9/1 interface (as used by some HP printers), with the given
// Function (class override).
func vendorIPPUsbPrinter(ctx context.Context, t *testing.T,
	f usb.ClassID) *Device {

	desc := usb.DeviceDescriptor{
		BCDUSB: 0x0200, Speed: usb.SpeedHigh, BMaxPacketSize: 64,
		Configurations: []usb.ConfigurationDescriptor{{
			BConfigurationValue: 1,
			Interfaces: []usb.Interface{{AltSettings: []usb.InterfaceDescriptor{{
				BInterfaceClass: 255, BInterfaceSubClass: 9, BInterfaceProtocol: 1,
				Function: f,
				Endpoints: []usb.EndpointDescriptor{
					{Type: usb.EndpointIn, BMAttributes: usb.XferBulk, WMaxPacketSize: 512},
					{Type: usb.EndpointOut, BMAttributes: usb.XferBulk, WMaxPacketSize: 512},
				},
			}}}},
		}},
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "0")
		w.Header().Set("X-Path", r.URL.Path)
	})

	dev, err := NewPrinter(ctx, desc, handler, nil)
	if err != nil {
		t.Fatal(err)
	}
	return dev
}

// usbClassIPP is the standard IPP over USB class
var usbClassIPP = usb.ClassID{Class: 7, SubClass: 1, Protocol: 4}

// TestVendorIPPUsbWithFunction: a 255/9/1 interface with Function
// set to 7/1/4 serves IPP over USB (HTTP) requests.
func TestVendorIPPUsbWithFunction(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dev := vendorIPPUsbPrinter(ctx, t, usbClassIPP)
	cli := startServer(t, dev)
	defer cli.Close()

	req := "GET /ipp/print HTTP/1.1\r\nHost: localhost\r\n\r\n"
	go func() {
		cli.Write(cmdSubmit(1, false, 1, uint32(len(req)), []byte(req)))
		cli.Write(cmdSubmit(2, true, 1, 16384, nil))
	}()

	var rsp string
	for i := 0; i < 2; i++ {
		var b [48]byte
		cli.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, err := io.ReadFull(cli, b[:]); err != nil {
			t.Fatalf("read RET_SUBMIT: %v", err)
		}
		if binary.BigEndian.Uint32(b[4:]) == 2 {
			data := make([]byte, binary.BigEndian.Uint32(b[24:]))
			io.ReadFull(cli, data)
			rsp = string(data)
		}
	}

	if !strings.HasPrefix(rsp, "HTTP/1.1 200") ||
		!strings.Contains(rsp, "X-Path: /ipp/print") {
		t.Fatalf("bad IPP over USB response: %q", rsp)
	}
}

// TestVendorIPPUsbWithoutFunction: without the Function override,
// a 255/9/1 interface is not IPP over USB, so the HTTP server
// must not be attached to it.
func TestVendorIPPUsbWithoutFunction(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dev := vendorIPPUsbPrinter(ctx, t, usb.ClassID{})
	if dev.OnUnplug != nil {
		t.Fatalf("255/9/1 without Function: HTTP server attached")
	}

	dev = vendorIPPUsbPrinter(ctx, t, usbClassIPP)
	if dev.OnUnplug == nil {
		t.Fatalf("255/9/1 with Function=7/1/4: HTTP server not attached")
	}
}

// TestNewPrinterIPPUsbRequiresHandler: device with IPP over USB
// interface requires the http.Handler.
func TestNewPrinterIPPUsbRequiresHandler(t *testing.T) {
	desc := usb.DeviceDescriptor{
		BCDUSB: 0x0200, Speed: usb.SpeedHigh, BMaxPacketSize: 64,
		Configurations: []usb.ConfigurationDescriptor{{
			BConfigurationValue: 1,
			Interfaces: []usb.Interface{{AltSettings: []usb.InterfaceDescriptor{{
				BInterfaceClass: 255, BInterfaceSubClass: 9, BInterfaceProtocol: 1,
				Function: usbClassIPP,
				Endpoints: []usb.EndpointDescriptor{
					{Type: usb.EndpointIn, BMAttributes: usb.XferBulk, WMaxPacketSize: 512},
					{Type: usb.EndpointOut, BMAttributes: usb.XferBulk, WMaxPacketSize: 512},
				},
			}}}},
		}},
	}

	_, err := NewPrinter(context.Background(), desc, nil, nil)
	if err == nil {
		t.Fatalf("NewPrinter: expected error, got nil")
	}
}
