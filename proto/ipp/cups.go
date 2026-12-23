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
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/OpenPrinting/go-mfp/util/optional"
	"github.com/OpenPrinting/goipp"
	"gopkg.in/ini.v1"
)

type (
	// CUPSGetDefaultRequest operation (0x4001) returns the default printer URI
	// and attributes.
	CUPSGetDefaultRequest struct {
		ObjectRawAttrs
		RequestHeader
		OperationGroup

		// Operation attributes
		RequestedAttributes []string             `ipp:"requested-attributes"`
		RequestingUserName  optional.Val[string] `ipp:"requesting-user-name"`
	}

	// CUPSGetDefaultResponse is the CUPS-Get-Default Response.
	CUPSGetDefaultResponse struct {
		ObjectRawAttrs
		ResponseHeader
		OperationGroup

		// Other attributes.
		Printer *PrinterAttributes
	}

	// CUPSGetPrintersRequest operation (0x4002) returns the printer
	// attributes for every printer known to the system.
	CUPSGetPrintersRequest struct {
		ObjectRawAttrs
		RequestHeader
		OperationGroup

		// Operation attributes
		FirstPrinterName    optional.Val[string] `ipp:"first-printer-name"`
		Limit               optional.Val[int]    `ipp:"limit"`
		PrinterID           optional.Val[int]    `ipp:"printer-id"`
		PrinterLocation     optional.Val[string] `ipp:"printer-location"`
		PrinterType         optional.Val[int]    `ipp:"printer-type"`
		PrinterTypeMask     optional.Val[int]    `ipp:"printer-type-mask"`
		RequestedAttributes []string             `ipp:"requested-attributes"`
		RequestingUserName  optional.Val[string] `ipp:"requesting-user-name"`
	}

	// CUPSGetPrintersResponse is the CUPS-Get-Printers Response.
	CUPSGetPrintersResponse struct {
		ObjectRawAttrs
		ResponseHeader
		OperationGroup

		// Operation attributes
		RequestingUserName optional.Val[string] `ipp:"requesting-user-name"`

		// Other attributes.
		Printer []*PrinterAttributes
	}

	// CUPSGetDevicesRequest operation (0x400b) performs search
	// for available printers and returns all of the supported
	// device-uri's
	CUPSGetDevicesRequest struct {
		ObjectRawAttrs
		RequestHeader
		OperationGroup

		// Operational attributes
		ExcludeSchemes      []string             `ipp:"exclude-schemes"`
		IncludeSchemes      []string             `ipp:"include-schemes"`
		Limit               optional.Val[int]    `ipp:"limit"`
		RequestedAttributes []string             `ipp:"requested-attributes"`
		Timeout             optional.Val[int]    `ipp:"timeout"`
		RequestingUserName  optional.Val[string] `ipp:"requesting-user-name"`
	}

	// CUPSGetDevicesResponse is the CUPS-Get-Devices Response.
	CUPSGetDevicesResponse struct {
		ObjectRawAttrs
		ResponseHeader
		OperationGroup

		// Other attributes.
		Printer []*DeviceAttributes
	}

	// CUPSGetPPDsRequest operation (0x400c) returns list of available PPDs
	CUPSGetPPDsRequest struct {
		ObjectRawAttrs
		RequestHeader

		OperationGroup
		CUPSPPDAttributesGroup

		// Operational attributes
		ExcludeSchemes      []string             `ipp:"exclude-schemes"`
		IncludeSchemes      []string             `ipp:"include-schemes"`
		Limit               optional.Val[int]    `ipp:"limit"`
		PPDMake             optional.Val[string] `ipp:"ppd-make"`
		PPDMakeAndModel     optional.Val[string] `ipp:"ppd-make-and-model"`
		PPDModelNumber      optional.Val[int]    `ipp:"ppd-model-number"`
		PPDNaturalLanguage  optional.Val[string] `ipp:"ppd-natural-language"`
		PPDProduct          optional.Val[string] `ipp:"ppd-product"`
		PPDPsVersion        optional.Val[string] `ipp:"ppd-psversion"`
		PPDType             optional.Val[string] `ipp:"ppd-type,keyword"`
		RequestedAttributes []string             `ipp:"requested-attributes"`
		RequestingUserName  optional.Val[string] `ipp:"requesting-user-name"`
	}

	// CUPSGetPPDsResponse is the CUPS-Get-PPDs Response.
	CUPSGetPPDsResponse struct {
		ObjectRawAttrs
		ResponseHeader
		OperationGroup

		// Other attributes.
		PPDs []*PPDAttributes
	}

	// CUPSGetPPDRequest operation (0x400f) returns PPD file from
	// the server.
	CUPSGetPPDRequest struct {
		ObjectRawAttrs
		RequestHeader

		OperationGroup
		CUPSPPDAttributesGroup

		// Operational attributes
		//
		// Use PrinterURI to specify particular print queue
		// or PPDName to request PPD file by its name.
		PrinterURI         optional.Val[string] `ipp:"printer-uri"`
		PPDName            optional.Val[string] `ipp:"ppd-name"`
		RequestingUserName optional.Val[string] `ipp:"requesting-user-name"`
	}

	// CUPSGetPPDResponse is the CUPS-Get-PPD Response.
	//
	// If the PPD file is found, goipp.StatusOk is returned with the PPD
	// file represented by the ResponseHeader.Body.
	//
	// If the PPD file cannot be served by the local server because the
	// printer-uri attribute points to an external printer, a
	// goipp.StatusCupsSeeOther is returned and PrinterURI contains
	// the correct URI to use.
	//
	// If the PPD file does not exist, goipp.StatusErrorNotFound is
	// returned.
	CUPSGetPPDResponse struct {
		ObjectRawAttrs
		ResponseHeader
		OperationGroup

		// Operational attributes
		PrinterURI optional.Val[string] `ipp:"printer-uri"`
	}

	// CUPSDeletePrinterRequest operation removes the printer
	// or class from the system.
	CUPSDeletePrinterRequest struct {
		ObjectRawAttrs
		RequestHeader
		OperationGroup

		// Operation attributes
		PrinterURI         string               `ipp:"printer-uri"`
		RequestingUserName optional.Val[string] `ipp:"requesting-user-name"`
	}

	// CUPSDeletePrinterResponse is the CUPS-Delete-Printer Response.
	CUPSDeletePrinterResponse struct {
		ObjectRawAttrs
		ResponseHeader
		OperationGroup
	}

	// CUPSAddModifyPrinterRequest operation (0x4003) adds or modifies
	// a printer. RequestHeader.Body may contain a PPD file.
	CUPSAddModifyPrinterRequest struct {
		ObjectRawAttrs
		RequestHeader
		OperationGroup

		// Operation attributes.
		PrinterURI         string               `ipp:"printer-uri"`
		RequestingUserName optional.Val[string] `ipp:"requesting-user-name"`

		// Printer configuration.
		Printer *CUPSPrinterConfiguration
	}

	// CUPSAddModifyPrinterResponse is the CUPS-Add-Modify-Printer response.
	CUPSAddModifyPrinterResponse struct {
		ObjectRawAttrs
		ResponseHeader
		OperationGroup
	}

	// CUPSPrinterConfiguration is the subset of [PrinterAttributes]
	// that can be used for configuring the printer with the
	// [CUPSAddModifyPrinterRequest].
	CUPSPrinterConfiguration struct {
		ObjectRawAttrs

		PrinterDescriptionGroup
		PrinterStatusGroup

		AuthInfoRequired            []string                           `ipp:"auth-info-required"`
		DeviceURI                   optional.Val[string]               `ipp:"device-uri"`
		JobKLimit                   optional.Val[int]                  `ipp:"job-k-limit"`
		JobPageLimit                optional.Val[int]                  `ipp:"job-page-limit"`
		JobQuotaPeriod              optional.Val[int]                  `ipp:"job-quota-period"`
		JobSheetsDefault            []KwJobSheets                      `ipp:"job-sheets-default"`
		PortMonitor                 optional.Val[string]               `ipp:"port-monitor"`
		PPDName                     optional.Val[string]               `ipp:"ppd-name"`
		PrinterErrorPolicy          optional.Val[KwPrinterErrorPolicy] `ipp:"printer-error-policy"`
		PrinterErrorPolicySupported []KwPrinterErrorPolicy             `ipp:"printer-error-policy-supported"`
		PrinterGeoLocation          optional.Val[string]               `ipp:"printer-geo-location"`
		PrinterInfo                 optional.Val[string]               `ipp:"printer-info"`
		PrinterIsAcceptingJobs      optional.Val[bool]                 `ipp:"printer-is-accepting-jobs"`
		PrinterIsShared             optional.Val[bool]                 `ipp:"printer-is-shared"`
		PrinterIsTemporary          optional.Val[bool]                 `ipp:"printer-is-temporary"`
		PrinterLocation             optional.Val[string]               `ipp:"printer-location"`
		PrinterMoreInfo             optional.Val[string]               `ipp:"printer-more-info"`
		PrinterName                 optional.Val[string]               `ipp:"printer-name"`
		PrinterOpPolicy             optional.Val[string]               `ipp:"printer-op-policy"`
		PrinterOrganization         []string                           `ipp:"printer-organization"`
		PrinterOrganizationalUnit   []string                           `ipp:"printer-organizational-unit"`
		PrinterState                optional.Val[int]                  `ipp:"printer-state"`
		PrinterStateMessage         optional.Val[string]               `ipp:"printer-state-message"`
		PrinterStateReasons         []KwPrinterStateReasons            `ipp:"printer-state-reasons"`
		RequestingUserNameAllowed   []string                           `ipp:"requesting-user-name-allowed"`
		RequestingUserNameDenied    []string                           `ipp:"requesting-user-name-denied"`

		// PPD contains the PPD file associated with this configuration.
		PPD []byte
	}
)

