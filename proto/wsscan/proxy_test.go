// MFP - Multi-Function Printers and scanners toolkit
// WS-Scan core protocol
//
// Copyright (C) 2027 and up by Anshu Aman
// See LICENSE for license terms and conditions
//
// WS-Scan Proxy test

package wsscan

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenPrinting/go-mfp/abstract"
	"github.com/OpenPrinting/go-mfp/internal/assert"
	"github.com/OpenPrinting/go-mfp/internal/testutils"
	"github.com/OpenPrinting/go-mfp/log/trace"
	"github.com/OpenPrinting/go-mfp/transport"
	"github.com/OpenPrinting/go-mfp/util/xmldoc"
)

// proxyTestRequest is the request with a vendor extension, which
// uses namespace prefixes different from ours. %TO% is the wsa:To.
const proxyTestRequest = `<?xml version="1.0" encoding="utf-8"?>
<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"
  xmlns:a="http://schemas.xmlsoap.org/ws/2004/08/addressing"
  xmlns:v="http://example.com/vendor">
  <s:Header><!-- comment -->
    <v:To>http://localhost/vendor</v:To>
    <a:To s:mustUnderstand="true">%TO%</a:To>
    <v:Extra v:attr='1'><![CDATA[<raw>]]></v:Extra>
  </s:Header>
  <s:Body><v:Custom><a:To>http://localhost/body</a:To></v:Custom></s:Body>
</s:Envelope>
`

// proxyTestFault is the SOAP fault, as sent by the device
const proxyTestFault = `<?xml version="1.0"?>
<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"
  xmlns:w="http://schemas.microsoft.com/windows/2006/08/wdp/scan">
  <s:Body><s:Fault><s:Code><s:Value>s:Sender</s:Value>
  <s:Subcode><s:Value>w:ClientErrorNoImagesAvailable</s:Value></s:Subcode>
  </s:Code></s:Fault></s:Body>
</s:Envelope>
`

// newTestProxy starts the proxy that forwards local /wsd path to the
// specified path at the device. It returns the proxy URL.
func newTestProxy(ctx context.Context, t *testing.T,
	device *httptest.Server, path string) string {

	proxy := NewProxy("/wsd", transport.MustParseURL(device.URL+path))

	srv := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, rq *http.Request) {
			proxy.ServeHTTP(w, rq.WithContext(ctx))
		}))
	t.Cleanup(srv.Close)

	return srv.URL + "/wsd"
}

// testPost sends POST request and returns response with the body fetched
func testPost(t *testing.T, url, body string) (*http.Response, string) {
	rsp, err := http.Post(url, "application/soap+xml",
		strings.NewReader(body))
	assert.NoError(err)
	defer rsp.Body.Close()

	data, err := io.ReadAll(rsp.Body)
	if err != nil {
		t.Errorf("POST %s: %s", url, err)
	}

	return rsp, string(data)
}

// testScan requests scanner elements, then scans and
// returns the received image.
func testScan(t *testing.T, url string) []byte {
	ctx := context.Background()
	clnt := NewClient(transport.MustParseURL(url), nil)

	elements, err := clnt.GetScannerElements(ctx, ScannerElemDefaultScanTicket)
	if err != nil {
		t.Fatalf("GetScannerElements: %s", err)
	}

	job, err := clnt.CreateScanJob(ctx, &CreateScanJobRequest{
		ScanTicket: *elements.ScannerElements[0].DefaultScanTicket})
	if err != nil {
		t.Fatalf("CreateScanJob: %s", err)
	}

	rsp, err := clnt.RetrieveImage(ctx, &RetrieveImageRequest{
		DocumentDescription: DocumentDescription{DocumentName: "test"},

		JobID:    job.JobID,
		JobToken: job.JobToken,
	})
	if err != nil {
		t.Fatalf("RetrieveImage: %s", err)
	}
	defer rsp.Image.Close()

	image, err := io.ReadAll(rsp.Image)
	if err != nil {
		t.Fatalf("RetrieveImage: %s", err)
	}

	return image
}

