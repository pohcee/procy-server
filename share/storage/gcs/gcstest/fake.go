// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

// Package gcstest is an in-memory fake of the parts of the Google Cloud Storage JSON API that package gcs uses, with
// Google's OAuth2 token endpoint, its STS (for gcs.Downscope) and a metadata server, for tests.
//
// It keeps one bucket: objects with generations (increasing with every write), metagenerations, custom metadata and
// CRC32C; preconditions (412); ranged reads; listings with prefixes, delimiters and pages; multipart and resumable
// uploads (308 with Range); rewrite; metadata patches; the bucket's soft-delete policy, with soft-deleted objects
// (kept on delete and overwrite while the policy is on), their listing and restore. Faults are injected with Fail
// and CutUpload; Calls counts requests by operation. Tokens made by its STS (or ScopedToken) are held to their access
// boundary (one or more rules); an add-only rule adds and reads objects but can't replace or delete them.
package gcstest

import (
	"bytes"
	"crypto"
	"crypto/md5" //nolint:gosec // the API's md5Hash
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pohcee/procy-server/share/storage/gcs"
)

// Operations, as Fail and Calls name them.
const (
	OpStat     = "stat"     // GET of an object's metadata
	OpList     = "list"     // objects.list
	OpRead     = "read"     // GET alt=media
	OpPut      = "put"      // uploadType=multipart or media
	OpStart    = "start"    // uploadType=resumable: opening a session
	OpChunk    = "chunk"    // PUT to a session: a chunk or a status query
	OpDelete   = "delete"   // objects.delete
	OpCopy     = "copy"     // objects.rewrite
	OpPatch    = "patch"    // objects.patch
	OpBucket   = "bucket"   // buckets.get
	OpRestore  = "restore"  // objects.restore
	OpToken    = "token"    // the OAuth2 token endpoint
	OpSTS      = "sts"      // the STS token exchange
	OpMetadata = "metadata" // the metadata server's token
)

// DefaultBucket is the bucket of a Fake made by New.
const DefaultBucket = "example-bucket"

const maxBody = 64 << 20

type object struct {
	data        []byte
	gen         int64
	metagen     int64
	updated     time.Time
	created     time.Time
	metadata    map[string]string
	contentType string
}

type session struct {
	mu          sync.Mutex // held by the request using the session
	name        string
	size        int64 // -1: not known yet
	data        []byte
	metadata    map[string]string
	contentType string
	ifGen       *int64
	crc         *uint32
	addOnly     bool   // opened with an add-only token: it may not replace an object
	done        []byte // the final object's JSON
}

// boundary is a downscoped token's rules; it may do what any of them allows.
type boundary []gcs.Rule

// allows says whether a rule covers name (or, for a listing, the listed prefix), for writing when write.
func (b boundary) allows(name string, write bool) bool {
	for _, r := range b {
		if strings.HasPrefix(name, r.Prefix) && (r.Write || !write) {
			return true
		}
	}
	return false
}

// addOnly says whether the rules let name be added but not replaced or deleted: an AddOnly write rule covers it and
// no other write rule does.
func (b boundary) addOnly(name string) bool {
	add := false
	for _, r := range b {
		if !r.Write || !strings.HasPrefix(name, r.Prefix) {
			continue
		}
		if !r.AddOnly {
			return false
		}
		add = true
	}
	return add
}

// errAddOnly is the answer to a token that may only add objects, asked to replace or delete one.
var errAddOnly = &apiErr{http.StatusForbidden, "the token may add objects but not replace or delete them"}

// softObject is a soft-deleted generation.
type softObject struct {
	name          string
	o             *object
	deleted, hard time.Time
}

// Fake is a fake GCS server. Its methods are safe for concurrent use.
type Fake struct {
	URL    string
	Bucket string

	srv *httptest.Server

	mu        sync.Mutex
	objects   map[string]*object
	soft      []softObject
	gen       int64
	now       func() time.Time
	softDel   int64
	labels    map[string]string
	fails     map[string][]int
	cut       int64
	cutRead   int64
	lose      map[string]int
	calls     map[string]int
	queries   map[string]url.Values
	sessions  map[string]*session
	pageSize  int
	rewriteN  int64
	rewrites  map[string]int64
	required  map[string]bool   // tokens accepted; empty = any or none
	issued    map[string]bool   // tokens the fake made
	scopes    map[string]string // scope of tokens made from a service-account key
	scoped    map[string]boundary
	stsReqs   []url.Values
	saKey     *rsa.PrivateKey
	refresh   string
	tokenSeq  int
	metaToken string
}

// New starts a fake with bucket DefaultBucket; it stops when the test ends.
func New(t testing.TB) *Fake {
	f := &Fake{Bucket: DefaultBucket, objects: map[string]*object{}, gen: 1_700_000_000_000_000,
		now:   func() time.Time { return time.Now().UTC().Truncate(time.Millisecond) },
		fails: map[string][]int{}, cut: -1, cutRead: -1, lose: map[string]int{}, calls: map[string]int{}, queries: map[string]url.Values{},
		sessions: map[string]*session{}, pageSize: 1000, rewrites: map[string]int64{}, required: map[string]bool{},
		issued: map[string]bool{}, scopes: map[string]string{}, scoped: map[string]boundary{}, metaToken: "fake-metadata-token"}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	f.URL = f.srv.URL
	t.Cleanup(f.srv.Close)
	return f
}

// Options are client options for this fake: its endpoint and bucket, fast retries (1 ms backoff), 256 KiB chunks.
func (f *Fake) Options() gcs.Options {
	return gcs.Options{Bucket: f.Bucket, Endpoint: f.URL, Attempts: 6, Backoff: time.Millisecond,
		ChunkSize: 256 << 10, IdleTimeout: 10 * time.Second}
}

// Client returns a client of this fake with Options.
func (f *Fake) Client(t testing.TB) *gcs.Client {
	c, err := gcs.New(f.Options())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// UseForAuth points gcs.OAuthTokenURL, gcs.STSURL and $GCE_METADATA_HOST at this fake until the test ends. Tests
// using it must not run in parallel.
func (f *Fake) UseForAuth(t testing.TB) {
	oauth, sts := gcs.OAuthTokenURL, gcs.STSURL
	gcs.OAuthTokenURL, gcs.STSURL = f.URL+"/oauth2/token", f.URL+"/sts/v1/token"
	t.Cleanup(func() { gcs.OAuthTokenURL, gcs.STSURL = oauth, sts })
	if tt, ok := t.(interface{ Setenv(k, v string) }); ok {
		tt.Setenv("GCE_METADATA_HOST", strings.TrimPrefix(f.URL, "http://"))
	}
}

// --- control

// Fail makes the next n requests of op answer status (0: drop the connection without an answer).
func (f *Fake) Fail(op string, n int, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for range n {
		f.fails[op] = append(f.fails[op], status)
	}
}

// CutUpload makes the next upload chunk drop its connection after receiving after bytes of it; the fake keeps what
// it received rounded down to 256 KiB, as Google may.
func (f *Fake) CutUpload(after int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cut = after
}

// LoseAnswer makes the next n requests of op take effect and then drop the connection without an answer, as when an
// answer is lost on the way back.
func (f *Fake) LoseAnswer(op string, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lose[op] += n
}

// CutRead makes the next download drop its connection after sending after bytes of the content.
func (f *Fake) CutRead(after int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cutRead = after
}

// Calls is how many requests of op arrived (failed ones included).
func (f *Fake) Calls(op string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[op]
}

// LastQuery is the query of the last request of op.
func (f *Fake) LastQuery(op string) url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.queries[op]
}

