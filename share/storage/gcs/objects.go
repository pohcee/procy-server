// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package gcs

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Stat returns an object's metadata; ErrNotFound if there is none.
func (c *Client) Stat(ctx context.Context, name string) (Object, error) {
	if err := ValidName(name); err != nil {
		return Object{}, err
	}
	var j objectJSON
	rq := request{method: http.MethodGet, url: c.objectURL(name) + "?fields=" + objectFields}
	if err := c.call(ctx, "stat", name, rq, &j); err != nil {
		return Object{}, err
	}
	return j.object()
}

// listFields is the fields= value of a listing.
const listFields = "items(" + objectFields + "),prefixes,nextPageToken"

// listPage is one page of a listing.
type listPage struct {
	Items         []objectJSON `json:"items"`
	Prefixes      []string     `json:"prefixes"`
	NextPageToken string       `json:"nextPageToken"`
}

// parseListPage decodes one page; it keeps only valid entries under prefix and sorts nothing.
func parseListPage(b []byte, prefix string) (objs []Object, dirs []string, next string, err error) {
	var p listPage
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, nil, "", fmt.Errorf("%w: %v", errDecode, err)
	}
	if len(p.Items)+len(p.Prefixes) > maxListItems {
		return nil, nil, "", fmt.Errorf("%w: %d entries in one page", errDecode, len(p.Items)+len(p.Prefixes))
	}
	for i := range p.Items {
		if !strings.HasPrefix(p.Items[i].Name, prefix) || ValidName(p.Items[i].Name) != nil {
			continue
		}
		o, err := p.Items[i].object()
		if err != nil {
			return nil, nil, "", fmt.Errorf("%w: object %q: %v", errDecode, p.Items[i].Name, err)
		}
		objs = append(objs, o)
	}
	for _, d := range p.Prefixes {
		if len(d) > len(prefix) && strings.HasPrefix(d, prefix) && ValidName(d) == nil {
			dirs = append(dirs, d)
		}
	}
	return objs, dirs, p.NextPageToken, nil
}

// List calls obj for every object under prefix and, when delim is not "", dir for every common prefix (a "folder",
// ending in delim) - together in name order. It asks for 1000 entries a page with a restricted fields= parameter;
// each page is retried on its own. An error returned by obj or dir stops the listing and is returned.
func (c *Client) List(ctx context.Context, prefix, delim string, obj func(Object) error,
	dir func(prefix string) error,
) error {
	return c.list(ctx, prefix, delim, listFields, nil, obj, dir)
}

// softDeletedFields is the fields= value of a listing of soft-deleted objects.
const softDeletedFields = "items(" + objectFields + ",softDeleteTime,hardDeleteTime),nextPageToken"

// ListSoftDeleted calls obj for every soft-deleted object under prefix (deleted or overwritten while the bucket has
// a soft-delete policy, and not yet gone for good), in name order, a name's generations in the order the bucket
// gives them. The objects carry SoftDeleteTime and HardDeleteTime; Restore brings one back.
func (c *Client) ListSoftDeleted(ctx context.Context, prefix string, obj func(Object) error) error {
	return c.list(ctx, prefix, "", softDeletedFields, url.Values{"softDeleted": {"true"}}, obj, nil)
}

// sizeFields is the fields= value of PrefixSize's listing.
const sizeFields = "items(name,size),nextPageToken"

// PrefixSize returns the bytes and the number of the live objects under prefix ("" = the whole bucket), by listing
// them with only their names and sizes. Soft-deleted objects (billed until their hard-delete time) are not counted.
func (c *Client) PrefixSize(ctx context.Context, prefix string) (bytes, objects int64, err error) {
	err = c.list(ctx, prefix, "", sizeFields, nil, func(o Object) error {
		bytes += o.Size
		objects++
		return nil
	}, nil)
	if err != nil {
		return 0, 0, err
	}
	return bytes, objects, nil
}