// readTrace reads the trace archive. Files are indexed by the
// base name.
func readTrace(t *testing.T, name string) map[string]string {
	data, err := os.ReadFile(name)
	assert.NoError(err)

	files := make(map[string]string)
	archive := tar.NewReader(bytes.NewReader(data))
	for {
		hdr, err := archive.Next()
		if err == io.EOF {
			return files
		}
		if err != nil {
			t.Fatalf("%s: %s", name, err)
		}

		data, err := io.ReadAll(archive)
		assert.NoError(err)
		files[path.Base(hdr.Name)] = string(data)
	}
}

// TestProxyScan performs the complete scan via the proxy
// and verifies content of the trace file.
func TestProxyScan(t *testing.T) {
	// Create virtual scanner
	xml, err := xmldoc.Decode(NsMap, bytes.NewReader(testutils.
		Kyocera.ECOSYS.M2040dn.WSD.GetScannerElementsResponse))
	assert.NoError(err)

	msg, err := DecodeMessage(xml)
	assert.NoError(err)

	caps := msg.Body.(*GetScannerElementsResponse)
	scanner := &abstract.VirtualScanner{
		ScanCaps: caps.ToAbstract(),
		Resolution: abstract.Resolution{
			XResolution: 600,
			YResolution: 600,
		},
		PlatenImage: testutils.Images.PNG5100x7016,
		ADFImages:   [][]byte{testutils.Images.PNG5100x7016},
	}

	device := httptest.NewServer(NewAbstractServer(AbstractServerOptions{
		Scanner:  scanner,
		BasePath: "/WSScan",
	}))
	defer device.Close()

	// Setup trace
	ctx := context.Background()
	name := filepath.Join(t.TempDir(), "trace")
	tracer, err := trace.NewWriter(ctx, name)
	assert.NoError(err)

	// Scan via the proxy
	ctx = trace.NewContext(ctx, tracer)
	image := string(testScan(t, newTestProxy(ctx, t, device, "/WSScan")))
	tracer.Close()

	if image == "" {
		t.Errorf("received image is empty")
	}

	// Check the trace
	files := readTrace(t, name+".tar")
	expected := []string{
		"req-GetScannerElementsRequest.xml",
		"rsp-GetScannerElementsResponse.xml",
		"req-CreateScanJobRequest.xml",
		"rsp-CreateScanJobResponse.xml",
		"req-RetrieveImageRequest.xml",
		"rsp-RetrieveImageResponse.xml",
	}

	for _, name := range expected {
		if files[name] == "" {
			t.Errorf("%s: missed in the trace", name)
		}
	}

	found := false
	for name, data := range files {
		if strings.HasPrefix(name, "rsp-RetrieveImageResponse.") &&
			data == image {
			found = true
		}
	}

	if !found {
		t.Errorf("received image is missed in the trace")
	}
}

// TestProxyForward tests that proxy translates only the wsa:To address
// and preserves everything else.
func TestProxyForward(t *testing.T) {
	type testData struct {
		name      string // Test name
		tls       bool   // Device uses HTTPS
		to        string // wsa:To sent by client, "" for proxy URL
		translate bool   // wsa:To must be translated
	}

	tests := []testData{
		{name: "http", translate: true},
		{name: "https", tls: true, translate: true},
		{name: "other URL", to: "http://example.com/?a=1&amp;b=2"},
		{name: "URN", to: "urn:uuid:1cf1d308-cb65-494c-9d17-9ad25ee8ac3c"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Fake device remembers request and responds with fault
			var received, receivedPath string
			handler := http.HandlerFunc(
				func(w http.ResponseWriter, rq *http.Request) {
					data, _ := io.ReadAll(rq.Body)
					received = string(data)
					receivedPath = rq.URL.Path

					w.Header().Set("Content-Type",
						"application/soap+xml")
					w.Header().Set("X-Vendor", "value")
					w.WriteHeader(http.StatusBadRequest)
					w.Write([]byte(proxyTestFault))
				})

			device := httptest.NewUnstartedServer(handler)
			if test.tls {
				device.StartTLS()
			} else {
				device.Start()
			}
			defer device.Close()

			// Send the request
			url := newTestProxy(context.Background(), t,
				device, "/Device/Scan")

			to := test.to
			if to == "" {
				to = url
			}

			rsp, body := testPost(t, url,
				strings.ReplaceAll(proxyTestRequest, "%TO%", to))

			// Check what device has received
			if test.translate {
				to = device.URL + "/Device/Scan"
			}

			diff := testutils.Diff(received,
				strings.ReplaceAll(proxyTestRequest, "%TO%", to))
			if diff != "" {
				t.Errorf("request mismatch:\n%s", diff)
			}

			if receivedPath != "/Device/Scan" {
				t.Errorf("request path mismatch: %s", receivedPath)
			}

			// Check what client has received
			if rsp.StatusCode != http.StatusBadRequest {
				t.Errorf("status mismatch: %s", rsp.Status)
			}

			if rsp.Header.Get("X-Vendor") != "value" {
				t.Errorf("response header is lost")
			}

			diff = testutils.Diff(body, proxyTestFault)
			if diff != "" {
				t.Errorf("response mismatch:\n%s", diff)
			}
		})
	}
}

