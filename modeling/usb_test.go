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
	"strings"
	"testing"

	"github.com/OpenPrinting/go-mfp/internal/assert"
	"github.com/OpenPrinting/go-mfp/internal/testutils"
	"github.com/OpenPrinting/go-mfp/proto/usb"
)

// TestUSBInterfaceFunction tests the Model.Write/Model.Read round trip
// of the usb.InterfaceDescriptor.Function field.
func TestUSBInterfaceFunction(t *testing.T) {
	iff := func(cls, sub, proto uint8, f usb.InterfaceFunction) usb.Interface {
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
				iff(7, 1, 2, usb.FunctionDefault),
				iff(255, 9, 1, usb.FunctionIPPUSB),
				iff(255, 1, 1, usb.FunctionPrinterUnidir),
				iff(255, 2, 2, usb.FunctionPrinterBidir),
				iff(7, 1, 4, usb.FunctionOther),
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
	if n := strings.Count(text, "Function = "); n != 4 {
		t.Errorf("Model.Write: expected 4 Function entries, "+
			"present %d:\n%s", n, text)
	}

	for _, s := range []string{
		"Function = usb.IPP_USB",
		"Function = usb.PRINTER_UNIDIR",
		"Function = usb.PRINTER_BIDIR",
		"Function = usb.OTHER",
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

// TestUSBInterfaceFunctionErrors tests decoding errors of the
// usb.InterfaceDescriptor.Function field.
func TestUSBInterfaceFunctionErrors(t *testing.T) {
	tests := []struct {
		function string
		err      string
	}{
		{"usb.IN", "can't convert"},
		{"'IPP_USB'", ""},
		{"'ipp_usb'", "can't convert"},
		{"1", "can't convert"},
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
		}
	}
}

// TestUSBExamplesHP verifies that HP example models, that implement
// IPP over USB at the vendor-specific 255/9/1 interfaces, are
// properly decoded.
func TestUSBExamplesHP(t *testing.T) {
	examples := []string{
		"examples/HP-LaserJet-M402dn.py",
		"examples/HP-LaserJet-MFP-M426fdn.py",
	}

	for _, file := range examples {
		model, err := NewModel()
		assert.NoError(err)

		err = model.Load(file)
		if err != nil {
			model.Close()
			t.Errorf("%s: %s", file, err)
			continue
		}

		desc := model.GetUSBDeviceDescriptor()
		model.Close()

		if desc == nil {
			t.Errorf("%s: missed USB Device Descriptor", file)
			continue
		}

		if n := desc.CntFunction(usb.FunctionIPPUSB); n != 2 {
			t.Errorf("%s: expected 2 IPP over USB interfaces, "+
				"present %d", file, n)
		}

		if n := desc.CntMatch(usb.ClassIDIPPUSB); n != 0 {
			t.Errorf("%s: unexpected 7/1/4 interfaces: %d",
				file, n)
		}
	}
}
