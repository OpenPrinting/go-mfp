// MFP - Miulti-Function Printers and scanners toolkit
// IPP - Internet Printing Protocol implementation
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// CUPS requests and responses

package ipp

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/OpenPrinting/go-mfp/util/optional"
	"github.com/OpenPrinting/goipp"
)

func TestCUPSPrinterConfigurations(t *testing.T) {
	checkConfigurations := func(got, want []*CUPSPrinterConfiguration) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("Configuration count: got %d, want %d", len(got), len(want))
		}
		for i := range want {
			if got[i] == nil {
				t.Fatalf("Configuration %d is nil", i)
			}
			gotValue := reflect.ValueOf(got[i]).Elem()
			wantValue := reflect.ValueOf(want[i]).Elem()
			for j := 0; j < wantValue.NumField(); j++ {
				field := wantValue.Type().Field(j)
				if field.Name == "ObjectRawAttrs" {
					continue
				}
				gotField := gotValue.Field(j).Interface()
				wantField := wantValue.Field(j).Interface()
				if !reflect.DeepEqual(gotField, wantField) {
					t.Errorf("Configuration %d, %s: got %#v, want %#v", i, field.Name, gotField, wantField)
				}
			}
		}
	}
	configuration := &CUPSPrinterConfiguration{
		PrinterName:        optional.New("HP.1018[test]"),
		DeviceURI:          optional.New("usb://HP/LaserJet%201018"),
		PrinterInfo:        optional.New(" Text with \"quotes\", ; # = ` and \\ \n\t "),
		PrinterLocation:    optional.New(""),
		PrinterIsShared:    optional.New(false),
		JobQuotaPeriod:     optional.New(0),
		JobSheetsDefault:   []KwJobSheets{KwJobSheetsNone, KwJobSheetsNone},
		PrinterErrorPolicy: optional.New(KwPrinterErrorPolicyRetryJob),
		PrinterOrganization: []string{
			"Example, Inc.", "A; B", "A#B", "A=B", "", " Example ",
		},
		RequestingUserNameAllowed: []string{},
	}
	ppds := [][]byte{
		nil,
		{},
		[]byte("*PPD-Adobe: \"4.3\"\n"),
		[]byte("*PPD-Adobe: \"4.3\"\r\n\tindented\r\n\r\n#comment\r\n;comment\r\n[ppd.other]\r\n|pipe\r\n end \t\r"),
	}
	for _, ppd := range ppds {
		configuration.PPD = ppd
		want := []*CUPSPrinterConfiguration{
			configuration,
			{PrinterName: optional.New("Second"), PPD: []byte("second PPD")},
		}
		var data bytes.Buffer
		if err := WriteCUPSPrinterConfigurations(&data, want); err != nil {
			t.Fatal(err)
		}
		got, err := ReadCUPSPrinterConfigurations(&data)
		if err != nil {
			t.Fatal(err)
		}
		checkConfigurations(got, want)
	}

	// Pair PPD sections by queue name even when they precede the settings.
	data := "[ppd.Test]\n|PPD\n|\n[printer.Test]\nprinter-info = Test printer\n"
	got, err := ReadCUPSPrinterConfigurations(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	want := []*CUPSPrinterConfiguration{{
		PrinterName: optional.New("Test"), PrinterInfo: optional.New("Test printer"), PPD: []byte("PPD"),
	}}
	checkConfigurations(got, want)
}