// list is List with a fields= value and more query parameters.
func (c *Client) list(ctx context.Context, prefix, delim, fields string, extra url.Values, obj func(Object) error,
	dir func(prefix string) error,
) error {
	token := ""
	seen := map[string]bool{}
	for {
		q := url.Values{"prefix": {prefix}, "maxResults": {"1000"}, "fields": {fields}}
		for k, v := range extra {
			q[k] = v
		}
		if prefix == "" {
			q.Del("prefix")
		}
		if delim != "" {
			q.Set("delimiter", delim)
		}
		if token != "" {
			q.Set("pageToken", token)
		}
		rq := request{method: http.MethodGet, url: c.objectsURL() + "?" + q.Encode()}
		var objs []Object
		var dirs []string
		var next string
		err := c.retry(ctx, idempotent, func(ctx context.Context, _ int) error {
			resp, err := c.send(ctx, "list", prefix, rq)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(io.LimitReader(resp.Body, maxListJSON+1))
			if err != nil {
				return err
			}
			if len(b) > maxListJSON {
				return fmt.Errorf("%w: a page of more than %d bytes", errDecode, maxListJSON)
			}
			objs, dirs, next, err = parseListPage(b, prefix)
			return err
		})
		if err != nil {
			return err
		}
		// merge the page's objects and prefixes in name order (each is sorted by the API)
		i, j := 0, 0
		for i < len(objs) || j < len(dirs) {
			if j >= len(dirs) || i < len(objs) && objs[i].Name < dirs[j] {
				if obj != nil {
					if err := obj(objs[i]); err != nil {
						return err
					}
				}
				i++
				continue
			}
			if dir != nil && delim != "" {
				if err := dir(dirs[j]); err != nil {
					return err
				}
			}
			j++
		}
		if next == "" {
			return nil
		}
		if seen[next] || len(next) > 4096 {
			return fmt.Errorf("gcs: list %q: the bucket repeats a page token", prefix)
		}
		seen[next] = true
		token = next
	}
}

// Read returns bytes [off, off+n) of an object (n < 0: to its end). gen > 0 reads that generation, and ErrNotFound
// if it is gone; else the reader keeps to the generation of its first answer. A connection that breaks or stalls is
// resumed where it stopped. Reading the whole object checks its CRC32C at the end. Reading at or past the end gives
// an empty reader; n == 0 sends nothing.
func (c *Client) Read(ctx context.Context, name string, gen, off, n int64) (io.ReadCloser, error) {
	if err := ValidName(name); err != nil {
		return nil, err
	}
	if off < 0 {
		return nil, fmt.Errorf("gcs: read %q: negative offset", name)
	}
	if n == 0 {
		return io.NopCloser(strings.NewReader("")), nil
	}
	r := &reader{c: c, ctx: ctx, name: name, gen: gen, pos: off, end: -1, whole: off == 0 && n < 0}
	if n > 0 {
		r.end = off + n
	}
	err := c.retry(ctx, idempotent, func(context.Context, int) error { return r.open() })
	if err != nil {
		return nil, err
	}
	return r, nil
}

// reader streams an object, reopening at its position after a broken connection.
type reader struct {
	c      *Client
	ctx    context.Context
	name   string
	gen    int64
	pos    int64 // next byte
	end    int64 // -1: the object's end
	whole  bool  // from 0 to the end: check the CRC32C
	crc    uint32
	hasCRC bool
	sum    uint32
	body   io.ReadCloser
	cancel context.CancelFunc
	idle   *time.Timer
	done   bool
	opens  int // requests sent
	fails  int // broken connections since the last byte
}