// TestProxyMultipart tests that multipart responses are forwarded
// byte by byte, even if they are malformed.
func TestProxyMultipart(t *testing.T) {
	const contentType = `multipart/related; boundary="b"`

	tail := strings.Repeat("0123456789abcdef", 65536)
	part := "--b\r\nX-Vendor: 1\r\n\r\n"

	tests := []string{
		"preamble\r\n" + part + proxyTestFault + "\r\n" +
			part + tail + "\r\n--b--\r\nepilogue",
		part + proxyTestFault + "\r\n--b--\r\n" + tail,
		part + tail,
		tail,
		"",
	}

	for i, test := range tests {
		device := httptest.NewServer(http.HandlerFunc(
			func(w http.ResponseWriter, rq *http.Request) {
				w.Header().Set("Content-Type", contentType)
				w.Write([]byte(test))
			}))

		url := newTestProxy(context.Background(), t, device, "/")
		rsp, body := testPost(t, url, proxyTestRequest)
		device.Close()

		if rsp.Header.Get("Content-Type") != contentType {
			t.Errorf("%d: Content-Type mismatch: %q",
				i, rsp.Header.Get("Content-Type"))
		}

		if body != test {
			t.Errorf("%d: body mismatch: expected %d bytes, present %d",
				i, len(test), len(body))
		}
	}
}

// TestProxyErrors tests proxy error handling
func TestProxyErrors(t *testing.T) {
	device := httptest.NewServer(http.NotFoundHandler())
	url := newTestProxy(context.Background(), t, device, "/")

	// Only POST is allowed
	rsp, err := http.Get(url)
	assert.NoError(err)
	rsp.Body.Close()

	if rsp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET: status mismatch: %s", rsp.Status)
	}

	// HTTP errors and non-XML messages are forwarded as is
	rsp, body := testPost(t, url, "not XML")
	if rsp.StatusCode != http.StatusNotFound ||
		body != "404 page not found\n" {
		t.Errorf("non-XML: response mismatch: %s: %q", rsp.Status, body)
	}

	// Device is not available
	device.Close()
	rsp, _ = testPost(t, url, proxyTestRequest)
	if rsp.StatusCode != http.StatusBadGateway {
		t.Errorf("no device: status mismatch: %s", rsp.Status)
	}
}

// TestProxyMessage tests naming and formatting of messages for the tracer
func TestProxyMessage(t *testing.T) {
	type testData struct {
		data string // Message data
		name string // Expected name
		log  string // Substring, expected in the log
	}

	tests := []testData{
		{proxyTestRequest, "Custom", "<wsa:To"},
		{proxyTestFault, "Fault", "ClientErrorNoImagesAvailable"},
		{"not XML", "Unknown", "not XML"},
		{"", "Unknown", ""},
	}

	for _, test := range tests {
		msg := newProxyMessage([]byte(test.data))

		if msg.Name() != test.name {
			t.Errorf("name mismatch: expected %q, present %q",
				test.name, msg.Name())
		}

		if string(msg.MarshalTrace()) != test.data {
			t.Errorf("%s: trace data mismatch", test.name)
		}

		if log := string(msg.MarshalLog()); !strings.Contains(log, test.log) {
			t.Errorf("%s: %q missed in the log:\n%s",
				test.name, test.log, log)
		}
	}
}
