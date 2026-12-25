// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package gcs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Upload is a resumable upload session. Its URI may be kept (Google keeps a session a week) and given to
// ResumeUpload after a restart. An Upload is not safe for concurrent use.
type Upload struct {
	c      *Client
	name   string
	uri    string
	size   int64
	offset int64
	crc    *uint32
	done   *Object
	// the CRC32C of the bytes Google committed, while known from offset 0
	hashOK bool
	hashed int64
	sum    uint32
}

// StartUpload opens a resumable upload of size bytes to name. o.CRC32C, when given, is checked by Google at the end;
// the precondition is checked when the upload completes.
func (c *Client) StartUpload(ctx context.Context, name string, size int64, o PutOptions) (*Upload, error) {
	if err := ValidName(name); err != nil {
		return nil, err
	}
	if size < 0 {
		return nil, fmt.Errorf("gcs: upload %q: negative size", name)
	}
	meta, err := json.Marshal(o.resource(name, o.CRC32C))
	if err != nil {
		return nil, err
	}
	q := url.Values{"uploadType": {"resumable"}, "fields": {objectFields}}
	genParam(q, o.IfGenerationMatch)
	ct := o.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	h := jsonHeader()
	h.Set("X-Upload-Content-Length", strconv.FormatInt(size, 10))
	h.Set("X-Upload-Content-Type", ct)
	rq := request{method: http.MethodPost, url: c.uploadURL() + "?" + q.Encode(), header: h, body: meta}
	var uri string
	// opening a session writes nothing: safe to send again
	err = c.retry(ctx, idempotent, func(ctx context.Context, _ int) error {
		resp, err := c.send(ctx, "upload", name, rq)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBody))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
			return final(fmt.Errorf("gcs: upload %q: unexpected status %d", name, resp.StatusCode))
		}
		uri = resp.Header.Get("Location")
		return final(c.checkSessionURI(uri))
	})
	if err != nil {
		return nil, err
	}
	return &Upload{c: c, name: name, uri: uri, size: size, crc: o.CRC32C, hashOK: true}, nil
}

// checkSessionURI refuses a session URI on another host than the endpoint: chunks are sent there.
func (c *Client) checkSessionURI(uri string) error {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != c.endpoint.Scheme || !strings.EqualFold(u.Host, c.endpoint.Host) {
		return fmt.Errorf("gcs: upload session URI %q is not on %s", uri, c.endpoint.Host)
	}
	return nil
}

// ResumeUpload continues a session made by StartUpload: it asks Google for the bytes it has. ErrNotFound when the
// session is gone (expired or canceled): start a new one.
func (c *Client) ResumeUpload(ctx context.Context, uri string, size int64) (*Upload, error) {
	if err := c.checkSessionURI(uri); err != nil {
		return nil, err
	}
	if size < 0 {
		return nil, errors.New("gcs: upload: negative size")
	}
	u := &Upload{c: c, uri: uri, size: size}
	if q, err := url.Parse(uri); err == nil {
		u.name = q.Query().Get("name")
	}
	if err := c.retry(ctx, idempotent, func(ctx context.Context, _ int) error { return u.query(ctx) }); err != nil {
		return nil, err
	}
	return u, nil
}

// URI is the session URI, to keep for ResumeUpload.
func (u *Upload) URI() string { return u.uri }

// Offset is how many bytes Google has.
func (u *Upload) Offset() int64 { return u.offset }

// query asks Google how many bytes it has.
func (u *Upload) query(ctx context.Context) error {
	resp, err := u.c.send(ctx, "upload", u.name, request{method: http.MethodPut, url: u.uri, noAuth: true,
		header: http.Header{"Content-Range": {"bytes */" + strconv.FormatInt(u.size, 10)}}, body: []byte{}})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return u.answer(resp, u.size) // after a restart Google may have more than we know
}

// answer reads a session's answer: 308 with the bytes Google has, or 200/201 with the object.
func (u *Upload) answer(resp *http.Response, sentTo int64) error {
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated:
		ob, err := decodeObject(resp.Body)
		if err != nil {
			return err
		}
		if ob.Size != u.size {
			return final(fmt.Errorf("gcs: upload %q: the bucket stored %d bytes, %d sent", u.name, ob.Size, u.size))
		}
		if u.crc != nil && (!ob.HasCRC32C || ob.CRC32C != *u.crc) {
			return final(fmt.Errorf("gcs: upload %q: the bucket stored CRC32C %s, %s sent", u.name,
				EncodeCRC32C(ob.CRC32C), EncodeCRC32C(*u.crc)))
		}
		u.offset, u.done = u.size, &ob
		return nil
	case http.StatusPermanentRedirect:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBody))
		n := int64(0)
		if r := resp.Header.Get("Range"); r != "" {
			s, ok := strings.CutPrefix(r, "bytes=0-")
			last, err := strconv.ParseInt(s, 10, 64)
			if !ok || err != nil || last < -1 || last >= u.size {
				return final(fmt.Errorf("gcs: upload %q: invalid Range %q", u.name, r))
			}
			n = last + 1
		}
		if n > sentTo {
			return final(fmt.Errorf("gcs: upload %q: the bucket has %d bytes, only %d sent", u.name, n, sentTo))
		}
		u.offset = n
		return nil
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBody))
		return final(fmt.Errorf("gcs: upload %q: unexpected status %d", u.name, resp.StatusCode))
	}
}