func TestCUPSPrinterConfigurationsErrors(t *testing.T) {
	inputs := []string{
		"[printer.]\n",
		"[printer.Test]\nprinter-name = Other\n",
		"[printer.Test]\nunknown-attribute = true\n",
		"[printer.Test]\nprinter-is-shared = invalid\n",
		"[printer.Test]\njob-quota-period = 1.5\n",
		"[printer.Test]\nprinter-organization = invalid\n",
		"[printer.Test]\n[printer.Test]\n",
		"[ppd.Test]\n|PPD\n|\n",
		"[printer.Test]\n[ppd.Test]\n|PPD\n",
		"[printer.Test]\n[ppd.Test]\nPPD\n|\n",
		"[printer.Test]\n[ppd.Test]\n|\n|\n[ppd.Test]\n|\n|\n",
		"[unknown.Test]\n",
		"printer-info = Test\n",
	}
	for _, input := range inputs {
		if _, err := ReadCUPSPrinterConfigurations(strings.NewReader(input)); err == nil {
			t.Errorf("Expected error for %q", input)
		}
	}

	invalid := [][]*CUPSPrinterConfiguration{
		{nil},
		{{}},
		{{PrinterName: optional.New("a\nb")}},
		{{PrinterName: optional.New("Test")}, {PrinterName: optional.New("Test")}},
	}
	for _, configurations := range invalid {
		var data bytes.Buffer
		if err := WriteCUPSPrinterConfigurations(&data, configurations); err == nil {
			t.Errorf("Expected error for %#v", configurations)
		}
		if data.Len() != 0 {
			t.Error("Validation error wrote a partial configuration file")
		}
	}
	errRead := errors.New("read failed")
	if _, err := ReadCUPSPrinterConfigurations(iotest.ErrReader(errRead)); !errors.Is(err, errRead) {
		t.Errorf("Got %v, want %v", err, errRead)
	}
	reader, writer := io.Pipe()
	reader.Close()
	defer writer.Close()
	if err := WriteCUPSPrinterConfigurations(writer, []*CUPSPrinterConfiguration{{PrinterName: optional.New("Test")}}); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("Got %v, want %v", err, io.ErrClosedPipe)
	}
	var data bytes.Buffer
	if err := WriteCUPSPrinterConfigurations(&data, nil); err != nil {
		t.Fatal(err)
	}
	if configurations, err := ReadCUPSPrinterConfigurations(&data); err != nil || len(configurations) != 0 {
		t.Errorf("Empty file: got %v, %v", configurations, err)
	}
}

var (
	_ Request = &CUPSAddModifyPrinterRequest{}
	_ Request = &CUPSDeletePrinterRequest{}
	_ Request = &CUPSGetDefaultRequest{}
	_ Request = &CUPSGetPrintersRequest{}
	_ Request = &CUPSGetDevicesRequest{}
	_ Request = &CUPSGetPPDsRequest{}
	_ Request = &CUPSGetPPDRequest{}

	_ Response = &CUPSAddModifyPrinterResponse{}
	_ Response = &CUPSDeletePrinterResponse{}
	_ Response = &CUPSGetDefaultResponse{}
	_ Response = &CUPSGetPrintersResponse{}
	_ Response = &CUPSGetDevicesResponse{}
	_ Response = &CUPSGetPPDsResponse{}
	_ Response = &CUPSGetPPDResponse{}
)