// open sends the request for [pos, end).
func (r *reader) open() error {
	r.closeBody()
	q := url.Values{"alt": {"media"}}
	if r.gen > 0 {
		q.Set("generation", strconv.FormatInt(r.gen, 10))
	}
	h := http.Header{"Accept-Encoding": {"identity"}} // a decompressed answer has other bytes than were stored
	switch {
	case r.end >= 0:
		h.Set("Range", fmt.Sprintf("bytes=%d-%d", r.pos, r.end-1))
	case r.pos > 0:
		h.Set("Range", fmt.Sprintf("bytes=%d-", r.pos))
	}
	ctx, cancel := context.WithCancel(r.ctx)
	idle := time.AfterFunc(r.c.o.IdleTimeout, cancel)
	resp, err := r.c.send(ctx, "read", r.name, request{method: http.MethodGet,
		url: r.c.objectURL(r.name) + "?" + q.Encode(), header: h})
	if err != nil {
		idle.Stop()
		cancel()
		var ae *Error
		if errors.As(err, &ae) && ae.Status == http.StatusRequestedRangeNotSatisfiable {
			r.done = true // at or past the end
			return nil
		}
		return err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close()
		idle.Stop()
		cancel()
		return final(fmt.Errorf("gcs: read %q: unexpected status %d", r.name, resp.StatusCode))
	}
	if r.gen == 0 {
		if g, err := strconv.ParseInt(resp.Header.Get("X-Goog-Generation"), 10, 64); err == nil && g > 0 {
			r.gen = g // later pieces must be of the same content
		}
	}
	r.opens++
	if r.whole && r.opens == 1 {
		if s, ok := DecodeCRC32C(hashOf(resp.Header.Values("X-Goog-Hash"), "crc32c")); ok &&
			resp.Header.Get("X-Goog-Stored-Content-Encoding") != "gzip" {
			r.crc, r.hasCRC = s, true
		}
	}
	var body io.Reader = resp.Body
	if resp.StatusCode == http.StatusOK && r.pos > 0 {
		// the server sent the whole object (an emulator without ranges): skip to pos
		if _, err := io.CopyN(io.Discard, resp.Body, r.pos); err != nil {
			resp.Body.Close()
			idle.Stop()
			cancel()
			if errors.Is(err, io.EOF) {
				r.done = true
				return nil
			}
			return err
		}
	} else if resp.StatusCode == http.StatusPartialContent {
		if start, ok := rangeStart(resp.Header.Get("Content-Range")); !ok || start != r.pos {
			resp.Body.Close()
			idle.Stop()
			cancel()
			return fmt.Errorf("gcs: read %q: answer starts at %q, %d asked", r.name,
				resp.Header.Get("Content-Range"), r.pos)
		}
	}
	if r.end >= 0 {
		body = io.LimitReader(body, r.end-r.pos)
	}
	r.body = struct {
		io.Reader
		io.Closer
	}{body, resp.Body}
	r.cancel, r.idle = cancel, idle
	return nil
}

func rangeStart(cr string) (int64, bool) {
	s, ok := strings.CutPrefix(cr, "bytes ")
	if !ok {
		return 0, false
	}
	a, _, ok := strings.Cut(s, "-")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(a, 10, 64)
	return n, err == nil
}

func (r *reader) closeBody() {
	if r.body != nil {
		r.body.Close()
		r.body = nil
	}
	if r.idle != nil {
		r.idle.Stop()
	}
	if r.cancel != nil {
		r.cancel()
	}
}

