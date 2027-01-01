// MFP - Miulti-Function Printers and scanners toolkit
// WSD device discovery
//
// Copyright (C) 2027 and up by Anshu Aman
// See LICENSE for license terms and conditions
//
// Publisher and MetadataServer tests

package wsdd

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/OpenPrinting/go-mfp/internal/netstate"
	"github.com/OpenPrinting/go-mfp/proto/wsd"
	"github.com/OpenPrinting/go-mfp/util/optional"
)

// testDevice is the Device used in tests
var testDevice = Device{
	Address: "urn:uuid:4509a320-00a0-008f-00b6-002507510eca",
	ThisDevice: wsd.ThisDeviceMetadata{
		FriendlyName: wsd.LocalizedStringList{{String: "Test MFP"}},
		SerialNumber: "VCF9192281",
	},
	ThisModel: wsd.ThisModelMetadata{
		Manufacturer: wsd.LocalizedStringList{{String: "Kyocera"}},
		ModelName:    wsd.LocalizedStringList{{String: "M2040dn"}},
	},
	Port:         50000,
	MetadataPath: "/WSDDevice",
	Services: []Service{
		{
			Type: wsd.ScannerServiceType,
			Path: "/WSScan",
			ID:   "uri:4509a320-00a0-008f-00b6-002507510eca/WSDScanner",
		},
	},
}

// TestPublisherRespond tests Publisher responses to the WSD messages
func TestPublisherRespond(t *testing.T) {
	addrs := []netip.Addr{
		netip.MustParseAddr("192.168.1.102"),
		netip.MustParseAddr("fe80::1%eth0"),
	}

	xaddrs := wsd.XAddrs{
		"http://192.168.1.102:50000/WSDDevice",
		"http://[fe80::1]:50000/WSDDevice",
	}

	resolve := func(addr wsd.AnyURI) wsd.Resolve {
		return wsd.Resolve{
			EndpointReference: wsd.EndpointReference{Address: addr},
		}
	}

	type testData struct {
		name  string       // Test name
		body  wsd.Body     // Received message body
		addrs []netip.Addr // Local addresses
		rsp   wsd.Action   // Expected response, 0 if none
	}

	tests := []testData{
		{
			name:  "Probe for any device",
			body:  wsd.Probe{Types: wsd.Types{wsd.Device}},
			addrs: addrs,
			rsp:   wsd.ActProbeMatches,
		},
		{
			name: "Probe for scanner",
			body: wsd.Probe{Types: wsd.Types{
				wsd.Device, wsd.ScannerServiceType}},
			addrs: addrs,
			rsp:   wsd.ActProbeMatches,
		},
		{
			name: "Probe for printer",
			body: wsd.Probe{Types: wsd.Types{
				wsd.Device, wsd.PrinterServiceType}},
			addrs: addrs,
		},
		{
			name:  "Probe for types unknown to decoder",
			body:  wsd.Probe{},
			addrs: addrs,
		},
		{
			name: "Probe from unknown interface",
			body: wsd.Probe{Types: wsd.Types{wsd.Device}},
		},
		{
			name:  "Resolve",
			body:  resolve(testDevice.Address),
			addrs: addrs,
			rsp:   wsd.ActResolveMatches,
		},
		{
			name: "Resolve, case difference",
			body: resolve(wsd.AnyURI(strings.ToUpper(
				string(testDevice.Address)))),
			addrs: addrs,
			rsp:   wsd.ActResolveMatches,
		},
		{
			name: "Resolve for another device",
			body: resolve(
				"urn:uuid:00000000-0000-0000-0000-000000000001"),
			addrs: addrs,
		},
		{
			name:  "Hello from another device",
			body:  wsd.Hello{},
			addrs: addrs,
		},
	}

	pub := &Publisher{dev: testDevice}

	for _, test := range tests {
		rq := wsd.Msg{
			Header: wsd.Header{
				Action:    test.body.Action(),
				MessageID: "urn:uuid:request",
			},
			Body: test.body,
		}

		rsp := pub.respond(rq, test.addrs)
		if rsp == nil {
			if test.rsp != wsd.ActUnknown {
				t.Errorf("%s: no response", test.name)
			}
			continue
		}

		if rsp.Header.Action != test.rsp {
			t.Errorf("%s: response mismatch:\n"+
				"expected: %s\n"+
				"present:  %s\n",
				test.name, test.rsp, rsp.Header.Action)
			continue
		}

		// Check what the receiver will see
		msg, err := wsd.DecodeMsg(rsp.Encode())
		if err != nil {
			t.Errorf("%s: %s", test.name, err)
			continue
		}

		if id := optional.Get(msg.Header.RelatesTo); id !=
			rq.Header.MessageID {
			t.Errorf("%s: RelatesTo mismatch: %q", test.name, id)
		}

		expected := []wsd.Announce{{
			EndpointReference: wsd.EndpointReference{
				Address: testDevice.Address,
			},
			Types:           wsd.Types{wsd.Device, wsd.ScannerServiceType},
			XAddrs:          xaddrs,
			MetadataVersion: 1,
		}}

		present := msg.Body.(wsd.AnnouncesBody).Announces()
		if !reflect.DeepEqual(expected, present) {
			t.Errorf("%s: announce mismatch:\n"+
				"expected: %v\n"+
				"present:  %v\n",
				test.name, expected, present)
		}
	}
}

// TestPublisherAppSequence tests that every message has its own number
func TestPublisherAppSequence(t *testing.T) {
	pub := &Publisher{dev: testDevice, started: 5}

	for i := uint64(1); i <= 3; i++ {
		msg := pub.newMsg(wsd.Hello{}, wsd.ToDiscovery)
		seq := optional.Get(msg.Header.AppSequence)
		if seq.InstanceID != 5 || seq.MessageNumber != i {
			t.Errorf("unexpected AppSequence: %v", seq)
		}
	}
}