// ----- CUPS printer configuration files -----

// ReadCUPSPrinterConfigurations reads printer configurations from an INI file.
// Sections named printer.<queue> contain IPP attributes. Matching ppd.<queue>
// sections contain PPD data, with each line prefixed by "|" and a final "|"
// line. This framing preserves whitespace, line endings and INI metacharacters.
// Attribute values use JSON syntax. Scalar strings may also be unquoted.
func ReadCUPSPrinterConfigurations(src io.Reader) ([]*CUPSPrinterConfiguration, error) {
	data, err := io.ReadAll(src)
	if err != nil {
		return nil, err
	}

	// Raw section names must be known before the INI parser reads their bodies.
	var rawSections []string
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if bytes.HasPrefix(line, []byte("[ppd.")) {
			if end := bytes.LastIndexByte(line, ']'); end >= 0 {
				rawSections = append(rawSections, string(line[1:end]))
			}
		}
	}

	file, err := ini.LoadSources(ini.LoadOptions{
		UnparseableSections:     rawSections,
		AllowNonUniqueSections:  true,
		IgnoreInlineComment:     true,
		IgnoreContinuation:      true,
		PreserveSurroundedQuote: true,
	}, data)
	if err != nil {
		return nil, err
	}

	fields := cupsConfigurationFields()
	seen := make(map[string]bool)
	ppds := make(map[string][]byte)
	var configurations []*CUPSPrinterConfiguration
	for _, section := range file.Sections() {
		name := section.Name()
		if seen[name] {
			return nil, fmt.Errorf("duplicate section %q", name)
		}
		seen[name] = true
		switch {
		case name == ini.DefaultSection && len(section.Keys()) == 0:
			continue
		case strings.HasPrefix(name, "printer."):
			configuration, err := cupsReadConfiguration(section, fields)
			if err != nil {
				return nil, err
			}
			configurations = append(configurations, configuration)
		case strings.HasPrefix(name, "ppd."):
			ppd, err := cupsReadPPD(section.Body())
			if err != nil {
				return nil, fmt.Errorf("section %q: %w", name, err)
			}
			ppds[strings.TrimPrefix(name, "ppd.")] = ppd
		default:
			return nil, fmt.Errorf("unexpected section %q", name)
		}
	}

	for _, configuration := range configurations {
		name := optional.Get(configuration.PrinterName)
		configuration.PPD = ppds[name]
		delete(ppds, name)
	}
	for name := range ppds {
		return nil, fmt.Errorf("PPD has no printer configuration: %q", name)
	}
	return configurations, nil
}

