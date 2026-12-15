// MFP - Miulti-Function Printers and scanners toolkit
// Printer and scanner modeling.
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// eSCL part of Model

package modeling

import (
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/OpenPrinting/go-mfp/abstract"
	"github.com/OpenPrinting/go-mfp/cpython"
	"github.com/OpenPrinting/go-mfp/log"
	"github.com/OpenPrinting/go-mfp/proto/escl"
	"github.com/OpenPrinting/go-mfp/transport"
	"github.com/OpenPrinting/go-mfp/util/optional"
)

// eSCL hook names, relative to escl.hook (see escl.py)
const (
	esclHookScannerCapabilitiesRequest  = "ScannerCapabilities.request"
	esclHookScannerCapabilitiesResponse = "ScannerCapabilities.response"
	esclHookScannerStatusRequest        = "ScannerStatus.request"
	esclHookScannerStatusResponse       = "ScannerStatus.response"
	esclHookScanJobsRequest             = "ScanJobs.request"
	esclHookScanJobsResponse            = "ScanJobs.response"
	esclHookNextDocumentRequest         = "NextDocument.request"
	esclHookNextDocumentResponse        = "NextDocument.response"
	esclHookDeleteJobRequest            = "DeleteJob.request"
)

// esclHookNames lists all eSCL hooks, for validation
var esclHookNames = []string{
	esclHookScannerCapabilitiesRequest,
	esclHookScannerCapabilitiesResponse,
	esclHookScannerStatusRequest,
	esclHookScannerStatusResponse,
	esclHookScanJobsRequest,
	esclHookScanJobsResponse,
	esclHookNextDocumentRequest,
	esclHookNextDocumentResponse,
	esclHookDeleteJobRequest,
}

// esclImageFilter defines image filtering options for the
// images, received from the eSCL scanner.
type esclImageFilter struct {
	OutputFormat optional.Val[string]         // Output format
	XResolution  optional.Val[int]            // X resolution, DPI
	YResolution  optional.Val[int]            // Y resolution, DPI
	ColorMode    optional.Val[escl.ColorMode] // Desired color mode
}

// FilterOptions exports esclImageFilter settings as abstract.FilterOptions.
func (flt *esclImageFilter) FilterOptions() (opt abstract.FilterOptions) {
	if flt.OutputFormat != nil {
		opt.OutputFormat = *flt.OutputFormat
	}

	if flt.XResolution != nil && flt.YResolution != nil {
		opt.Res.XResolution = *flt.XResolution
		opt.Res.YResolution = *flt.YResolution
	}

	if flt.ColorMode != nil {
		switch *flt.ColorMode {
		case escl.BlackAndWhite1:
			opt.Mode = abstract.ColorModeBinary
		case escl.Grayscale8:
			opt.Mode = abstract.ColorModeMono
			opt.Depth = abstract.ColorDepth8
		case escl.Grayscale16:
			opt.Mode = abstract.ColorModeMono
			opt.Depth = abstract.ColorDepth16
		case escl.RGB24:
			opt.Mode = abstract.ColorModeColor
			opt.Depth = abstract.ColorDepth8
		case escl.RGB48:
			opt.Mode = abstract.ColorModeColor
			opt.Depth = abstract.ColorDepth16
		}
	}

	return
}

// SetESCLScanCaps sets the [escl.ScannerCapabilities].
func (model *Model) SetESCLScanCaps(caps *escl.ScannerCapabilities) {
	model.esclScanCaps = caps
}

// GetESCLScanCaps returns the [escl.ScannerCapabilities].
func (model *Model) GetESCLScanCaps() *escl.ScannerCapabilities {
	return model.esclScanCaps
}

// esclLoad decodes eSCL part of model. The model file assumed to
// be preloaded into the Model's Python interpreter (model.py).
func (model *Model) esclLoad() error {
	// Load and decode ScannerCapabilities
	name := "escl.scanner"
	obj := model.py.Eval(name)
	if obj.Err() != nil {
		name = "escl.caps"
		obj = model.py.Eval(name)
	}

	if err := obj.Err(); err != nil {
		err = fmt.Errorf("%s: %w", name, err)
		return err
	}

	if !obj.IsNone() {
		caps, err := esclImportScannerCapabilities(obj)
		if err != nil {
			err = fmt.Errorf("%s: %w", name, err)
			return err
		}

		model.esclScanCaps = caps
	}

	// Validate eSCL hooks. Hooks are looked up at the call time,
	// but misconfigured hooks better to be reported early.
	for _, name := range esclHookNames {
		obj = model.py.Eval("escl.hook." + name)
		switch {
		case obj.Err() != nil:
			err := obj.Err()
			return fmt.Errorf("escl.hook.%s: %w", name, err)
		case obj.IsNone():
		case !obj.IsCallable():
			return fmt.Errorf("escl.hook.%s is not function", name)
		}
	}

	return nil
}

