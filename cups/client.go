// MFP - Miulti-Function Printers and scanners toolkit
// CUPS Client and Server
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// CUPS Client

package cups

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/OpenPrinting/go-mfp/proto/ipp"
	"github.com/OpenPrinting/go-mfp/transport"
	"github.com/OpenPrinting/go-mfp/util/optional"
	"github.com/OpenPrinting/goipp"
)

// Client represents the CUPS client.
type Client struct {
	IPPClient *ipp.Client // Underlying IPP client
}

// NewClient creates a new CUPS client.
//
// If tr is nil, [transport.NewTransport] will be used to create
// a new transport.
func NewClient(u *url.URL, tr *transport.Transport) *Client {
	return &Client{
		IPPClient: ipp.NewClient(u, tr),
	}
}

// SetDecoderOptions updates the [DecoderrOptions] that affect decoding
// of the received IPP messages
func (c *Client) SetDecoderOptions(opt *ipp.DecoderOptions) {
	c.IPPClient.SetDecoderOptions(opt)
}

// PrinterURI returns printer URI for the specified printer name
// (the queue name, in CUPS terms).
func (c *Client) PrinterURI(name string) string {
	return "ipp://localhost/printers/" + url.PathEscape(name)
}

// UniquePrinterName returns name if available, otherwise the first
// available name obtained by calling [NextPrinterName] repeatedly.
func (c *Client) UniquePrinterName(ctx context.Context, name string) (string, error) {
	for {
		rq := &ipp.GetPrinterAttributesRequest{
			RequestHeader:       ipp.DefaultRequestHeader,
			PrinterURI:          c.PrinterURI(name),
			RequestedAttributes: []string{"printer-name"},
		}
		rsp := &cupsPrinterConfigurationResponse{}
		if err := c.IPPClient.Do(ctx, rq, rsp); err != nil {
			return "", err
		}
		switch rsp.Status {
		case goipp.StatusErrorNotFound:
			return name, nil
		case goipp.StatusOk:
			name = NextPrinterName(name)
		default:
			return "", fmt.Errorf("IPP: %s", rsp.Status)
		}
	}
}

// CUPSAddModifyPrinter adds or modifies the specified print queue.
// The associated PPD file, if any, is supplied in attrs.PPD.
// If PortMonitor is set, it is applied in a separate request. If that
// request fails, the other changes have already been applied.
func (c *Client) CUPSAddModifyPrinter(
	ctx context.Context,
	printerURI string,
	attrs *ipp.CUPSPrinterConfiguration,
) error {
	if attrs == nil || attrs.PortMonitor == nil {
		return c.cupsAddModifyPrinter(ctx, printerURI, attrs)
	}

	// CUPS validates port-monitor against the queue's installed PPD
	// before processing the PPD supplied in the request.
	config := *attrs
	config.PortMonitor = nil
	if err := c.cupsAddModifyPrinter(ctx, printerURI, &config); err != nil {
		return err
	}

	monitor := &ipp.CUPSPrinterConfiguration{PortMonitor: attrs.PortMonitor}
	if err := c.cupsAddModifyPrinter(ctx, printerURI, monitor); err != nil {
		return fmt.Errorf("setting port-monitor: %w", err)
	}
	return nil
}

// cupsAddModifyPrinter sends a single CUPS-Add-Modify-Printer request.
func (c *Client) cupsAddModifyPrinter(
	ctx context.Context,
	printerURI string,
	attrs *ipp.CUPSPrinterConfiguration,
) error {
	rq := &ipp.CUPSAddModifyPrinterRequest{
		RequestHeader: ipp.DefaultRequestHeader,
		PrinterURI:    printerURI,
		Printer:       attrs,
	}
	if attrs != nil && len(attrs.PPD) != 0 {
		rq.Body = bytes.NewReader(attrs.PPD)
	}

	rsp := &ipp.CUPSAddModifyPrinterResponse{}

	err := c.IPPClient.DoWithBody(ctx, rq, rsp)
	if err != nil {
		return err
	}
	defer rsp.Body.Close()

	if rsp.Status != goipp.StatusOk {
		return fmt.Errorf("IPP: %s", rsp.Status)
	}

	return nil
}