// WriteCUPSPrinterConfigurations writes printer configurations and their PPD
// files in the format accepted by [ReadCUPSPrinterConfigurations]. PrinterName
// identifies each queue and must be present and unique. Nil attributes are
// omitted. Explicit zero values and empty lists are preserved.
func WriteCUPSPrinterConfigurations(dst io.Writer, configurations []*CUPSPrinterConfiguration) error {
	file := ini.Empty(ini.LoadOptions{IgnoreInlineComment: true})
	fields := cupsConfigurationFields()
	names := make([]string, 0, len(fields))
	for name := range fields {
		if name != "printer-name" {
			names = append(names, name)
		}
	}
	sort.Strings(names)

	seen := make(map[string]bool)
	for _, configuration := range configurations {
		if configuration == nil {
			return fmt.Errorf("nil printer configuration")
		}
		name := optional.Get(configuration.PrinterName)
		if name == "" || strings.ContainsAny(name, "\r\n") {
			return fmt.Errorf("invalid printer-name %q", name)
		}
		if seen[name] {
			return fmt.Errorf("duplicate printer-name %q", name)
		}
		seen[name] = true
		section, err := file.NewSection("printer." + name)
		if err != nil {
			return err
		}
		value := reflect.ValueOf(configuration).Elem()
		for _, key := range names {
			field := value.FieldByIndex(fields[key].Index)
			if field.IsZero() {
				continue
			}
			encoded, err := json.Marshal(field.Interface())
			if err != nil {
				return fmt.Errorf("printer %q, attribute %q: %w", name, key, err)
			}
			if _, err = section.NewKey(key, string(encoded)); err != nil {
				return err
			}
		}
		if configuration.PPD != nil {
			body := "|" + strings.ReplaceAll(string(configuration.PPD), "\n", "\n|") + "\n|\n"
			if _, err = file.NewRawSection("ppd."+name, body); err != nil {
				return err
			}
		}
	}
	_, err := file.WriteTo(dst)
	return err
}

