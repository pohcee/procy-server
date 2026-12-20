// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package switches

import "testing"

func TestManagedAndAccepts(t *testing.T) {
	for _, d := range []Device{
		{Commands: true, Scripts: true, FileReception: true},
		{Commands: true},
		{},
	} {
		if Managed(d) {
			t.Errorf("Managed(%+v) = true for a computer that isn't paired", d)
		}
		if Accepts(d) {
			t.Errorf("Accepts(%+v) = true for a computer that isn't paired", d)
		}
	}
	for _, c := range []struct {
		d       Device
		managed bool
	}{
		{Device{Paired: true, Commands: true}, true},
		{Device{Paired: true, Scripts: true}, true},
		{Device{Paired: true, FileReception: true}, true},
		{Device{Paired: true}, false},
	} {
		if got := Managed(c.d); got != c.managed {
			t.Errorf("Managed(%+v) = %v, want %v", c.d, got, c.managed)
		}
		if !Accepts(c.d) {
			t.Errorf("Accepts(%+v) = false for a paired device", c.d)
		}
	}
}