// CUPSDeletePrinter removes the print queue specified by printerURI.
func (c *Client) CUPSDeletePrinter(ctx context.Context, printerURI string) error {
	rq := &ipp.CUPSDeletePrinterRequest{
		RequestHeader: ipp.DefaultRequestHeader,
		PrinterURI:    printerURI,
	}

	rsp := &ipp.CUPSDeletePrinterResponse{}

	err := c.IPPClient.Do(ctx, rq, rsp)
	if err != nil {
		return err
	}

	if rsp.Status != goipp.StatusOk {
		return fmt.Errorf("IPP: %s", rsp.Status)
	}

	return nil
}

// CUPSGetDefault returns information on default printer.
// The attrs attribute allows to specify list of requested attributes.
func (c *Client) CUPSGetDefault(ctx context.Context,
	attrs []string) (*ipp.PrinterAttributes, error) {

	rq := &ipp.CUPSGetDefaultRequest{
		RequestHeader:       ipp.DefaultRequestHeader,
		RequestedAttributes: attrs,
	}

	rsp := &ipp.CUPSGetDefaultResponse{}

	err := c.IPPClient.Do(ctx, rq, rsp)
	if err != nil {
		return nil, err
	}

	return rsp.Printer, nil
}

// CUPSGetPrinters returns printer attributes for printers known
// to the system.
//
// If [GetPrintersSelection] argument is not nil, it allows to
// specify a subset of printers to be returned.
//
// The attrs attribute allows to specify list of requested attributes.
func (c *Client) CUPSGetPrinters(ctx context.Context,
	sel *GetPrintersSelection, attrs []string) (
	[]*ipp.PrinterAttributes, error) {

	if sel == nil {
		sel = DefaultGetPrintersSelection
	}

	rq := &ipp.CUPSGetPrintersRequest{
		RequestHeader:       ipp.DefaultRequestHeader,
		FirstPrinterName:    optional.NotZero(sel.FirstPrinterName),
		Limit:               optional.NotZero(sel.Limit),
		PrinterID:           optional.NotZero(sel.PrinterID),
		PrinterLocation:     optional.NotZero(sel.PrinterLocation),
		PrinterType:         optional.NotZero(sel.PrinterType),
		PrinterTypeMask:     optional.NotZero(sel.PrinterTypeMask),
		RequestingUserName:  optional.NotZero(sel.User),
		RequestedAttributes: attrs,
	}

	rsp := &ipp.CUPSGetPrintersResponse{}

	err := c.IPPClient.Do(ctx, rq, rsp)
	if err != nil {
		return nil, err
	}
	// CUPS returns not-found when there are no destinations.
	if rsp.Status == goipp.StatusErrorNotFound {
		return nil, nil
	}
	if rsp.Status != goipp.StatusOk {
		return nil, fmt.Errorf("IPP: %s", rsp.Status)
	}

	return rsp.Printer, nil
}

// CUPSGetDevices performs search for available devices and returns
// found devices.
//
// If [GetDevicesSelection] argument is not nil, it allows to
// specify a subset of devices to be returned.
//
// The attrs attribute allows to specify list of requested attributes.
func (c *Client) CUPSGetDevices(ctx context.Context,
	sel *GetDevicesSelection, attrs []string) (
	[]*ipp.DeviceAttributes, error) {

	if sel == nil {
		sel = DefaultGetDevicesSelection
	}

	tm := 0
	if sel.Timeout != 0 {
		tm = int((sel.Timeout + time.Second - 1) / time.Second)
	}

	rq := &ipp.CUPSGetDevicesRequest{
		RequestHeader:       ipp.DefaultRequestHeader,
		ExcludeSchemes:      sel.ExcludeSchemes,
		IncludeSchemes:      sel.IncludeSchemes,
		Limit:               optional.NotZero(sel.Limit),
		Timeout:             optional.NotZero(tm),
		RequestedAttributes: attrs,
	}

	rsp := &ipp.CUPSGetDevicesResponse{}

	err := c.IPPClient.Do(ctx, rq, rsp)
	if err != nil {
		return nil, err
	}

	return rsp.Printer, nil
}

