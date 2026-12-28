// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package gcs

import (
	"strings"
	"testing"
)

func TestAccessBoundaryAddOnly(t *testing.T) {
	roles := func(r Rule) string {
		t.Helper()
		b, err := AccessBoundaryRules("example-archive", []Rule{r})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	addOnly := roles(Rule{Prefix: "a/", Write: true, AddOnly: true})
	if !strings.Contains(addOnly, `["inRole:roles/storage.objectViewer","inRole:roles/storage.objectCreator"]`) {
		t.Errorf("add only: %s", addOnly)
	}
	if strings.Contains(addOnly, "objectUser") {
		t.Errorf("add only may replace and delete: %s", addOnly)
	}
	if got, want := roles(Rule{Prefix: "a/", AddOnly: true}), roles(Rule{Prefix: "a/"}); got != want {
		t.Errorf("add only without write: %s, want %s", got, want)
	}
}
