// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package gcs_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

func ptr[T any](v T) *T { return &v }

func content(n int, seed uint64) []byte {
	r := rand.New(rand.NewPCG(seed, seed+1)) //nolint:gosec // test data
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32()) //nolint:gosec // truncation wanted
	}
	return b
}

func readAll(t *testing.T, c *gcs.Client, name string, gen, off, n int64) []byte {
	t.Helper()
	r, err := c.Read(context.Background(), name, gen, off, n)
	if err != nil {
		t.Fatalf("Read(%q, %d, %d, %d): %v", name, gen, off, n, err)
	}
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("reading %q: %v", name, err)
	}
	return b
}

// awkward names: every operation must address them exactly.
var awkward = []string{
	"plain.txt",
	"a b/c d.txt",
	"hash#/question?.txt",
	"percent%/100%25 done.txt",
	"ünïcödé/文件 📄.bin",
	"plus+and&eq=semi;colon:at@dollar$comma,bang!'()*.txt",
	"dir/sub/",
	"x/../y",
	"tab\there",
	"back\\slash",
}

func TestAwkwardNames(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ctx := context.Background()
	for i, name := range awkward {
		data := []byte(fmt.Sprintf("content %d of %s", i, name))
		ob, err := c.Put(ctx, name, bytes.NewReader(data), int64(len(data)), gcs.PutOptions{IfGenerationMatch: ptr(int64(0))})
		if err != nil {
			t.Fatalf("Put %q: %v", name, err)
		}
		if ob.Name != name {
			t.Fatalf("Put %q returned name %q", name, ob.Name)
		}
		if got, _, ok := f.Object(name); !ok || !bytes.Equal(got, data) {
			t.Fatalf("fake has %q = %q, %v", name, got, ok)
		}
		st, err := c.Stat(ctx, name)
		if err != nil || st.Generation != ob.Generation {
			t.Fatalf("Stat %q: %+v %v", name, st, err)
		}
		if got := readAll(t, c, name, 0, 0, -1); !bytes.Equal(got, data) {
			t.Fatalf("Read %q = %q", name, got)
		}
		cp, err := c.Copy(ctx, name, ob.Generation, "copies/"+name, ptr(int64(0)))
		if err != nil || cp.Name != "copies/"+name || cp.Size != int64(len(data)) {
			t.Fatalf("Copy %q: %+v %v", name, cp, err)
		}
		if _, err := c.SetMTime(ctx, name, ob.Metageneration, time.Unix(1700000000, 0)); err != nil {
			t.Fatalf("SetMTime %q: %v", name, err)
		}
		up, err := c.StartUpload(ctx, "up/"+name, int64(len(data)), gcs.PutOptions{})
		if err != nil {
			t.Fatalf("StartUpload %q: %v", name, err)
		}
		if _, err := up.Send(ctx, bytes.NewReader(data), nil); err != nil {
			t.Fatalf("Send %q: %v", name, err)
		}
	}
	var listed []string
	if err := c.List(ctx, "", "", func(o gcs.Object) error { listed = append(listed, o.Name); return nil }, nil); err != nil {
		t.Fatal(err)
	}
	if want := f.Names(); !slices.Equal(listed, want) {
		t.Fatalf("listed %q, want %q", listed, want)
	}
	for _, name := range awkward {
		if err := c.Delete(ctx, name, nil); err != nil {
			t.Fatalf("Delete %q: %v", name, err)
		}
		if _, err := c.Stat(ctx, name); !errors.Is(err, gcs.ErrNotFound) {
			t.Fatalf("Stat after delete %q: %v", name, err)
		}
	}
}

func TestInvalidNames(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	for _, name := range []string{"", ".", "..", "a\nb", "a\rb", string([]byte{0xff}), strings.Repeat("x", 1025)} {
		if _, err := c.Stat(context.Background(), name); err == nil {
			t.Errorf("Stat(%q) accepted", name)
		}
	}
	if f.Calls(gcstest.OpStat) != 0 {
		t.Fatal("invalid names were sent")
	}
}