// CUPSGetPPD requests PPD file by printer URI or the PPD file name.
//
// It returns one of the following:
//   - non-nil body where requested PPD file can be read from
//   - nil body and non-empty seeOtherURI string, that specify
//     the printer URI that can serve the request
//   - nil body, empty seeOtherURI and non-nil err in a case of error.
//
// If non-nil body returned, caller MUST close it after use.
func (c *Client) CUPSGetPPD(ctx context.Context,
	printerURI, ppdName string) (
	body io.ReadCloser, seeOtherURI string, err error) {

	rq := &ipp.CUPSGetPPDRequest{
		RequestHeader: ipp.DefaultRequestHeader,
		PrinterURI:    optional.NotZero(printerURI),
		PPDName:       optional.NotZero(ppdName),
	}

	rsp := &ipp.CUPSGetPPDResponse{}

	err = c.IPPClient.DoWithBody(ctx, rq, rsp)
	if err != nil {
		return
	}

	if rsp.Status == goipp.StatusOk {
		return rsp.Body, "", nil
	}

	rsp.Body.Close()
	if rsp.Status == goipp.StatusCupsSeeOther {
		return nil, optional.Get(rsp.PrinterURI), nil
	}

	return nil, "", fmt.Errorf("IPP: %s", rsp.Status)
}

// CUPSGetPPDs requests information about PPD files available at the server.
//
// If GetPPDsSelection is nil, all PPDs will be returned (the response could be
// really large at this case).
//
// The attrs attribute allows to specify list of requested attributes
// ("all" if set to nil).
func (c *Client) CUPSGetPPDs(ctx context.Context,
	sel *GetPPDsSelection, attrs []string) ([]*ipp.PPDAttributes, error) {

	if sel == nil {
		sel = &GetPPDsSelection{}
	}

	if attrs == nil {
		attrs = []string{"all"}
	}

	rq := &ipp.CUPSGetPPDsRequest{
		RequestHeader:       ipp.DefaultRequestHeader,
		ExcludeSchemes:      sel.ExcludeSchemes,
		IncludeSchemes:      sel.IncludeSchemes,
		Limit:               optional.NotZero(sel.Limit),
		PPDMake:             optional.NotZero(sel.PPDMake),
		PPDMakeAndModel:     optional.NotZero(sel.PPDMakeAndModel),
		PPDModelNumber:      optional.NotZero(sel.PPDModelNumber),
		PPDNaturalLanguage:  optional.NotZero(sel.PPDNaturalLanguage),
		PPDProduct:          optional.NotZero(sel.PPDProduct),
		PPDPsVersion:        optional.NotZero(sel.PPDPsVersion),
		PPDType:             optional.NotZero(sel.PPDType),
		RequestedAttributes: attrs,
	}

	rsp := &ipp.CUPSGetPPDsResponse{}

	err := c.IPPClient.Do(ctx, rq, rsp)
	if err != nil {
		return nil, err
	}

	if rsp.Status == goipp.StatusOk {
		return rsp.PPDs, err
	}

	return nil, fmt.Errorf("IPP: %s", rsp.Status)
}

// EnablePrinter makes the printer accept new print jobs.
func (c *Client) EnablePrinter(ctx context.Context, printerURI string) error {
	rq := &ipp.EnablePrinterRequest{
		RequestHeader: ipp.DefaultRequestHeader,
		PrinterURI:    printerURI,
	}

	rsp := &ipp.EnablePrinterResponse{}

	err := c.IPPClient.Do(ctx, rq, rsp)
	if err != nil {
		return err
	}

	if rsp.Status != goipp.StatusOk {
		return fmt.Errorf("IPP: %s", rsp.Status)
	}

	return nil
}

