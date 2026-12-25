// MFP       - Miulti-Function Printers and scanners toolkit
// TRANSPORT - Transport protocol implementation
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// TLS auto-detect

package transport

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"
)

// TLS certificate, for testing
var testAutoTLSCert = testAutoTLSCertGenerate()

// testAutoTLSAddr tests Addr() method of child listeners
func testAutoTLSAddr(t *testing.T, tr *Transport, l net.Listener) {
	p, e := NewAutoTLSListener(l)

	addr := l.Addr().String()
	if p.Addr().String() != addr {
		t.Errorf("plain.Addr(): expected %s, present %s",
			p.Addr(), addr)
	}

	if e.Addr().String() != addr {
		t.Errorf("encrypted.Addr(): expected %s, present %s",
			e.Addr(), addr)
	}
}

// testAutoTLSHTTP tests HTTP/HTTPS request over AutoTLS listener
func testAutoTLSHTTP(t *testing.T, tr *Transport, l net.Listener) {
	const response = "Hello, world!"

	// Build http/https URLs
	addr := l.Addr()
	urlHTTP := MustParseURL(fmt.Sprintf("http://%s/", addr))
	urlHTTPS := MustParseURL(fmt.Sprintf("https://%s/", addr))

	// Create a client
	clnt := NewClient(tr)
	clnt.Timeout = 5 * time.Second

	// Create http.Server
	handler := func(w http.ResponseWriter, rq *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(response))
	}

	srvr1 := &http.Server{
		Handler:      http.HandlerFunc(handler),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 5 * time.Second,
		TLSConfig: &tls.Config{
			GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
				return testAutoTLSCert, nil
			},
		},
	}

	srvr2 := &http.Server{
		Handler:      http.HandlerFunc(handler),
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 5 * time.Second,
		TLSConfig: &tls.Config{
			GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
				return testAutoTLSCert, nil
			},
		},
	}

	// Run server in background
	var done sync.WaitGroup
	done.Add(2)

	p, e := NewAutoTLSListener(l)
	go func() {
		srvr1.Serve(p)
		done.Done()
	}()

	go func() {
		srvr2.ServeTLS(e, "", "")
		done.Done()
	}()

	// Perform HTTP requests
	for _, u := range []*url.URL{urlHTTP, urlHTTPS} {
		rq, err := NewRequest(context.Background(), "GET", u, nil)
		if err != nil {
			t.Errorf("GET %s: %s", u, err)
			continue
		}

		clnt.CloseIdleConnections()
		rsp, err := clnt.Do(rq)
		if err != nil {
			t.Errorf("GET %s: %s", u, err)
			continue
		}

		if rsp.StatusCode != http.StatusOK {
			t.Errorf("GET %s: status expected %d, present %d",
				u, rsp.StatusCode, http.StatusOK)
		}

		rsp.Body.Close()
	}

	// Shutdown the server
	srvr1.Close()
	srvr2.Close()
	done.Wait()
}

// testAutoTLSServerClose tests that incoming but not yet accepted connections
// are properly closed
func testAutoTLSServerClose(t *testing.T, tr *Transport, l net.Listener) {
	// Build http/https URLs
	addr := l.Addr()
	urlHTTP := MustParseURL(fmt.Sprintf("http://%s/", addr))
	urlHTTPS := MustParseURL(fmt.Sprintf("https://%s/", addr))

	// Create a client
	clnt := NewClient(tr)
	clnt.Timeout = 5 * time.Second

	// Setup AutoTLS listener
	atl, p, e := newAutoTLSListener(l)

	// Initiate incoming requests
	var done sync.WaitGroup
	numConn := 0

	for i := 0; i < 64; i++ {
		for _, u := range []*url.URL{urlHTTP, urlHTTPS} {
			rq, err := NewRequest(context.Background(), "GET", u, nil)
			if err != nil {
				t.Errorf("GET %s: %s", u, err)
				continue
			}

			numConn++
			done.Add(1)
			go func() {

				rsp, err := clnt.Do(rq)
				if err == nil {
					rsp.Body.Close()
				}

				done.Done()
			}()
		}
	}

	// Wait until all connections are internally accepted
	for {
		plain, encrypted, pending := atl.testCounters()
		total := plain + encrypted + pending

		if total == numConn {
			break
		}

		atl.acceptWait()
	}

	// Close listeners
	p.Close()
	e.Close()

	// Running requests MUST terminate
	done.Wait()
}