func (r *reader) Read(p []byte) (int, error) {
	for {
		if r.done || r.end >= 0 && r.pos >= r.end {
			return 0, io.EOF
		}
		if r.body == nil {
			if err := r.c.retry(r.ctx, idempotent, func(context.Context, int) error { return r.open() }); err != nil {
				return 0, err
			}
			continue
		}
		n, err := r.body.Read(p)
		if n > 0 {
			r.idle.Reset(r.c.o.IdleTimeout)
			r.fails = 0
			r.pos += int64(n)
			if r.hasCRC {
				r.sum = crc32Update(r.sum, p[:n])
			}
			return n, nil
		}
		if err == io.EOF {
			r.closeBody()
			if r.end >= 0 && r.pos < r.end {
				// the object is shorter than asked: that is its end
				r.done = true
				return 0, io.EOF
			}
			r.done = true
			if r.hasCRC && r.sum != r.crc {
				return 0, fmt.Errorf("gcs: read %q: CRC32C %s, the bucket says %s", r.name, EncodeCRC32C(r.sum),
					EncodeCRC32C(r.crc))
			}
			return 0, io.EOF
		}
		if err != nil {
			r.closeBody()
			if r.ctx.Err() != nil {
				return 0, r.ctx.Err()
			}
			r.fails++
			if r.fails > r.c.o.Attempts {
				return 0, fmt.Errorf("gcs: read %q: %w", r.name, err)
			}
			if err := r.c.sleep(r.ctx, r.c.o.Backoff); err != nil {
				return 0, err
			}
			continue // reopen at pos
		}
	}
}

func (r *reader) Close() error {
	r.closeBody()
	r.done = true
	return nil
}

func crc32Update(sum uint32, p []byte) uint32 { return crc32.Update(sum, castagnoli, p) }

// PutOptions are the options of a write.
type PutOptions struct {
	// IfGenerationMatch: nil = no precondition; 0 = the object must not exist; else its generation must be this.
	IfGenerationMatch *int64
	// MTime is stored as metadata goog-reserved-file-mtime (Unix seconds); zero = not set.
	MTime time.Time
	// CRC32C of the content: sent so that Google checks what it receives. Put computes it when nil.
	CRC32C      *uint32
	ContentType string // default application/octet-stream
	// Metadata is more custom metadata.
	Metadata map[string]string
}

func (o PutOptions) resource(name string, sum *uint32) map[string]any {
	m := map[string]any{"name": name}
	ct := o.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	m["contentType"] = ct
	if sum != nil {
		m["crc32c"] = EncodeCRC32C(*sum)
	}
	md := map[string]string{}
	for k, v := range o.Metadata {
		md[k] = v
	}
	if !o.MTime.IsZero() {
		md[MTimeKey] = strconv.FormatInt(o.MTime.Unix(), 10)
	}
	if len(md) > 0 {
		m["metadata"] = md
	}
	return m
}