// TestPublisherOverNetwork runs Publisher against the real network
// and sends requests to it, as client will do.
func TestPublisherOverNetwork(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(),
		10*time.Second)
	defer cancel()

	// Find a suitable local address
	local, ok := testMulticastAddr()
	if !ok {
		t.Skip("no IPv4 address on a multicast interface")
	}

	pub, err := NewPublisher(ctx, testDevice,
		PublisherOptions{LocalOnly: true})
	if err != nil {
		t.Skipf("multicast not available: %s", err)
	}
	defer pub.Close()

	// Wait until Publisher is ready
	for len(pub.addrsByIfIdx(local.Interface().Index())) == 0 {
		select {
		case <-ctx.Done():
			t.Fatal("Publisher doesn't announce " + local.String())
		case <-time.After(10 * time.Millisecond):
		}
	}

	// Send Probe and wait for response
	uc, err := newUconn(local, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer uc.Close()

	probe := wsd.Msg{
		Header: wsd.Header{
			Action:    wsd.ActProbe,
			MessageID: "urn:uuid:request",
			To:        optional.New(wsd.ToDiscovery),
		},
		Body: wsd.Probe{Types: wsd.Types{wsd.Device}},
	}

	_, err = uc.WriteToUDPAddrPort(probe.Encode(), wsddMulticastIP4)
	if err != nil {
		t.Fatal(err)
	}

	deadline, _ := ctx.Deadline()
	uc.SetReadDeadline(deadline)

	// Other devices may respond as well
	for {
		var buf [65536]byte
		n, _, err := uc.RecvFrom(buf[:])
		if err != nil {
			t.Fatalf("no response to Probe: %s", err)
		}

		msg, err := wsd.DecodeMsg(buf[:n])
		if err != nil {
			continue
		}

		matches, ok := msg.Body.(wsd.ProbeMatches)
		if !ok || len(matches.ProbeMatch) != 1 {
			continue
		}

		match := matches.ProbeMatch[0]
		if match.EndpointReference.Address != testDevice.Address {
			continue
		}

		expected := "http://" + local.Addr().String() +
			":50000/WSDDevice"
		for _, xaddr := range match.XAddrs {
			if xaddr == expected {
				return
			}
		}

		t.Fatalf("%s not found in %q", expected, match.XAddrs)
	}
}

// testMulticastAddr returns IPv4 address of some multicast interface.
func testMulticastAddr() (netstate.Addr, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	netmon := netstate.NewNotifier()
	for {
		evnt, err := netmon.Get(ctx)
		if err != nil {
			return netstate.Addr{}, false
		}

		add, ok := evnt.(netstate.EventAddPrimaryAddress)
		if ok && add.Addr.Is4() && add.Addr.Interface().Flags().
			All(netstate.NetIfMulticast) {
			return add.Addr, true
		}
	}
}

// TestIsLocalAddr tests isLocalAddr function
func TestIsLocalAddr(t *testing.T) {
	if !isLocalAddr(netip.MustParseAddr("127.0.0.1")) {
		t.Errorf("127.0.0.1 must be local")
	}

	// 192.0.2.0/24 is reserved for documentation
	if isLocalAddr(netip.MustParseAddr("192.0.2.1")) {
		t.Errorf("192.0.2.1 must not be local")
	}
}

// TestMetadataServer tests that metadata, returned by MetadataServer,
// is understood by our own client.
func TestMetadataServer(t *testing.T) {
	srv := httptest.NewServer(NewMetadataServer(testDevice))
	defer srv.Close()

	u, err := url.Parse(srv.URL + testDevice.MetadataPath)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	mex := newMexGetter(&source{ctx: ctx})
	meta, err := mex.fetchHTTP(ctx, testDevice.Address, u)
	if err != nil {
		t.Fatal(err)
	}

	expected := wsd.Metadata{
		ThisDevice: testDevice.ThisDevice,
		ThisModel:  testDevice.ThisModel,
		Relationship: wsd.Relationship{
			Hosted: []wsd.ServiceMetadata{{
				EndpointReference: []wsd.EndpointReference{
					{Address: wsd.AnyURI(srv.URL + "/WSScan")},
				},
				Types:     wsd.Types{wsd.ScannerServiceType},
				ServiceID: testDevice.Services[0].ID,
			}},
		},
	}

	if !reflect.DeepEqual(expected, meta.Metadata) {
		t.Errorf("metadata mismatch:\n"+
			"expected: %v\n"+
			"present:  %v\n",
			expected, meta.Metadata)
	}
}

// TestMetadataServerErrors tests MetadataServer errors handling
func TestMetadataServerErrors(t *testing.T) {
	probe := wsd.Msg{
		Header: wsd.Header{
			Action:    wsd.ActProbe,
			MessageID: "urn:uuid:request",
		},
		Body: wsd.Probe{Types: wsd.Types{wsd.Device}},
	}

	type testData struct {
		method string // Request method
		body   []byte // Request body
		status int    // Expected status
	}

	tests := []testData{
		{"GET", nil, http.StatusMethodNotAllowed},
		{"POST", nil, http.StatusBadRequest},
		{"POST", []byte("not XML"), http.StatusBadRequest},
		{"POST", probe.Encode(), http.StatusBadRequest},
	}

	srv := NewMetadataServer(testDevice)
	for _, test := range tests {
		rq := httptest.NewRequest(test.method, "/WSDDevice",
			bytes.NewReader(test.body))
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, rq)

		if w.Code != test.status {
			t.Errorf("%s %q: status mismatch:\n"+
				"expected: %d\n"+
				"present:  %d\n",
				test.method, test.body, test.status, w.Code)
		}
	}
}
