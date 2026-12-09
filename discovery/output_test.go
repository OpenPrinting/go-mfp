// MFP - Multi-Function Printers and scanners toolkit
// Device discovery tests
//
// Copyright (C) 2026 and up by OpenPrinting contributors
// See LICENSE for license terms and conditions

package discovery

import (
	"testing"

	"github.com/OpenPrinting/go-mfp/util/uuid"
)

func TestMergeUnitGroupsByUUIDPreservesGroupsWithoutUUID(t *testing.T) {
	withoutUUID1 := unitgroup{&unit{}}
	withUUID := unitgroup{&unit{ID: UnitID{UUID: uuid.Random()}}}
	withoutUUID2 := unitgroup{&unit{}}

	tests := []struct {
		name   string
		groups []unitgroup
		want   int
	}{
		{
			name:   "all groups lack UUIDs",
			groups: []unitgroup{withoutUUID1, withoutUUID2},
			want:   2,
		},
		{
			name:   "UUID and non-UUID groups",
			groups: []unitgroup{withoutUUID1, withUUID, withoutUUID2},
			want:   3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := (&output{}).mergeUnitGrousByUUID(tt.groups)
			if len(got) != tt.want {
				t.Fatalf("mergeUnitGrousByUUID() returned %d groups, want %d", len(got), tt.want)
			}

			units := make(map[*unit]int)
			for _, grp := range got {
				for _, un := range grp {
					units[un]++
				}
			}
			for _, grp := range tt.groups {
				for _, un := range grp {
					if units[un] != 1 {
						t.Errorf("unit %p appears %d times in merged groups, want once", un, units[un])
					}
				}
			}
		})
	}
}