// Send uploads the bytes from Offset to the end, read from r at their offsets, in chunks, and returns the object.
// A failed or stalled chunk is retried from what Google has (backoff restarts after each chunk that made progress).
// progress, when not nil, is called after each chunk with the number of bytes newly committed by Google (> 0).
// ErrNotFound: the session is gone; ErrPrecondition: the object's generation did not match at the end.
func (u *Upload) Send(ctx context.Context, r io.ReaderAt, progress func(n int64)) (Object, error) {
	if u.done != nil {
		return *u.done, nil
	}
	buf := make([]byte, min(u.c.o.ChunkSize, u.size))
	for u.done == nil {
		before := u.offset
		err := u.c.retry(ctx, idempotent, func(ctx context.Context, attempt int) error {
			if attempt > 0 {
				// where are we? (the last chunk may have arrived in part or whole)
				if err := u.query(ctx); err != nil {
					return err
				}
				if u.done != nil || u.offset > before {
					return nil // progress: count it and go on with fresh retries
				}
			}
			if err := u.sendChunk(ctx, r, buf); err != nil {
				return err
			}
			if u.done == nil && u.offset <= before {
				return errors.New("gcs: upload: the bucket kept none of the chunk")
			}
			return nil
		})
		if err != nil {
			return Object{}, err
		}
		// the bytes newly committed are buf[:u.offset-before]: the last chunk read, at before
		switch {
		case u.offset < before || u.hashed != before:
			u.hashOK = false
		case u.hashOK && u.offset > before:
			u.sum = crc32.Update(u.sum, castagnoli, buf[:u.offset-before])
			u.hashed = u.offset
		}
		if progress != nil && u.offset > before {
			progress(u.offset - before)
		}
	}
	if u.hashOK && u.hashed == u.size && u.done.HasCRC32C && u.done.CRC32C != u.sum {
		return Object{}, fmt.Errorf("gcs: upload %q: the bucket stored CRC32C %s, the bytes read had %s (did the"+
			" content change during the upload?)", u.name, EncodeCRC32C(u.done.CRC32C), EncodeCRC32C(u.sum))
	}
	return *u.done, nil
}

// sendChunk sends the chunk at Offset.
func (u *Upload) sendChunk(ctx context.Context, r io.ReaderAt, buf []byte) error {
	n := min(int64(len(buf)), u.size-u.offset)
	chunk := buf[:n]
	if n > 0 {
		m, err := r.ReadAt(chunk, u.offset)
		if int64(m) < n {
			if err == nil || errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return final(fmt.Errorf("gcs: upload %q: reading the content at %d: %w", u.name, u.offset, err))
		}
	}
	cr := "bytes */" + strconv.FormatInt(u.size, 10)
	if n > 0 {
		cr = fmt.Sprintf("bytes %d-%d/%d", u.offset, u.offset+n-1, u.size)
	}
	// a chunk that moves no byte for IdleTimeout is cut; a slow one isn't
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	body := &idleReader{data: chunk, idle: time.AfterFunc(u.c.o.IdleTimeout, cancel), d: u.c.o.IdleTimeout}
	defer body.idle.Stop()
	// the transport may read the body after Do returns; once closed here it can't, and buf may be used again
	defer body.Close()
	req, err := http.NewRequestWithContext(cctx, http.MethodPut, u.uri, body)
	if err != nil {
		return final(err)
	}
	req.ContentLength = n
	req.Header.Set("Content-Range", cr)
	req.GetBody = nil
	resp, err := u.c.do(cctx, "upload", u.name, req, true)
	if err != nil {
		if ctx.Err() == nil && cctx.Err() != nil {
			return fmt.Errorf("gcs: upload %q: no progress for %v", u.name, u.c.o.IdleTimeout)
		}
		return err
	}
	defer resp.Body.Close()
	return u.answer(resp, u.offset+n)
}

// idleReader is a chunk's body; each read pushes the idle timer back.
type idleReader struct {
	mu     sync.Mutex
	data   []byte
	off    int
	closed bool
	idle   *time.Timer
	d      time.Duration
}

var errBodyClosed = errors.New("gcs: chunk body closed")

func (b *idleReader) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return 0, errBodyClosed
	}
	if b.off >= len(b.data) {
		return 0, io.EOF
	}
	b.idle.Reset(b.d)
	n := copy(p, b.data[b.off:])
	b.off += n
	return n, nil
}

func (b *idleReader) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	return nil
}