// Put writes an object in one request; the content (size bytes from r) is at most MaxPutSize. With a precondition
// the write is retried; a retry that finds a 412 looks whether the object is the one sent (an earlier attempt that
// succeeded) and returns it. Without a precondition, after a doubtful failure, the object is looked at and returned
// when it has this content, else the error is returned (the caller decides whether to write blindly again).
func (c *Client) Put(ctx context.Context, name string, r io.Reader, size int64, o PutOptions) (Object, error) {
	if err := ValidName(name); err != nil {
		return Object{}, err
	}
	if size < 0 || size > MaxPutSize {
		return Object{}, fmt.Errorf("gcs: put %q: size %d is not 0 to %d (use an upload)", name, size, MaxPutSize)
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		return Object{}, fmt.Errorf("gcs: put %q: reading the content: %w", name, err)
	}
	if n, _ := r.Read(make([]byte, 1)); n > 0 {
		return Object{}, fmt.Errorf("gcs: put %q: the content is longer than %d bytes", name, size)
	}
	sum := Checksum(data)
	if o.CRC32C != nil && *o.CRC32C != sum {
		return Object{}, fmt.Errorf("gcs: put %q: the content's CRC32C is %s, %s was given (did the file change?)",
			name, EncodeCRC32C(sum), EncodeCRC32C(*o.CRC32C))
	}
	meta, err := json.Marshal(o.resource(name, &sum))
	if err != nil {
		return Object{}, err
	}
	var body bytes.Buffer
	boundary := randomHex(16)
	mw := multipart.NewWriter(&body)
	if err := mw.SetBoundary(boundary); err != nil {
		return Object{}, err
	}
	pw, _ := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json; charset=UTF-8"}})
	_, _ = pw.Write(meta)
	ct := o.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	pw, _ = mw.CreatePart(textproto.MIMEHeader{"Content-Type": {ct}})
	_, _ = pw.Write(data)
	_ = mw.Close()

	q := url.Values{"uploadType": {"multipart"}, "fields": {objectFields}}
	genParam(q, o.IfGenerationMatch)
	rq := request{method: http.MethodPost, url: c.uploadURL() + "?" + q.Encode(), body: body.Bytes(),
		header: http.Header{"Content-Type": {"multipart/related; boundary=" + boundary},
			"X-Goog-Hash": {"crc32c=" + EncodeCRC32C(sum)}}}

	wantMeta, _ := o.resource(name, nil)["metadata"].(map[string]string)
	matches := func(ob Object) bool {
		if ob.Size != size || !ob.HasCRC32C || ob.CRC32C != sum {
			return false
		}
		for k, v := range wantMeta {
			if ob.Metadata[k] != v {
				return false
			}
		}
		return true
	}
	var out Object
	try := func(ctx context.Context, attempt int) error {
		resp, err := c.send(ctx, "put", name, rq)
		if attempt > 0 && errors.Is(err, ErrPrecondition) {
			// an earlier attempt may have written it
			ob, serr := c.Stat(ctx, name)
			switch {
			case serr == nil && matches(ob):
				out = ob
				return nil
			case serr != nil && !errors.Is(serr, ErrNotFound):
				return final(fmt.Errorf("gcs: put %q: can't tell whether an earlier attempt was written: %w",
					name, serr))
			}
			return final(err)
		}
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		ob, err := decodeObject(resp.Body)
		if err != nil {
			return err
		}
		if !matches(ob) {
			return final(fmt.Errorf("gcs: put %q: the bucket stored %d bytes with CRC32C %s, sent %d with %s",
				name, ob.Size, EncodeCRC32C(ob.CRC32C), size, EncodeCRC32C(sum)))
		}
		out = ob
		return nil
	}
	p := idempotent
	if o.IfGenerationMatch == nil {
		p = ifUnsent
	}
	err = c.retry(ctx, p, try)
	if err != nil && o.IfGenerationMatch == nil && retryable(err) && ctx.Err() == nil {
		// doubtful: did it land?
		if ob, serr := c.Stat(ctx, name); serr == nil && matches(ob) {
			return ob, nil
		}
	}
	return out, err
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Delete deletes an object; ErrNotFound if there is none, ErrPrecondition if ifGenerationMatch is given and is not
// its generation. With a precondition it is retried (a 404 after a lost answer is success); without one it is sent
// again only when the first attempt surely didn't arrive, and after a doubtful failure a 404 from Stat is success.
func (c *Client) Delete(ctx context.Context, name string, ifGenerationMatch *int64) error {
	if err := ValidName(name); err != nil {
		return err
	}
	q := url.Values{}
	genParam(q, ifGenerationMatch)
	u := c.objectURL(name)
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	rq := request{method: http.MethodDelete, url: u}
	p := idempotent
	if ifGenerationMatch == nil {
		p = ifUnsent
	}
	err := c.retry(ctx, p, func(ctx context.Context, attempt int) error {
		resp, err := c.send(ctx, "delete", name, rq)
		if err != nil {
			if attempt > 0 && errors.Is(err, ErrNotFound) {
				return nil // deleted by an earlier attempt whose answer was lost
			}
			return err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBody))
		return resp.Body.Close()
	})
	if err != nil && ifGenerationMatch == nil && retryable(err) && ctx.Err() == nil {
		if _, serr := c.Stat(ctx, name); errors.Is(serr, ErrNotFound) {
			return nil
		}
	}
	return err
}