// DisablePrinter makes the printer reject new print jobs.
func (c *Client) DisablePrinter(ctx context.Context, printerURI string) error {
	rq := &ipp.DisablePrinterRequest{
		RequestHeader: ipp.DefaultRequestHeader,
		PrinterURI:    printerURI,
	}

	rsp := &ipp.DisablePrinterResponse{}

	err := c.IPPClient.Do(ctx, rq, rsp)
	if err != nil {
		return err
	}

	if rsp.Status != goipp.StatusOk {
		return fmt.Errorf("IPP: %s", rsp.Status)
	}

	return nil
}

// GetCUPSPrinterConfiguration returns the administrative configuration
// for the specified printer, including its PPD file in configuration.PPD.
// If no PPD exists, configuration.PPD is nil.
func (c *Client) GetCUPSPrinterConfiguration(ctx context.Context,
	printerURI string) (*ipp.CUPSPrinterConfiguration, error) {

	rq := &ipp.GetPrinterAttributesRequest{
		RequestHeader:       ipp.DefaultRequestHeader,
		PrinterURI:          printerURI,
		RequestedAttributes: []string{ipp.GetPrinterAttributesAll},
	}
	rsp := &cupsPrinterConfigurationResponse{}
	err := c.IPPClient.Do(ctx, rq, rsp)
	if err != nil {
		return nil, err
	}
	if rsp.Status != goipp.StatusOk {
		return nil, fmt.Errorf("IPP: %s", rsp.Status)
	}

	client := c.IPPClient
	for redirects := 0; redirects < 10; redirects++ {
		ppdRequest := &ipp.CUPSGetPPDRequest{
			RequestHeader: ipp.DefaultRequestHeader,
			PrinterURI:    optional.New(printerURI),
		}
		ppdResponse := &ipp.CUPSGetPPDResponse{}
		err = client.DoWithBody(ctx, ppdRequest, ppdResponse)
		if err != nil {
			return nil, err
		}

		if ppdResponse.Status == goipp.StatusOk {
			rsp.Printer.PPD, err = io.ReadAll(ppdResponse.Body)
			ppdResponse.Body.Close()
			if err != nil {
				return nil, err
			}
			return rsp.Printer, nil
		}
		ppdResponse.Body.Close()

		switch ppdResponse.Status {
		case goipp.StatusErrorNotFound:
			return rsp.Printer, nil
		case goipp.StatusCupsSeeOther:
			printerURI = optional.Get(ppdResponse.PrinterURI)
			u, parseErr := url.ParseRequestURI(printerURI)
			if parseErr != nil {
				return nil, fmt.Errorf("invalid PPD printer-uri %q: %w", printerURI, parseErr)
			}
			client = &ipp.Client{URL: u, HTTPClient: c.IPPClient.HTTPClient}
		default:
			return nil, fmt.Errorf("IPP: %s", ppdResponse.Status)
		}
	}

	return nil, fmt.Errorf("too many PPD redirects")
}

// cupsPrinterConfigurationResponse decodes printer configuration from
// a Get-Printer-Attributes response.
type cupsPrinterConfigurationResponse struct {
	ipp.GetPrinterAttributesResponse
	Printer *ipp.CUPSPrinterConfiguration
}

// Decode decodes a Get-Printer-Attributes reply into printer configuration.
func (rsp *cupsPrinterConfigurationResponse) Decode(
	msg *goipp.Message, opt *ipp.DecoderOptions) error {

	rsp.Version = msg.Version
	rsp.RequestID = msg.RequestID
	rsp.Status = goipp.Status(msg.Code)

	dec := ipp.NewDecoder(opt)
	defer dec.Free()
	if err := dec.Decode(&rsp.GetPrinterAttributesResponse, msg.Operation); err != nil {
		return err
	}
	if rsp.Status != goipp.StatusOk {
		return nil
	}
	if len(msg.Printer) == 0 {
		return fmt.Errorf("missed printer attributes in response")
	}

	rsp.Printer = &ipp.CUPSPrinterConfiguration{}
	return dec.Decode(rsp.Printer, msg.Printer)
}
