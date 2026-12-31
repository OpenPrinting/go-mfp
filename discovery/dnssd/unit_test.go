// MFP - Miulti-Function Printers and scanners toolkit
// DNS-SD service discovery
//
// Copyright (C) 2024 and up by Susmita Bhattacharya (sb2318@it.jgec.ac.in)
// See LICENSE for license terms and conditions
//
// Discovered unit tests

package dnssd

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/OpenPrinting/go-mfp/discovery"
	"github.com/OpenPrinting/go-mfp/util/uuid"
)

type unitTestBackend struct {
	setup func(queue *discovery.Eventqueue)
}

func (b *unitTestBackend) Name() string {
	return "dnssd-unit-test"
}

func (b *unitTestBackend) DeviceID(id discovery.UnitID) discovery.UnitID {
	return Backend.DeviceID(id)
}

func (b *unitTestBackend) Open(_ context.Context,
	queue *discovery.Eventqueue) (discovery.Source, error) {
	b.setup(queue)
	return unitTestSource{}, nil
}

type unitTestSource struct{}

func (unitTestSource) Close() {}

// TestUnitDefaultQueue verifies that SetTxtPrinter preserves the default
// queue set by decodeTxtPrinter when rp is omitted, and uses rp when present.
func TestUnitDefaultQueue(t *testing.T) {
	tests := []struct {
		name      string
		svcType   string
		txt       []string
		wantQueue string
	}{
		{
			name:      "LPD default queue",
			svcType:   svcTypeLPD,
			txt:       []string{"txtvers=1", "ty=Test LPD"},
			wantQueue: "auto",
		},
		{
			name:      "LPD explicit rp",
			svcType:   svcTypeLPD,
			txt:       []string{"txtvers=1", "ty=Test LPD", "rp=raw"},
			wantQueue: "raw",
		},
		{
			name:      "IPP default queue",
			svcType:   svcTypeIPP,
			txt:       []string{"txtvers=1", "ty=Test IPP"},
			wantQueue: "ipp/print",
		},
		{
			name:      "IPP explicit rp",
			svcType:   svcTypeIPP,
			txt:       []string{"txtvers=1", "ty=Test IPP", "rp=ipp/custom"},
			wantQueue: "ipp/custom",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			txt, err := decodeTxtPrinter(test.svcType, "Test", test.txt)
			if err != nil {
				t.Fatalf("decodeTxtPrinter: %s", err)
			}

			uid, err := uuid.Parse("00000000-0000-0000-0000-000000000001")
			if err != nil {
				t.Fatalf("uuid.Parse: %s", err)
			}

			id := discovery.UnitID{
				Backend:   Backend,
				SvcType:   discovery.ServicePrinter,
				SvcProto:  svcTypeToDiscoveryServiceProto(test.svcType),
				UUID:      uid,
				DNSSDName: "Test",
				Queue:     txt.rp,
			}

			var backend *unitTestBackend
			backend = &unitTestBackend{
				setup: func(q *discovery.Eventqueue) {
					id.Backend = backend
					un := newPrinterUnit(q, id, txt)
					un.SetPort(515)
					un.AddAddr(netip.MustParseAddr("127.0.0.1"))
				},
			}

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			clnt, err := discovery.NewClient(ctx, backend)
			if err != nil {
				t.Fatalf("discovery.NewClient: %s", err)
			}
			defer clnt.Close()

			var devs []*discovery.Device
			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) {
				devs, err = clnt.GetDevices(ctx, discovery.ModeSnapshot)
				if err != nil {
					t.Fatalf("GetDevices: %s", err)
				}
				if len(devs) > 0 {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if len(devs) != 1 || len(devs[0].PrintUnits) != 1 {
				t.Fatalf("expected 1 device with 1 print unit, got %+v", devs)
			}

			got := devs[0].PrintUnits[0].Params.Queue
			if got != test.wantQueue {
				t.Errorf("Queue: expected %q, present %q", test.wantQueue, got)
			}
		})
	}
}