// cupsConfigurationFields maps IPP names to the existing Go field definitions.
func cupsConfigurationFields() map[string]reflect.StructField {
	fields := make(map[string]reflect.StructField)
	for _, field := range reflect.VisibleFields(reflect.TypeOf(CUPSPrinterConfiguration{})) {
		name, _, _ := strings.Cut(field.Tag.Get("ipp"), ",")
		if name != "" {
			fields[name] = field
		}
	}
	return fields
}

// cupsReadConfiguration reads printer settings from a printer.<queue> section.
// The section suffix supplies PrinterName. The fields map associates INI keys
// with Go fields whose values are decoded using JSON syntax. Scalar strings
// may also be unquoted. Unknown keys, invalid values and a conflicting
// printer-name return an error.
func cupsReadConfiguration(section *ini.Section, fields map[string]reflect.StructField) (*CUPSPrinterConfiguration, error) {
	name := strings.TrimPrefix(section.Name(), "printer.")
	if name == "" || strings.ContainsAny(name, "\r\n") {
		return nil, fmt.Errorf("invalid printer-name %q", name)
	}
	configuration := &CUPSPrinterConfiguration{PrinterName: optional.New(name)}
	value := reflect.ValueOf(configuration).Elem()
	for _, key := range section.Keys() {
		field, found := fields[key.Name()]
		if !found {
			return nil, fmt.Errorf("printer %q: unknown attribute %q", name, key.Name())
		}
		encoded := []byte(key.Value())
		if field.Type.Kind() == reflect.Pointer && field.Type.Elem().Kind() == reflect.String && !bytes.HasPrefix(encoded, []byte{'"'}) {
			encoded, _ = json.Marshal(key.Value())
		}
		if err := json.Unmarshal(encoded, value.FieldByIndex(field.Index).Addr().Interface()); err != nil {
			return nil, fmt.Errorf("printer %q, attribute %q: %w", name, key.Name(), err)
		}
	}
	if optional.Get(configuration.PrinterName) != name {
		return nil, fmt.Errorf("printer-name does not match section %q", section.Name())
	}
	return configuration, nil
}