// NewESCLServer creates a virtual eSCL server based on eSCL scanner
// capabilities, defined by the model (see also [Model.SetESCLScanCaps]).
//
// The actual scanning facilities provided by the supplied [abstract.Scanner].
//
// It will return nil, if model doesn't have the eSCL scanner capabilities.
func (model *Model) NewESCLServer(
	scanner abstract.Scanner) *escl.AbstractServer {

	// Obtain scanner capabilities
	caps := model.GetESCLScanCaps()
	if caps == nil {
		return nil
	}

	// Setup hooks
	hooks := escl.ServerHooks{
		OnScannerCapabilitiesRequest:  model.esclOnScannerCapabilitiesRequest,
		OnScannerCapabilitiesResponse: model.esclOnScannerCapabilitiesResponse,
		OnScannerStatusRequest:        model.esclOnScannerStatusRequest,
		OnScannerStatusResponse:       model.esclOnScannerStatusResponse,
		OnScanJobsRequest:             model.esclOnScanJobsRequest,
		OnScanJobsResponse:            model.esclOnScanJobsResponse,
		OnNextDocumentRequest:         model.esclOnNextDocumentRequest,
		OnNextDocumentResponse:        model.esclOnNextDocumentResponse,
		OnDeleteRequest:               model.esclOnDeleteRequest,
	}

	// Setup options
	options := escl.AbstractServerOptions{
		Version:  caps.Version,
		Scanner:  scanner,
		BasePath: "/eSCL",
		Hooks:    hooks,
	}

	// Create the eSCL server
	return escl.NewAbstractServer(options)
}

// esclHook returns the eSCL hook by name, or nil if hook is not set.
func (model *Model) esclHook(name string) *cpython.Object {
	hook := model.py.Eval("escl.hook." + name)
	if hook.Err() != nil || hook.IsNone() {
		return nil
	}
	return hook
}

// esclCallHook calls the eSCL hook with the query and the eSCL
// object (use nil for hooks without object).
//
// The query HTTP headers are updated from the possibly
// modified query.Query object.
//
// It returns true if query processing may continue. Otherwise,
// query is already rejected:
//   - if hook raised query.HTTPError, its status is returned
//     to the client
//   - any other error is considered as a model bug, reported
//     with the 500 Internal Server Error status
func (model *Model) esclCallHook(query *transport.ServerQuery,
	name string, hook, obj *cpython.Object) bool {

	// Setup logging
	ctx := query.RequestContext()
	log.Debug(ctx, "MODEL: calling escl.hook.%s", name)

	var err error

	defer func() {
		if err != nil {
			log.Begin(ctx).
				Error("MODEL: on escl.hook.%s:", name).
				Error("MODEL:   %s", err).
				Commit()

			query.Reject(http.StatusInternalServerError, err)
		}
	}()

	// Export query to Python
	q := model.queryToPython(query)
	if err = q.Err(); err != nil {
		return false
	}

	if obj == nil {
		obj = model.py.None()
	}

	// Call the hook
	rejected := model.modQuery.Get("call").Call(hook, q, obj)
	if err = rejected.Err(); err != nil {
		return false
	}

	// Update query headers from Python. Do it even if hook
	// rejected the query, as hook may add some response headers
	// (for example, Retry-After).
	err = model.queryFromPython(query, q)
	if err != nil {
		return false
	}

	// Handle query.HTTPError
	if !rejected.IsNone() {
		var status int64
		status, err = rejected.Get("status").Int()
		if err != nil {
			return false
		}

		var reason error
		if msg := rejected.Get("message"); !msg.IsNone() {
			var s string
			s, err = msg.Str()
			if err != nil {
				return false
			}
			reason = errors.New(s)
		}

		log.Debug(ctx, "MODEL: escl.hook.%s: rejected with %d (%v)",
			name, status, reason)
		query.Reject(int(status), reason)
		return false
	}

	return true
}