func TestNewValidates(t *testing.T) {
	for _, b := range []string{"", "ab", "UPPER", "-a-b", "a..b", "a b", "bucket-", strings.Repeat("a", 64) + ".b" + strings.Repeat("c", 160)} {
		if _, err := gcs.New(gcs.Options{Bucket: b}); err == nil {
			t.Errorf("bucket %q accepted", b)
		}
	}
	for _, b := range []string{"example-archive", "a.b.c", "abc_def", "a1b"} {
		if _, err := gcs.New(gcs.Options{Bucket: b}); err != nil {
			t.Errorf("bucket %q: %v", b, err)
		}
	}
	for _, e := range []string{"ftp://x", "http://", "://", "http://h?x=1"} {
		if _, err := gcs.New(gcs.Options{Bucket: "abc", Endpoint: e}); err == nil {
			t.Errorf("endpoint %q accepted", e)
		}
	}
}

func TestEmulatorHost(t *testing.T) {
	f := gcstest.New(t)
	f.PutObject("x", []byte("hi"), time.Time{})
	t.Setenv("STORAGE_EMULATOR_HOST", strings.TrimPrefix(f.URL, "http://"))
	c, err := gcs.New(gcs.Options{Bucket: f.Bucket})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Stat(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
}

func TestPutPreconditionsAndGenerations(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ctx := context.Background()
	mtime := time.Date(2026, 12, 25, 14, 3, 0, 0, time.UTC)
	a, err := c.Put(ctx, "f", strings.NewReader("one"), 3, gcs.PutOptions{IfGenerationMatch: ptr(int64(0)), MTime: mtime,
		ContentType: "text/plain", Metadata: map[string]string{"k": "v"}})
	if err != nil {
		t.Fatal(err)
	}
	if !a.MTime.Equal(mtime) || a.Metadata["k"] != "v" || !a.HasCRC32C || a.CRC32C != gcs.Checksum([]byte("one")) {
		t.Fatalf("object %+v", a)
	}
	if _, err := c.Put(ctx, "f", strings.NewReader("two"), 3, gcs.PutOptions{IfGenerationMatch: ptr(int64(0))}); !errors.Is(err, gcs.ErrPrecondition) {
		t.Fatalf("second create: %v", err)
	}
	var ge *gcs.Error
	_, err = c.Put(ctx, "f", strings.NewReader("two"), 3, gcs.PutOptions{IfGenerationMatch: ptr(a.Generation + 1)})
	if !errors.As(err, &ge) || ge.Status != http.StatusPreconditionFailed {
		t.Fatalf("wrong generation: %v", err)
	}
	b, err := c.Put(ctx, "f", strings.NewReader("two"), 3, gcs.PutOptions{IfGenerationMatch: ptr(a.Generation)})
	if err != nil || b.Generation <= a.Generation {
		t.Fatalf("update: %+v %v", b, err)
	}
	if !b.MTime.Equal(b.Updated) {
		t.Fatalf("without an mtime, MTime is Updated: %+v", b)
	}
	if f.Calls(gcstest.OpPut) != 4 {
		t.Fatalf("puts: %d", f.Calls(gcstest.OpPut))
	}
}

func TestPutChecksContent(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ctx := context.Background()
	if _, err := c.Put(ctx, "f", strings.NewReader("abc"), 3, gcs.PutOptions{CRC32C: ptr(uint32(1))}); err == nil {
		t.Fatal("a wrong CRC32C was accepted")
	}
	if _, err := c.Put(ctx, "f", strings.NewReader("ab"), 3, gcs.PutOptions{}); err == nil {
		t.Fatal("short content accepted")
	}
	if _, err := c.Put(ctx, "f", strings.NewReader("abcd"), 3, gcs.PutOptions{}); err == nil {
		t.Fatal("long content accepted")
	}
	if _, err := c.Put(ctx, "f", strings.NewReader(""), gcs.MaxPutSize+1, gcs.PutOptions{}); err == nil {
		t.Fatal("too large accepted")
	}
	if f.Calls(gcstest.OpPut) != 0 {
		t.Fatal("bad puts were sent")
	}
	sum := gcs.Checksum([]byte("abc"))
	if _, err := c.Put(ctx, "f", strings.NewReader("abc"), 3, gcs.PutOptions{CRC32C: &sum}); err != nil {
		t.Fatal(err)
	}
	if q := f.LastQuery(gcstest.OpPut); q.Get("uploadType") != "multipart" {
		t.Fatalf("query %v", q)
	}
	if _, err := c.Put(ctx, "empty", strings.NewReader(""), 0, gcs.PutOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestPutRetries(t *testing.T) {
	ctx := context.Background()
	t.Run("with a precondition, on 503 and broken connections", func(t *testing.T) {
		f := gcstest.New(t)
		c := f.Client(t)
		f.Fail(gcstest.OpPut, 1, 503)
		f.Fail(gcstest.OpPut, 1, 0)
		if _, err := c.Put(ctx, "f", strings.NewReader("x"), 1, gcs.PutOptions{IfGenerationMatch: ptr(int64(0))}); err != nil {
			t.Fatal(err)
		}
		if n := f.Calls(gcstest.OpPut); n != 3 {
			t.Fatalf("calls %d", n)
		}
	})
	t.Run("with a precondition, a lost answer is found", func(t *testing.T) {
		f := gcstest.New(t)
		c := f.Client(t)
		f.LoseAnswer(gcstest.OpPut, 1)
		ob, err := c.Put(ctx, "f", strings.NewReader("x"), 1, gcs.PutOptions{IfGenerationMatch: ptr(int64(0))})
		if err != nil || ob.Size != 1 {
			t.Fatal(ob, err)
		}
		if n := f.Calls(gcstest.OpPut); n != 2 {
			t.Fatalf("calls %d", n)
		}
	})
	t.Run("with a precondition, a 412 after a lost answer for other content stays a 412", func(t *testing.T) {
		f := gcstest.New(t)
		c := f.Client(t)
		f.Fail(gcstest.OpPut, 1, 503)
		f.PutObject("f", []byte("other"), time.Time{})
		_, err := c.Put(ctx, "f", strings.NewReader("x"), 1, gcs.PutOptions{IfGenerationMatch: ptr(int64(0))})
		if !errors.Is(err, gcs.ErrPrecondition) {
			t.Fatal(err)
		}
	})
	t.Run("without a precondition, a 503 is not sent again", func(t *testing.T) {
		f := gcstest.New(t)
		c := f.Client(t)
		f.Fail(gcstest.OpPut, 1, 503)
		if _, err := c.Put(ctx, "f", strings.NewReader("x"), 1, gcs.PutOptions{}); err == nil {
			t.Fatal("no error")
		}
		if n := f.Calls(gcstest.OpPut); n != 1 {
			t.Fatalf("calls %d", n)
		}
		if f.Calls(gcstest.OpStat) != 1 {
			t.Fatal("did not look whether it landed")
		}
	})
	t.Run("without a precondition, a 429 is sent again", func(t *testing.T) {
		f := gcstest.New(t)
		c := f.Client(t)
		f.Fail(gcstest.OpPut, 2, 429)
		if _, err := c.Put(ctx, "f", strings.NewReader("x"), 1, gcs.PutOptions{}); err != nil {
			t.Fatal(err)
		}
		if n := f.Calls(gcstest.OpPut); n != 3 {
			t.Fatalf("calls %d", n)
		}
	})
	t.Run("without a precondition, a lost answer that landed is success", func(t *testing.T) {
		f := gcstest.New(t)
		c := f.Client(t)
		f.LoseAnswer(gcstest.OpPut, 1)
		if _, err := c.Put(ctx, "f", strings.NewReader("x"), 1, gcs.PutOptions{}); err != nil {
			t.Fatal(err)
		}
		if n := f.Calls(gcstest.OpPut); n != 1 {
			t.Fatalf("calls %d", n)
		}
	})
	t.Run("a 400 is not retried", func(t *testing.T) {
		f := gcstest.New(t)
		c := f.Client(t)
		f.Fail(gcstest.OpPut, 1, 400)
		var ge *gcs.Error
		_, err := c.Put(ctx, "f", strings.NewReader("x"), 1, gcs.PutOptions{IfGenerationMatch: ptr(int64(0))})
		if !errors.As(err, &ge) || ge.Status != 400 || ge.Op != "put" || ge.Name != "f" {
			t.Fatal(err)
		}
		if f.Calls(gcstest.OpPut) != 1 {
			t.Fatal("retried")
		}
	})
	t.Run("gives up after Attempts", func(t *testing.T) {
		f := gcstest.New(t)
		c := f.Client(t)
		f.Fail(gcstest.OpPut, 100, 503)
		if _, err := c.Put(ctx, "f", strings.NewReader("x"), 1, gcs.PutOptions{IfGenerationMatch: ptr(int64(0))}); err == nil {
			t.Fatal("no error")
		}
		if n := f.Calls(gcstest.OpPut); n != 6 {
			t.Fatalf("calls %d", n)
		}
	})
}

func TestDelete(t *testing.T) {
	ctx := context.Background()
	f := gcstest.New(t)
	c := f.Client(t)
	ob := f.PutObject("f", []byte("x"), time.Time{})
	if err := c.Delete(ctx, "f", ptr(ob.Generation+1)); !errors.Is(err, gcs.ErrPrecondition) {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, "nothing", nil); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatal(err)
	}
	f.LoseAnswer(gcstest.OpDelete, 1)
	if err := c.Delete(ctx, "f", ptr(ob.Generation)); err != nil {
		t.Fatal(err)
	}
	if f.Calls(gcstest.OpDelete) != 4 {
		t.Fatal(f.Calls(gcstest.OpDelete))
	}
	f.PutObject("g", []byte("x"), time.Time{})
	f.LoseAnswer(gcstest.OpDelete, 1)
	if err := c.Delete(ctx, "g", nil); err != nil {
		t.Fatal(err)
	}
	if f.Calls(gcstest.OpDelete) != 5 {
		t.Fatal("an unconditional delete was sent again")
	}
	f.PutObject("h", []byte("x"), time.Time{})
	f.Fail(gcstest.OpDelete, 1, 503)
	if err := c.Delete(ctx, "h", nil); err == nil {
		t.Fatal("a 503 that did not delete is success")
	}
}

func TestStat(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ctx := context.Background()
	_, err := c.Stat(ctx, "none")
	var ge *gcs.Error
	if !errors.Is(err, gcs.ErrNotFound) || !errors.As(err, &ge) || ge.Status != 404 || ge.Op != "stat" {
		t.Fatal(err)
	}
	mt := time.Unix(1600000000, 0).UTC()
	want := f.PutObject("a", []byte("abc"), mt)
	f.Fail(gcstest.OpStat, 2, 500)
	got, err := c.Stat(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if got.Size != 3 || got.CRC32C != want.CRC32C || !got.HasCRC32C || got.Generation != want.Generation ||
		got.Metageneration != 1 || !got.MTime.Equal(mt) || got.Updated.IsZero() {
		t.Fatalf("%+v", got)
	}
	if q := f.LastQuery(gcstest.OpStat); q.Get("fields") != "name,size,crc32c,generation,metageneration,updated,metadata" {
		t.Fatal(q)
	}
}

func TestList(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ctx := context.Background()
	f.SetPageSize(3)
	names := []string{"p/a", "p/b/1", "p/b/2", "p/c", "p/d/", "p/d/x", "p/e/f/g", "p/f", "p/g", "q/x", "p"}
	for _, n := range names {
		f.PutObject(n, []byte(n), time.Time{})
	}
	var all []string
	err := c.List(ctx, "p/", "", func(o gcs.Object) error { all = append(all, o.Name); return nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"p/a", "p/b/1", "p/b/2", "p/c", "p/d/", "p/d/x", "p/e/f/g", "p/f", "p/g"}; !slices.Equal(all, want) {
		t.Fatalf("got %q", all)
	}
	q := f.LastQuery(gcstest.OpList)
	if q.Get("maxResults") != "1000" || q.Get("fields") != "items(name,size,crc32c,generation,metageneration,updated,metadata),prefixes,nextPageToken" {
		t.Fatal(q)
	}
	pages := f.Calls(gcstest.OpList)
	if pages != 3 {
		t.Fatalf("pages %d", pages)
	}

	var seq []string
	f.Fail(gcstest.OpList, 1, 503)
	err = c.List(ctx, "p/", "/",
		func(o gcs.Object) error { seq = append(seq, "o:"+o.Name); return nil },
		func(p string) error { seq = append(seq, "d:"+p); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"o:p/a", "d:p/b/", "o:p/c", "d:p/d/", "d:p/e/", "o:p/f", "o:p/g"}; !slices.Equal(seq, want) {
		t.Fatalf("got %q", seq)
	}

	stop := errors.New("stop")
	n := 0
	err = c.List(ctx, "", "", func(gcs.Object) error { n++; return stop }, nil)
	if !errors.Is(err, stop) || n != 1 {
		t.Fatal(err, n)
	}
	// nil dir with a delimiter: prefixes skipped
	seq = nil
	if err := c.List(ctx, "p/", "/", func(o gcs.Object) error { seq = append(seq, o.Name); return nil }, nil); err != nil {
		t.Fatal(err)
	}
	if want := []string{"p/a", "p/c", "p/f", "p/g"}; !slices.Equal(seq, want) {
		t.Fatalf("got %q", seq)
	}
}

func TestListLarge(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	for i := range 2500 {
		f.PutObject(fmt.Sprintf("d/%05d", i), nil, time.Time{})
	}
	n := 0
	last := ""
	if err := c.List(context.Background(), "d/", "/", func(o gcs.Object) error {
		if o.Name <= last {
			t.Fatalf("out of order: %q after %q", o.Name, last)
		}
		last = o.Name
		n++
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	if n != 2500 || f.Calls(gcstest.OpList) != 3 {
		t.Fatal(n, f.Calls(gcstest.OpList))
	}
}

func TestRead(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ctx := context.Background()
	data := content(1<<20+17, 1)
	ob := f.PutObject("big", data, time.Time{})
	if got := readAll(t, c, "big", 0, 0, -1); !bytes.Equal(got, data) {
		t.Fatal("whole read differs")
	}
	if got := readAll(t, c, "big", ob.Generation, 1000, 500); !bytes.Equal(got, data[1000:1500]) {
		t.Fatal("range differs")
	}
	if got := readAll(t, c, "big", 0, int64(len(data))-10, -1); !bytes.Equal(got, data[len(data)-10:]) {
		t.Fatal("tail differs")
	}
	if got := readAll(t, c, "big", 0, int64(len(data))-10, 100); !bytes.Equal(got, data[len(data)-10:]) {
		t.Fatal("past the end differs")
	}
	if got := readAll(t, c, "big", 0, int64(len(data)), 10); len(got) != 0 {
		t.Fatal("at the end is not empty")
	}
	if got := readAll(t, c, "big", 0, 5, 0); len(got) != 0 {
		t.Fatal("n=0 not empty")
	}
	if q := f.LastQuery(gcstest.OpRead); q.Get("alt") != "media" {
		t.Fatal(q)
	}
	if _, err := c.Read(ctx, "big", ob.Generation+1, 0, -1); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := c.Read(ctx, "none", 0, 0, -1); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatal(err)
	}
	f.Fail(gcstest.OpRead, 2, 503)
	if got := readAll(t, c, "big", 0, 0, -1); !bytes.Equal(got, data) {
		t.Fatal("read after 503 differs")
	}
	empty := f.PutObject("empty", nil, time.Time{})
	if got := readAll(t, c, "empty", empty.Generation, 0, -1); len(got) != 0 {
		t.Fatal("empty object not empty")
	}
}

func TestReadResumesAfterCut(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	data := content(3<<20, 2)
	f.PutObject("big", data, time.Time{})
	before := f.Calls(gcstest.OpRead)
	f.CutRead(100_000)
	if got := readAll(t, c, "big", 0, 0, -1); !bytes.Equal(got, data) {
		t.Fatal("resumed read differs")
	}
	if n := f.Calls(gcstest.OpRead) - before; n != 2 {
		t.Fatalf("requests %d", n)
	}
	f.CutRead(10)
	if got := readAll(t, c, "big", 0, 5000, 300000); !bytes.Equal(got, data[5000:305000]) {
		t.Fatal("resumed range differs")
	}
}

func TestReadKeepsItsGeneration(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	data := content(1<<20, 3)
	f.PutObject("f", data, time.Time{})
	f.CutRead(1000)
	r, err := c.Read(context.Background(), "f", 0, 0, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	buf := make([]byte, 500)
	if _, err := io.ReadFull(r, buf); err != nil {
		t.Fatal(err)
	}
	f.PutObject("f", content(1<<20, 4), time.Time{}) // replaced while read
	if _, err := io.ReadAll(r); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatalf("a replaced object read on: %v", err)
	}
}

// corrupting serves objects whose content doesn't match the X-Goog-Hash it sends.
func TestReadChecksCRC(t *testing.T) {
	srv := newScripted(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Goog-Hash", "crc32c="+gcs.EncodeCRC32C(gcs.Checksum([]byte("good"))))
		w.Header().Set("X-Goog-Generation", "5")
		_, _ = w.Write([]byte("evil"))
	})
	c, _ := gcs.New(gcs.Options{Bucket: "abc", Endpoint: srv, Backoff: time.Millisecond})
	r, err := c.Read(context.Background(), "x", 0, 0, -1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(r); err == nil || !strings.Contains(err.Error(), "CRC32C") {
		t.Fatal(err)
	}
}

func TestCopy(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ctx := context.Background()
	mt := time.Unix(1500000000, 0).UTC()
	src := f.PutObject("src", content(1000, 5), mt)
	f.SetRewriteChunk(100)
	ob, err := c.Copy(ctx, "src", src.Generation, "dst", ptr(int64(0)))
	if err != nil {
		t.Fatal(err)
	}
	if ob.CRC32C != src.CRC32C || !ob.MTime.Equal(mt) || ob.Generation <= src.Generation {
		t.Fatalf("%+v", ob)
	}
	if n := f.Calls(gcstest.OpCopy); n != 10 {
		t.Fatalf("rewrite calls %d", n)
	}
	if _, err := c.Copy(ctx, "src", src.Generation, "dst", ptr(int64(0))); !errors.Is(err, gcs.ErrPrecondition) {
		t.Fatal(err)
	}
	if _, err := c.Copy(ctx, "src", src.Generation+999, "dst2", nil); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatal(err)
	}
	f.SetRewriteChunk(0)
	f.Fail(gcstest.OpCopy, 1, 503)
	if _, err := c.Copy(ctx, "src", 0, "dst3", ptr(int64(0))); err != nil {
		t.Fatal(err)
	}
	f.Fail(gcstest.OpCopy, 1, 503)
	if _, err := c.Copy(ctx, "src", 0, "dst4", nil); err == nil {
		t.Fatal("an unconditional copy was retried after a 503")
	}
}

func TestSetMTime(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ctx := context.Background()
	ob := f.PutObject("f", []byte("x"), time.Time{})
	mt := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	got, err := c.SetMTime(ctx, "f", ob.Metageneration, mt)
	if err != nil || !got.MTime.Equal(mt) || got.Metageneration != 2 || got.Generation != ob.Generation {
		t.Fatal(got, err)
	}
	if _, err := c.SetMTime(ctx, "f", 1, mt); !errors.Is(err, gcs.ErrPrecondition) {
		t.Fatal(err)
	}
	f.LoseAnswer(gcstest.OpPatch, 1)
	mt2 := mt.Add(time.Hour)
	got, err = c.SetMTime(ctx, "f", 2, mt2)
	if err != nil || !got.MTime.Equal(mt2) {
		t.Fatal(got, err)
	}
	if _, err := c.SetMTime(ctx, "f", 0, mt); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetMTime(ctx, "none", 0, mt); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestSetMTimeIf(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ctx := context.Background()
	ob := f.PutObject("f", []byte("x"), time.Time{})
	mt := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if _, err := c.SetMTimeIf(ctx, "f", ob.Generation+1, 0, mt); !errors.Is(err, gcs.ErrPrecondition) {
		t.Fatal("a newer generation must refuse:", err)
	}
	got, err := c.SetMTimeIf(ctx, "f", ob.Generation, ob.Metageneration, mt)
	if err != nil || !got.MTime.Equal(mt) {
		t.Fatal(got, err)
	}
	if q := f.LastQuery(gcstest.OpPatch); q.Get("ifGenerationMatch") != strconv.FormatInt(ob.Generation, 10) {
		t.Fatal(q)
	}
	// Someone rewrites the object between Stat and the patch: our time must not land on their content.
	again := f.PutObject("f", []byte("theirs"), time.Time{})
	if _, err := c.SetMTimeIf(ctx, "f", ob.Generation, 0, mt.Add(time.Hour)); !errors.Is(err, gcs.ErrPrecondition) {
		t.Fatal(err)
	}
	if o, _ := c.Stat(ctx, "f"); o.Generation != again.Generation || o.MTime.Equal(mt.Add(time.Hour)) {
		t.Fatal(o)
	}
}

func TestSoftDeleteDays(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	if d, err := c.SoftDeleteDays(context.Background()); err != nil || d != 0 {
		t.Fatal(d, err)
	}
	f.SetSoftDeleteDays(7)
	if d, err := c.SoftDeleteDays(context.Background()); err != nil || d != 7 {
		t.Fatal(d, err)
	}
	if q := f.LastQuery(gcstest.OpBucket); q.Get("fields") != "softDeletePolicy" {
		t.Fatal(q)
	}
}

func TestUnknownBucket(t *testing.T) {
	f := gcstest.New(t)
	o := f.Options()
	o.Bucket = "other-bucket"
	c, _ := gcs.New(o)
	if _, err := c.Stat(context.Background(), "x"); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestStaticTokens(t *testing.T) {
	f := gcstest.New(t)
	f.RequireToken("good")
	o := f.Options()
	o.Tokens = gcs.StaticToken("bad")
	c, _ := gcs.New(o)
	var ge *gcs.Error
	if _, err := c.Stat(context.Background(), "x"); !errors.As(err, &ge) || ge.Status != 401 {
		t.Fatal(err)
	}
	if f.Calls(gcstest.OpStat) != 1 {
		t.Fatal("a 401 was retried")
	}
	o.Tokens = gcs.StaticToken("good")
	c, _ = gcs.New(o)
	if _, err := c.Stat(context.Background(), "x"); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := gcs.StaticToken("").Token(context.Background()); err == nil {
		t.Fatal("empty token")
	}
}

func TestContextCancel(t *testing.T) {
	f := gcstest.New(t)
	o := f.Options()
	o.Backoff = time.Hour
	c, _ := gcs.New(o)
	f.Fail(gcstest.OpStat, 1, 503)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := c.Stat(ctx, "x"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("did not stop waiting")
	}
}

func TestConcurrent(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			name := fmt.Sprintf("c/%d", i)
			data := content(300<<10, uint64(i)) //nolint:gosec // small
			if i%2 == 0 {
				if _, err := c.Put(context.Background(), name, bytes.NewReader(data), int64(len(data)), gcs.PutOptions{}); err != nil {
					t.Error(err)
				}
			} else {
				u, err := c.StartUpload(context.Background(), name, int64(len(data)), gcs.PutOptions{})
				if err == nil {
					_, err = u.Send(context.Background(), bytes.NewReader(data), nil)
				}
				if err != nil {
					t.Error(err)
				}
			}
			if got := readAll(t, c, name, 0, 0, -1); !bytes.Equal(got, data) {
				t.Error("differs", name)
			}
		})
	}
	wg.Wait()
}

func TestCopyLostAnswer(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	src := f.PutObject("src", []byte("data"), time.Time{})
	f.LoseAnswer(gcstest.OpCopy, 1)
	ob, err := c.Copy(context.Background(), "src", src.Generation, "dst", ptr(int64(0)))
	if err != nil || ob.Name != "dst" || ob.CRC32C != src.CRC32C {
		t.Fatal(ob, err)
	}
	if f.Calls(gcstest.OpCopy) != 2 {
		t.Fatal(f.Calls(gcstest.OpCopy))
	}
	f.PutObject("dst2", []byte("other"), time.Time{})
	f.Fail(gcstest.OpCopy, 1, 503)
	if _, err := c.Copy(context.Background(), "src", 0, "dst2", ptr(int64(0))); !errors.Is(err, gcs.ErrPrecondition) {
		t.Fatal(err)
	}
}

func TestLostAnswerCheckSurvivesAFailedStat(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	f.LoseAnswer(gcstest.OpPut, 1)
	f.Fail(gcstest.OpStat, 1, 503)
	if _, err := c.Put(context.Background(), "f", strings.NewReader("x"), 1, gcs.PutOptions{IfGenerationMatch: ptr(int64(0))}); err != nil {
		t.Fatal(err)
	}
	// when the check can't be made, the answer is not a false 412
	f.LoseAnswer(gcstest.OpPut, 1)
	f.Fail(gcstest.OpStat, 100, 503)
	_, err := c.Put(context.Background(), "g", strings.NewReader("x"), 1, gcs.PutOptions{IfGenerationMatch: ptr(int64(0))})
	if err == nil || errors.Is(err, gcs.ErrPrecondition) {
		t.Fatal(err)
	}
}

func TestDoubtfulPutComparesTheMTime(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	f.PutObject("f", []byte("same"), time.Unix(1000, 0))
	f.Fail(gcstest.OpPut, 1, 503)
	if _, err := c.Put(context.Background(), "f", strings.NewReader("same"), 4, gcs.PutOptions{MTime: time.Unix(2000, 0)}); err == nil {
		t.Fatal("a put that did not land, of the same bytes with another mtime, is success")
	}
}

func TestCopyDoubtfulWithoutPrecondition(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	f.PutObject("src", []byte("data"), time.Unix(5, 0))
	f.LoseAnswer(gcstest.OpCopy, 1)
	if _, err := c.Copy(context.Background(), "src", 0, "dst", nil); err != nil {
		t.Fatal(err)
	}
	if f.Calls(gcstest.OpCopy) != 1 {
		t.Fatal("sent again")
	}
}

func TestEmulatorHostGetsNoToken(t *testing.T) {
	var auth []string
	var mu sync.Mutex
	srv := newScripted(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth = append(auth, r.Header.Get("Authorization"))
		mu.Unlock()
		http.Error(w, "{}", http.StatusNotFound)
	})
	t.Setenv("STORAGE_EMULATOR_HOST", strings.TrimPrefix(srv, "http://"))
	c, _ := gcs.New(gcs.Options{Bucket: "abc", Tokens: gcs.StaticToken("secret")})
	_, _ = c.Stat(context.Background(), "x")
	if len(auth) != 1 || auth[0] != "" {
		t.Fatalf("%q", auth)
	}
}

func TestBadCertificateIsNotRetried(t *testing.T) {
	n := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { n++ }))
	defer srv.Close()
	c, _ := gcs.New(gcs.Options{Bucket: "abc", Endpoint: srv.URL, Backoff: time.Millisecond})
	if _, err := c.Stat(context.Background(), "x"); err == nil {
		t.Fatal("no error")
	}
	if n != 0 {
		t.Fatal("reached")
	}
}
