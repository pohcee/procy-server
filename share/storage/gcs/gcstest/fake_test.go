// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package gcstest_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

// listing in pages of 1 gives the same entries as in one page, also when a prefix spans pages.
func TestListPages(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	for _, n := range []string{"a", "b/1", "b/2", "b/3", "b0", "c/", "c/x/y", "d"} {
		f.PutObject(n, nil, time.Time{})
	}
	list := func() []string {
		var out []string
		err := c.List(context.Background(), "", "/",
			func(o gcs.Object) error { out = append(out, o.Name); return nil },
			func(p string) error { out = append(out, p); return nil })
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	whole := list()
	if want := []string{"a", "b/", "b0", "c/", "d"}; !slices.Equal(whole, want) {
		t.Fatalf("%q", whole)
	}
	f.SetPageSize(1)
	if paged := list(); !slices.Equal(paged, whole) {
		t.Fatalf("%q", paged)
	}
}

// a session keeps only whole 256 KiB units of a chunk that is not the last.
func TestChunkUnits(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	u, err := c.StartUpload(context.Background(), "f", 1<<20, gcs.PutOptions{})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPut, u.URI(), bytes.NewReader(make([]byte, 300<<10)))
	req.Header.Set("Content-Range", "bytes 0-307199/1048576")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPermanentRedirect || resp.Header.Get("Range") != "bytes=0-262143" {
		t.Fatal(resp.Status, resp.Header.Get("Range"))
	}
	if f.OpenUploads() != 1 {
		t.Fatal("no open session")
	}
}

func TestFailDropsConnection(t *testing.T) {
	f := gcstest.New(t)
	f.Fail(gcstest.OpStat, 1, 0)
	resp, err := http.Get(f.URL + "/storage/v1/b/" + f.Bucket + "/o/x")
	if err == nil {
		resp.Body.Close()
		t.Fatal("answered")
	}
	if f.Calls(gcstest.OpStat) != 1 {
		t.Fatal(f.Calls(gcstest.OpStat))
	}
}