// TestCupsRequests tests CUPS requests
func TestCupsRequests(t *testing.T) {
	const (
		ippVersion   = goipp.DefaultVersion
		ippRequestID = 12345
	)

	hdr := RequestHeader{
		Version:                   ippVersion,
		RequestID:                 ippRequestID,
		AttributesCharset:         DefaultCharset,
		AttributesNaturalLanguage: DefaultNaturalLanguage,
	}

	type testData struct {
		op  goipp.Op       // Operation code
		rq  Request        // Pointer to Request structure
		msg *goipp.Message // Its IPP representation
		err string         // expected decode error
	}

	tests := []testData{
		// ----- CUPSAddModifyPrinterRequest tests -----
		{
			op: 0x4003,

			rq: &CUPSAddModifyPrinterRequest{
				RequestHeader: hdr,
				PrinterURI:    "ipp://localhost/printers/TestPrinter",
				Printer: &CUPSPrinterConfiguration{
					PrinterOrganization: []string{"Example"},
					PrinterIsShared:     optional.New(false),
				},
			},

			msg: goipp.NewMessageWithGroups(
				ippVersion,
				goipp.Code(goipp.OpCupsAddModifyPrinter),
				ippRequestID,
				goipp.Groups{
					{
						Tag: goipp.TagOperationGroup,
						Attrs: []goipp.Attribute{
							goipp.MakeAttribute(
								"attributes-charset",
								goipp.TagCharset,
								goipp.String(DefaultCharset)),
							goipp.MakeAttribute(
								"attributes-natural-language",
								goipp.TagLanguage,
								goipp.String(DefaultNaturalLanguage)),
							goipp.MakeAttribute(
								"printer-uri",
								goipp.TagURI,
								goipp.String("ipp://localhost/printers/TestPrinter")),
						},
					},
					{
						Tag: goipp.TagPrinterGroup,
						Attrs: []goipp.Attribute{
							goipp.MakeAttribute(
								"printer-geo-location",
								goipp.TagUnknown,
								goipp.Void{}),
							goipp.MakeAttribute(
								"printer-is-shared",
								goipp.TagBoolean,
								goipp.Boolean(false)),
							goipp.MakeAttribute(
								"printer-organization",
								goipp.TagText,
								goipp.String("Example")),
							goipp.MakeAttribute(
								"requesting-user-name-allowed",
								goipp.TagDeleteAttr,
								goipp.Void{}),
							goipp.MakeAttribute(
								"requesting-user-name-denied",
								goipp.TagDeleteAttr,
								goipp.Void{}),
						},
					},
				},
			),
		},

		{
			rq: &CUPSAddModifyPrinterRequest{},

			msg: goipp.NewMessageWithGroups(
				ippVersion,
				goipp.Code(goipp.OpCupsAddModifyPrinter),
				ippRequestID,
				goipp.Groups{
					{
						Tag: goipp.TagOperationGroup,
						Attrs: []goipp.Attribute{
							goipp.MakeAttribute(
								"attributes-charset",
								goipp.TagInteger,
								goipp.Integer(111)),
							goipp.MakeAttribute(
								"attributes-natural-language",
								goipp.TagLanguage,
								goipp.String(DefaultNaturalLanguage)),
							goipp.MakeAttribute(
								"printer-uri",
								goipp.TagURI,
								goipp.String("ipp://localhost/printers/TestPrinter")),
						},
					},
				},
			),

			err: `IPP decode ipp.CUPSAddModifyPrinterRequest: "attributes-charset": can't use integer as charset`,
		},
		// ----- CUPSDeletePrinterRequest tests -----
		{
			op: 0x4004,

			rq: &CUPSDeletePrinterRequest{
				RequestHeader: hdr,
				PrinterURI:    "ipp://localhost/printers/TestPrinter",
			},

			msg: goipp.NewMessageWithGroups(
				ippVersion,
				goipp.Code(goipp.OpCupsDeletePrinter),
				ippRequestID,
				goipp.Groups{
					{
						Tag: goipp.TagOperationGroup,
						Attrs: []goipp.Attribute{
							goipp.MakeAttribute(
								"attributes-charset",
								goipp.TagCharset,
								goipp.String(DefaultCharset)),
							goipp.MakeAttribute(
								"attributes-natural-language",
								goipp.TagLanguage,
								goipp.String(DefaultNaturalLanguage)),
							goipp.MakeAttribute(
								"printer-uri",
								goipp.TagURI,
								goipp.String("ipp://localhost/printers/TestPrinter")),
						},
					},
				},
			),
		},

		{
			rq: &CUPSDeletePrinterRequest{},

			msg: goipp.NewMessageWithGroups(
				ippVersion,
				goipp.Code(goipp.OpCupsDeletePrinter),
				ippRequestID,
				goipp.Groups{
					{
						Tag: goipp.TagOperationGroup,
						Attrs: []goipp.Attribute{
							goipp.MakeAttribute(
								"attributes-charset",
								goipp.TagInteger,
								goipp.Integer(111)),
							goipp.MakeAttribute(
								"attributes-natural-language",
								goipp.TagLanguage,
								goipp.String(DefaultNaturalLanguage)),
							goipp.MakeAttribute(
								"printer-uri",
								goipp.TagURI,
								goipp.String("ipp://localhost/printers/TestPrinter")),
						},
					},
				},
			),

			err: `IPP decode ipp.CUPSDeletePrinterRequest: "attributes-charset": can't use integer as charset`,
		},
		// ----- CUPSGetDefaultRequest tests -----
		{
			op: 0x4001,

			rq: &CUPSGetDefaultRequest{
				RequestHeader:       hdr,
				RequestedAttributes: []string{"all"},
			},

			msg: goipp.NewMessageWithGroups(
				ippVersion,
				goipp.Code(goipp.OpCupsGetDefault),
				ippRequestID,
				goipp.Groups{
					{
						Tag: goipp.TagOperationGroup,
						Attrs: []goipp.Attribute{
							goipp.MakeAttribute(
								"attributes-charset",
								goipp.TagCharset,
								goipp.String(DefaultCharset)),
							goipp.MakeAttribute(
								"attributes-natural-language",
								goipp.TagLanguage,
								goipp.String(DefaultNaturalLanguage)),
							goipp.MakeAttribute(
								"requested-attributes",
								goipp.TagKeyword,
								goipp.String("all")),
						},
					},
				},
			),
		},

		{
			rq: &CUPSGetDefaultRequest{},

			msg: goipp.NewMessageWithGroups(
				ippVersion,
				goipp.Code(goipp.OpCupsGetDefault),
				ippRequestID,

				goipp.Groups{
					{
						Tag: goipp.TagOperationGroup,
						Attrs: []goipp.Attribute{
							goipp.MakeAttribute(
								"attributes-charset",
								goipp.TagInteger,
								goipp.Integer(111)),
							goipp.MakeAttribute(
								"attributes-natural-language",
								goipp.TagLanguage,
								goipp.String(DefaultNaturalLanguage)),
							goipp.MakeAttribute(
								"requested-attributes",
								goipp.TagKeyword,
								goipp.String("all")),
						},
					},
				},
			),

			err: `IPP decode ipp.CUPSGetDefaultRequest: "attributes-charset": can't use integer as charset`,
		},
	}

	for _, test := range tests {
		rqType := reflect.TypeOf(test.rq).Elem()

		// Test of Encode and Request interface
		if test.err == "" {
			if test.rq.GetOp() != test.op {
				t.Errorf("%s: GetOp(): expected 0x%x, present 0x%x",
					rqType, int(test.op), int(test.rq.GetOp()))
			}

			if test.rq.Header().Version != ippVersion {
				t.Errorf("%s: Header().Version: expected %s, present %s",
					rqType, ippVersion, test.rq.Header().Version)
			}

			if test.rq.Header().RequestID != ippRequestID {
				t.Errorf("%s: Header().RequestID: expected %d, present %d",
					rqType, ippRequestID, test.rq.Header().RequestID)
			}

			msg := test.rq.Encode()
			if !msg.Similar(*test.msg) {
				buf := &bytes.Buffer{}

				t.Errorf("Encode error. Message expected:")
				test.msg.Print(buf, true)
				t.Errorf("Message expected:\n%s", buf)

				buf.Reset()
				msg.Print(buf, true)
				t.Errorf("Message received:\n%s", buf)
			}
		}

		// Decode test
		rq := reflect.New(rqType).Interface().(Request)

		err := rq.Decode(test.msg, nil)
		if err == nil {
			err = errors.New("")
		}

		if err.Error() != test.err {
			t.Errorf("Error mismatch:\n  <<< %s\n  >>> %s\n", test.err, err)
		} else if test.err == "" {
			if addModify, ok := rq.(*CUPSAddModifyPrinterRequest); ok && addModify.Printer != nil {
				// Ignore saved raw attributes in the nested printer settings.
				addModify.Printer.ObjectRawAttrs = ObjectRawAttrs{}
			}
			diff := testDiffStruct(test.rq, rq)
			if diff != "" {
				t.Errorf("Decoded data doesn't match:\n%s", diff)
			}
		}
	}
}