// Copy copies src (generation srcGen, 0 = the live one) to dst in the bucket, server-side (objects.rewrite, called
// until done). The copy keeps the metadata, so the mtime too. ifDstGeneration as PutOptions.IfGenerationMatch. Without
// it the first call is sent again only when it surely didn't arrive, and after a doubtful failure Copy returns success
// when dst has src's content (as Put); later calls continue a rewrite token and are retried.
func (c *Client) Copy(ctx context.Context, src string, srcGen int64, dst string, ifDstGeneration *int64) (Object,
	error,
) {
	if err := ValidName(src); err != nil {
		return Object{}, err
	}
	if err := ValidName(dst); err != nil {
		return Object{}, err
	}
	base := c.objectURL(src) + "/rewriteTo/b/" + url.PathEscape(c.bucket) + "/o/" + url.PathEscape(dst)
	token := ""
	var lastDone int64 = -1
	for range 100000 {
		q := url.Values{"fields": {"done,rewriteToken,totalBytesRewritten,resource(" + objectFields + ")"}}
		if srcGen > 0 {
			q.Set("sourceGeneration", strconv.FormatInt(srcGen, 10))
		}
		genParam(q, ifDstGeneration)
		if token != "" {
			q.Set("rewriteToken", token)
		}
		var res struct {
			Done                bool       `json:"done"`
			RewriteToken        string     `json:"rewriteToken"`
			TotalBytesRewritten string     `json:"totalBytesRewritten"`
			Resource            objectJSON `json:"resource"`
		}
		p := idempotent
		if ifDstGeneration == nil && token == "" {
			p = ifUnsent
		}
		rq := request{method: http.MethodPost, url: base + "?" + q.Encode(), header: jsonHeader(), body: []byte("{}")}
		var landed *Object
		err := c.retry(ctx, p, func(ctx context.Context, attempt int) error {
			resp, err := c.send(ctx, "copy", dst, rq)
			if attempt > 0 && errors.Is(err, ErrPrecondition) {
				// an earlier attempt whose answer was lost may have made the copy
				ob, ok, cerr := c.copied(ctx, src, srcGen, dst)
				switch {
				case ok:
					landed = &ob
					return nil
				case cerr != nil:
					return final(fmt.Errorf("gcs: copy %q: can't tell whether an earlier attempt copied: %w",
						dst, cerr))
				}
				return final(err)
			}
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			return decodeJSON(resp.Body, maxObjectJSON, &res)
		})
		if err != nil && p == ifUnsent && retryable(err) && ctx.Err() == nil {
			// doubtful: did it land?
			if ob, ok, _ := c.copied(ctx, src, srcGen, dst); ok {
				return ob, nil
			}
		}
		if err != nil {
			return Object{}, err
		}
		if landed != nil {
			return *landed, nil
		}
		if res.Done {
			return res.Resource.object()
		}
		if res.RewriteToken == "" || len(res.RewriteToken) > 64<<10 {
			return Object{}, fmt.Errorf("gcs: copy %q: the bucket gave no rewrite token", dst)
		}
		n, _ := strconv.ParseInt(res.TotalBytesRewritten, 10, 64)
		if n < lastDone {
			return Object{}, fmt.Errorf("gcs: copy %q: the rewrite went backwards", dst)
		}
		lastDone, token = n, res.RewriteToken
	}
	return Object{}, fmt.Errorf("gcs: copy %q: too many rewrite calls", dst)
}

// copied says whether dst has the content and mtime of src (generation srcGen); err when that can't be told.
func (c *Client) copied(ctx context.Context, src string, srcGen int64, dst string) (Object, bool, error) {
	d, err := c.Stat(ctx, dst)
	if errors.Is(err, ErrNotFound) {
		return Object{}, false, nil
	}
	if err != nil {
		return Object{}, false, err
	}
	u := c.objectURL(src) + "?fields=" + objectFields
	if srcGen > 0 {
		u += "&generation=" + strconv.FormatInt(srcGen, 10)
	}
	var j objectJSON
	if err := c.call(ctx, "stat", src, request{method: http.MethodGet, url: u}, &j); err != nil {
		return Object{}, false, err
	}
	s, err := j.object()
	if err != nil {
		return Object{}, false, err
	}
	if s.Size != d.Size || !s.HasCRC32C || !d.HasCRC32C || s.CRC32C != d.CRC32C ||
		s.Metadata[MTimeKey] != d.Metadata[MTimeKey] {
		return Object{}, false, nil
	}
	return d, true, nil
}

