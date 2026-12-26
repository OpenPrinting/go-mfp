// MFP - Miulti-Function Printers and scanners toolkit
// Printer and scanner modeling.
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// Tests for eSCL hooks

package modeling

import (
	"bytes"
	_ "embed" // For go:embed to work
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OpenPrinting/go-mfp/abstract"
	"github.com/OpenPrinting/go-mfp/internal/assert"
	"github.com/OpenPrinting/go-mfp/internal/testutils"
	"github.com/OpenPrinting/go-mfp/proto/escl"
	"github.com/OpenPrinting/go-mfp/util/optional"
	"github.com/OpenPrinting/go-mfp/util/xmldoc"
)

// testModelESCLHooks is the hooks example. It is embedded at build
// time, as tests may not have access to the source tree at runtime.
//
//go:embed examples/hooks/escl-hooks.py
var testModelESCLHooks string

// esclTestServer runs the modeled eSCL scanner with the given hooks
// on the top of the Kyocera ECOSYS M2040dn scanner capabilities.
type esclTestServer struct {
	t      *testing.T
	model  *Model
	server *httptest.Server
}

// newESCLTestServer creates a new esclTestServer.
// hooks is the Python code that defines hooks.
func newESCLTestServer(t *testing.T, hooks string) *esclTestServer {
	// Decode Kyocera ScannerCapabilities
	rd := bytes.NewReader(testutils.Kyocera.
		ECOSYS.M2040dn.ESCL.ScannerCapabilities)
	xml, err := xmldoc.Decode(escl.NsMap, rd)
	assert.NoError(err)

	caps, err := escl.DecodeScannerCapabilities(xml)
	assert.NoError(err)

	// Create the model
	model, err := NewModel()
	assert.NoError(err)

	err = model.Read("hooks.py", strings.NewReader(hooks))
	if err != nil {
		model.Close()
		t.Fatalf("Model.Read: %s", err)
	}

	model.SetESCLScanCaps(caps)

	// Create the virtual scanner and eSCL server
	img := testutils.Images.PNG100x75rgb8
	scanner := &abstract.VirtualScanner{
		ScanCaps:    caps.ToAbstract(),
		Resolution:  abstract.Resolution{XResolution: 300, YResolution: 300},
		PlatenImage: img,
		ADFImages:   [][]byte{img, img},
	}

	srv := &esclTestServer{
		t:      t,
		model:  model,
		server: httptest.NewServer(model.NewESCLServer(scanner)),
	}

	t.Cleanup(func() {
		srv.server.Close()
		srv.model.Close()
	})

	return srv
}

// do performs HTTP request and returns response with the body read.
func (srv *esclTestServer) do(method, path string,
	body io.Reader) (*http.Response, string) {

	url := path
	if !strings.HasPrefix(path, "http") {
		url = srv.server.URL + path
	}

	rq, err := http.NewRequest(method, url, body)
	assert.NoError(err)

	rsp, err := srv.server.Client().Do(rq)
	if err != nil {
		srv.t.Fatalf("%s %s: %s", method, path, err)
	}

	data, _ := io.ReadAll(rsp.Body)
	rsp.Body.Close()

	return rsp, string(data)
}

// scanJobs sends the ScanJobs request.
func (srv *esclTestServer) scanJobs(ss escl.ScanSettings) (
	*http.Response, string) {

	ss.Version = escl.DefaultVersion
	body := ss.ToXML().EncodeString(escl.NsMap)

	return srv.do("POST", "/eSCL/ScanJobs", strings.NewReader(body))
}

// esclPlatenScan returns ScanSettings for platen scan at
// the specified resolution.
func esclPlatenScan(res int) escl.ScanSettings {
	return escl.ScanSettings{
		InputSource: optional.New(escl.InputPlaten),
		ColorMode:   optional.New(escl.RGB24),
		XResolution: optional.New(res),
		YResolution: optional.New(res),
	}
}

// TestESCLHookModifyRequest: ScanJobs.request hook modifies
// the request in place.
func TestESCLHookModifyRequest(t *testing.T) {
	const hooks = `
def on_scan_jobs(q, ss):
    # Absent optional fields are None
    if ss.Brightness is not None:
        raise query.HTTPError(400, "Brightness must be None")

    if ss.XResolution > 600:
        ss.XResolution = 600
    if ss.YResolution > 600:
        ss.YResolution = 600

escl.hook.ScanJobs.request = on_scan_jobs
`

	srv := newESCLTestServer(t, hooks)

	// 1200 DPI is not supported by the scanner, so the request
	// succeeds only if hook did its work.
	rsp, body := srv.scanJobs(esclPlatenScan(1200))
	if rsp.StatusCode != http.StatusCreated {
		t.Fatalf("ScanJobs: %s\n%s", rsp.Status, body)
	}

	ss := srv.model.esclScanSettings
	if ss.XResolution == nil || *ss.XResolution != 600 ||
		ss.YResolution == nil || *ss.YResolution != 600 {
		t.Errorf("ScanJobs: resolution not modified by hook")
	}
}