// cupsReadPPD restores PPD bytes from a raw ppd.<queue> section body.
// It removes the final marker line and the leading "|" from each content line,
// preserving the original whitespace and line endings. A missing marker or
// line prefix returns an error.
func cupsReadPPD(body string) ([]byte, error) {
	if !strings.HasSuffix(body, "\n|") {
		return nil, fmt.Errorf("missing PPD end marker")
	}
	lines := strings.Split(strings.TrimSuffix(body, "\n|"), "\n")
	for i, line := range lines {
		if !strings.HasPrefix(line, "|") {
			return nil, fmt.Errorf("PPD line %d has no '|' prefix", i+1)
		}
		lines[i] = line[1:]
	}
	return []byte(strings.Join(lines, "\n")), nil
}

// ----- CUPS-Get-Default methods -----

// GetOp returns CUPSGetDefaultRequest IPP Operation code.
func (rq *CUPSGetDefaultRequest) GetOp() goipp.Op {
	return goipp.OpCupsGetDefault
}

// Encode encodes CUPSGetDefaultRequest into the goipp.Message.
func (rq *CUPSGetDefaultRequest) Encode() *goipp.Message {
	enc := ippEncoder{}

	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rq),
		},
	}

	msg := goipp.NewMessageWithGroups(rq.Version, goipp.Code(rq.GetOp()),
		rq.RequestID, groups)

	return msg
}

// Decode decodes CUPSGetDefaultRequest from goipp.Message.
func (rq *CUPSGetDefaultRequest) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rq.Version = msg.Version
	rq.RequestID = msg.RequestID

	dec := NewDecoder(opt)
	defer dec.Free()

	err := dec.Decode(rq, msg.Operation)
	if err != nil {
		return err
	}

	return nil
}

// Encode encodes CUPSGetDefaultResponse into goipp.Message.
func (rsp *CUPSGetDefaultResponse) Encode() *goipp.Message {
	enc := ippEncoder{}

	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rsp),
		},
	}

	if rsp.Printer != nil {
		groups.Add(goipp.Group{
			Tag:   goipp.TagPrinterGroup,
			Attrs: enc.Encode(rsp.Printer),
		})
	}

	msg := goipp.NewMessageWithGroups(rsp.Version, goipp.Code(rsp.Status),
		rsp.RequestID, groups)

	return msg
}

// Decode decodes CUPSGetDefaultResponse from goipp.Message.
func (rsp *CUPSGetDefaultResponse) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rsp.Version = msg.Version
	rsp.RequestID = msg.RequestID
	rsp.Status = goipp.Status(msg.Code)

	dec := NewDecoder(opt)
	defer dec.Free()

	err := dec.Decode(rsp, msg.Operation)
	if err != nil {
		return err
	}

	if len(msg.Printer) != 0 {
		rsp.Printer, err = DecodePrinterAttributes(msg.Printer, opt)
		if err != nil {
			return err
		}
	}

	return nil
}

// ----- CUPS-Get-Printers methods -----

// GetOp returns CUPSGetPrintersRequest IPP Operation code.
func (rq *CUPSGetPrintersRequest) GetOp() goipp.Op {
	return goipp.OpCupsGetPrinters
}

// Encode encodes CUPSGetPrintersRequest into the goipp.Message.
func (rq *CUPSGetPrintersRequest) Encode() *goipp.Message {
	enc := ippEncoder{}

	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rq),
		},
	}

	msg := goipp.NewMessageWithGroups(rq.Version, goipp.Code(rq.GetOp()),
		rq.RequestID, groups)

	return msg
}

// Decode decodes CUPSGetPrintersRequest from goipp.Message.
func (rq *CUPSGetPrintersRequest) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rq.Version = msg.Version
	rq.RequestID = msg.RequestID

	dec := NewDecoder(opt)
	defer dec.Free()

	err := dec.Decode(rq, msg.Operation)
	if err != nil {
		return err
	}

	return nil
}

