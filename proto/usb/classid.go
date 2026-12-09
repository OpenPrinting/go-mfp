// MFP - Multi-Function Printers and scanners toolkit
// Virtual USB/IP device emulator for testing and fuzzing
//
// Copyright (C) 2025 and up by GO-MFP authors.
// See LICENSE for license terms and conditions
//
// ClassID type

package usb

// ClassID represents combination of Class, SubClass and Protocol
// code, useful to identify the [InterfaceDescriptor] by its function.
type ClassID struct {
	Class    uint8
	SubClass uint8
	Protocol uint8
}

// IsZero reports if ClassID is zero (all fields are 0).
func (id ClassID) IsZero() bool {
	return id == ClassID{}
}