// SetLabels sets the bucket's labels.
func (f *Fake) SetLabels(labels map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.labels = maps(labels)
}

// SetSoftDeleteDays sets the bucket's soft-delete retention (0 = off).
func (f *Fake) SetSoftDeleteDays(days int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.softDel = int64(days) * 86400
}

// SetPageSize caps the entries of a listing page (default 1000).
func (f *Fake) SetPageSize(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pageSize = max(n, 1)
}

// SetRewriteChunk makes a rewrite copy n bytes per call (0: all at once), so that callers loop on rewriteToken.
func (f *Fake) SetRewriteChunk(n int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rewriteN = n
}

// SetNow sets the clock of updated times.
func (f *Fake) SetNow(now func() time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = now
}

// RequireToken makes requests need one of tokens (or a token the fake made) as Bearer.
func (f *Fake) RequireToken(tokens ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range tokens {
		f.required[t] = true
	}
}

// ExpireUploads forgets every open upload session: later requests to them get 404.
func (f *Fake) ExpireUploads() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.sessions)
}

// OpenUploads is the number of sessions not completed.
func (f *Fake) OpenUploads() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, s := range f.sessions {
		if s.done == nil {
			n++
		}
	}
	return n
}

// STSRequests are the forms of the STS exchanges received.
func (f *Fake) STSRequests() []url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.stsReqs)
}

// Boundary is the access boundary of a token made by the fake's STS with one rule (its first rule otherwise).
func (f *Fake) Boundary(token string) (prefix string, write, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.scoped[token]
	if !ok || len(b) == 0 {
		return "", false, false
	}
	return b[0].Prefix, b[0].Write, true
}

// Rules are the rules of a token made by the fake's STS, in the order asked.
func (f *Fake) Rules(token string) ([]gcs.Rule, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.scoped[token]
	return slices.Clone([]gcs.Rule(b)), ok
}

// ScopedToken makes a token held to rules, as the fake's STS would make it (for tests that don't exchange one).
func (f *Fake) ScopedToken(rules ...gcs.Rule) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.issue("fake-downscoped")
	f.scoped[t] = slices.Clone(rules)
	return t
}

// SoftDeleted are the names of the soft-deleted objects not yet gone for good, sorted, a name once per generation.
func (f *Fake) SoftDeleted() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.expireSoft()
	var out []string
	for _, so := range f.soft {
		out = append(out, so.name)
	}
	sort.Strings(out)
	return out
}

// --- soft delete (f.mu held)

// set makes o the live object of name; the one it replaces is soft-deleted.
func (f *Fake) set(name string, o *object) {
	f.retire(name)
	f.objects[name] = o
}

// retire removes the live object of name, soft-deleting it while the bucket's policy is on.
func (f *Fake) retire(name string) {
	o, ok := f.objects[name]
	if !ok {
		return
	}
	delete(f.objects, name)
	if f.softDel > 0 {
		now := f.now()
		f.soft = append(f.soft, softObject{name: name, o: o, deleted: now,
			hard: now.Add(time.Duration(f.softDel) * time.Second)})
	}
}

// expireSoft forgets soft-deleted objects past their hard-delete time.
func (f *Fake) expireSoft() {
	now := f.now()
	f.soft = slices.DeleteFunc(f.soft, func(so softObject) bool { return !now.Before(so.hard) })
}

// findSoft returns the index of the soft-deleted generation gen of name, or -1.
func (f *Fake) findSoft(name string, gen int64) int {
	f.expireSoft()
	return slices.IndexFunc(f.soft, func(so softObject) bool { return so.name == name && so.o.gen == gen })
}

func (f *Fake) softJSON(so softObject) map[string]any {
	j := f.objectJSON(so.name, so.o)
	j["softDeleteTime"] = so.deleted.Format(time.RFC3339Nano)
	j["hardDeleteTime"] = so.hard.Format(time.RFC3339Nano)
	return j
}

// --- objects, directly

func (f *Fake) newGen() int64 {
	f.gen++
	return f.gen
}

// PutObject stores an object directly (as another program writing the bucket would) and returns it. A non-zero
// mtime is stored as goog-reserved-file-mtime.
func (f *Fake) PutObject(name string, data []byte, mtime time.Time) gcs.Object {
	f.mu.Lock()
	defer f.mu.Unlock()
	md := map[string]string{}
	if !mtime.IsZero() {
		md[gcs.MTimeKey] = strconv.FormatInt(mtime.Unix(), 10)
	}
	now := f.now()
	o := &object{data: slices.Clone(data), gen: f.newGen(), metagen: 1, updated: now, created: now, metadata: md,
		contentType: "application/octet-stream"}
	f.set(name, o)
	return f.toObject(name, o)
}

// Object returns an object's content and metadata.
func (f *Fake) Object(name string) ([]byte, gcs.Object, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.objects[name]
	if !ok {
		return nil, gcs.Object{}, false
	}
	return slices.Clone(o.data), f.toObject(name, o), true
}