// Encode encodes CUPSGetPrintersResponse into goipp.Message.
func (rsp *CUPSGetPrintersResponse) Encode() *goipp.Message {
	enc := ippEncoder{}

	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rsp),
		},
	}

	for _, prn := range rsp.Printer {
		groups.Add(goipp.Group{
			Tag:   goipp.TagPrinterGroup,
			Attrs: enc.Encode(prn),
		})
	}

	msg := goipp.NewMessageWithGroups(rsp.Version, goipp.Code(rsp.Status),
		rsp.RequestID, groups)

	return msg
}

// Decode decodes CUPSGetPrintersResponse from goipp.Message.
func (rsp *CUPSGetPrintersResponse) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rsp.Version = msg.Version
	rsp.RequestID = msg.RequestID
	rsp.Status = goipp.Status(msg.Code)

	dec := NewDecoder(opt)
	defer dec.Free()

	err := dec.Decode(rsp, msg.Operation)
	if err != nil {
		return err
	}

	for _, grp := range msg.Groups {
		if grp.Tag == goipp.TagPrinterGroup && len(grp.Attrs) > 0 {
			prn, err := DecodePrinterAttributes(grp.Attrs, opt)
			if err != nil {
				return err
			}

			rsp.Printer = append(rsp.Printer, prn)
		}
	}

	return nil
}

// ----- CUPS-Get-Devices methods -----

// GetOp returns CUPSGetDevicesRequest IPP Operation code.
func (rq *CUPSGetDevicesRequest) GetOp() goipp.Op {
	return goipp.OpCupsGetDevices
}

// Encode encodes CUPSGetDevicesRequest into the goipp.Message.
func (rq *CUPSGetDevicesRequest) Encode() *goipp.Message {
	enc := ippEncoder{}

	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rq),
		},
	}

	msg := goipp.NewMessageWithGroups(rq.Version, goipp.Code(rq.GetOp()),
		rq.RequestID, groups)

	return msg
}

// Decode decodes CUPSGetDevicesRequest from goipp.Message.
func (rq *CUPSGetDevicesRequest) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rq.Version = msg.Version
	rq.RequestID = msg.RequestID

	dec := NewDecoder(opt)
	defer dec.Free()

	err := dec.Decode(rq, msg.Operation)
	if err != nil {
		return err
	}

	return nil
}

// Encode encodes CUPSGetDevicesResponse into goipp.Message.
func (rsp *CUPSGetDevicesResponse) Encode() *goipp.Message {
	enc := ippEncoder{}

	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rsp),
		},
	}

	for _, prn := range rsp.Printer {
		groups.Add(goipp.Group{
			Tag:   goipp.TagPrinterGroup,
			Attrs: enc.Encode(prn),
		})
	}

	msg := goipp.NewMessageWithGroups(rsp.Version, goipp.Code(rsp.Status),
		rsp.RequestID, groups)

	return msg
}

// Decode decodes CUPSGetDevicesResponse from goipp.Message.
func (rsp *CUPSGetDevicesResponse) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rsp.Version = msg.Version
	rsp.RequestID = msg.RequestID
	rsp.Status = goipp.Status(msg.Code)

	dec := NewDecoder(opt)
	defer dec.Free()

	err := dec.Decode(rsp, msg.Operation)
	if err != nil {
		return err
	}

	for _, grp := range msg.Groups {
		if grp.Tag == goipp.TagPrinterGroup && len(grp.Attrs) > 0 {
			dev := &DeviceAttributes{}
			err = dec.Decode(dev, grp.Attrs)
			if err != nil {
				return err
			}

			rsp.Printer = append(rsp.Printer, dev)
		}
	}

	return nil
}

// ----- CUPS-Get-PPDs methods -----

// GetOp returns CUPSGetPPDsRequest IPP Operation code.
func (rq *CUPSGetPPDsRequest) GetOp() goipp.Op {
	return goipp.OpCupsGetPpds
}

// Encode encodes CUPSGetPPDsRequest into the goipp.Message.
func (rq *CUPSGetPPDsRequest) Encode() *goipp.Message {
	enc := ippEncoder{}

	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rq),
		},
	}

	msg := goipp.NewMessageWithGroups(rq.Version, goipp.Code(rq.GetOp()),
		rq.RequestID, groups)

	return msg
}