// esclCallHookJobURI calls the eSCL hook that accepts JobUri
// wrapped into the Python object of the specified type (escl.JobRef
// or escl.ScanJobsResponse).
//
// It returns the new JobUri if it was changed by the hook, or
// empty string otherwise.
func (model *Model) esclCallHookJobURI(query *transport.ServerQuery,
	name, pytype, joburi string) string {

	// Nothing to do if hook not in use
	hook := model.esclHook(name)
	if hook == nil {
		return ""
	}

	// Export JobUri to Python
	kwargs := []cpython.KWArg{{Name: "JobUri", Value: joburi}}
	obj := model.py.Eval(pytype).CallKWArgs(kwargs)
	if err := obj.Err(); err != nil {
		query.Reject(http.StatusInternalServerError, err)
		return ""
	}

	// Call the hook
	if !model.esclCallHook(query, name, hook, obj) {
		return ""
	}

	// Fetch possibly modified JobUri
	joburi2, err := obj.Get("JobUri").Str()
	if err != nil {
		err = fmt.Errorf("escl.hook.%s: JobUri: %w", name, err)
		query.Reject(http.StatusInternalServerError, err)
		return ""
	}

	if joburi2 == joburi {
		return ""
	}

	return joburi2
}

// esclOnScannerCapabilitiesRequest implements the
// [escl.ServerHooks.OnScannerCapabilitiesRequest] hook
// for the modeled eSCL scanner.
func (model *Model) esclOnScannerCapabilitiesRequest(
	query *transport.ServerQuery) {

	name := esclHookScannerCapabilitiesRequest
	if hook := model.esclHook(name); hook != nil {
		model.esclCallHook(query, name, hook, nil)
	}
}

// esclOnScannerCapabilitiesResponse implements the
// [escl.ServerHooks.OnScannerCapabilitiesResponse] hook
// for the modeled eSCL scanner.
func (model *Model) esclOnScannerCapabilitiesResponse(
	query *transport.ServerQuery,
	caps *escl.ScannerCapabilities) *escl.ScannerCapabilities {

	caps2 := model.GetESCLScanCaps()
	if caps2 == nil {
		query.Reject(http.StatusServiceUnavailable, nil)
		return nil
	}

	// Nothing more to do if hook not in use
	name := esclHookScannerCapabilitiesResponse
	hook := model.esclHook(name)
	if hook == nil {
		return caps2
	}

	// Export capabilities to Python and call the hook.
	// Model's capabilities are not affected, as hook
	// works with the copy.
	obj := structExport(model.py, keywordMapESCL, caps2)
	if err := obj.Err(); err != nil {
		query.Reject(http.StatusInternalServerError, err)
		return nil
	}

	if !model.esclCallHook(query, name, hook, obj) {
		return nil
	}

	// Convert possibly modified capabilities back to Go
	caps3, err := esclImportScannerCapabilities(obj)
	if err != nil {
		err = fmt.Errorf("escl.hook.%s: %w", name, err)
		query.Reject(http.StatusInternalServerError, err)
		return nil
	}

	return caps3
}

// esclOnScannerStatusRequest implements the
// [escl.ServerHooks.OnScannerStatusRequest] hook
// for the modeled eSCL scanner.
func (model *Model) esclOnScannerStatusRequest(
	query *transport.ServerQuery) {

	name := esclHookScannerStatusRequest
	if hook := model.esclHook(name); hook != nil {
		model.esclCallHook(query, name, hook, nil)
	}
}

// esclOnScannerStatusResponse implements the
// [escl.ServerHooks.OnScannerStatusResponse] hook
// for the modeled eSCL scanner.
func (model *Model) esclOnScannerStatusResponse(
	query *transport.ServerQuery,
	status *escl.ScannerStatus) *escl.ScannerStatus {

	// Nothing to do if hook not in use
	name := esclHookScannerStatusResponse
	hook := model.esclHook(name)
	if hook == nil {
		return nil
	}

	// Export status to Python and call the hook
	obj := structExport(model.py, keywordMapESCL, status)
	if err := obj.Err(); err != nil {
		query.Reject(http.StatusInternalServerError, err)
		return nil
	}

	if !model.esclCallHook(query, name, hook, obj) {
		return nil
	}

	// Convert possibly modified status back to Go
	var status2 escl.ScannerStatus
	err := structImport(obj, keywordMapESCL, &status2)
	if err != nil {
		err = fmt.Errorf("escl.hook.%s: %w", name, err)
		query.Reject(http.StatusInternalServerError, err)
		return nil
	}

	return &status2
}

