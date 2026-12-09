// MFP - Miulti-Function Printers and scanners toolkit
// Printer and scanner modeling.
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// Tests for USB part of the Model

package modeling

import (
	"bytes"
	_ "embed" // For go:embed to work
	"strings"
	"testing"

	"github.com/OpenPrinting/go-mfp/internal/assert"
	"github.com/OpenPrinting/go-mfp/internal/testutils"
	"github.com/OpenPrinting/go-mfp/proto/usb"
)

// Example models are embedded at build time, as tests may not
// have access to the source tree at runtime (outside of testdata).
var (
	//go:embed examples/HP-LaserJet-M402dn.py
	testModelHPLaserJetM402dn string

	//go:embed examples/HP-LaserJet-MFP-M426fdn.py
	testModelHPLaserJetMFPM426fdn string
)

// TestUSBFunction tests the Model.Write/Model.Read round trip
// of the usb.InterfaceDescriptor.Function field.
func TestUSBFunction(t *testing.T) {
	iff := func(cls, sub, proto uint8, f usb.ClassID) usb.Interface {
		return usb.Interface{AltSettings: []usb.InterfaceDescriptor{{
			BInterfaceClass:    cls,
			BInterfaceSubClass: sub,
			BInterfaceProtocol: proto,
			Function:           f,
		}}}
	}

	desc := &usb.DeviceDescriptor{
		BCDUSB: usb.USB20,
		Configurations: []usb.ConfigurationDescriptor{{
			BConfigurationValue: 1,
			Interfaces: []usb.Interface{
				iff(7, 1, 2, usb.ClassID{}),
				iff(255, 9, 1, usb.ClassID{Class: 7, SubClass: 1, Protocol: 4}),
				iff(255, 2, 2, usb.ClassID{Class: 7, SubClass: 1, Protocol: 2}),
			},
		}},
	}

	model, err := NewModel()
	assert.NoError(err)
	defer model.Close()

	buf := &bytes.Buffer{}
	model.SetUSBDeviceDescriptor(desc)
	err = model.Write(buf)
	if err != nil {
		t.Fatalf("Model.Write: %s", err)
	}

	// Function must be written only when explicitly set
	text := buf.String()
	if n := strings.Count(text, "Function = "); n != 2 {
		t.Errorf("Model.Write: expected 2 Function entries, "+
			"present %d:\n%s", n, text)
	}

	for _, s := range []string{
		"Function = usb.Class(7, 1, 4)",
		"Function = usb.Class(7, 1, 2)",
	} {
		if !strings.Contains(text, s) {
			t.Errorf("Model.Write: missed %q:\n%s", s, text)
		}
	}

	// Read it back
	model2, err := NewModel()
	assert.NoError(err)
	defer model2.Close()

	err = model2.Read("test", buf)
	if err != nil {
		t.Fatalf("Model.Read: %s", err)
	}

	diff := testutils.Diff(desc, model2.GetUSBDeviceDescriptor())
	if diff != "" {
		t.Errorf("Model.Write/Model.Read:\n%s", diff)
	}
}

// TestUSBFunctionSyntax tests accepted and rejected forms of the
// usb.InterfaceDescriptor.Function field.
func TestUSBFunctionSyntax(t *testing.T) {
	ipp := usb.ClassID{Class: 7, SubClass: 1, Protocol: 4}

	tests := []struct {
		function string
		want     usb.ClassID
		err      string
	}{
		{function: "usb.Class(7, 1, 4)", want: ipp},
		{function: "(7, 1, 4)", want: ipp},
		{function: "[7, 1, 4]", want: ipp},
		{function: "(7, 1)", err: "expected 3 items"},
		{function: "(7, 1, 4, 0)", err: "expected 3 items"},
		{function: "(7, 1, 256)", err: "range 0...255"},
		{function: "(7, 1, -1)", err: "range 0...255"},
		{function: "(7, 1, 'x')", err: "range 0...255"},
		{function: "'714'", err: "can't convert"},
		{function: "714", err: "can't convert"},
	}

	for _, test := range tests {
		src := "usb.device = usb.DeviceDescriptor(\n" +
			"    bcdUSB = '2.0',\n" +
			"    Configurations = [usb.ConfigurationDescriptor(\n" +
			"        Interfaces = [usb.Interface(AltSettings = [\n" +
			"            usb.InterfaceDescriptor(\n" +
			"                bInterfaceClass = 255,\n" +
			"                Function = " + test.function + ",\n" +
			"            ),\n" +
			"        ])],\n" +
			"    )],\n" +
			")\n"

		model, err := NewModel()
		assert.NoError(err)

		err = model.Read("test", strings.NewReader(src))
		desc := model.GetUSBDeviceDescriptor()
		model.Close()

		switch {
		case test.err == "" && err != nil:
			t.Errorf("Function = %s: unexpected error: %s",
				test.function, err)

		case test.err != "" && err == nil:
			t.Errorf("Function = %s: error expected", test.function)

		case test.err != "" && !strings.Contains(err.Error(), test.err):
			t.Errorf("Function = %s: error mismatch:\n"+
				"expected: %s\npresent:  %s",
				test.function, test.err, err)

		case test.err == "":
			got := desc.Configurations[0].Interfaces[0].
				AltSettings[0].Function
			if got != test.want {
				t.Errorf("Function = %s: expected %v, present %v",
					test.function, test.want, got)
			}
		}
	}
}

// TestUSBExamplesHP verifies that HP example models, that implement
// IPP over USB at the vendor-specific 255/9/1 interfaces, are
// properly decoded.
func TestUSBExamplesHP(t *testing.T) {
	examples := []struct {
		name, src string
	}{
		{"HP-LaserJet-M402dn.py", testModelHPLaserJetM402dn},
		{"HP-LaserJet-MFP-M426fdn.py", testModelHPLaserJetMFPM426fdn},
	}

	ipp := usb.ClassID{Class: 7, SubClass: 1, Protocol: 4}

	for _, ex := range examples {
		model, err := NewModel()
		assert.NoError(err)

		err = model.Read(ex.name, strings.NewReader(ex.src))
		desc := model.GetUSBDeviceDescriptor()
		model.Close()

		if err != nil {
			t.Errorf("%s: %s", ex.name, err)
			continue
		}

		if desc == nil {
			t.Errorf("%s: missed USB Device Descriptor", ex.name)
			continue
		}

		if n := desc.CntMatch(ipp); n != 2 {
			t.Errorf("%s: expected 2 IPP over USB interfaces, "+
				"present %d", ex.name, n)
		}
	}
}