// TestESCLHookHTTPError: query.HTTPError rejects the query with
// the requested status, message and response headers.
func TestESCLHookHTTPError(t *testing.T) {
	const hooks = `
from http import HTTPStatus

def on_scan_jobs(q, ss):
    if ss.InputSource == escl.Feeder:
        q.response["Retry-After"] = "5"
        raise query.HTTPError(HTTPStatus.CONFLICT, "ADF is empty")

escl.hook.ScanJobs.request = on_scan_jobs
`

	srv := newESCLTestServer(t, hooks)

	ss := esclPlatenScan(300)
	ss.InputSource = optional.New(escl.InputFeeder)

	rsp, body := srv.scanJobs(ss)
	if rsp.StatusCode != http.StatusConflict {
		t.Errorf("ScanJobs: expected 409, present %s", rsp.Status)
	}

	if !strings.Contains(body, "ADF is empty") {
		t.Errorf("ScanJobs: message missed in body: %q", body)
	}

	if v := rsp.Header.Get("Retry-After"); v != "5" {
		t.Errorf("ScanJobs: Retry-After: expected %q, present %q",
			"5", v)
	}

	// Platen scan is not affected
	rsp, body = srv.scanJobs(esclPlatenScan(300))
	if rsp.StatusCode != http.StatusCreated {
		t.Errorf("ScanJobs: %s\n%s", rsp.Status, body)
	}
}

// TestESCLHookException: unexpected exception is reported as
// 500 Internal Server Error.
func TestESCLHookException(t *testing.T) {
	const hooks = `
def on_status(q, obj):
    return 1 / 0

escl.hook.ScannerStatus.request = on_status
`

	srv := newESCLTestServer(t, hooks)

	rsp, body := srv.do("GET", "/eSCL/ScannerStatus", nil)
	if rsp.StatusCode != http.StatusInternalServerError {
		t.Errorf("ScannerStatus: expected 500, present %s", rsp.Status)
	}

	if !strings.Contains(body, "ZeroDivisionError") {
		t.Errorf("ScannerStatus: exception missed in body: %q", body)
	}
}

// TestESCLHookModifyResponse: response hooks modify the
// ScannerCapabilities and ScannerStatus responses.
func TestESCLHookModifyResponse(t *testing.T) {
	const hooks = `
def on_caps(q, caps):
    caps.MakeAndModel = "Hooked Scanner"
    q.response["Server"] = "Hooked/1.0"

def on_status(q, status):
    status.AdfState = escl.ScannerAdfEmpty

escl.hook.ScannerCapabilities.response = on_caps
escl.hook.ScannerStatus.response = on_status
`

	srv := newESCLTestServer(t, hooks)

	rsp, body := srv.do("GET", "/eSCL/ScannerCapabilities", nil)
	if rsp.StatusCode != http.StatusOK ||
		!strings.Contains(body, "Hooked Scanner") {
		t.Errorf("ScannerCapabilities: %s\n%s", rsp.Status, body)
	}

	if v := rsp.Header.Get("Server"); v != "Hooked/1.0" {
		t.Errorf("ScannerCapabilities: Server: %q", v)
	}

	// Model's own capabilities are not affected
	if mm := srv.model.GetESCLScanCaps().MakeAndModel; mm != nil && *mm == "Hooked Scanner" {
		t.Errorf("ScannerCapabilities: hook modified the model")
	}

	rsp, body = srv.do("GET", "/eSCL/ScannerStatus", nil)
	if rsp.StatusCode != http.StatusOK ||
		!strings.Contains(body, "ScannerAdfEmpty") {
		t.Errorf("ScannerStatus: %s\n%s", rsp.Status, body)
	}
}

