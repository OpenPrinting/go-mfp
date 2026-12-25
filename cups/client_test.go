// MFP - Miulti-Function Printers and scanners toolkit
// CUPS Client and Server
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// CUPS client test

package cups

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OpenPrinting/go-mfp/proto/ipp"
	"github.com/OpenPrinting/go-mfp/util/optional"
	"github.com/OpenPrinting/goipp"
)

func TestCUPS(t *testing.T) {
	c := NewClient(DefaultUNIXURL, nil)
	c.SetDecoderOptions(&ipp.DecoderOptions{KeepTrying: true})
	rsp, err := c.CUPSGetDefault(context.Background(), []string{"all"})

	if err != nil {
		t.Errorf("%s", err)
		return
	}

	_ = rsp
	//fmt.Printf("%#v", rsp)
}

func TestUniquePrinterName(t *testing.T) {
	const prefix = "ipp://localhost/printers/"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg goipp.Message
		if err := msg.Decode(r.Body); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var rq ipp.GetPrinterAttributesRequest
		if err := rq.Decode(&msg, nil); err != nil || msg.Code != goipp.Code(rq.GetOp()) {
			t.Errorf("Unexpected request: %v, %v", msg.Code, err)
		}
		if !reflect.DeepEqual(rq.RequestedAttributes, []string{"printer-name"}) {
			t.Errorf("Requested attributes: %v", rq.RequestedAttributes)
		}

		status := goipp.StatusErrorNotFound
		switch rq.PrinterURI {
		case prefix + "Office", prefix + "Office-2", prefix + "Office-4":
			status = goipp.StatusOk
		case prefix + "Denied":
			status = goipp.StatusErrorForbidden
		}
		rsp := goipp.NewResponse(msg.Version, status, msg.RequestID)
		if status == goipp.StatusOk {
			name := strings.TrimPrefix(rq.PrinterURI, prefix)
			rsp.Printer.Add(goipp.MakeAttribute("printer-name", goipp.TagName, goipp.String(name)))
		}
		w.Header().Set("Content-Type", "application/ipp")
		if err := rsp.Encode(w); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(u, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, test := range []struct{ name, want string }{
		{"Free", "Free"},
		{"Office", "Office-3"},
		{"Office-4", "Office-5"},
	} {
		if got, err := client.UniquePrinterName(ctx, test.name); err != nil || got != test.want {
			t.Errorf("UniquePrinterName(%q) = %q, %v, want %q", test.name, got, err, test.want)
		}
	}
	if _, err := client.UniquePrinterName(ctx, "Denied"); err == nil {
		t.Error("Expected a lookup error")
	}
}

func TestCUPSAddModifyPrinterPPD(t *testing.T) {
	const printerURI = "ipp://localhost/printers/Test"
	withMonitor := &ipp.CUPSPrinterConfiguration{
		PrinterInfo: optional.New("Test printer"),
		PortMonitor: optional.New("none"),
		PPD:         []byte("configuration PPD"),
	}

	tests := []struct {
		name          string
		configuration *ipp.CUPSPrinterConfiguration
		printerURI    string
		statuses      []goipp.Status
		want          string
		wantMonitor   string
		wantError     string
	}{
		{
			name: "configuration PPD", printerURI: printerURI,
			configuration: &ipp.CUPSPrinterConfiguration{PPD: []byte("configuration PPD")},
			want:          "configuration PPD",
		},
		{
			name: "no PPD", printerURI: printerURI,
			configuration: &ipp.CUPSPrinterConfiguration{},
		},
		{
			name: "empty PPD", printerURI: printerURI,
			configuration: &ipp.CUPSPrinterConfiguration{PPD: []byte{}},
		},
		{name: "nil configuration", printerURI: printerURI},
		{
			name: "empty printer URI", statuses: []goipp.Status{goipp.StatusErrorBadRequest},
			configuration: &ipp.CUPSPrinterConfiguration{},
			wantError:     "IPP: client-error-bad-request",
		},
		{
			name: "PPD then port-monitor", printerURI: printerURI,
			configuration: withMonitor, want: "configuration PPD", wantMonitor: "none",
			statuses: []goipp.Status{goipp.StatusOk, goipp.StatusOk},
		},
		{
			name: "port-monitor without PPD", printerURI: printerURI,
			configuration: &ipp.CUPSPrinterConfiguration{
				PrinterInfo: optional.New("Test printer"),
				PortMonitor: optional.New("bcp"),
			},
			wantMonitor: "bcp",
			statuses:    []goipp.Status{goipp.StatusOk, goipp.StatusOk},
		},
		{
			name: "first request failed", printerURI: printerURI,
			configuration: withMonitor, want: "configuration PPD", wantMonitor: "none",
			statuses:  []goipp.Status{goipp.StatusErrorBadRequest},
			wantError: "IPP: client-error-bad-request",
		},
		{
			name: "port-monitor failed", printerURI: printerURI,
			configuration: withMonitor, want: "configuration PPD", wantMonitor: "none",
			statuses:  []goipp.Status{goipp.StatusOk, goipp.StatusErrorNotPossible},
			wantError: "setting port-monitor: IPP: client-error-not-possible",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.statuses == nil {
				test.statuses = []goipp.Status{goipp.StatusOk}
			}
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i := int(requests.Add(1)) - 1
				if i >= len(test.statuses) {
					t.Errorf("Unexpected request %d", i+1)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				rq := &goipp.Message{}
				if err := rq.Decode(r.Body); err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				wantBody := test.want
				if test.wantMonitor != "" {
					want := goipp.MakeAttribute("printer-info", goipp.TagText, goipp.String("Test printer"))
					if i == 1 {
						want = goipp.MakeAttribute("port-monitor", goipp.TagName, goipp.String(test.wantMonitor))
						wantBody = ""
					}
					if !rq.Printer.Equal(goipp.Attributes{want}) {
						t.Errorf("Request %d: got %v, want only %v", i+1, rq.Printer, want)
					}
					var op ipp.CUPSAddModifyPrinterRequest
					if err := op.Decode(rq, nil); err != nil || op.PrinterURI != printerURI || rq.Code != goipp.Code(op.GetOp()) {
						t.Errorf("Unexpected request %d: %v, %q, %v", i+1, rq.Code, op.PrinterURI, err)
					}
				}
				if string(body) != wantBody {
					t.Errorf("PPD body: got %q, want %q", body, wantBody)
				}
				rsp := goipp.NewResponse(rq.Version, test.statuses[i], rq.RequestID)
				w.Header().Set("Content-Type", "application/ipp")
				if err := rsp.Encode(w); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			u, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			client := NewClient(u, nil)
			err = client.CUPSAddModifyPrinter(context.Background(), test.printerURI, test.configuration)
			if got := int(requests.Load()); got != len(test.statuses) {
				t.Errorf("Requests: got %d, want %d", got, len(test.statuses))
			}
			if cfg := test.configuration; cfg != nil {
				if optional.Get(cfg.PortMonitor) != test.wantMonitor || string(cfg.PPD) != test.want {
					t.Error("Caller configuration changed")
				}
			}
			if test.wantError != "" {
				if err == nil || err.Error() != test.wantError {
					t.Fatalf("Expected error %q, got %v", test.wantError, err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestGetCUPSPrinterConfiguration(t *testing.T) {
	const printerURI = "ipp://localhost/printers/TestPrinter"
	const ppd = "*PPD-Adobe: \"4.3\"\r\n*NickName: \"Test Printer\"\r\n"

	wantConfiguration := &ipp.CUPSPrinterConfiguration{
		PrinterName:        optional.New("TestPrinter"),
		DeviceURI:          optional.New("usb://HP/LaserJet%201018"),
		PrinterInfo:        optional.New("Test printer"),
		PrinterIsShared:    optional.New(false),
		JobQuotaPeriod:     optional.New(0),
		JobSheetsDefault:   []ipp.KwJobSheets{ipp.KwJobSheetsNone, ipp.KwJobSheetsNone},
		PrinterErrorPolicy: optional.New(ipp.KwPrinterErrorPolicyRetryJob),
	}
	printerAttributes := goipp.Attributes{
		goipp.MakeAttribute("printer-name", goipp.TagName, goipp.String("TestPrinter")),
		goipp.MakeAttribute("device-uri", goipp.TagURI, goipp.String("usb://HP/LaserJet%201018")),
		goipp.MakeAttribute("printer-info", goipp.TagText, goipp.String("Test printer")),
		goipp.MakeAttribute("printer-is-shared", goipp.TagBoolean, goipp.Boolean(false)),
		goipp.MakeAttribute("job-quota-period", goipp.TagInteger, goipp.Integer(0)),
		{
			Name: "job-sheets-default",
			Values: goipp.Values{
				{T: goipp.TagKeyword, V: goipp.String("none")},
				{T: goipp.TagKeyword, V: goipp.String("none")},
			},
		},
		goipp.MakeAttribute("printer-error-policy", goipp.TagKeyword, goipp.String("retry-job")),
	}

	tests := []struct {
		name             string
		printerURI       string
		attributesStatus goipp.Status
		ppdStatus        goipp.Status
		redirects        int
		redirectURI      string
		wantPPDRequests  int
		wantPPD          []byte
		wantError        string
	}{
		{
			name: "configuration and PPD", printerURI: printerURI, wantPPDRequests: 1,
			wantPPD: []byte(ppd),
		},
		{
			name: "PPD not found", printerURI: printerURI, ppdStatus: goipp.StatusErrorNotFound,
			wantPPDRequests: 1,
		},
		{
			name: "PPD redirect", printerURI: printerURI, redirects: 1, wantPPDRequests: 2,
			wantPPD: []byte(ppd),
		},
		{
			name: "malformed redirect URI", printerURI: printerURI, redirects: 1,
			redirectURI: "http://[invalid", wantPPDRequests: 1,
			wantError: "invalid PPD printer-uri",
		},
		{
			name: "redirect limit", printerURI: printerURI, redirects: 10, wantPPDRequests: 10,
			wantError: "too many PPD redirects",
		},
		{
			name: "PPD on last allowed request", printerURI: printerURI, redirects: 9,
			wantPPDRequests: 10, wantPPD: []byte(ppd),
		},
		{
			name: "empty printer URI", attributesStatus: goipp.StatusErrorBadRequest,
			wantError: "IPP: client-error-bad-request",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var requestCount atomic.Int32
			redirectURI := test.redirectURI
			var initialHost, redirectHost string
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requestIndex := int(requestCount.Add(1)) - 1
				if requestIndex > test.wantPPDRequests {
					t.Errorf("Unexpected extra request %d", requestIndex)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/ipp" {
					t.Errorf("Unexpected HTTP request: %s %s", r.Method, r.Header.Get("Content-Type"))
				}
				rq := &goipp.Message{}
				if err := rq.Decode(r.Body); err != nil {
					t.Errorf("Decode request: %s", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}

				wantOp := goipp.OpCupsGetPpd
				wantURI := test.printerURI
				wantPath := "/"
				wantHost := initialHost
				status := test.ppdStatus
				if requestIndex == 0 {
					wantOp = goipp.OpGetPrinterAttributes
					status = test.attributesStatus
				} else if requestIndex <= test.redirects {
					status = goipp.StatusCupsSeeOther
				}
				if requestIndex > 1 {
					wantURI = redirectURI
					wantPath = "/printers/redirected"
					wantHost = redirectHost
				}
				if rq.Code != goipp.Code(wantOp) {
					t.Errorf("Operation: got %s, want %s", goipp.Op(rq.Code), wantOp)
				}
				if r.URL.Path != wantPath {
					t.Errorf("Request path: got %q, want %q", r.URL.Path, wantPath)
				}
				if r.Host != wantHost {
					t.Errorf("Request host: got %q, want %q", r.Host, wantHost)
				}
				uriFound := false
				for _, attr := range rq.Operation {
					if attr.Name == "printer-uri" {
						uriFound = true
						if len(attr.Values) != 1 || attr.Values[0].V.String() != wantURI {
							t.Errorf("Unexpected printer-uri: %v, want %q", attr.Values, wantURI)
						}
					}
				}
				if !uriFound {
					t.Error("Request has no printer-uri")
				}

				rsp := goipp.NewResponse(rq.Version, status, rq.RequestID)
				rsp.Operation.Add(goipp.MakeAttribute("attributes-charset", goipp.TagCharset, goipp.String(ipp.DefaultCharset)))
				rsp.Operation.Add(goipp.MakeAttribute("attributes-natural-language", goipp.TagLanguage, goipp.String(ipp.DefaultNaturalLanguage)))
				if requestIndex == 0 {
					rsp.Printer = printerAttributes.Clone()
				}
				if status == goipp.StatusCupsSeeOther {
					rsp.Operation.Add(goipp.MakeAttribute("printer-uri", goipp.TagURI, goipp.String(redirectURI)))
				}
				w.Header().Set("Content-Type", "application/ipp")
				if err := rsp.Encode(w); err != nil {
					t.Errorf("Encode response: %s", err)
					return
				}
				if requestIndex > 0 && status == goipp.StatusOk {
					if _, err := io.WriteString(w, ppd); err != nil {
						t.Errorf("Write PPD: %s", err)
					}
				}
			}))
			redirectServer := httptest.NewUnstartedServer(server.Config.Handler)
			initialHost = server.Listener.Addr().String()
			redirectHost = redirectServer.Listener.Addr().String()
			if redirectURI == "" {
				redirectURI = "http://" + redirectHost + "/printers/redirected"
			}
			server.Start()
			defer server.Close()
			redirectServer.Start()
			defer redirectServer.Close()

			u, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			client := NewClient(u, nil)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			configuration, err := client.GetCUPSPrinterConfiguration(ctx, test.printerURI)
			if got := int(requestCount.Load()) - 1; got != test.wantPPDRequests {
				t.Errorf("PPD requests: got %d, want %d", got, test.wantPPDRequests)
			}
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("Expected error containing %q, got %v", test.wantError, err)
				}
				if configuration != nil {
					t.Error("Expected nil configuration on error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if configuration == nil {
				t.Fatal("Missing printer configuration")
			}
			expectedConfiguration := *wantConfiguration
			expectedConfiguration.PPD = test.wantPPD
			wantValue := reflect.ValueOf(expectedConfiguration)
			gotValue := reflect.ValueOf(configuration).Elem()
			for i := 0; i < wantValue.NumField(); i++ {
				field := wantValue.Type().Field(i)
				if field.Type == reflect.TypeOf(ipp.ObjectRawAttrs{}) {
					continue
				}
				want := wantValue.Field(i).Interface()
				got := gotValue.Field(i).Interface()
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s: got %#v, want %#v", field.Name, got, want)
				}
			}
		})
	}
}