// Names are the objects' names, sorted.
func (f *Fake) Names() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := make([]string, 0, len(f.objects))
	for n := range f.objects {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// DeleteObject deletes an object directly (soft-deleting it while the bucket's policy is on); false if there was
// none.
func (f *Fake) DeleteObject(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.objects[name]
	f.retire(name)
	return ok
}

func (f *Fake) toObject(name string, o *object) gcs.Object {
	sum := gcs.Checksum(o.data)
	ob := gcs.Object{Name: name, Size: int64(len(o.data)), CRC32C: sum, HasCRC32C: true, Generation: o.gen,
		Metageneration: o.metagen, Updated: o.updated, MTime: o.updated, Metadata: maps(o.metadata)}
	if s, ok := o.metadata[gcs.MTimeKey]; ok {
		if sec, err := strconv.ParseInt(s, 10, 64); err == nil {
			ob.MTime = time.Unix(sec, 0).UTC()
		}
	}
	return ob
}

func maps(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (f *Fake) objectJSON(name string, o *object) map[string]any {
	md5sum := md5.Sum(o.data) //nolint:gosec // the API's md5Hash
	j := map[string]any{
		"kind": "storage#object", "id": f.Bucket + "/" + name + "/" + strconv.FormatInt(o.gen, 10),
		"name": name, "bucket": f.Bucket, "size": strconv.Itoa(len(o.data)),
		"crc32c": gcs.EncodeCRC32C(gcs.Checksum(o.data)), "md5Hash": base64.StdEncoding.EncodeToString(md5sum[:]),
		"generation": strconv.FormatInt(o.gen, 10), "metageneration": strconv.FormatInt(o.metagen, 10),
		"contentType": o.contentType, "updated": o.updated.Format(time.RFC3339Nano),
		"timeCreated": o.created.Format(time.RFC3339Nano),
	}
	if len(o.metadata) > 0 {
		j["metadata"] = o.metadata
	}
	return j
}

// --- serving

type apiErr struct {
	status int
	msg    string
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": status, "message": msg,
		"errors": []map[string]string{{"message": msg}}}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func drop(w http.ResponseWriter) {
	if hj, ok := w.(http.Hijacker); ok {
		if c, _, err := hj.Hijack(); err == nil {
			_ = c.Close()
			return
		}
	}
	panic(http.ErrAbortHandler)
}

// route names the operation of a request and the object names in its path.
func (f *Fake) route(r *http.Request) (op string, names []string, bucketOK bool) {
	p := r.URL.EscapedPath()
	seg := strings.Split(strings.TrimPrefix(p, "/"), "/")
	un := func(s string) string {
		v, err := url.PathUnescape(s)
		if err != nil {
			return "\x00invalid"
		}
		return v
	}
	q := r.URL.Query()
	switch {
	case p == "/oauth2/token":
		return OpToken, nil, true
	case p == "/sts/v1/token":
		return OpSTS, nil, true
	case p == "/computeMetadata/v1/instance/service-accounts/default/token":
		return OpMetadata, nil, true
	case len(seg) == 6 && seg[0] == "upload" && seg[1] == "storage" && seg[2] == "v1" && seg[3] == "b" && seg[5] == "o":
		ok := un(seg[4]) == f.Bucket
		switch {
		case r.Method == http.MethodPut && q.Get("upload_id") != "":
			return OpChunk, nil, ok
		case r.Method == http.MethodPost && q.Get("uploadType") == "resumable":
			return OpStart, nil, ok
		case r.Method == http.MethodPost:
			return OpPut, nil, ok
		}
	case len(seg) >= 4 && seg[0] == "storage" && seg[1] == "v1" && seg[2] == "b":
		return f.routeJSON(r, seg, un)
	}
	return "", nil, false
}

// routeJSON is route for the JSON API (/storage/v1/b/...).
func (f *Fake) routeJSON(r *http.Request, seg []string, un func(string) string) (op string, names []string,
	bucketOK bool,
) {
	q := r.URL.Query()
	ok := un(seg[3]) == f.Bucket
	switch {
	case len(seg) == 4 && r.Method == http.MethodGet:
		return OpBucket, nil, ok
	case len(seg) == 5 && seg[4] == "o" && r.Method == http.MethodGet:
		return OpList, nil, ok
	case len(seg) == 6 && seg[4] == "o":
		name := un(seg[5])
		switch r.Method {
		case http.MethodGet:
			if q.Get("alt") == "media" {
				return OpRead, []string{name}, ok
			}
			return OpStat, []string{name}, ok
		case http.MethodDelete:
			return OpDelete, []string{name}, ok
		case http.MethodPatch:
			return OpPatch, []string{name}, ok
		}
	case len(seg) == 7 && seg[4] == "o" && seg[6] == "restore" && r.Method == http.MethodPost:
		return OpRestore, []string{un(seg[5])}, ok
	case len(seg) == 11 && seg[4] == "o" && seg[6] == "rewriteTo" && seg[7] == "b" && seg[9] == "o" &&
		r.Method == http.MethodPost:
		return OpCopy, []string{un(seg[5]), un(seg[10])}, ok && un(seg[8]) == f.Bucket
	}
	return "", nil, false
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	op, names, bucketOK := f.route(r)
	if op == "" {
		writeErr(w, http.StatusNotFound, "Not Found: "+r.Method+" "+r.URL.Path)
		return
	}
	f.mu.Lock()
	f.calls[op]++
	f.queries[op] = r.URL.Query()
	var fail = -1
	if q := f.fails[op]; len(q) > 0 {
		fail, f.fails[op] = q[0], q[1:]
	}
	lose := fail < 0 && f.lose[op] > 0
	if lose {
		f.lose[op]--
	}
	f.mu.Unlock()
	if lose {
		f.serveOp(&lostWriter{h: http.Header{}}, r, op, names, bucketOK)
		drop(w)
		return
	}
	switch {
	case fail == 0:
		drop(w)
		return
	case fail > 0:
		writeErr(w, fail, "injected "+http.StatusText(fail))
		return
	}
	f.serveOp(w, r, op, names, bucketOK)
}

// lostWriter swallows an answer.
type lostWriter struct{ h http.Header }

func (l *lostWriter) Header() http.Header         { return l.h }
func (l *lostWriter) Write(b []byte) (int, error) { return len(b), nil }
func (l *lostWriter) WriteHeader(int)             {}

func (f *Fake) serveOp(w http.ResponseWriter, r *http.Request, op string, names []string, bucketOK bool) {
	switch op {
	case OpToken:
		f.serveToken(w, r)
		return
	case OpSTS:
		f.serveSTS(w, r)
		return
	case OpMetadata:
		f.serveMetadata(w, r)
		return
	}
	if !bucketOK {
		writeErr(w, http.StatusNotFound, "The specified bucket does not exist.")
		return
	}
	for _, n := range names {
		if err := gcs.ValidName(n); err != nil {
			writeErr(w, http.StatusBadRequest, "Invalid object name")
			return
		}
	}
	if op != OpChunk { // a session URI is its own authority
		write := op == OpPut || op == OpStart || op == OpDelete || op == OpCopy || op == OpPatch || op == OpRestore
		if e := f.authorize(r, op, names, write); e != nil {
			writeErr(w, e.status, e.msg)
			return
		}
	}
	switch op {
	case OpStat:
		f.serveStat(w, r, names[0])
	case OpRead:
		f.serveRead(w, r, names[0])
	case OpList:
		f.serveList(w, r)
	case OpPut:
		f.servePut(w, r)
	case OpStart:
		f.serveStart(w, r)
	case OpChunk:
		f.serveChunk(w, r)
	case OpDelete:
		f.serveDelete(w, r, names[0])
	case OpCopy:
		f.serveCopy(w, r, names[0], names[1])
	case OpPatch:
		f.servePatch(w, r, names[0])
	case OpRestore:
		f.serveRestore(w, r, names[0])
	case OpBucket:
		f.mu.Lock()
		s, labels := f.softDel, maps(f.labels)
		f.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"kind": "storage#bucket", "name": f.Bucket, "labels": labels,
			"softDeletePolicy": map[string]string{"retentionDurationSeconds": strconv.FormatInt(s, 10)}})
	}
}