// TestCupsRequests tests CUPS responses
func TestCupsRequesponses(t *testing.T) {
	const (
		ippVersion   = goipp.DefaultVersion
		ippRequestID = 12345
	)

	hdr := ResponseHeader{
		Version:                   ippVersion,
		RequestID:                 ippRequestID,
		AttributesCharset:         DefaultCharset,
		AttributesNaturalLanguage: DefaultNaturalLanguage,
		StatusMessage:             "success",
	}

	type testData struct {
		rsp Response       // Pointer to Response structure
		msg *goipp.Message // Its IPP representation
		err string         // Expected decode error
	}

	tests := []testData{
		// ----- CUPSAddModifyPrinterResponse tests -----
		{
			rsp: &CUPSAddModifyPrinterResponse{
				ResponseHeader: hdr,
			},

			msg: goipp.NewMessageWithGroups(
				ippVersion,
				goipp.Code(goipp.StatusOk),
				ippRequestID,
				goipp.Groups{
					{
						Tag: goipp.TagOperationGroup,
						Attrs: []goipp.Attribute{
							goipp.MakeAttribute(
								"attributes-charset",
								goipp.TagCharset,
								goipp.String(DefaultCharset)),
							goipp.MakeAttribute(
								"attributes-natural-language",
								goipp.TagLanguage,
								goipp.String(DefaultNaturalLanguage)),
							goipp.MakeAttribute(
								"status-message",
								goipp.TagText,
								goipp.String("success")),
						},
					},
				},
			),
		},

		{
			rsp: &CUPSAddModifyPrinterResponse{},

			msg: goipp.NewMessageWithGroups(
				ippVersion,
				goipp.Code(goipp.StatusOk),
				ippRequestID,
				goipp.Groups{
					{
						Tag: goipp.TagOperationGroup,
						Attrs: []goipp.Attribute{
							goipp.MakeAttribute(
								"attributes-charset",
								goipp.TagCharset,
								goipp.String(DefaultCharset)),
							goipp.MakeAttribute(
								"attributes-natural-language",
								goipp.TagBoolean,
								goipp.Boolean(true)),
							goipp.MakeAttribute(
								"status-message",
								goipp.TagText,
								goipp.String("success")),
						},
					},
				},
			),

			err: `IPP decode ipp.CUPSAddModifyPrinterResponse: "attributes-natural-language": can't use boolean as naturalLanguage`,
		},
		// ----- CUPSDeletePrinterResponse tests -----
		{
			rsp: &CUPSDeletePrinterResponse{
				ResponseHeader: hdr,
			},

			msg: goipp.NewMessageWithGroups(
				ippVersion,
				goipp.Code(goipp.StatusOk),
				ippRequestID,
				goipp.Groups{
					{
						Tag: goipp.TagOperationGroup,
						Attrs: []goipp.Attribute{
							goipp.MakeAttribute(
								"attributes-charset",
								goipp.TagCharset,
								goipp.String(DefaultCharset)),
							goipp.MakeAttribute(
								"attributes-natural-language",
								goipp.TagLanguage,
								goipp.String(DefaultNaturalLanguage)),
							goipp.MakeAttribute(
								"status-message",
								goipp.TagText,
								goipp.String("success")),
						},
					},
				},
			),
		},

		{
			rsp: &CUPSDeletePrinterResponse{},

			msg: goipp.NewMessageWithGroups(
				ippVersion,
				goipp.Code(goipp.StatusOk),
				ippRequestID,
				goipp.Groups{
					{
						Tag: goipp.TagOperationGroup,
						Attrs: []goipp.Attribute{
							goipp.MakeAttribute(
								"attributes-charset",
								goipp.TagCharset,
								goipp.String(DefaultCharset)),
							goipp.MakeAttribute(
								"attributes-natural-language",
								goipp.TagBoolean,
								goipp.Boolean(true)),
							goipp.MakeAttribute(
								"status-message",
								goipp.TagText,
								goipp.String("success")),
						},
					},
				},
			),

			err: `IPP decode ipp.CUPSDeletePrinterResponse: "attributes-natural-language": can't use boolean as naturalLanguage`,
		},
		// ----- CUPSGetDefaultResponse tests -----
		{
			rsp: &CUPSGetDefaultResponse{
				ResponseHeader: hdr,
			},

			msg: goipp.NewMessageWithGroups(
				ippVersion,
				goipp.Code(goipp.StatusOk),
				ippRequestID,

				goipp.Groups{
					{
						Tag: goipp.TagOperationGroup,
						Attrs: []goipp.Attribute{
							goipp.MakeAttribute(
								"attributes-charset",
								goipp.TagCharset,
								goipp.String(DefaultCharset)),
							goipp.MakeAttribute(
								"attributes-natural-language",
								goipp.TagLanguage,
								goipp.String(DefaultNaturalLanguage)),
							goipp.MakeAttribute(
								"status-message",
								goipp.TagText,
								goipp.String("success")),
						},
					},
				},
			),
		},

		{
			rsp: &CUPSGetDefaultResponse{},

			msg: goipp.NewMessageWithGroups(
				ippVersion,
				goipp.Code(goipp.StatusOk),
				ippRequestID,

				goipp.Groups{
					{
						Tag: goipp.TagOperationGroup,
						Attrs: []goipp.Attribute{
							goipp.MakeAttribute(
								"attributes-charset",
								goipp.TagCharset,
								goipp.String(DefaultCharset)),
							goipp.MakeAttribute(
								"attributes-natural-language",
								goipp.TagBoolean,
								goipp.Boolean(true)),
							goipp.MakeAttribute(
								"status-message",
								goipp.TagText,
								goipp.String("success")),
						},
					},
				},
			),

			err: `IPP decode ipp.CUPSGetDefaultResponse: "attributes-natural-language": can't use boolean as naturalLanguage`,
		},
	}

	for _, test := range tests {
		rspType := reflect.TypeOf(test.rsp).Elem()

		// Test of Encode and Response interface
		if test.err == "" {
			if test.rsp.Header().Version != ippVersion {
				t.Errorf("%s: Header().Version: expected %s, present %s",
					rspType, ippVersion, test.rsp.Header().Version)
			}

			if test.rsp.Header().RequestID != ippRequestID {
				t.Errorf("%s: Header().RequestID: expected %d, present %d",
					rspType, ippRequestID, test.rsp.Header().RequestID)
			}

			msg := test.rsp.Encode()
			if !msg.Similar(*test.msg) {
				buf := &bytes.Buffer{}

				t.Errorf("Encode error. Message expected:")
				test.msg.Print(buf, false)
				t.Errorf("Message expected:\n%s", buf)

				buf.Reset()
				msg.Print(buf, false)
				t.Errorf("Message received:\n%s", buf)
			}
		}

		// Decode test
		rsp := reflect.New(rspType).Interface().(Response)

		err := rsp.Decode(test.msg, nil)
		if err == nil {
			err = errors.New("")
		}

		if err.Error() != test.err {
			t.Errorf("Error mismatch:\n  <<< %s\n  >>> %s\n", test.err, err)
		} else if test.err == "" {
			diff := testDiffStruct(test.rsp, rsp)
			if diff != "" {
				t.Errorf("Decoded data doesn't match:\n%s", diff)
			}
		}
	}
}
