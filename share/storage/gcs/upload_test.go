// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package gcs_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

func newScripted(t *testing.T, h http.HandlerFunc) string {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func upload(t *testing.T, c *gcs.Client, name string, data []byte, o gcs.PutOptions) (gcs.Object, int64, error) {
	t.Helper()
	u, err := c.StartUpload(context.Background(), name, int64(len(data)), o)
	if err != nil {
		return gcs.Object{}, 0, err
	}
	var sum int64
	ob, err := u.Send(context.Background(), bytes.NewReader(data), func(n int64) {
		if n <= 0 {
			t.Errorf("progress %d", n)
		}
		sum += n
	})
	return ob, sum, err
}

func TestUpload(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	data := content(1<<20+123, 10)
	sum := gcs.Checksum(data)
	mt := time.Unix(1700000000, 0).UTC()
	ob, progress, err := upload(t, c, "u/big", data, gcs.PutOptions{IfGenerationMatch: ptr(int64(0)), CRC32C: &sum, MTime: mt})
	if err != nil {
		t.Fatal(err)
	}
	if ob.Size != int64(len(data)) || ob.CRC32C != sum || !ob.MTime.Equal(mt) || progress != int64(len(data)) {
		t.Fatalf("%+v progress %d", ob, progress)
	}
	if got, _, _ := f.Object("u/big"); !bytes.Equal(got, data) {
		t.Fatal("content differs")
	}
	if n := f.Calls(gcstest.OpChunk); n != 5 {
		t.Fatalf("chunks %d", n)
	}
	if q := f.LastQuery(gcstest.OpStart); q.Get("uploadType") != "resumable" || q.Get("ifGenerationMatch") != "0" {
		t.Fatal(q)
	}
	if f.OpenUploads() != 0 {
		t.Fatal("session left open")
	}
}

func TestUploadEmpty(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ob, _, err := upload(t, c, "empty", nil, gcs.PutOptions{})
	if err != nil || ob.Size != 0 {
		t.Fatal(ob, err)
	}
	if _, _, ok := f.Object("empty"); !ok {
		t.Fatal("not stored")
	}
}

func TestUploadSurvivesFaults(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	data := content(2<<20+5, 11)
	f.Fail(gcstest.OpStart, 1, 503)
	f.Fail(gcstest.OpChunk, 2, 503)
	f.Fail(gcstest.OpChunk, 1, 0)
	_, progress, err := upload(t, c, "f", data, gcs.PutOptions{})
	if err != nil || progress != int64(len(data)) {
		t.Fatal(err, progress)
	}
	if got, _, _ := f.Object("f"); !bytes.Equal(got, data) {
		t.Fatal("content differs")
	}
}

func TestUploadCut(t *testing.T) {
	for _, cut := range []int64{0, 1000, 256 << 10, 300 << 10} {
		f := gcstest.New(t)
		o := f.Options()
		o.ChunkSize = 1 << 20
		c, _ := gcs.New(o)
		data := content(3<<20+77, 12)
		ctx := context.Background()
		u, err := c.StartUpload(ctx, "f", int64(len(data)), gcs.PutOptions{})
		if err != nil {
			t.Fatal(err)
		}
		f.CutUpload(cut)
		var progress int64
		ob, err := u.Send(ctx, bytes.NewReader(data), func(n int64) { progress += n })
		if err != nil {
			t.Fatalf("cut %d: %v", cut, err)
		}
		if ob.CRC32C != gcs.Checksum(data) || progress != int64(len(data)) {
			t.Fatalf("cut %d: %+v %d", cut, ob, progress)
		}
		if got, _, _ := f.Object("f"); !bytes.Equal(got, data) {
			t.Fatalf("cut %d: content differs", cut)
		}
	}
}

func TestUploadResumeAfterRestart(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	data := content(1<<20, 13)
	u, err := c.StartUpload(context.Background(), "f", int64(len(data)), gcs.PutOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	_, err = u.Send(ctx, bytes.NewReader(data), func(int64) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	uri := u.URI()

	c2 := f.Client(t) // a new process
	r, err := c2.ResumeUpload(context.Background(), uri, int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if r.Offset() != 256<<10 {
		t.Fatalf("offset %d", r.Offset())
	}
	var progress int64
	ob, err := r.Send(context.Background(), bytes.NewReader(data), func(n int64) { progress += n })
	if err != nil || ob.Size != int64(len(data)) || progress != int64(len(data))-256<<10 {
		t.Fatal(ob, err, progress)
	}
	if got, _, _ := f.Object("f"); !bytes.Equal(got, data) {
		t.Fatal("content differs")
	}
	// a finished session answers with the object
	r, err = c2.ResumeUpload(context.Background(), uri, int64(len(data)))
	if err != nil || r.Offset() != int64(len(data)) {
		t.Fatal(err)
	}
	if again, err := r.Send(context.Background(), bytes.NewReader(data), nil); err != nil || again.Generation != ob.Generation {
		t.Fatal(again, err)
	}
}

func TestUploadSessionGone(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	u, err := c.StartUpload(context.Background(), "f", 10, gcs.PutOptions{})
	if err != nil {
		t.Fatal(err)
	}
	f.ExpireUploads()
	if _, err := c.ResumeUpload(context.Background(), u.URI(), 10); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := u.Send(context.Background(), bytes.NewReader(make([]byte, 10)), nil); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestUploadPreconditionAtTheEnd(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	data := content(600<<10, 14)
	u, err := c.StartUpload(context.Background(), "f", int64(len(data)), gcs.PutOptions{IfGenerationMatch: ptr(int64(0))})
	if err != nil {
		t.Fatal(err)
	}
	f.PutObject("f", []byte("someone else"), time.Time{})
	if _, err := u.Send(context.Background(), bytes.NewReader(data), nil); !errors.Is(err, gcs.ErrPrecondition) {
		t.Fatal(err)
	}
	if _, err := c.StartUpload(context.Background(), "f", 1, gcs.PutOptions{IfGenerationMatch: ptr(int64(0))}); !errors.Is(err, gcs.ErrPrecondition) {
		t.Fatal(err)
	}
}

func TestUploadCRCMismatch(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	data := content(1000, 15)
	_, _, err := upload(t, c, "f", data, gcs.PutOptions{CRC32C: ptr(gcs.Checksum(data) + 1)})
	var ge *gcs.Error
	if !errors.As(err, &ge) || ge.Status != 400 {
		t.Fatal(err)
	}
	if _, _, ok := f.Object("f"); ok {
		t.Fatal("stored")
	}
}

func TestUploadShortReader(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	u, err := c.StartUpload(context.Background(), "f", 100, gcs.PutOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.Send(context.Background(), strings.NewReader("short"), nil); err == nil {
		t.Fatal("short content accepted")
	}
}

func TestUploadSessionOnOtherHost(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	if _, err := c.ResumeUpload(context.Background(), "https://elsewhere.example/upload?upload_id=1", 10); err == nil {
		t.Fatal("foreign session URI accepted")
	}
	evil := newScripted(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "https://elsewhere.example/upload?upload_id=1")
	})
	c2, _ := gcs.New(gcs.Options{Bucket: "abc", Endpoint: evil, Backoff: time.Millisecond})
	if _, err := c2.StartUpload(context.Background(), "f", 1, gcs.PutOptions{}); err == nil {
		t.Fatal("foreign session URI accepted")
	}
}

func TestUploadStalledChunkIsCut(t *testing.T) {
	f := gcstest.New(t)
	var mu sync.Mutex
	stalled := false
	// a proxy that never answers the first chunk
	proxy := newScripted(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		stall := r.Method == http.MethodPut && r.Header.Get("Content-Range") == "bytes 0-999/1000" && !stalled
		if stall {
			stalled = true
		}
		mu.Unlock()
		if stall {
			_, _ = io.Copy(io.Discard, r.Body)
			<-r.Context().Done()
			return
		}
		req, _ := http.NewRequestWithContext(r.Context(), r.Method, f.URL+r.URL.RequestURI(), r.Body) //nolint:gosec // test proxy
		req.Header = r.Header.Clone()
		req.ContentLength = r.ContentLength
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, v := range resp.Header {
			w.Header()[k] = v
		}
		if loc := resp.Header.Get("Location"); loc != "" {
			w.Header().Set("Location", strings.Replace(loc, f.URL, "http://"+r.Host, 1))
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
	o := f.Options()
	o.Endpoint = proxy
	o.IdleTimeout = 200 * time.Millisecond
	c, _ := gcs.New(o)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	u, err := c.StartUpload(ctx, "f", 1000, gcs.PutOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = u.Send(ctx, bytes.NewReader(make([]byte, 1000)), nil); err != nil {
		t.Fatal(err)
	}
	if !stalled {
		t.Fatal("did not stall")
	}
}

// changing is content whose bytes change after the first chunk has been read.
type changing struct {
	data  []byte
	reads int
}

func (c *changing) ReadAt(p []byte, off int64) (int, error) {
	c.reads++
	n := copy(p, c.data[off:])
	if c.reads > 1 {
		for i := range p[:n] {
			p[i] ^= 0xff
		}
	}
	return n, nil
}

func TestUploadNoticesChangedContent(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	data := content(600<<10, 16)
	sum := gcs.Checksum(data) // as the copy engine computes it while scanning
	u, err := c.StartUpload(context.Background(), "f", int64(len(data)), gcs.PutOptions{CRC32C: &sum})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = u.Send(context.Background(), &changing{data: data}, nil); err == nil {
		t.Fatal("content that changed during the upload was accepted")
	}
	if _, _, ok := f.Object("f"); ok {
		t.Fatal("stored")
	}
}