// TestESCLHookJobURI: hooks rewrite JobUri in the ScanJobs response
// and map it back in the NextDocument and DeleteJob requests. The
// NextDocument response hook converts images to PNG.
func TestESCLHookJobURI(t *testing.T) {
	const hooks = `
def on_scan_jobs_response(q, rsp):
    rsp.JobUri = rsp.JobUri.replace("/ScanJobs/", "/Jobs/")

def to_real_uri(q, job):
    job.JobUri = job.JobUri.replace("/Jobs/", "/ScanJobs/")

def on_next_document_response(q, flt):
    flt.OutputFormat = "image/png"

escl.hook.ScanJobs.response = on_scan_jobs_response
escl.hook.NextDocument.request = to_real_uri
escl.hook.NextDocument.response = on_next_document_response
escl.hook.DeleteJob.request = to_real_uri
`

	srv := newESCLTestServer(t, hooks)

	ss := esclPlatenScan(300)
	ss.DocumentFormat = optional.New("image/jpeg")

	rsp, body := srv.scanJobs(ss)
	if rsp.StatusCode != http.StatusCreated {
		t.Fatalf("ScanJobs: %s\n%s", rsp.Status, body)
	}

	location := rsp.Header.Get("Location")
	if !strings.Contains(location, "/eSCL/Jobs/") {
		t.Fatalf("ScanJobs: JobUri not rewritten: %q", location)
	}

	// NextDocument: hook maps JobUri back and converts image
	rsp, body = srv.do("GET", location+"/NextDocument", nil)
	if rsp.StatusCode != http.StatusOK {
		t.Fatalf("NextDocument: %s\n%s", rsp.Status, body)
	}

	if !strings.HasPrefix(body, "\x89PNG") {
		t.Errorf("NextDocument: image is not PNG")
	}

	// DELETE: hook maps JobUri back
	rsp, body = srv.do("DELETE", location, nil)
	if rsp.StatusCode != http.StatusOK {
		t.Errorf("DELETE: %s\n%s", rsp.Status, body)
	}
}

// TestESCLHookLoadErrors: misconfigured hooks are reported at
// the model load time.
func TestESCLHookLoadErrors(t *testing.T) {
	tests := []struct {
		hooks string
		err   string
	}{
		{
			hooks: "escl.hook.ScanJobs.request = 5",
			err:   "escl.hook.ScanJobs.request is not function",
		},
		{
			// Misspelled hook
			hooks: "escl.hook.ScanJobs.reqest = print",
			err:   "AttributeError",
		},
		{
			// Misspelled operation
			hooks: "escl.hook.ScanJob.request = print",
			err:   "AttributeError",
		},
		{
			// DeleteJob has no response hook
			hooks: "escl.hook.DeleteJob.response = print",
			err:   "AttributeError",
		},
	}

	for _, test := range tests {
		model, err := NewModel()
		assert.NoError(err)

		err = model.Read("hooks.py", strings.NewReader(test.hooks))
		model.Close()

		switch {
		case err == nil:
			t.Errorf("%q: error expected", test.hooks)
		case !strings.Contains(err.Error(), test.err):
			t.Errorf("%q: error mismatch:\n"+
				"expected: %s\npresent:  %s",
				test.hooks, test.err, err)
		}
	}
}

// TestESCLHookExamples verifies that the hook examples work
// as described.
func TestESCLHookExamples(t *testing.T) {
	srv := newESCLTestServer(t, testModelESCLHooks)

	// Example 6: Server header
	rsp, body := srv.do("GET", "/eSCL/ScannerCapabilities", nil)
	if rsp.StatusCode != http.StatusOK {
		t.Fatalf("ScannerCapabilities: %s\n%s", rsp.Status, body)
	}

	if v := rsp.Header.Get("Server"); v != "Example HTTP Server" {
		t.Errorf("ScannerCapabilities: Server: %q", v)
	}

	// Example 3: ADF is reported as empty
	rsp, body = srv.do("GET", "/eSCL/ScannerStatus", nil)
	if !strings.Contains(body, "ScannerAdfEmpty") {
		t.Errorf("ScannerStatus: %s\n%s", rsp.Status, body)
	}

	// Example 2: ADF scan is rejected
	ss := esclPlatenScan(300)
	ss.InputSource = optional.New(escl.InputFeeder)
	rsp, _ = srv.scanJobs(ss)
	if rsp.StatusCode != http.StatusConflict {
		t.Errorf("ScanJobs (ADF): expected 409, present %s",
			rsp.Status)
	}

	// Example 1: resolution is clamped to 600 DPI
	ss = esclPlatenScan(1200)
	ss.DocumentFormat = optional.New("application/pdf")
	rsp, body = srv.scanJobs(ss)
	if rsp.StatusCode != http.StatusCreated {
		t.Fatalf("ScanJobs (Platen): %s\n%s", rsp.Status, body)
	}

	location := rsp.Header.Get("Location")

	// Example 5: the image is converted to JPEG
	rsp, body = srv.do("GET", location+"/NextDocument", nil)
	if rsp.StatusCode != http.StatusOK ||
		!strings.HasPrefix(body, "\xff\xd8") {
		t.Errorf("NextDocument #1: %s: image is not JPEG", rsp.Status)
	}

	// Example 4: the 3rd NextDocument request jams. Platen has
	// only one page, so the 2nd request ends the document.
	srv.do("GET", location+"/NextDocument", nil)

	rsp, _ = srv.do("GET", location+"/NextDocument", nil)
	if rsp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("NextDocument #3: expected 503, present %s",
			rsp.Status)
	}
}
