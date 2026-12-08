// MFP - Multi-Function Printers and scanners toolkit
// Virtual USB/IP device emulator for testing and fuzzing
//
// Copyright (C) 2025 and up by GO-MFP authors.
// See LICENSE for license terms and conditions
//
// ClassID type

package usb

import "fmt"

// ClassID represents combination of Class, SubClass and Protocol
// code, useful to identify the [InterfaceDescriptor] by its function.
type ClassID struct {
	Class    uint8
	SubClass uint8
	Protocol uint8
}

// Well-known ClassIDs of the printer class interfaces.
var (
	// ClassIDPrinterUnidir is the unidirectional printer (7/1/1).
	ClassIDPrinterUnidir = ClassID{Class: 7, SubClass: 1, Protocol: 1}

	// ClassIDPrinterBidir is the bidirectional printer (7/1/2).
	ClassIDPrinterBidir = ClassID{Class: 7, SubClass: 1, Protocol: 2}

	// ClassIDIPPUSB is the IPP over USB interface (7/1/4).
	ClassIDIPPUSB = ClassID{Class: 7, SubClass: 1, Protocol: 4}
)

// String returns string representation of the ClassID, as
// Class/SubClass/Protocol.
func (id ClassID) String() string {
	return fmt.Sprintf("%d/%d/%d", id.Class, id.SubClass, id.Protocol)
}

// Function returns the [InterfaceFunction], implied by the ClassID.
//
// For the ClassIDs that don't correspond to any of the known
// functions, [FunctionOther] is returned.
func (id ClassID) Function() InterfaceFunction {
	switch id {
	case ClassIDPrinterUnidir:
		return FunctionPrinterUnidir
	case ClassIDPrinterBidir:
		return FunctionPrinterBidir
	case ClassIDIPPUSB:
		return FunctionIPPUSB
	}

	return FunctionOther
}

// InterfaceFunction defines how the interface is used by
// the printer device.
//
// Normally, the function is implied by the interface's
// Class/SubClass/Protocol combination (see [ClassID.Function]),
// but some devices use non-standard combinations for the
// standard functions. For example, some HP printers implement
// IPP over USB at interfaces with the vendor-specific 255/9/1
// combination instead of the standard 7/1/4.
//
// [InterfaceDescriptor.Function] allows to express this
// fact explicitly.
type InterfaceFunction int

// InterfaceFunction values:
const (
	// FunctionDefault means that the function is implied by the
	// interface's Class/SubClass/Protocol (see [ClassID.Function]).
	FunctionDefault InterfaceFunction = iota

	// FunctionOther is any function, not handled by the printer
	// emulation (vendor-specific, scanner, storage and so on).
	FunctionOther

	// FunctionPrinterUnidir is the unidirectional printer
	// (the standard combination is 7/1/1).
	FunctionPrinterUnidir

	// FunctionPrinterBidir is the bidirectional printer
	// (the standard combination is 7/1/2).
	FunctionPrinterBidir

	// FunctionIPPUSB is the IPP over USB
	// (the standard combination is 7/1/4).
	FunctionIPPUSB
)

// String returns the name of the InterfaceFunction.
//
// The returned names are the same as used in the Python
// models (e.g., "IPP_USB" for usb.IPP_USB).
func (f InterfaceFunction) String() string {
	switch f {
	case FunctionDefault:
		return "DEFAULT"
	case FunctionOther:
		return "OTHER"
	case FunctionPrinterUnidir:
		return "PRINTER_UNIDIR"
	case FunctionPrinterBidir:
		return "PRINTER_BIDIR"
	case FunctionIPPUSB:
		return "IPP_USB"
	}

	return fmt.Sprintf("Unknown(%d)", int(f))
}

// DecodeInterfaceFunction decodes [InterfaceFunction] out of its
// string representation, as returned by [InterfaceFunction.String].
//
// It returns FunctionDefault and false, if string is not recognized.
func DecodeInterfaceFunction(s string) (InterfaceFunction, bool) {
	for f := FunctionDefault; f <= FunctionIPPUSB; f++ {
		if s == f.String() {
			return f, true
		}
	}
	return FunctionDefault, false
}

// IsPrinter reports whether the function is one of the legacy
// IEEE-1284 printer functions (unidirectional or bidirectional).
//
// These interfaces respond to the printer class-specific
// requests (GET_DEVICE_ID and so on) and are connected
// to the IEEE-1284 printer by the emulator.
func (f InterfaceFunction) IsPrinter() bool {
	return f == FunctionPrinterUnidir || f == FunctionPrinterBidir
}