// testAutoTLSFrozenClient tests AutoTLS behaviour when client
// connects and doesn't send any data.
func testAutoTLSFrozenClient(t *testing.T, tr *Transport, l net.Listener) {
	// Build http URL
	addr := l.Addr()
	u := MustParseURL(fmt.Sprintf("http://%s/", addr))

	// Create a client
	clnt := NewClient(tr)
	clnt.Timeout = 5 * time.Second

	// Hook Transport.DialContext
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context,
		network, addr string) (net.Conn, error) {

		// Connect
		conn, err := dial(ctx, network, addr)
		if err != nil {
			return conn, err
		}

		// And now wait until Context is canceled, effectively
		// preventing client from sending anything
		<-ctx.Done()
		return conn, err
	}

	// Setup AutoTLS listener
	atl, p, e := newAutoTLSListener(l)

	// Initiate HTTP request
	var done sync.WaitGroup

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	rq, err := NewRequest(ctx, "GET", u, nil)
	if err != nil {
		t.Errorf("GET %s: %s", u, err)
		return
	}

	done.Add(1)
	go func() {
		rsp, err := clnt.Do(rq)
		if err == nil {
			rsp.Body.Close()
		}

		done.Done()
	}()

	// Wait until we have pending connection
	done.Add(1)
	go func() {
		var err error
		for err == nil {
			err = atl.acceptWait()
		}
		done.Done()
	}()

	for {
		plain, encrypted, pending := atl.testCounters()
		total := plain + encrypted + pending

		if total != 0 {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	// Close listeners
	p.Close()
	e.Close()

	// Make sure there is no pending connections now
	plain, encrypted, pending := atl.testCounters()
	total := plain + encrypted + pending
	if total != 0 {
		t.Errorf("testAutoTLSFrozenClient: connections still pending: %d", total)
	}

	// Unlock the client
	cancel()
	done.Wait()
}

// testAutoTLSAbortingClient tests AutoTLS behaviour when client
// connects and then drops the connection
func testAutoTLSAbortingClient(t *testing.T, tr *Transport, l net.Listener) {
	// Build http URL
	addr := l.Addr()
	u := MustParseURL(fmt.Sprintf("http://%s/", addr))

	// Create a cancelable context
	cancelable, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Hook Transport.DialContext
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context,
		network, addr string) (net.Conn, error) {

		// Connect
		conn, err := dial(cancelable, network, addr)
		if err != nil {
			return nil, err
		}

		// And now wait until Context is canceled, effectively
		// preventing client from sending anything

		<-cancelable.Done()
		connAbort(conn)

		return nil, errors.New("canceled")
	}

	// Create a client
	clnt := NewClient(tr)
	clnt.Timeout = 5 * time.Second

	// Setup AutoTLS listener
	atl, p, e := newAutoTLSListener(l)

	// Initiate HTTP request
	var done sync.WaitGroup

	rq, err := NewRequest(cancelable, "GET", u, nil)
	if err != nil {
		t.Errorf("GET %s: %s", u, err)
		return
	}

	done.Add(1)
	go func() {
		rsp, err := clnt.Do(rq)
		if err == nil {
			rsp.Body.Close()
		}

		done.Done()
	}()

	// Wait until we have pending connection
	go func() {
		var err error
		for err == nil {
			err = atl.acceptWait()
		}
	}()

	for {
		plain, encrypted, pending := atl.testCounters()
		total := plain + encrypted + pending

		if total != 0 {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	// Abort the client
	cancel()
	done.Wait()

	// And wait until there are no pending connections anymore
	for i := 0; i < 100; i++ {
		plain, encrypted, pending := atl.testCounters()
		total := plain + encrypted + pending

		if total == 0 {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	// Make sure there is no pending connection
	plain, encrypted, pending := atl.testCounters()
	total := plain + encrypted + pending
	if total != 0 {
		t.Errorf("testAutoTLSAbortingClient: connections still pending: %d", total)
	}

	// Cleanup listeners
	p.Close()
	e.Close()
}

// testAutoTLSServe runs HTTP and HTTPS servers on a top of the
// autoTLSListener. It returns function that stops these servers.
func testAutoTLSServe(p, e net.Listener) (stop func()) {
	handler := func(w http.ResponseWriter, rq *http.Request) {
		w.WriteHeader(http.StatusOK)
	}

	srvr := NewServer(context.Background(),
		&http.Server{
			TLSConfig: &tls.Config{
				Certificates: []tls.Certificate{*testAutoTLSCert},
			},
		},
		http.HandlerFunc(handler))

	// See comments in the Server.ServeAutoTLS
	srvr.ServeTLS(ErrListener{}, "", "")

	var done sync.WaitGroup
	done.Add(2)

	go func() {
		srvr.Serve(p)
		done.Done()
	}()

	go func() {
		srvr.ServeTLS(e, "", "")
		done.Done()
	}()

	return func() {
		srvr.Close()
		done.Wait()
	}
}

// testAutoTLSCheck verifies that server responds to HTTP and HTTPS requests
func testAutoTLSCheck(t *testing.T, name string, tr *Transport, addr net.Addr) {
	t.Helper()

	clnt := NewClient(tr)
	clnt.Timeout = 5 * time.Second

	for _, scheme := range []string{"http", "https"} {
		u := MustParseURL(fmt.Sprintf("%s://%s/", scheme, addr))
		rq, err := NewRequest(context.Background(), "GET", u, nil)
		if err != nil {
			t.Errorf("%s: GET %s: %s", name, u, err)
			continue
		}

		clnt.CloseIdleConnections()
		rsp, err := clnt.Do(rq)
		if err != nil {
			t.Errorf("%s: GET %s: %s", name, u, err)
			continue
		}

		rsp.Body.Close()
	}
}

// testAutoTLSWaitPending waits until autoTLSListener has the specified number
// of pending connections
func testAutoTLSWaitPending(t *testing.T,
	name string, atl *autoTLSListener, expected int) {

	t.Helper()

	pending := -1
	for i := 0; i < 500; i++ {
		_, _, pending = atl.testCounters()
		if pending == expected {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Errorf("%s: pending connections: expected %d, present %d",
		name, expected, pending)
}

// testAutoTLSIdleClient tests that clients that connect and don't send
// any data don't prevent other clients from being served.
func testAutoTLSIdleClient(t *testing.T, tr *Transport, l net.Listener) {
	const name = "testAutoTLSIdleClient"
	const count = 5

	atl, p, e := newAutoTLSListener(l)
	stop := testAutoTLSServe(p, e)
	defer stop()

	for i := 0; i < count; i++ {
		conn, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Errorf("%s: %s", name, err)
			return
		}
		defer conn.Close()
	}

	testAutoTLSWaitPending(t, name, atl, count)
	testAutoTLSCheck(t, name, tr, l.Addr())
}

// testAutoTLSResetClient tests that server survives if client connects
// and then resets the connection without sending any data.
func testAutoTLSResetClient(t *testing.T, tr *Transport, l net.Listener) {
	const name = "testAutoTLSResetClient"

	atl, p, e := newAutoTLSListener(l)
	stop := testAutoTLSServe(p, e)
	defer stop()

	conn, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Errorf("%s: %s", name, err)
		return
	}

	testAutoTLSWaitPending(t, name, atl, 1)
	connAbort(conn)
	testAutoTLSWaitPending(t, name, atl, 0)

	testAutoTLSCheck(t, name, tr, l.Addr())
}

// testAutoTLSDetectTimeout tests that connection is dropped, if client
// doesn't send any data for too long, and that the detection timeout
// doesn't affect connections that already passed the detection.
func testAutoTLSDetectTimeout(t *testing.T, tr *Transport, l net.Listener) {
	const name = "testAutoTLSDetectTimeout"
	const timeout = 250 * time.Millisecond

	atl, p, e := newAutoTLSListener(l)
	atl.timeout = timeout
	defer p.Close()
	defer e.Close()

	// Connect two clients. Only one of them sends some data.
	var clients [2]net.Conn
	for i := range clients {
		conn, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Errorf("%s: %s", name, err)
			return
		}
		defer conn.Close()

		conn.SetDeadline(time.Now().Add(5 * time.Second))
		clients[i] = conn
	}

	idle, active := clients[0], clients[1]
	active.Write([]byte("1"))

	conn, err := p.Accept()
	if err != nil {
		t.Errorf("%s: %s", name, err)
		return
	}
	defer conn.Close()

	// Idle connection must be dropped by the server
	_, err = idle.Read(make([]byte, 1))
	var neterr net.Error
	switch {
	case err == nil:
		t.Errorf("%s: unexpected data received", name)
	case errors.As(err, &neterr) && neterr.Timeout():
		t.Errorf("%s: idle connection was not dropped", name)
	}

	testAutoTLSWaitPending(t, name, atl, 0)

	// Active connection must be still usable, even if client
	// makes a long pause.
	time.AfterFunc(2*timeout, func() { active.Write([]byte("2")) })

	buf := make([]byte, 2)
	_, err = io.ReadFull(conn, buf)
	if err != nil {
		t.Errorf("%s: active connection: %s", name, err)
	} else if string(buf) != "12" {
		t.Errorf("%s: data mismatch: expected %q, present %q",
			name, "12", buf)
	}
}

// testAutoTLSParentError tests that errors from the parent listener
// are reported to callers of both child listeners.
func testAutoTLSParentError(t *testing.T, tr *Transport, l net.Listener) {
	const name = "testAutoTLSParentError"

	expected := errors.New("parent error")
	p, e := NewAutoTLSListener(ErrListener{Err: expected})

	errchan := make(chan error, 2)
	for _, child := range []net.Listener{p, e} {
		child := child
		go func() {
			_, err := child.Accept()
			errchan <- err
		}()
	}

	for i := 0; i < cap(errchan); i++ {
		select {
		case err := <-errchan:
			if err != expected {
				t.Errorf("%s: error expected %v, present %v",
					name, expected, err)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: Accept() doesn't return", name)
			return
		}
	}
}

// TestAutoTLS performs a series of tests of the AutoTLS listener
func TestAutoTLS(t *testing.T) {
	var dialer net.Dialer

	// prep function for TCP connections
	prepTCP := func() (*Transport, net.Listener, error) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, nil, err
		}

		template := (http.DefaultTransport.(*http.Transport)).Clone()
		template.DialContext = dialer.DialContext
		template.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}

		tr := NewTransport(template)

		return tr, l, nil
	}

	// testData represents a single test
	type testData struct {
		prep func() (*Transport, net.Listener, error)
		test func(*testing.T, *Transport, net.Listener)
	}

	// tests contains a series of tests to be performed
	tests := []testData{
		{
			prep: prepTCP,
			test: testAutoTLSAddr,
		},

		{
			prep: prepTCP,
			test: testAutoTLSHTTP,
		},

		{
			prep: prepTCP,
			test: testAutoTLSServerClose,
		},

		{
			prep: prepTCP,
			test: testAutoTLSFrozenClient,
		},

		{
			prep: prepTCP,
			test: testAutoTLSAbortingClient,
		},

		{
			prep: prepTCP,
			test: testAutoTLSIdleClient,
		},

		{
			prep: prepTCP,
			test: testAutoTLSResetClient,
		},

		{
			prep: prepTCP,
			test: testAutoTLSDetectTimeout,
		},

		{
			prep: prepTCP,
			test: testAutoTLSParentError,
		},
	}

	// Run tests in loop
	for _, test := range tests {
		// Setup things
		tr, l, err := test.prep()
		if err != nil {
			t.Errorf("%s", err)
			continue
		}

		// Run a test
		test.test(t, tr, l)

		// Cleanup
		l.Close()
	}
}

// testAutoTLSCertGenerate generates TLS certificate, for testing
func testAutoTLSCertGenerate() *tls.Certificate {
	// Generate private key
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}

	// Fill certificate template
	serialNumber := big.NewInt(12345)
	notBefore := time.Now()
	notAfter := notBefore.Add(time.Hour * 24 * 365)
	keyUsage := x509.KeyUsageDigitalSignature

	template := x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			Organization: []string{"Test Certificate"},
		},

		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              keyUsage,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
	}

	// Generate certificate
	der, err := x509.CreateCertificate(rand.Reader,
		&template, &template, pub, priv)

	if err != nil {
		panic(err)
	}

	cert := &tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}

	return cert
}
