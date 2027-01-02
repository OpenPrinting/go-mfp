// MFP - Multi-Function Printers and scanners toolkit
// Device discovery
//
// Copyright (C) 2026 and up by Anand Biju
// See LICENSE for license terms and conditions
//
// Discovery cache and output tests

package discovery

import (
	"context"
	"testing"
	"time"

	"github.com/OpenPrinting/go-mfp/util/uuid"
)

// TestOutputCachedTTL checks that output.Cached returns the cached
// devices while the TTL is in the future, and nil once it has passed.
func TestOutputCachedTTL(t *testing.T) {
	out := output{ctx: context.Background()}

	out.Generate(time.Now().Add(time.Hour), nil)
	if out.Cached() == nil {
		t.Errorf("Cached() returned nil while TTL is still valid")
	}

	out.Generate(time.Now().Add(-time.Second), nil)
	if out.Cached() != nil {
		t.Errorf("Cached() returned devices after TTL expired")
	}

	out.Generate(time.Now().Add(time.Hour), nil)
	out.Invalidate()
	if out.Cached() != nil {
		t.Errorf("Cached() returned devices after Invalidate")
	}
}

// TestCacheExportUsesCachedOutput checks that cache.Export keeps
// its output cached between calls, until the cache is modified.
func TestCacheExportUsesCachedOutput(t *testing.T) {
	c := newCache(context.Background(), 0, 0)

	c.Export()
	if c.out.Cached() == nil {
		t.Fatalf("Export() result is not cached")
	}

	if !c.ReadyAt(ModeWaitIncomplete).IsZero() {
		t.Errorf("ReadyAt(ModeWaitIncomplete) waits, " +
			"though cached output is valid")
	}

	c.AddUnit(&EventAddUnit{ID: UnitID{DNSSDName: "test"}})
	if c.out.Cached() != nil {
		t.Errorf("cached output is not invalidated by AddUnit")
	}
}

// TestCacheExportKeepsEntries checks that exporting the cached data
// doesn't modify cache entries, so endpoints deleted afterwards don't
// stay in the output.
func TestCacheExportKeepsEntries(t *testing.T) {
	id := UnitID{
		DNSSDName: "test",
		Backend:   mockBackend{},
		UUID:      uuid.Random(),
		SvcType:   ServicePrinter,
		SvcProto:  ServiceIPP,
	}

	// The same printer, seen over IP4 and IP6
	id4, id6 := id, id
	id4.Variant, id6.Variant = "ip4", "ip6"

	endpoints := map[UnitID][]string{
		id4: {"ipp://192.168.1.100/ipp/print"},
		id6: {"ipp://[fd00::100]/ipp/print"},
	}

	tests := []struct {
		name              string
		stabilizationTime time.Duration
		export            func(c *cache) []*Device
	}{
		{"Export", 0, (*cache).Export},
		{"Snapshot", time.Hour, (*cache).Snapshot},
	}

	for _, test := range tests {
		c := newCache(context.Background(), 0, test.stabilizationTime)
		for id, ep := range endpoints {
			c.AddUnit(&EventAddUnit{ID: id})
			c.SetPrinterParameters(&EventPrinterParameters{ID: id})
			c.AddEndpoint(&EventAddEndpoint{ID: id, Endpoints: ep})
		}

		if n := len(test.export(c)); n != 1 {
			t.Errorf("%s: %d devices found, expected 1", test.name, n)
		}

		for id, ep := range endpoints {
			c.DelEndpoint(&EventDelEndpoint{ID: id, Endpoints: ep})
		}

		for _, dev := range test.export(c) {
			t.Errorf("%s: deleted endpoints still present: %s",
				test.name, dev.PrintUnits[0].Endpoints)
		}
	}
}
