// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package gcs_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pohcee/procy-server/share/storage/gcs"
)

// TestEmulator runs the client against fsouza/fake-gcs-server when PROCY_TEST_GCS_EMULATOR is its URL, e.g.
//
//	docker run -d -p 4443:4443 fsouza/fake-gcs-server -scheme http -public-host localhost:4443
//	PROCY_TEST_GCS_EMULATOR=http://localhost:4443 go test -run Emulator ./gcs/
func TestEmulator(t *testing.T) {
	ep := os.Getenv("PROCY_TEST_GCS_EMULATOR")
	if ep == "" {
		t.Skip("PROCY_TEST_GCS_EMULATOR is not set")
	}
	bucket := fmt.Sprintf("procy-test-%d", time.Now().UnixNano())
	bucketsURL := ep + "/storage/v1/b?project=test"
	req, _ := http.NewRequest(http.MethodPost, bucketsURL, //nolint:gosec // the test emulator
		strings.NewReader(`{"name":"`+bucket+`"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // the test emulator
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("creating the bucket: %d", resp.StatusCode)
	}
	c, err := gcs.New(gcs.Options{Bucket: bucket, Endpoint: ep, Backoff: time.Millisecond, ChunkSize: 256 << 10})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	mt := time.Unix(1700000000, 0).UTC()

	for _, name := range []string{"dir/a b.txt", "dir/ü#?.txt", "dir/sub/x", "top"} {
		data := []byte("content of " + name)
		if _, err := c.Put(ctx, name, bytes.NewReader(data), int64(len(data)),
			gcs.PutOptions{IfGenerationMatch: ptr(int64(0)), MTime: mt}); err != nil {
			t.Fatalf("Put %q: %v", name, err)
		}
		ob, err := c.Stat(ctx, name)
		if err != nil || ob.Size != int64(len(data)) || !ob.MTime.Equal(mt) || ob.Generation == 0 {
			t.Fatalf("Stat %q: %+v %v", name, ob, err)
		}
		if got := readAll(t, c, name, 0, 0, -1); !bytes.Equal(got, data) {
			t.Fatalf("Read %q: %q", name, got)
		}
		if got := readAll(t, c, name, ob.Generation, 3, 4); !bytes.Equal(got, data[3:7]) {
			t.Fatalf("Read range %q: %q", name, got)
		}
	}
	if _, err := c.Put(ctx, "top", strings.NewReader("x"), 1, gcs.PutOptions{IfGenerationMatch: ptr(int64(0))}); !errors.Is(err, gcs.ErrPrecondition) {
		t.Fatalf("precondition: %v", err)
	}
	var seq []string
	if err := c.List(ctx, "dir/", "/", func(o gcs.Object) error { seq = append(seq, o.Name); return nil },
		func(p string) error { seq = append(seq, p); return nil }); err != nil {
		t.Fatal(err)
	}
	if strings.Join(seq, "|") != "dir/a b.txt|dir/sub/|dir/ü#?.txt" {
		t.Fatalf("list %q", seq)
	}
	data := content(700<<10, 99)
	u, err := c.StartUpload(ctx, "big", int64(len(data)), gcs.PutOptions{IfGenerationMatch: ptr(int64(0))})
	if err != nil {
		t.Fatal(err)
	}
	ob, err := u.Send(ctx, bytes.NewReader(data), nil)
	if err != nil || ob.Size != int64(len(data)) {
		t.Fatal(ob, err)
	}
	if got := readAll(t, c, "big", 0, 0, -1); !bytes.Equal(got, data) {
		t.Fatal("upload differs")
	}
	cp, err := c.Copy(ctx, "big", ob.Generation, "big copy", ptr(int64(0)))
	if err != nil || cp.Size != ob.Size {
		t.Fatal(cp, err)
	}
	if _, err := c.SetMTime(ctx, "big copy", 0, mt); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, "big copy", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Stat(ctx, "big copy"); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatal(err)
	}
}