// Decode decodes CUPSGetPPDsRequest from goipp.Message.
func (rq *CUPSGetPPDsRequest) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rq.Version = msg.Version
	rq.RequestID = msg.RequestID

	dec := NewDecoder(opt)
	defer dec.Free()

	err := dec.Decode(rq, msg.Operation)
	if err != nil {
		return err
	}

	return nil
}

// Encode encodes CUPSGetPPDsResponse into goipp.Message.
func (rsp *CUPSGetPPDsResponse) Encode() *goipp.Message {
	enc := ippEncoder{}

	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rsp),
		},
	}

	for _, ppd := range rsp.PPDs {
		groups.Add(goipp.Group{
			Tag:   goipp.TagPrinterGroup,
			Attrs: enc.Encode(ppd),
		})
	}

	msg := goipp.NewMessageWithGroups(rsp.Version, goipp.Code(rsp.Status),
		rsp.RequestID, groups)

	return msg
}

// Decode decodes CUPSGetPPDsResponse from goipp.Message.
func (rsp *CUPSGetPPDsResponse) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rsp.Version = msg.Version
	rsp.RequestID = msg.RequestID
	rsp.Status = goipp.Status(msg.Code)

	dec := NewDecoder(opt)
	defer dec.Free()

	err := dec.Decode(rsp, msg.Operation)
	if err != nil {
		return err
	}

	for _, grp := range msg.Groups {
		if grp.Tag == goipp.TagPrinterGroup && len(grp.Attrs) > 0 {
			ppd := &PPDAttributes{}
			err = dec.Decode(ppd, grp.Attrs)
			if err != nil {
				return err
			}

			rsp.PPDs = append(rsp.PPDs, ppd)
		}
	}

	return nil
}

// ----- CUPS-Get-PPD methods -----

// GetOp returns CUPSGetPPDRequest IPP Operation code.
func (rq *CUPSGetPPDRequest) GetOp() goipp.Op {
	return goipp.OpCupsGetPpd
}

// Encode encodes CUPSGetPPDRequest into the goipp.Message.
func (rq *CUPSGetPPDRequest) Encode() *goipp.Message {
	enc := ippEncoder{}

	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rq),
		},
	}

	msg := goipp.NewMessageWithGroups(rq.Version, goipp.Code(rq.GetOp()),
		rq.RequestID, groups)

	return msg
}

// Decode decodes CUPSGetPPDRequest from goipp.Message.
func (rq *CUPSGetPPDRequest) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rq.Version = msg.Version
	rq.RequestID = msg.RequestID

	dec := NewDecoder(opt)
	defer dec.Free()

	err := dec.Decode(rq, msg.Operation)
	if err != nil {
		return err
	}

	return nil
}

// Encode encodes CUPSGetPPDResponse into goipp.Message.
func (rsp *CUPSGetPPDResponse) Encode() *goipp.Message {
	enc := ippEncoder{}

	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rsp),
		},
	}

	msg := goipp.NewMessageWithGroups(rsp.Version, goipp.Code(rsp.Status),
		rsp.RequestID, groups)

	return msg
}

// Decode decodes CUPSGetPPDResponse from goipp.Message.
func (rsp *CUPSGetPPDResponse) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rsp.Version = msg.Version
	rsp.RequestID = msg.RequestID
	rsp.Status = goipp.Status(msg.Code)

	dec := NewDecoder(opt)
	defer dec.Free()

	err := dec.Decode(rsp, msg.Operation)
	if err != nil {
		return err
	}

	return nil
}

// ----- CUPS-Delete-Printer methods -----

// GetOp returns CUPSDeletePrinterRequest IPP Operation code.
func (rq *CUPSDeletePrinterRequest) GetOp() goipp.Op {
	return goipp.OpCupsDeletePrinter
}

// Encode encodes CUPSDeletePrinterRequest into the goipp.Message.
func (rq *CUPSDeletePrinterRequest) Encode() *goipp.Message {
	enc := ippEncoder{}

	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rq),
		},
	}

	msg := goipp.NewMessageWithGroups(rq.Version, goipp.Code(rq.GetOp()),
		rq.RequestID, groups)

	return msg
}