// SetMTime sets metadata goog-reserved-file-mtime of the live generation (with ifMetagenerationMatch when metagen > 0)
// and returns the object. A retry that meets a 412 after an attempt whose answer was lost returns the object when it
// has the mtime.
func (c *Client) SetMTime(ctx context.Context, name string, metagen int64, mtime time.Time) (Object, error) {
	return c.SetMTimeIf(ctx, name, 0, metagen, mtime)
}

// SetMTimeIf is SetMTime that also requires the object's generation to be gen (ifGenerationMatch) when gen > 0, so
// that a time is never put on content someone else wrote meanwhile.
func (c *Client) SetMTimeIf(ctx context.Context, name string, gen, metagen int64, mtime time.Time) (Object, error) {
	if err := ValidName(name); err != nil {
		return Object{}, err
	}
	q := url.Values{"fields": {objectFields}}
	if gen > 0 {
		q.Set("ifGenerationMatch", strconv.FormatInt(gen, 10))
	}
	if metagen > 0 {
		q.Set("ifMetagenerationMatch", strconv.FormatInt(metagen, 10))
	}
	sec := strconv.FormatInt(mtime.Unix(), 10)
	body, _ := json.Marshal(map[string]any{"metadata": map[string]string{MTimeKey: sec}})
	rq := request{method: http.MethodPatch, url: c.objectURL(name) + "?" + q.Encode(), header: jsonHeader(), body: body}
	var out Object
	err := c.retry(ctx, idempotent, func(ctx context.Context, attempt int) error {
		resp, err := c.send(ctx, "patch", name, rq)
		if attempt > 0 && errors.Is(err, ErrPrecondition) {
			ob, serr := c.Stat(ctx, name)
			switch {
			case serr == nil && ob.Metadata[MTimeKey] == sec && ob.Metageneration == metagen+1 &&
				(gen <= 0 || ob.Generation == gen):
				out = ob
				return nil
			case serr != nil && !errors.Is(serr, ErrNotFound):
				return final(fmt.Errorf("gcs: patch %q: can't tell whether an earlier attempt was applied: %w",
					name, serr))
			}
			return final(err)
		}
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		out, err = decodeObject(resp.Body)
		return err
	})
	return out, err
}

// Restore brings back generation gen of the soft-deleted object name (see ListSoftDeleted) as its live object, with
// a new generation; a live object of that name is replaced (and soft-deleted in turn). ErrNotFound when there is no
// such soft-deleted generation. The token needs storage.objects.restore (roles/storage.objectUser or objectAdmin).
// The soft-deleted generation and the live object are read first; the restore is sent with ifGenerationMatch of the
// live generation (0: none), so a retry after a lost answer can never restore twice, and a retry's 404 or 412 is
// success when the live object is a newer one with the restored content. A second Restore call after one that
// succeeded may answer ErrNotFound (the generation is no longer soft-deleted).
func (c *Client) Restore(ctx context.Context, name string, gen int64) (Object, error) {
	return c.restore(ctx, name, gen, false)
}

// RestoreIfAbsent is Restore that never replaces a live object: the restore is sent with ifGenerationMatch=0, so it
// fails with ErrPrecondition when an object of that name exists (atomically, whoever wrote it meanwhile). A retry's
// 404 or 412 is success when the live object is the restored content, as with Restore.
func (c *Client) RestoreIfAbsent(ctx context.Context, name string, gen int64) (Object, error) {
	return c.restore(ctx, name, gen, true)
}