// authorize checks the Bearer token: one of RequireToken's or the fake's own when any is required; a token of the
// fake's STS is held to its boundary.
func (f *Fake) authorize(r *http.Request, op string, names []string, write bool) *apiErr {
	tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.required) > 0 && !f.required[tok] && !f.issued[tok] {
		return &apiErr{http.StatusUnauthorized, "Invalid Credentials"}
	}
	b, ok := f.scoped[tok]
	if !ok {
		return nil
	}
	if write && !slices.ContainsFunc(b, func(r gcs.Rule) bool { return r.Write }) {
		return &apiErr{http.StatusForbidden, "the token may not write"}
	}
	switch op {
	case OpBucket:
		return &apiErr{http.StatusForbidden, "the token may not read the bucket"}
	case OpList:
		if !b.allows(r.URL.Query().Get("prefix"), false) {
			return &apiErr{http.StatusForbidden, "the token may not list outside its prefixes"}
		}
		return nil
	case OpStart, OpPut:
		// the name is in the body; checked when stored
		return nil
	case OpCopy:
		// read the source, write the destination
		if !b.allows(names[0], false) || !b.allows(names[1], true) {
			return &apiErr{http.StatusForbidden, "the token may not copy " + names[0] + " to " + names[1]}
		}
		if b.addOnly(names[1]) && f.objects[names[1]] != nil {
			return errAddOnly
		}
		return nil
	case OpDelete, OpPatch, OpRestore:
		if b.addOnly(names[0]) {
			return errAddOnly
		}
	}
	for _, n := range names {
		if !b.allows(n, write) {
			return &apiErr{http.StatusForbidden, "the token may not use " + n}
		}
	}
	return nil
}

// allowedName checks a name of an upload against the boundary of the request's token.
func (f *Fake) allowedName(r *http.Request, name string) bool {
	tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.scoped[tok]
	return !ok || b.allows(name, true)
}

// addOnlyName says whether the request's token may add name but not replace it.
func (f *Fake) addOnlyName(r *http.Request, name string) bool {
	tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.scoped[tok]
	return ok && b.addOnly(name)
}

func parseGen(q url.Values, key string) (*int64, bool) {
	s := q.Get(key)
	if s == "" {
		return nil, true
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return nil, false
	}
	return &n, true
}

// precondition checks ifGenerationMatch / ifMetagenerationMatch against o (nil: none).
func precondition(q url.Values, o *object) *apiErr {
	g, ok := parseGen(q, "ifGenerationMatch")
	if !ok {
		return &apiErr{http.StatusBadRequest, "Invalid ifGenerationMatch"}
	}
	if g != nil {
		cur := int64(0)
		if o != nil {
			cur = o.gen
		}
		if *g != cur {
			return &apiErr{http.StatusPreconditionFailed, "At least one of the pre-conditions you specified did not hold."}
		}
	}
	m, ok := parseGen(q, "ifMetagenerationMatch")
	if !ok {
		return &apiErr{http.StatusBadRequest, "Invalid ifMetagenerationMatch"}
	}
	if m != nil && (o == nil || *m != o.metagen) {
		return &apiErr{http.StatusPreconditionFailed, "At least one of the pre-conditions you specified did not hold."}
	}
	return nil
}

// lookup returns the live object, or nil, honoring a generation parameter (and softDeleted=true, which needs one).
func (f *Fake) lookup(q url.Values, name string) (*object, *apiErr) {
	o := f.objects[name]
	g, ok := parseGen(q, "generation")
	if !ok {
		return nil, &apiErr{http.StatusBadRequest, "Invalid generation"}
	}
	if q.Get("softDeleted") == "true" {
		if g == nil {
			return nil, &apiErr{http.StatusBadRequest, "A generation is required with softDeleted"}
		}
		if i := f.findSoft(name, *g); i >= 0 {
			return f.soft[i].o, nil
		}
		return nil, &apiErr{http.StatusNotFound, "No such object: " + f.Bucket + "/" + name}
	}
	if o == nil || g != nil && *g != o.gen {
		return nil, &apiErr{http.StatusNotFound, "No such object: " + f.Bucket + "/" + name}
	}
	return o, nil
}

func (f *Fake) serveStat(w http.ResponseWriter, r *http.Request, name string) {
	f.mu.Lock()
	q := r.URL.Query()
	o, e := f.lookup(q, name)
	var j map[string]any
	if e == nil {
		j = f.objectJSON(name, o)
		if q.Get("softDeleted") == "true" {
			for _, so := range f.soft {
				if so.o == o {
					j = f.softJSON(so)
				}
			}
		}
	}
	f.mu.Unlock()
	if e != nil {
		writeErr(w, e.status, e.msg)
		return
	}
	writeJSON(w, http.StatusOK, j)
}

func (f *Fake) serveRead(w http.ResponseWriter, r *http.Request, name string) {
	f.mu.Lock()
	o, e := f.lookup(r.URL.Query(), name)
	var data []byte
	var gen, metagen int64
	if e == nil {
		data, gen, metagen = o.data, o.gen, o.metagen
	}
	f.mu.Unlock()
	if e != nil {
		writeErr(w, e.status, e.msg)
		return
	}
	size := int64(len(data))
	md5sum := md5.Sum(data) //nolint:gosec // the API's md5Hash
	h := w.Header()
	h.Set("X-Goog-Generation", strconv.FormatInt(gen, 10))
	h.Set("X-Goog-Metageneration", strconv.FormatInt(metagen, 10))
	h.Set("X-Goog-Stored-Content-Length", strconv.FormatInt(size, 10))
	h.Set("X-Goog-Stored-Content-Encoding", "identity")
	h.Add("X-Goog-Hash", "crc32c="+gcs.EncodeCRC32C(gcs.Checksum(data)))
	h.Add("X-Goog-Hash", "md5="+base64.StdEncoding.EncodeToString(md5sum[:]))
	h.Set("Content-Type", "application/octet-stream")
	f.mu.Lock()
	cut := f.cutRead
	f.cutRead = -1
	f.mu.Unlock()
	if cut >= 0 {
		// announce everything, send part, and go
		defer drop(w)
		write := func(status int, b []byte) {
			h.Set("Content-Length", strconv.Itoa(len(b)))
			w.WriteHeader(status)
			_, _ = w.Write(b[:min(int64(len(b)), cut)])
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
		}
		if spec, ok := strings.CutPrefix(r.Header.Get("Range"), "bytes="); ok {
			a, _, _ := strings.Cut(spec, "-")
			start, _ := strconv.ParseInt(a, 10, 64)
			start = min(max(start, 0), size)
			h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, size-1, size))
			write(http.StatusPartialContent, data[start:])
			return
		}
		write(http.StatusOK, data)
		return
	}
	rg := r.Header.Get("Range")
	if rg == "" {
		h.Set("Content-Length", strconv.FormatInt(size, 10))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
	spec, ok := strings.CutPrefix(rg, "bytes=")
	a, b, ok2 := strings.Cut(spec, "-")
	start, err := strconv.ParseInt(a, 10, 64)
	if !ok || !ok2 || err != nil || start < 0 {
		writeErr(w, http.StatusBadRequest, "Invalid Range")
		return
	}
	end := size - 1
	if b != "" {
		e, err := strconv.ParseInt(b, 10, 64)
		if err != nil || e < start {
			writeErr(w, http.StatusBadRequest, "Invalid Range")
			return
		}
		end = min(e, size-1)
	}
	if start >= size {
		h.Del("X-Goog-Hash")
		writeErr(w, http.StatusRequestedRangeNotSatisfiable, "The requested range cannot be satisfied.")
		return
	}
	h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	h.Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write(data[start : end+1])
}

