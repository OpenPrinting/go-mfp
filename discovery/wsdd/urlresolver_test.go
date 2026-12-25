// MFP - Multi-Function Printers and scanners toolkit
// WSD device discovery
//
// Copyright (C) 2026 and up by Ayush Srivastava (ayush.sri0705@gmail.com)
// See LICENSE for license terms and conditions
//
// URL resolver tests

package wsdd

import (
	"context"
	"net/netip"
	"sync"
	"testing"
	"time"
)

type stubHostResolver struct {
	entered chan struct{}
	release chan struct{}
}

func (s *stubHostResolver) LookupHost(
	_ context.Context, _ int, _ string,
) ([]netip.Addr, error) {
	s.entered <- struct{}{}
	<-s.release
	return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
}

func (s *stubHostResolver) Close() {}

// TestURLResolverCloseWithConcurrentHolders verifies that urlResolver.Close
// does not deadlock when multiple callers hold the shared resolver concurrently
// before releasing it.
func TestURLResolverCloseWithConcurrentHolders(t *testing.T) {
	stub := &stubHostResolver{
		entered: make(chan struct{}, 2),
		release: make(chan struct{}),
	}

	urlres := newURLResolver(nil)
	urlres.newResolver = func() (hostResolver, error) {
		return stub, nil
	}

	u := urlParse("http://printer.local:8080/wsd")

	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			urlres.Resolve(context.Background(), 0, u)
		}()
	}

	// Ensure both Resolve calls hold the resolver concurrently.
	<-stub.entered
	<-stub.entered
	close(stub.release)
	wg.Wait()

	closed := make(chan struct{})
	go func() {
		urlres.Close()
		close(closed)
	}()

	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("urlResolver.Close() deadlocked due to leaked WaitGroup count")
	}
}