func (c *Client) restore(ctx context.Context, name string, gen int64, ifAbsent bool) (Object, error) {
	if err := ValidName(name); err != nil {
		return Object{}, err
	}
	if gen <= 0 {
		return Object{}, fmt.Errorf("gcs: restore %q: a generation is needed", name)
	}
	g := strconv.FormatInt(gen, 10)
	// what is restored, to recognize it after a lost answer
	var sj objectJSON
	if err := c.call(ctx, "stat", name, request{method: http.MethodGet, url: c.objectURL(name) + "?" +
		url.Values{"softDeleted": {"true"}, "generation": {g}, "fields": {objectFields}}.Encode()},
		&sj); err != nil {
		return Object{}, err
	}
	soft, err := sj.object()
	if err != nil {
		return Object{}, fmt.Errorf("gcs: restore %q: %w: %v", name, errDecode, err)
	}
	var live int64
	if !ifAbsent {
		switch lo, err := c.Stat(ctx, name); {
		case err == nil:
			live = lo.Generation
		case !errors.Is(err, ErrNotFound):
			return Object{}, err
		}
	}
	restored := func(ctx context.Context) (Object, bool, error) {
		o, err := c.Stat(ctx, name)
		if errors.Is(err, ErrNotFound) {
			return Object{}, false, nil
		}
		if err != nil {
			return Object{}, false, err
		}
		return o, o.Generation > gen && o.Generation > live && o.Size == soft.Size && o.HasCRC32C == soft.HasCRC32C &&
			o.CRC32C == soft.CRC32C && o.Metadata[MTimeKey] == soft.Metadata[MTimeKey], nil
	}
	rq := request{method: http.MethodPost, url: c.objectURL(name) + "/restore?" +
		url.Values{"generation": {g}, "ifGenerationMatch": {strconv.FormatInt(live, 10)},
			"fields": {objectFields}}.Encode(), header: jsonHeader(), body: []byte("{}")}
	var out Object
	// sent again after any retryable failure: the precondition makes a second restore fail with 412
	err = c.retry(ctx, idempotent, func(ctx context.Context, attempt int) error {
		resp, err := c.send(ctx, "restore", name, rq)
		if attempt > 0 && (errors.Is(err, ErrNotFound) || errors.Is(err, ErrPrecondition)) {
			if o, ok, serr := restored(ctx); serr == nil && ok {
				out = o
				return nil
			}
			return final(err)
		}
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		out, err = decodeObject(resp.Body)
		return err
	})
	if err != nil && retryable(err) && ctx.Err() == nil {
		// doubtful: did it land?
		if o, ok, serr := restored(ctx); serr == nil && ok {
			return o, nil
		}
	}
	return out, err
}

// SoftDeleteDays returns the bucket's soft-delete retention in days (rounded down, at least 1 when on); 0 = off.
func (c *Client) SoftDeleteDays(ctx context.Context) (int, error) {
	var b struct {
		SoftDeletePolicy *struct {
			RetentionDurationSeconds string `json:"retentionDurationSeconds"`
		} `json:"softDeletePolicy"`
	}
	rq := request{method: http.MethodGet,
		url: c.endpoint.String() + "/storage/v1/b/" + url.PathEscape(c.bucket) + "?fields=softDeletePolicy"}
	if err := c.call(ctx, "bucket", "", rq, &b); err != nil {
		return 0, err
	}
	if b.SoftDeletePolicy == nil || b.SoftDeletePolicy.RetentionDurationSeconds == "" {
		return 0, nil
	}
	s, err := strconv.ParseInt(b.SoftDeletePolicy.RetentionDurationSeconds, 10, 64)
	if err != nil || s < 0 {
		return 0, fmt.Errorf("gcs: bucket: %w: retention %q", errDecode, b.SoftDeletePolicy.RetentionDurationSeconds)
	}
	if s == 0 {
		return 0, nil
	}
	return int(max(s/86400, 1)), nil
}