// esclOnScanJobsRequest implements the [escl.ServerHooks.OnScanJobsRequest]
// hook for the modeled eSCL scanner.
func (model *Model) esclOnScanJobsRequest(
	query *transport.ServerQuery,
	ss *escl.ScanSettings) *escl.ScanSettings {

	// Nothing to do if hook not in use
	name := esclHookScanJobsRequest
	hook := model.esclHook(name)
	if hook == nil {
		return nil
	}

	// Export request to Python and call the hook
	obj := structExport(model.py, keywordMapESCL, ss)
	if err := obj.Err(); err != nil {
		query.Reject(http.StatusInternalServerError, err)
		return nil
	}

	if !model.esclCallHook(query, name, hook, obj) {
		return nil
	}

	// Convert possibly modified request back to Go
	ss2, err := esclImportScanSettings(obj)
	if err != nil {
		err = fmt.Errorf("escl.hook.%s: %w", name, err)
		query.Reject(http.StatusInternalServerError, err)
		return nil
	}

	return ss2
}

// esclOnScanJobsResponse implements the [escl.ServerHooks.OnScanJobsResponse]
// hook for the modeled eSCL scanner.
func (model *Model) esclOnScanJobsResponse(
	query *transport.ServerQuery,
	ss *escl.ScanSettings, joburi string) string {

	// Save ScanSettings of the last successful ScanJobs request.
	// We will need it later for image filtering.
	//
	// Any explicit synchronization is not required here,
	// because only a single scan request can be active
	// in time.
	model.esclScanSettings = *ss

	return model.esclCallHookJobURI(query, esclHookScanJobsResponse,
		"escl.ScanJobsResponse", joburi)
}

// esclOnNextDocumentRequest implements the
// [escl.ServerHooks.OnNextDocumentRequest] hook
// for the modeled eSCL scanner.
func (model *Model) esclOnNextDocumentRequest(
	query *transport.ServerQuery, joburi string) string {

	return model.esclCallHookJobURI(query, esclHookNextDocumentRequest,
		"escl.JobRef", joburi)
}

// esclOnNextDocumentResponse implements the
// [escl.ServerHooks.OnNextDocumentResponse] hook
// for the modeled eSCL scanner.
func (model *Model) esclOnNextDocumentResponse(
	query *transport.ServerQuery,
	body io.ReadCloser) io.ReadCloser {

	// Nothing to do if hook not in use
	name := esclHookNextDocumentResponse
	hook := model.esclHook(name)
	if hook == nil {
		return nil
	}

	// Create empty image filter and call the hook
	flt := model.py.Eval("escl.ImageFilter").Call()
	if err := flt.Err(); err != nil {
		query.Reject(http.StatusInternalServerError, err)
		return nil
	}

	if !model.esclCallHook(query, name, hook, flt) {
		return nil
	}

	// Convert image filter to Go
	var filter esclImageFilter
	err := structImport(flt, keywordMapESCL, &filter)
	if err != nil {
		err = fmt.Errorf("escl.hook.%s: %w", name, err)
		query.Reject(http.StatusInternalServerError, err)
		return nil
	}

	opt := filter.FilterOptions()
	var res abstract.Resolution

	if model.esclScanSettings.XResolution != nil &&
		model.esclScanSettings.YResolution != nil {
		res.XResolution = *model.esclScanSettings.XResolution
		res.YResolution = *model.esclScanSettings.YResolution
	}

	return abstract.NewStreamFilter(body, res, "", opt)
}

// esclOnDeleteRequest implements the [escl.ServerHooks.OnDeleteRequest]
// hook for the modeled eSCL scanner.
func (model *Model) esclOnDeleteRequest(
	query *transport.ServerQuery, joburi string) string {

	return model.esclCallHookJobURI(query, esclHookDeleteJobRequest,
		"escl.JobRef", joburi)
}
