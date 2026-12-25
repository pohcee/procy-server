// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package gcs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCRC32CEncoding(t *testing.T) {
	// the API's example: CRC32C of "hello world" is c99465aa, base64 yZRlqg==
	sum := Checksum([]byte("hello world"))
	if sum != 0xc99465aa || EncodeCRC32C(sum) != "yZRlqg==" {
		t.Fatalf("%08x %s", sum, EncodeCRC32C(sum))
	}
	if v, ok := DecodeCRC32C("yZRlqg=="); !ok || v != sum {
		t.Fatal(v, ok)
	}
	for _, bad := range []string{"", "yZRl", "!!!!", "yZRlqgAA"} {
		if _, ok := DecodeCRC32C(bad); ok {
			t.Errorf("%q decoded", bad)
		}
	}
	h := NewCRC32C()
	_, _ = h.Write([]byte("hello "))
	_, _ = h.Write([]byte("world"))
	if h.Sum32() != sum {
		t.Fatal("hash differs")
	}
	if hashOf([]string{"md5=abc", "crc32c=yZRlqg==,md5=x"}, "crc32c") != "yZRlqg==" {
		t.Fatal("hashOf")
	}
}

func TestParseListPage(t *testing.T) {
	page := `{"items":[
		{"name":"p/a","size":"3","crc32c":"yZRlqg==","generation":"7","metageneration":"2",
		 "updated":"2026-12-25T10:00:00.123Z","metadata":{"goog-reserved-file-mtime":"1700000000","k":"v"}},
		{"name":"elsewhere","size":"1"},
		{"name":"p/bad\nname","size":"1"}],
		"prefixes":["p/d/","x/","p/"],"nextPageToken":"t"}`
	objs, dirs, next, err := parseListPage([]byte(page), "p/")
	if err != nil {
		t.Fatal(err)
	}
	if len(objs) != 1 || len(dirs) != 1 || dirs[0] != "p/d/" || next != "t" {
		t.Fatal(objs, dirs, next)
	}
	o := objs[0]
	if o.Size != 3 || o.Generation != 7 || o.Metageneration != 2 || !o.HasCRC32C || o.CRC32C != 0xc99465aa ||
		o.MTime.Unix() != 1700000000 || o.Updated.UnixMilli()%1000 != 123 || o.Metadata["k"] != "v" {
		t.Fatalf("%+v", o)
	}
	for _, bad := range []string{
		`{"items":[{"name":"p/a","size":"x"}]}`,
		`{"items":[{"name":"p/a","size":"-1"}]}`,
		`{"items":[{"name":"p/a","crc32c":"zz"}]}`,
		`{"items":[{"name":"p/a","updated":"yesterday"}]}`,
		`{"items":[{"name":"p/a","generation":"1e3"}]}`,
		`[`,
		`{"items":` + "[" + strings.Repeat(`{"name":"p/a"},`, maxListItems) + `{"name":"p/a"}]}`,
	} {
		if _, _, _, err := parseListPage([]byte(bad), "p/"); err == nil || !errors.Is(err, errDecode) {
			t.Errorf("%.60s: %v", bad, err)
		}
	}
}

func FuzzParseListPage(f *testing.F) {
	f.Add([]byte(`{"items":[{"name":"a","size":"1","crc32c":"AAAAAA==","generation":"1"}],"prefixes":["b/"]}`), "")
	f.Add([]byte(`{"nextPageToken":"x"}`), "a/")
	f.Fuzz(func(t *testing.T, b []byte, prefix string) {
		objs, dirs, _, err := parseListPage(b, prefix)
		if err != nil {
			return
		}
		for _, o := range objs {
			if !strings.HasPrefix(o.Name, prefix) || ValidName(o.Name) != nil || o.Size < 0 {
				t.Fatalf("bad object %+v", o)
			}
		}
		for _, d := range dirs {
			if !strings.HasPrefix(d, prefix) || len(d) <= len(prefix) {
				t.Fatalf("bad prefix %q", d)
			}
		}
	})
}

func TestRetryClassification(t *testing.T) {
	refused := &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}
	reset := &net.OpError{Op: "read", Err: syscall.ECONNRESET}
	cases := []struct {
		err               error
		retryable, unsent bool
	}{
		{&Error{Status: 503}, true, false},
		{&Error{Status: 500}, true, false},
		{&Error{Status: 408}, true, false},
		{&Error{Status: 429}, true, true},
		{&Error{Status: 400}, false, false},
		{&Error{Status: 401}, false, false},
		{&Error{Status: 404}, false, false},
		{&Error{Status: 412}, false, false},
		{refused, true, true},
		{reset, true, false},
		{io.ErrUnexpectedEOF, true, false},
		{context.Canceled, false, false},
		{fmt.Errorf("x: %w", errDecode), false, false},
		{final(io.EOF), false, false},
		{&tokenError{&Error{Status: 400}}, false, false},
		{&tokenError{&Error{Status: 503}}, true, true},
		{&tokenError{reset}, true, true},
		{&tokenError{final(reset)}, false, false},
	}
	for _, c := range cases {
		if retryable(c.err) != c.retryable || unsent(c.err) != c.unsent {
			t.Errorf("%v: retryable %v unsent %v", c.err, retryable(c.err), unsent(c.err))
		}
	}
	if !errors.Is(&Error{Status: 410}, ErrNotFound) || !errors.Is(&Error{Status: 412}, ErrPrecondition) ||
		errors.Is(&Error{Status: 500}, ErrNotFound) {
		t.Fatal("Is")
	}
}

// bounded answers: too large bodies are refused and not retried.
func TestAnswerBounds(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = io.WriteString(w, `{"name":"`+strings.Repeat("x", maxObjectJSON)+`"}`)
	}))
	defer srv.Close()
	c, _ := New(Options{Bucket: "abc", Endpoint: srv.URL, Backoff: time.Millisecond})
	if _, err := c.Stat(context.Background(), "x"); !errors.Is(err, errDecode) {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal("retried", calls)
	}
}

func TestListRepeatedToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"items":[{"name":"a"}],"nextPageToken":"same"}`)
	}))
	defer srv.Close()
	c, _ := New(Options{Bucket: "abc", Endpoint: srv.URL, Backoff: time.Millisecond})
	n := 0
	err := c.List(context.Background(), "", "", func(Object) error { n++; return nil }, nil)
	if err == nil || n != 2 {
		t.Fatal(err, n)
	}
}

func TestChunkSizeRounding(t *testing.T) {
	for in, want := range map[int64]int64{0: DefaultChunkSize, 1: chunkUnit, chunkUnit*3 + 5: chunkUnit * 3} {
		c, _ := New(Options{Bucket: "abc", ChunkSize: in})
		if c.o.ChunkSize != want {
			t.Errorf("%d → %d", in, c.o.ChunkSize)
		}
	}
}