func (f *Fake) serveList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	prefix, delim := q.Get("prefix"), q.Get("delimiter")
	maxN := 1000
	if s := q.Get("maxResults"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			writeErr(w, http.StatusBadRequest, "Invalid maxResults")
			return
		}
		maxN = min(n, 1000)
	}
	if q.Get("softDeleted") == "true" {
		f.mu.Lock()
		out, e := f.listSoft(q, prefix, min(maxN, f.pageSize))
		f.mu.Unlock()
		if e != nil {
			writeErr(w, e.status, e.msg)
			return
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	after, afterPrefix := "", false
	if t := q.Get("pageToken"); t != "" {
		b, err := base64.RawURLEncoding.DecodeString(t)
		if err != nil || len(b) < 1 {
			writeErr(w, http.StatusBadRequest, "Invalid pageToken")
			return
		}
		after, afterPrefix = string(b[1:]), b[0] == 'p'
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	maxN = min(maxN, f.pageSize)
	names := make([]string, 0, len(f.objects))
	for n := range f.objects {
		if strings.HasPrefix(n, prefix) {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	items := []map[string]any{}
	prefixes := []string{}
	last, lastIsPrefix := "", false
	count := 0
	next := ""
	for _, n := range names {
		if after != "" && (n <= after || afterPrefix && strings.HasPrefix(n, after)) {
			continue
		}
		key, isPrefix := n, false
		if delim != "" {
			if i := strings.Index(n[len(prefix):], delim); i >= 0 {
				key, isPrefix = n[:len(prefix)+i+len(delim)], true
			}
		}
		if isPrefix && lastIsPrefix && key == last {
			continue
		}
		if count == maxN {
			k := "o"
			if lastIsPrefix {
				k = "p"
			}
			next = base64.RawURLEncoding.EncodeToString([]byte(k + last))
			break
		}
		count++
		last, lastIsPrefix = key, isPrefix
		if isPrefix {
			prefixes = append(prefixes, key)
		} else {
			items = append(items, f.objectJSON(n, f.objects[n]))
		}
	}
	out := map[string]any{"kind": "storage#objects"}
	if len(items) > 0 {
		out["items"] = items
	}
	if len(prefixes) > 0 {
		out["prefixes"] = prefixes
	}
	if next != "" {
		out["nextPageToken"] = next
	}
	writeJSON(w, http.StatusOK, out)
}

// resource is the object resource of an upload.
type resource struct {
	Name        string            `json:"name"`
	CRC32C      string            `json:"crc32c"`
	ContentType string            `json:"contentType"`
	Metadata    map[string]string `json:"metadata"`
}

// store writes an object after checking the precondition and the checksums; it returns the object's JSON.
// store writes an object; addOnly refuses to replace one (after the preconditions, which Google checks first too).
func (f *Fake) store(q url.Values, res resource, data []byte, hashHeader []string, addOnly bool) (map[string]any, *apiErr) {
	if err := gcs.ValidName(res.Name); err != nil {
		return nil, &apiErr{http.StatusBadRequest, "Invalid object name"}
	}
	sum := gcs.Checksum(data)
	if res.CRC32C != "" {
		want, ok := gcs.DecodeCRC32C(res.CRC32C)
		if !ok || want != sum {
			return nil, &apiErr{http.StatusBadRequest, "Provided CRC32C \"" + res.CRC32C +
				"\" doesn't match calculated CRC32C \"" + gcs.EncodeCRC32C(sum) + "\"."}
		}
	}
	for _, v := range hashHeader {
		for _, part := range strings.Split(v, ",") {
			if k, val, ok := strings.Cut(strings.TrimSpace(part), "="); ok && k == "crc32c" && val != gcs.EncodeCRC32C(sum) {
				return nil, &apiErr{http.StatusBadRequest, "The CRC32C you specified did not match what we received."}
			}
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if e := precondition(q, f.objects[res.Name]); e != nil {
		return nil, e
	}
	if addOnly && f.objects[res.Name] != nil {
		return nil, errAddOnly
	}
	ct := res.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	now := f.now()
	o := &object{data: data, gen: f.newGen(), metagen: 1, updated: now, created: now, metadata: maps(res.Metadata),
		contentType: ct}
	f.set(res.Name, o)
	return f.objectJSON(res.Name, o), nil
}

func (f *Fake) servePut(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		writeErr(w, http.StatusBadRequest, "body")
		return
	}
	var res resource
	var data []byte
	switch q.Get("uploadType") {
	case "media":
		res.Name, res.ContentType, data = q.Get("name"), r.Header.Get("Content-Type"), body
	case "multipart":
		mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mt != "multipart/related" || params["boundary"] == "" {
			writeErr(w, http.StatusBadRequest, "multipart/related expected")
			return
		}
		mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
		p, err := mr.NextPart()
		if err != nil {
			writeErr(w, http.StatusBadRequest, "no metadata part")
			return
		}
		if err := json.NewDecoder(p).Decode(&res); err != nil {
			writeErr(w, http.StatusBadRequest, "metadata part is not JSON")
			return
		}
		p, err = mr.NextPart()
		if err != nil {
			writeErr(w, http.StatusBadRequest, "no media part")
			return
		}
		if data, err = io.ReadAll(p); err != nil {
			writeErr(w, http.StatusBadRequest, "media part")
			return
		}
		if res.ContentType == "" {
			res.ContentType = p.Header.Get("Content-Type")
		}
		if _, err := mr.NextPart(); err != io.EOF {
			writeErr(w, http.StatusBadRequest, "more than two parts")
			return
		}
	default:
		writeErr(w, http.StatusBadRequest, "uploadType "+q.Get("uploadType")+" is not supported")
		return
	}
	if !f.allowedName(r, res.Name) {
		writeErr(w, http.StatusForbidden, "the token may not use "+res.Name)
		return
	}
	j, e := f.store(q, res, data, r.Header.Values("X-Goog-Hash"), f.addOnlyName(r, res.Name))
	if e != nil {
		writeErr(w, e.status, e.msg)
		return
	}
	writeJSON(w, http.StatusOK, j)
}

func (f *Fake) serveStart(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var res resource
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &res); err != nil {
			writeErr(w, http.StatusBadRequest, "metadata is not JSON")
			return
		}
	}
	if res.Name == "" {
		res.Name = q.Get("name")
	}
	if err := gcs.ValidName(res.Name); err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid object name")
		return
	}
	if !f.allowedName(r, res.Name) {
		writeErr(w, http.StatusForbidden, "the token may not use "+res.Name)
		return
	}
	s := &session{name: res.Name, size: -1, metadata: res.Metadata, contentType: res.ContentType,
		addOnly: f.addOnlyName(r, res.Name)}
	if v := r.Header.Get("X-Upload-Content-Length"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			writeErr(w, http.StatusBadRequest, "Invalid X-Upload-Content-Length")
			return
		}
		s.size = n
	}
	if s.contentType == "" {
		s.contentType = r.Header.Get("X-Upload-Content-Type")
	}
	if res.CRC32C != "" {
		sum, ok := gcs.DecodeCRC32C(res.CRC32C)
		if !ok {
			writeErr(w, http.StatusBadRequest, "Invalid crc32c")
			return
		}
		s.crc = &sum
	}
	g, ok := parseGen(q, "ifGenerationMatch")
	if !ok {
		writeErr(w, http.StatusBadRequest, "Invalid ifGenerationMatch")
		return
	}
	s.ifGen = g
	id := randomID()
	f.mu.Lock()
	if e := precondition(q, f.objects[res.Name]); e != nil {
		f.mu.Unlock()
		writeErr(w, e.status, e.msg)
		return
	}
	f.sessions[id] = s
	f.mu.Unlock()
	w.Header().Set("Location", f.URL+"/upload/storage/v1/b/"+url.PathEscape(f.Bucket)+"/o?"+url.Values{
		"uploadType": {"resumable"}, "name": {res.Name}, "upload_id": {id}}.Encode())
	w.WriteHeader(http.StatusOK)
}

func randomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// parseContentRange reads "bytes a-b/total", "bytes */total" or "bytes a-b/*"; first = -1 for "*", total = -1 for
// "*".
func parseContentRange(s string) (first, last, total int64, ok bool) {
	spec, ok := strings.CutPrefix(s, "bytes ")
	if !ok {
		return 0, 0, 0, false
	}
	rng, tot, ok := strings.Cut(spec, "/")
	if !ok {
		return 0, 0, 0, false
	}
	total = -1
	if tot != "*" {
		n, err := strconv.ParseInt(tot, 10, 64)
		if err != nil || n < 0 {
			return 0, 0, 0, false
		}
		total = n
	}
	if rng == "*" {
		return -1, -1, total, true
	}
	a, b, ok := strings.Cut(rng, "-")
	if !ok {
		return 0, 0, 0, false
	}
	first, err1 := strconv.ParseInt(a, 10, 64)
	last, err2 := strconv.ParseInt(b, 10, 64)
	if err1 != nil || err2 != nil || first < 0 || last < first {
		return 0, 0, 0, false
	}
	return first, last, total, true
}

const unit = 256 << 10

func (f *Fake) serveChunk(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("upload_id")
	f.mu.Lock()
	s := f.sessions[id]
	cut := f.cut
	f.cut = -1
	f.mu.Unlock()
	if s == nil {
		writeErr(w, http.StatusNotFound, "No such upload session")
		return
	}
	// one request at a time per session (a client's retry may overlap a request it gave up)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done != nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, maxBody))
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(s.done)
		return
	}
	first, last, total, ok := parseContentRange(r.Header.Get("Content-Range"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "Invalid Content-Range")
		return
	}
	f.mu.Lock()
	if total >= 0 && s.size >= 0 && total != s.size {
		f.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "The total size does not match the session's")
		return
	}
	if total >= 0 {
		s.size = total
	}
	committed := int64(len(s.data))
	f.mu.Unlock()

	if first >= 0 {
		if first > committed {
			writeErr(w, http.StatusBadRequest, "Invalid request: the chunk starts after the bytes received")
			return
		}
		want := last - first + 1
		var body []byte
		var err error
		if cut >= 0 && cut < want {
			body, _ = io.ReadAll(io.LimitReader(r.Body, cut))
			end := first + int64(len(body))
			f.mu.Lock()
			if keep := end / unit * unit; keep > committed {
				s.data = append(s.data, body[committed-first:keep-first]...)
			}
			f.mu.Unlock()
			drop(w)
			return
		}
		body, err = io.ReadAll(io.LimitReader(r.Body, maxBody+1))
		if err != nil {
			return // the client went away
		}
		if int64(len(body)) != want {
			writeErr(w, http.StatusBadRequest, "The body's length is not the Content-Range's")
			return
		}
		end := first + want
		f.mu.Lock()
		if end > committed {
			keep := end
			if s.size < 0 || end < s.size {
				keep = end / unit * unit // only whole 256 KiB units are kept before the end
			}
			if keep > committed {
				s.data = append(s.data, body[committed-first:keep-first]...)
			}
		}
		f.mu.Unlock()
	}
	f.mu.Lock()
	complete := s.size >= 0 && int64(len(s.data)) == s.size
	n := int64(len(s.data))
	f.mu.Unlock()
	if !complete {
		if n > 0 {
			w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", n-1))
		}
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusPermanentRedirect)
		return
	}
	q := url.Values{}
	if s.ifGen != nil {
		q.Set("ifGenerationMatch", strconv.FormatInt(*s.ifGen, 10))
	}
	res := resource{Name: s.name, ContentType: s.contentType, Metadata: s.metadata}
	if s.crc != nil {
		res.CRC32C = gcs.EncodeCRC32C(*s.crc)
	}
	j, e := f.store(q, res, s.data, nil, s.addOnly)
	if e != nil {
		f.mu.Lock()
		delete(f.sessions, id)
		f.mu.Unlock()
		writeErr(w, e.status, e.msg)
		return
	}
	b, _ := json.Marshal(j)
	f.mu.Lock()
	s.done, s.data = b, nil
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func (f *Fake) serveDelete(w http.ResponseWriter, r *http.Request, name string) {
	q := r.URL.Query()
	f.mu.Lock()
	o, e := f.lookup(q, name)
	if e == nil {
		e = precondition(q, o)
	}
	if e == nil {
		f.retire(name)
	}
	f.mu.Unlock()
	if e != nil {
		writeErr(w, e.status, e.msg)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *Fake) servePatch(w http.ResponseWriter, r *http.Request, name string) {
	q := r.URL.Query()
	var body struct {
		Metadata    map[string]*string `json:"metadata"`
		ContentType *string            `json:"contentType"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "body is not JSON")
		return
	}
	f.mu.Lock()
	o, e := f.lookup(q, name)
	if e == nil {
		e = precondition(q, o)
	}
	var j map[string]any
	if e == nil {
		md := maps(o.metadata)
		if md == nil {
			md = map[string]string{}
		}
		for k, v := range body.Metadata {
			if v == nil {
				delete(md, k)
			} else {
				md[k] = *v
			}
		}
		n := *o
		n.metadata, n.metagen, n.updated = maps(md), o.metagen+1, f.now()
		if body.ContentType != nil {
			n.contentType = *body.ContentType
		}
		f.objects[name] = &n
		j = f.objectJSON(name, &n)
	}
	f.mu.Unlock()
	if e != nil {
		writeErr(w, e.status, e.msg)
		return
	}
	writeJSON(w, http.StatusOK, j)
}

func (f *Fake) serveCopy(w http.ResponseWriter, r *http.Request, src, dst string) {
	q := r.URL.Query()
	sq := url.Values{}
	if g := q.Get("sourceGeneration"); g != "" {
		sq.Set("generation", g)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	o, e := f.lookup(sq, src)
	if e != nil {
		writeErr(w, e.status, e.msg)
		return
	}
	size := int64(len(o.data))
	if f.rewriteN > 0 && size > f.rewriteN {
		tok := q.Get("rewriteToken")
		prev := int64(0)
		if tok != "" {
			p, ok := f.rewrites[tok]
			if !ok {
				writeErr(w, http.StatusBadRequest, "Invalid rewriteToken")
				return
			}
			prev = p
		}
		done := min(prev+f.rewriteN, size)
		if done < size {
			nt := randomID()
			f.rewrites[nt] = done
			writeJSON(w, http.StatusOK, map[string]any{"kind": "storage#rewriteResponse",
				"totalBytesRewritten": strconv.FormatInt(done, 10), "objectSize": strconv.FormatInt(size, 10),
				"done": false, "rewriteToken": nt})
			return
		}
	}
	if e := precondition(q, f.objects[dst]); e != nil {
		writeErr(w, e.status, e.msg)
		return
	}
	now := f.now()
	n := &object{data: o.data, gen: f.newGen(), metagen: 1, updated: now, created: now, metadata: maps(o.metadata),
		contentType: o.contentType}
	f.set(dst, n)
	writeJSON(w, http.StatusOK, map[string]any{"kind": "storage#rewriteResponse",
		"totalBytesRewritten": strconv.FormatInt(size, 10), "objectSize": strconv.FormatInt(size, 10),
		"done": true, "resource": f.objectJSON(dst, n)})
}

// listSoft is a page of soft-deleted objects (f.mu held): by name, then generation; the page token is the last
// entry sent (name and generation), so changes between pages neither skip nor repeat entries.
func (f *Fake) listSoft(q url.Values, prefix string, maxN int) (map[string]any, *apiErr) {
	f.expireSoft()
	var all []softObject
	for _, so := range f.soft {
		if strings.HasPrefix(so.name, prefix) {
			all = append(all, so)
		}
	}
	less := func(n1 string, g1 int64, n2 string, g2 int64) bool { return n1 < n2 || n1 == n2 && g1 < g2 }
	sort.Slice(all, func(i, j int) bool { return less(all[i].name, all[i].o.gen, all[j].name, all[j].o.gen) })
	start := 0
	if t := q.Get("pageToken"); t != "" {
		b, err := base64.RawURLEncoding.DecodeString(t)
		name, gs, ok := strings.Cut(string(b), "\x00")
		gen, gerr := strconv.ParseInt(gs, 10, 64)
		if err != nil || !ok || gerr != nil {
			return nil, &apiErr{http.StatusBadRequest, "Invalid pageToken"}
		}
		start = sort.Search(len(all), func(i int) bool { return less(name, gen, all[i].name, all[i].o.gen) })
	}
	end := min(start+maxN, len(all))
	items := []map[string]any{}
	for _, so := range all[start:end] {
		items = append(items, f.softJSON(so))
	}
	out := map[string]any{"kind": "storage#objects"}
	if len(items) > 0 {
		out["items"] = items
	}
	if end < len(all) {
		last := all[end-1]
		out["nextPageToken"] = base64.RawURLEncoding.EncodeToString([]byte(last.name + "\x00" +
			strconv.FormatInt(last.o.gen, 10)))
	}
	return out, nil
}

// serveRestore makes a soft-deleted generation the live object again, with a new generation.
func (f *Fake) serveRestore(w http.ResponseWriter, r *http.Request, name string) {
	q := r.URL.Query()
	g, ok := parseGen(q, "generation")
	if !ok || g == nil {
		writeErr(w, http.StatusBadRequest, "A generation is required")
		return
	}
	f.mu.Lock()
	i := f.findSoft(name, *g)
	if i < 0 {
		f.mu.Unlock()
		writeErr(w, http.StatusNotFound, "No such object: "+f.Bucket+"/"+name)
		return
	}
	if e := precondition(q, f.objects[name]); e != nil {
		f.mu.Unlock()
		writeErr(w, e.status, e.msg)
		return
	}
	so := f.soft[i]
	f.soft = slices.Delete(f.soft, i, i+1)
	now := f.now()
	n := *so.o
	n.gen, n.metagen, n.updated, n.metadata = f.newGen(), 1, now, maps(so.o.metadata)
	f.set(name, &n)
	j := f.objectJSON(name, &n)
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, j)
}

// --- auth endpoints

// ServiceAccountKeyJSON returns a service-account key (made once per fake) whose tokens the fake's OAuth endpoint
// gives; its token_uri is the fake's, so call UseForAuth too.
func (f *Fake) ServiceAccountKeyJSON() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saKey == nil {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		f.saKey = k
	}
	der, _ := x509.MarshalPKCS8PrivateKey(f.saKey)
	b, _ := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "example-project", "private_key_id": "fake-key-1",
		"private_key":  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		"client_email": "copier@example-project.iam.gserviceaccount.com", "client_id": "1",
		"token_uri": f.URL + "/oauth2/token",
	})
	return b
}

// AuthorizedUserJSON returns authorized_user credentials (as gcloud auth application-default login writes them)
// that the fake's OAuth endpoint accepts.
func (f *Fake) AuthorizedUserJSON() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refresh == "" {
		f.refresh = "fake-refresh-" + randomID()
	}
	b, _ := json.Marshal(map[string]string{"type": "authorized_user", "client_id": "fake-client",
		"client_secret": "fake-secret", "refresh_token": f.refresh})
	return b
}

func (f *Fake) issue(prefix string) string {
	f.tokenSeq++
	t := fmt.Sprintf("%s-%d-%s", prefix, f.tokenSeq, randomID()[:8])
	f.issued[t] = true
	return t
}

func tokenErr(w http.ResponseWriter, status int, code, desc string) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": desc})
}

func (f *Fake) serveToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || r.Method != http.MethodPost {
		tokenErr(w, http.StatusBadRequest, "invalid_request", "a POST form is expected")
		return
	}
	switch r.PostForm.Get("grant_type") {
	case "urn:ietf:params:oauth:grant-type:jwt-bearer":
		scope, err := f.checkJWT(r.PostForm.Get("assertion"))
		if err != nil {
			tokenErr(w, http.StatusBadRequest, "invalid_grant", err.Error())
			return
		}
		f.mu.Lock()
		t := f.issue("fake-sa-token")
		f.scopes[t] = scope
		f.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"access_token": t, "expires_in": 3599, "token_type": "Bearer"})
	case "refresh_token":
		f.mu.Lock()
		ok := f.refresh != "" && r.PostForm.Get("refresh_token") == f.refresh &&
			r.PostForm.Get("client_id") == "fake-client" && r.PostForm.Get("client_secret") == "fake-secret"
		var t string
		if ok {
			t = f.issue("fake-user-token")
		}
		f.mu.Unlock()
		if !ok {
			tokenErr(w, http.StatusBadRequest, "invalid_grant", "Bad Request")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"access_token": t, "expires_in": 3599, "token_type": "Bearer"})
	default:
		tokenErr(w, http.StatusBadRequest, "unsupported_grant_type", "Invalid grant_type")
	}
}

func (f *Fake) checkJWT(jwt string) (string, error) {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return "", fmt.Errorf("not a JWT")
	}
	enc := base64.RawURLEncoding
	hb, err1 := enc.DecodeString(parts[0])
	cb, err2 := enc.DecodeString(parts[1])
	sig, err3 := enc.DecodeString(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return "", fmt.Errorf("invalid JWT encoding")
	}
	var h struct{ Alg, Typ, Kid string }
	var c struct {
		Iss, Scope, Aud string
		Iat, Exp        int64
	}
	if json.Unmarshal(hb, &h) != nil || json.Unmarshal(cb, &c) != nil {
		return "", fmt.Errorf("invalid JWT JSON")
	}
	f.mu.Lock()
	key := f.saKey
	f.mu.Unlock()
	if key == nil {
		return "", fmt.Errorf("no key made")
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if h.Alg != "RS256" || rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, sum[:], sig) != nil {
		return "", fmt.Errorf("invalid JWT signature")
	}
	now := time.Now().Unix()
	switch {
	case c.Aud != f.URL+"/oauth2/token":
		return "", fmt.Errorf("invalid JWT audience %q", c.Aud)
	case c.Iss != "copier@example-project.iam.gserviceaccount.com":
		return "", fmt.Errorf("invalid issuer")
	case c.Scope == "":
		return "", fmt.Errorf("invalid scope")
	case c.Exp < now || c.Iat > now+60 || c.Exp-c.Iat > 3600:
		return "", fmt.Errorf("invalid JWT: token must be a short-lived token (60 minutes) and in a reasonable timeframe")
	case h.Kid != "fake-key-1":
		return "", fmt.Errorf("invalid key id")
	}
	return c.Scope, nil
}

var (
	resourcePrefix = regexp.MustCompile(`resource\.name\.startsWith\('((?:[^'\\]|\\.)*)'\)`)
	listPrefix     = regexp.MustCompile(`objectListPrefix', ''\)\.startsWith\('((?:[^'\\]|\\.)*)'\)`)
)

