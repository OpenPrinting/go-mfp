// MFP - Multi-Function Printers and scanners toolkit
// Virtual USB/IP device emulator for testing and fuzzing
//
// Copyright (C) 2025 and up by GO-MFP authors.
// See LICENSE for license terms and conditions
//
// Virtual printer device

package usbip

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/OpenPrinting/go-mfp/log"
	"github.com/OpenPrinting/go-mfp/proto/ieee1284"
	"github.com/OpenPrinting/go-mfp/proto/usb"
	"github.com/OpenPrinting/go-mfp/transport"
)

// NewPrinter creates the new USBIP virtual printer.
//
// It forwards the IPP over USB requests to the provided
// [http.Handler] and legacy unidirectional and bidirectional
// print requests to the provided [ieee1284.Printer]s.
//
// Interfaces are classified by their function (see
// [usb.InterfaceDescriptor.EffectiveFunction]), so devices that
// use non-standard Class/SubClass/Protocol combinations for the
// standard functions are supported as well.
func NewPrinter(ctx context.Context,
	desc usb.DeviceDescriptor,
	handler http.Handler,
	printers []*ieee1284.Printer) (*Device, error) {

	// Validate things
	cntLegacy := desc.CntFunction(usb.FunctionPrinterUnidir) +
		desc.CntFunction(usb.FunctionPrinterBidir)
	cntIPPUSB := desc.CntFunction(usb.FunctionIPPUSB)

	if cntLegacy > len(printers) {
		err := fmt.Errorf("not enough ieee1284.Printer (want %d have %d)",
			cntLegacy, len(printers))
		return nil, err
	}

	if cntIPPUSB > 0 && handler == nil {
		err := errors.New("device has IPP over USB interface but handler not provided")
		return nil, err
	}

	// Create USB device
	dev, err := NewDevice(desc)
	if err != nil {
		return nil, err
	}

	// Initialize I/O on IEEE-1284 interfaces
	if cntLegacy > 0 {
		match := func(alt usb.InterfaceDescriptor) bool {
			return alt.EffectiveFunction().IsPrinter()
		}

		endpointsByInterface := dev.EndpointsByFunc(match)
		for i, endpoints := range endpointsByInterface {
			if i < len(printers) {
				go runLegacyPrinter(ctx, endpoints,
					printers[i])
			}
		}
	}

	// IPP over USB is the HTTP-based protocol.
	// Create HTTP server on a top of the USB device endpoints.
	if cntIPPUSB > 0 {
		srv := transport.NewServer(ctx, nil, handler)

		endpointsByInterface := dev.EndpointsByFunction(usb.FunctionIPPUSB)
		pairs := []EndpointPair{}

		for _, endpoints := range endpointsByInterface {
			in, out := EndpointsInOut(endpoints)
			if in != nil && out != nil {
				pairs = append(pairs, EndpointPair{in, out})
			}
		}

		listener := NewEndpointListener(pairs)
		dev.OnUnplug = listener.CloseConns

		go srv.Serve(listener)
	}

	return dev, nil
}

// runLegacyPrinter pipes data between a USB endpoint and an
// IEEE 1284 printer in both directions:
//   - Host to printer: endpoint.Read() → printer.Write()
//   - Printer to host: printer.Read() → endpoint.Write()
func runLegacyPrinter(ctx context.Context, endpoints []*Endpoint,
	printer *ieee1284.Printer) {

	// Locate input and output endpoints
	in, out := EndpointsInOut(endpoints)

	// Host → Printer
	if out != nil {
		go func() {
			buf := make([]byte, 512)
			for {
				n, err := out.Read(buf)
				if err != nil {
					log.Debug(ctx, "usbip: legacy printer: "+
						"endpoint read: %s", err)
					printer.Close()
					return
				}
				printer.Write(buf[:n])
			}
		}()
	}

	// Printer → Host
	if in != nil {
		go func() {
			buf := make([]byte, 512)
			for {
				n, err := printer.Read(buf)
				if err != nil {
					log.Debug(ctx, "usbip: legacy printer: "+
						"printer read: %s", err)
					return
				}
				in.Write(buf[:n])
			}
		}()
	}
}