// Decode decodes CUPSDeletePrinterRequest from goipp.Message.
func (rq *CUPSDeletePrinterRequest) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rq.Version = msg.Version
	rq.RequestID = msg.RequestID

	dec := NewDecoder(opt)
	defer dec.Free()

	err := dec.Decode(rq, msg.Operation)
	if err != nil {
		return err
	}

	return nil
}

// Encode encodes CUPSDeletePrinterResponse into the goipp.Message.
func (rsp *CUPSDeletePrinterResponse) Encode() *goipp.Message {
	enc := ippEncoder{}

	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rsp),
		},
	}

	msg := goipp.NewMessageWithGroups(rsp.Version, goipp.Code(rsp.Status),
		rsp.RequestID, groups)

	return msg
}

// Decode decodes CUPSDeletePrinterResponse from goipp.Message.
func (rsp *CUPSDeletePrinterResponse) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rsp.Version = msg.Version
	rsp.RequestID = msg.RequestID
	rsp.Status = goipp.Status(msg.Code)

	dec := NewDecoder(opt)
	defer dec.Free()

	err := dec.Decode(rsp, msg.Operation)
	if err != nil {
		return err
	}

	return nil
}

// ----- CUPS-Add-Modify-Printer methods -----

// GetOp returns CUPSAddModifyPrinterRequest IPP Operation code.
func (rq *CUPSAddModifyPrinterRequest) GetOp() goipp.Op {
	return goipp.OpCupsAddModifyPrinter
}

// Encode encodes CUPSAddModifyPrinterRequest into goipp.Message.
func (rq *CUPSAddModifyPrinterRequest) Encode() *goipp.Message {
	enc := ippEncoder{}

	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rq),
		},
	}

	if rq.Printer != nil {
		printerAttrs := enc.Encode(rq.Printer)
		// Omit unset fields on partial updates. The generic encoder
		// emits out-of-band values such as delete-attribute for nil ACLs.
		printerAttrs = slices.DeleteFunc(printerAttrs, func(attr goipp.Attribute) bool {
			return attr.Values[0].T.Type() == goipp.TypeVoid
		})
		if len(printerAttrs) != 0 {
			groups.Add(goipp.Group{
				Tag:   goipp.TagPrinterGroup,
				Attrs: printerAttrs,
			})
		}
	}

	msg := goipp.NewMessageWithGroups(rq.Version, goipp.Code(rq.GetOp()),
		rq.RequestID, groups)

	return msg
}

// Decode decodes CUPSAddModifyPrinterRequest from goipp.Message.
func (rq *CUPSAddModifyPrinterRequest) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rq.Version = msg.Version
	rq.RequestID = msg.RequestID

	dec := NewDecoder(opt)
	defer dec.Free()

	if err := dec.Decode(rq, msg.Operation); err != nil {
		return err
	}

	if len(msg.Printer) != 0 {
		rq.Printer = &CUPSPrinterConfiguration{}
		err := dec.Decode(rq.Printer, msg.Printer)
		if err != nil {
			return err
		}
	}

	return nil
}

// Encode encodes CUPSAddModifyPrinterResponse into goipp.Message.
func (rsp *CUPSAddModifyPrinterResponse) Encode() *goipp.Message {
	enc := ippEncoder{}
	groups := goipp.Groups{
		{
			Tag:   goipp.TagOperationGroup,
			Attrs: enc.Encode(rsp),
		},
	}

	msg := goipp.NewMessageWithGroups(rsp.Version, goipp.Code(rsp.Status),
		rsp.RequestID, groups)

	return msg
}

// Decode decodes CUPSAddModifyPrinterResponse from goipp.Message.
func (rsp *CUPSAddModifyPrinterResponse) Decode(
	msg *goipp.Message, opt *DecoderOptions) error {

	rsp.Version = msg.Version
	rsp.RequestID = msg.RequestID
	rsp.Status = goipp.Status(msg.Code)

	dec := NewDecoder(opt)
	defer dec.Free()

	return dec.Decode(rsp, msg.Operation)
}
