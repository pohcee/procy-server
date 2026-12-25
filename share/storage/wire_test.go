// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package storage_test

import (
	"encoding/json"
	"testing"

	"github.com/pohcee/procy-server/share/storage"
)

// a Location without Full encodes as in 0.44, so old clients get the same bytes.
func TestLocationWithoutFullAsBefore(t *testing.T) {
	l := storage.Location{ID: "shared", Kind: "gcs", Bucket: "example-archive", Prefix: "orgs/1/", Access: storage.AccessKey}
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"shared","kind":"gcs","bucket":"example-archive","prefix":"orgs/1/","access":"key"}`
	if string(b) != want {
		t.Fatalf("%s\nwant\n%s", b, want)
	}
	l.Full = true
	b, _ = json.Marshal(l)
	if want := `{"id":"shared","kind":"gcs","bucket":"example-archive","prefix":"orgs/1/","access":"key","full":true}`; string(b) != want {
		t.Fatalf("%s", b)
	}
	var back storage.Location
	if err := json.Unmarshal(b, &back); err != nil || !back.Full {
		t.Fatal(back, err)
	}
	if storage.HeldStorageFull != "storage_full" || storage.VersionFull != 2 || storage.Version != 1 {
		t.Fatal("constants")
	}
}
