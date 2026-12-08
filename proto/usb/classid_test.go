// MFP - Multi-Function Printers and scanners toolkit
// Virtual USB/IP device emulator for testing and fuzzing
//
// Copyright (C) 2025 and up by GO-MFP authors.
// See LICENSE for license terms and conditions
//
// ClassID and InterfaceFunction tests

package usb

import "testing"

// TestClassIDFunction tests ClassID.Function
func TestClassIDFunction(t *testing.T) {
	tests := []struct {
		id   ClassID
		want InterfaceFunction
	}{
		{ClassID{7, 1, 1}, FunctionPrinterUnidir},
		{ClassID{7, 1, 2}, FunctionPrinterBidir},
		{ClassID{7, 1, 4}, FunctionIPPUSB},
		{ClassID{7, 1, 3}, FunctionOther},
		{ClassID{255, 9, 1}, FunctionOther},
		{ClassID{0, 0, 0}, FunctionOther},
	}

	for _, test := range tests {
		got := test.id.Function()
		if got != test.want {
			t.Errorf("%s: expected %s, present %s",
				test.id, test.want, got)
		}
	}
}

// TestInterfaceDescriptorEffectiveFunction tests
// InterfaceDescriptor.EffectiveFunction
func TestInterfaceDescriptorEffectiveFunction(t *testing.T) {
	tests := []struct {
		alt  InterfaceDescriptor
		want InterfaceFunction
	}{
		{
			// Standard IPP over USB
			alt: InterfaceDescriptor{
				BInterfaceClass:    7,
				BInterfaceSubClass: 1,
				BInterfaceProtocol: 4,
			},
			want: FunctionIPPUSB,
		},
		{
			// HP vendor-specific IPP over USB, no override
			alt: InterfaceDescriptor{
				BInterfaceClass:    255,
				BInterfaceSubClass: 9,
				BInterfaceProtocol: 1,
			},
			want: FunctionOther,
		},
		{
			// HP vendor-specific IPP over USB, with override
			alt: InterfaceDescriptor{
				BInterfaceClass:    255,
				BInterfaceSubClass: 9,
				BInterfaceProtocol: 1,
				Function:           FunctionIPPUSB,
			},
			want: FunctionIPPUSB,
		},
		{
			// Standard function explicitly disabled
			alt: InterfaceDescriptor{
				BInterfaceClass:    7,
				BInterfaceSubClass: 1,
				BInterfaceProtocol: 4,
				Function:           FunctionOther,
			},
			want: FunctionOther,
		},
	}

	for _, test := range tests {
		got := test.alt.EffectiveFunction()
		if got != test.want {
			t.Errorf("%s (Function=%s): expected %s, present %s",
				test.alt.ClassID(), test.alt.Function,
				test.want, got)
		}
	}
}

// TestDeviceDescriptorCntFunction tests DeviceDescriptor.CntFunction
func TestDeviceDescriptorCntFunction(t *testing.T) {
	iff := func(cls, sub, proto uint8, f InterfaceFunction) Interface {
		return Interface{AltSettings: []InterfaceDescriptor{{
			BInterfaceClass:    cls,
			BInterfaceSubClass: sub,
			BInterfaceProtocol: proto,
			Function:           f,
		}}}
	}

	// Layout of HP LaserJet M402dn
	desc := DeviceDescriptor{
		Configurations: []ConfigurationDescriptor{{
			Interfaces: []Interface{
				iff(7, 1, 2, FunctionDefault),
				iff(255, 4, 1, FunctionDefault),
				iff(255, 4, 1, FunctionDefault),
				iff(255, 9, 1, FunctionIPPUSB),
				iff(255, 9, 1, FunctionIPPUSB),
			},
		}},
	}

	tests := []struct {
		f    InterfaceFunction
		want int
	}{
		{FunctionPrinterUnidir, 0},
		{FunctionPrinterBidir, 1},
		{FunctionIPPUSB, 2},
		{FunctionOther, 2},
	}

	for _, test := range tests {
		got := desc.CntFunction(test.f)
		if got != test.want {
			t.Errorf("CntFunction(%s): expected %d, present %d",
				test.f, test.want, got)
		}
	}

	// CntMatch still works on the raw class codes
	if n := desc.CntMatch(ClassIDIPPUSB); n != 0 {
		t.Errorf("CntMatch(%s): expected 0, present %d",
			ClassIDIPPUSB, n)
	}
}

// TestInterfaceFunctionString tests InterfaceFunction.String
// and DecodeInterfaceFunction
func TestInterfaceFunctionString(t *testing.T) {
	for f := FunctionDefault; f <= FunctionIPPUSB; f++ {
		s := f.String()
		f2, ok := DecodeInterfaceFunction(s)
		if !ok || f2 != f {
			t.Errorf("%s: decode: expected %d, present %d (ok=%v)",
				s, f, f2, ok)
		}
	}

	if _, ok := DecodeInterfaceFunction("ipp_usb"); ok {
		t.Errorf("DecodeInterfaceFunction must be case-sensitive")
	}

	if s := InterfaceFunction(100).String(); s != "Unknown(100)" {
		t.Errorf("InterfaceFunction(100): %q", s)
	}
}
