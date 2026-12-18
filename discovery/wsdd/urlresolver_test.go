// MFP - Multi-Function Printers and scanners toolkit
// WSD device discovery
//
// Copyright (C) 2026 and up by Ayush Srivastava (ayush.sri0705@gmail.com)
// See LICENSE for license terms and conditions
//
// URL resolver tests

package wsdd

import (
	"testing"
	"time"
)

// TestURLResolverCloseWithConcurrentHolders verifies that urlResolver.Close
// does not deadlock when multiple callers hold the shared dnssd.Resolver
// concurrently before releasing it.
func TestURLResolverCloseWithConcurrentHolders(t *testing.T) {
	urlres := newURLResolver(nil)

	if _, err := urlres.getDNSSDResolver(); err != nil {
		t.Skipf("avahi daemon not available: %v", err)
	}
	if _, err := urlres.getDNSSDResolver(); err != nil {
		urlres.putDNSSDResolver()
		t.Fatalf("second getDNSSDResolver failed: %v", err)
	}

	urlres.putDNSSDResolver()
	urlres.putDNSSDResolver()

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
