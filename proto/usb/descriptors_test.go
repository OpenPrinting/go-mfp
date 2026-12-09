// MFP - Multi-Function Printers and scanners toolkit
// Virtual USB/IP device emulator for testing and fuzzing
//
// Copyright (C) 2025 and up by GO-MFP authors.
// See LICENSE for license terms and conditions
//
// USB descriptors tests

package usb

import "testing"

// TestInterfaceDescriptorFunction tests how InterfaceDescriptor.Function
// affects class matching.
func TestInterfaceDescriptorFunction(t *testing.T) {
	ipp := ClassID{Class: 7, SubClass: 1, Protocol: 4}
	hp := ClassID{Class: 255, SubClass: 9, Protocol: 1}

	plain := InterfaceDescriptor{
		BInterfaceClass:    255,
		BInterfaceSubClass: 9,
		BInterfaceProtocol: 1,
	}

	override := plain
	override.Function = ipp

	// Without Function, interface matches its own class
	if plain.EffectiveClassID() != hp || !plain.Match(hp) || plain.Match(ipp) {
		t.Errorf("no Function: EffectiveClassID=%v", plain.EffectiveClassID())
	}

	// With Function, interface matches the override; ClassID()
	// still returns what the USB host sees
	if override.EffectiveClassID() != ipp || !override.Match(ipp) ||
		override.Match(hp) {
		t.Errorf("Function=7/1/4: EffectiveClassID=%v",
			override.EffectiveClassID())
	}

	if override.ClassID() != hp {
		t.Errorf("Function=7/1/4: ClassID=%v", override.ClassID())
	}

	// CntMatch and Contains respect the override
	desc := DeviceDescriptor{
		Configurations: []ConfigurationDescriptor{{
			Interfaces: []Interface{
				{AltSettings: []InterfaceDescriptor{plain}},
				{AltSettings: []InterfaceDescriptor{override}},
				{AltSettings: []InterfaceDescriptor{override}},
			},
		}},
	}

	if n := desc.CntMatch(ipp); n != 2 {
		t.Errorf("CntMatch(7/1/4): expected 2, present %d", n)
	}

	if n := desc.CntMatch(hp); n != 1 {
		t.Errorf("CntMatch(255/9/1): expected 1, present %d", n)
	}

	if !desc.Contains(7, 1, 4) {
		t.Errorf("Contains(7, 1, 4): expected true")
	}
}