func unCEL(s string) string {
	return strings.NewReplacer(`\\`, `\`, `\'`, `'`).Replace(s)
}

func (f *Fake) serveSTS(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || r.Method != http.MethodPost {
		tokenErr(w, http.StatusBadRequest, "invalid_request", "a POST form is expected")
		return
	}
	form := r.PostForm
	f.mu.Lock()
	f.stsReqs = append(f.stsReqs, form)
	subject := form.Get("subject_token")
	subjectOK := subject != "" && (len(f.required) == 0 || f.required[subject] || f.issued[subject])
	_, scopedSubject := f.scoped[subject]
	scope, fromKey := f.scopes[subject]
	f.mu.Unlock()
	if fromKey && !strings.Contains(" "+scope+" ", " https://www.googleapis.com/auth/cloud-platform ") {
		tokenErr(w, http.StatusBadRequest, "invalid_request", "the subject token lacks the cloud-platform scope")
		return
	}
	switch {
	case form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:token-exchange",
		form.Get("subject_token_type") != "urn:ietf:params:oauth:token-type:access_token",
		form.Get("requested_token_type") != "urn:ietf:params:oauth:token-type:access_token":
		tokenErr(w, http.StatusBadRequest, "invalid_request", "invalid token types")
		return
	case !subjectOK || scopedSubject:
		tokenErr(w, http.StatusUnauthorized, "invalid_grant", "The subject token is invalid")
		return
	}
	var opts struct {
		AccessBoundary struct {
			AccessBoundaryRules []struct {
				AvailablePermissions  []string `json:"availablePermissions"`
				AvailableResource     string   `json:"availableResource"`
				AvailabilityCondition *struct {
					Expression string `json:"expression"`
				} `json:"availabilityCondition"`
			} `json:"accessBoundaryRules"`
		} `json:"accessBoundary"`
	}
	if err := json.Unmarshal([]byte(form.Get("options")), &opts); err != nil {
		tokenErr(w, http.StatusBadRequest, "invalid_request", "options is not JSON")
		return
	}
	rules := opts.AccessBoundary.AccessBoundaryRules
	if len(rules) < 1 || len(rules) > gcs.MaxRules {
		// Google allows at most 10 rules in a boundary
		tokenErr(w, http.StatusBadRequest, "invalid_request", "1 to 10 access boundary rules expected")
		return
	}
	var b boundary
	for _, rule := range rules {
		perms := strings.Join(rule.AvailablePermissions, " ")
		if rule.AvailableResource != "//storage.googleapis.com/projects/_/buckets/"+f.Bucket {
			tokenErr(w, http.StatusBadRequest, "invalid_request", "unknown resource "+rule.AvailableResource)
			return
		}
		var br gcs.Rule
		switch perms {
		case "inRole:roles/storage.objectViewer":
		case "inRole:roles/storage.objectUser":
			br.Write = true
		case "inRole:roles/storage.objectViewer inRole:roles/storage.objectCreator":
			br.Write, br.AddOnly = true, true
		default:
			tokenErr(w, http.StatusBadRequest, "invalid_request", "unsupported permission")
			return
		}
		if c := rule.AvailabilityCondition; c != nil {
			rm := resourcePrefix.FindStringSubmatch(c.Expression)
			lm := listPrefix.FindStringSubmatch(c.Expression)
			want := "projects/_/buckets/" + f.Bucket + "/objects/"
			if rm == nil || lm == nil || !strings.HasPrefix(unCEL(rm[1]), want) ||
				strings.TrimPrefix(unCEL(rm[1]), want) != unCEL(lm[1]) {
				tokenErr(w, http.StatusBadRequest, "invalid_request", "unsupported condition")
				return
			}
			br.Prefix = unCEL(lm[1])
		}
		b = append(b, br)
	}
	f.mu.Lock()
	t := f.issue("fake-downscoped")
	f.scoped[t] = b
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"access_token": t, "expires_in": 3600, "token_type": "Bearer", //nolint:gosec // fake
		"issued_token_type": "urn:ietf:params:oauth:token-type:access_token"})
}

func (f *Fake) serveMetadata(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Metadata-Flavor") != "Google" {
		http.Error(w, "Missing Metadata-Flavor:Google header.", http.StatusForbidden)
		return
	}
	f.mu.Lock()
	f.issued[f.metaToken] = true
	t := f.metaToken
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"access_token": t, "expires_in": 3599, "token_type": "Bearer"})
}
