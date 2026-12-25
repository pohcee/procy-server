// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package gcs_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

// noCredentials clears the environment DeviceCredentials looks at.
func noCredentials(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	t.Setenv("CLOUDSDK_CONFIG", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
}

func clientWith(t *testing.T, f *gcstest.Fake, ts gcs.TokenSource) *gcs.Client {
	o := f.Options()
	o.Tokens = ts
	c, err := gcs.New(o)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestServiceAccountKey(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	f.RequireToken("nothing-else")
	ts, err := gcs.ServiceAccountKey(f.ServiceAccountKeyJSON(), gcs.ScopeReadWrite)
	if err != nil {
		t.Fatal(err)
	}
	c := clientWith(t, f, ts)
	for range 3 {
		if _, err := c.Stat(context.Background(), "x"); !errors.Is(err, gcs.ErrNotFound) {
			t.Fatal(err)
		}
	}
	if n := f.Calls(gcstest.OpToken); n != 1 {
		t.Fatalf("token requests %d (not cached)", n)
	}
}

func TestServiceAccountKeyErrors(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	var k map[string]string
	_ = json.Unmarshal(f.ServiceAccountKeyJSON(), &k)
	mod := func(key, val string) []byte {
		m := map[string]string{}
		for a, b := range k {
			m[a] = b
		}
		m[key] = val
		b, _ := json.Marshal(m)
		return b
	}
	for name, key := range map[string][]byte{
		"not json":       []byte("{"),
		"wrong type":     mod("type", "authorized_user"),
		"no email":       mod("client_email", ""),
		"not pem":        mod("private_key", "nope"),
		"bad der":        mod("private_key", "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"),
		"foreign token":  mod("token_uri", "https://evil.example/token"),
		"metadata token": mod("token_uri", "http://169.254.169.254/token"),
	} {
		if _, err := gcs.ServiceAccountKey(key, ""); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// a key the fake doesn't know: the token endpoint refuses; the error says why and is not retried
	ts, err := gcs.ServiceAccountKey(mod("client_email", "someone@example-project.iam.gserviceaccount.com"), "")
	if err != nil {
		t.Fatal(err)
	}
	c := clientWith(t, f, ts)
	_, err = c.Stat(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "invalid_grant") {
		t.Fatal(err)
	}
	if f.Calls(gcstest.OpToken) != 1 || f.Calls(gcstest.OpStat) != 0 {
		t.Fatal("a refused grant was retried", f.Calls(gcstest.OpToken))
	}
	// a token endpoint that is briefly away is retried
	f.Fail(gcstest.OpToken, 2, 503)
	ts, _ = gcs.ServiceAccountKey(f.ServiceAccountKeyJSON(), "")
	c = clientWith(t, f, ts)
	if _, err := c.Stat(context.Background(), "x"); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestDeviceCredentials(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	f.RequireToken("nothing-else")
	dir := t.TempDir()
	saPath := filepath.Join(dir, "key.json")
	userPath := filepath.Join(dir, "user.json")
	if err := os.WriteFile(saPath, f.ServiceAccountKeyJSON(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userPath, f.AuthorizedUserJSON(), 0o600); err != nil {
		t.Fatal(err)
	}
	check := func(name string, ts gcs.TokenSource, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := clientWith(t, f, ts).Stat(context.Background(), "x"); !errors.Is(err, gcs.ErrNotFound) {
			t.Fatalf("%s: %v", name, err)
		}
	}

	noCredentials(t)
	ts, err := gcs.DeviceCredentials(saPath)
	check("path, service account", ts, err)
	ts, err = gcs.DeviceCredentials(userPath)
	check("path, authorized user", ts, err)

	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", userPath)
	ts, err = gcs.DeviceCredentials("")
	check("GOOGLE_APPLICATION_CREDENTIALS", ts, err)

	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	cfg := t.TempDir()
	if err := os.WriteFile(filepath.Join(cfg, "application_default_credentials.json"), f.AuthorizedUserJSON(), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLOUDSDK_CONFIG", cfg)
	before := f.Calls(gcstest.OpToken)
	ts, err = gcs.DeviceCredentials("")
	check("gcloud application default", ts, err)
	if f.Calls(gcstest.OpToken) != before+1 {
		t.Fatal("did not use the gcloud file")
	}

	t.Setenv("CLOUDSDK_CONFIG", t.TempDir())
	ts, err = gcs.DeviceCredentials("")
	check("metadata server", ts, err)
	if f.Calls(gcstest.OpMetadata) != 1 {
		t.Fatal("did not use the metadata server")
	}

	if _, err := gcs.DeviceCredentials(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("a missing named file is not an error")
	}
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", filepath.Join(dir, "missing.json"))
	if _, err := gcs.DeviceCredentials(""); err == nil {
		t.Fatal("a missing GOOGLE_APPLICATION_CREDENTIALS file is not an error")
	}
	ext := filepath.Join(dir, "ext.json")
	_ = os.WriteFile(ext, []byte(`{"type":"external_account"}`), 0o600)
	if _, err := gcs.DeviceCredentials(ext); err == nil || !strings.Contains(err.Error(), "external_account") {
		t.Fatal(err)
	}
}

func TestMetadataUnreachable(t *testing.T) {
	f := gcstest.New(t)
	t.Setenv("GCE_METADATA_HOST", "127.0.0.1:1")
	c := clientWith(t, f, gcs.MetadataToken())
	start := time.Now()
	_, err := c.Stat(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "no Google credentials") {
		t.Fatal(err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("slow")
	}
	if f.Calls(gcstest.OpStat) != 0 {
		t.Fatal("sent without a token")
	}
}

func TestDownscope(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	f.RequireToken("source")
	ctx := context.Background()
	f.PutObject("sites/a/x", []byte("x"), time.Time{})
	f.PutObject("other/y", []byte("y"), time.Time{})

	tok, exp, err := gcs.Downscope(ctx, nil, "source", f.Bucket, "sites/a/", false)
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(exp) < 59*time.Minute || time.Until(exp) > 61*time.Minute {
		t.Fatal(exp)
	}
	reqs := f.STSRequests()
	if len(reqs) != 1 {
		t.Fatal(reqs)
	}
	r := reqs[0]
	if r.Get("grant_type") != "urn:ietf:params:oauth:grant-type:token-exchange" ||
		r.Get("subject_token_type") != "urn:ietf:params:oauth:token-type:access_token" ||
		r.Get("requested_token_type") != "urn:ietf:params:oauth:token-type:access_token" ||
		r.Get("subject_token") != "source" {
		t.Fatal(r)
	}
	want := `{"accessBoundary":{"accessBoundaryRules":[{"availabilityCondition":{"expression":"resource.name.startsWith('projects/_/buckets/example-bucket/objects/sites/a/') || api.getAttribute('storage.googleapis.com/objectListPrefix', '').startsWith('sites/a/')","title":"procy prefix"},"availablePermissions":["inRole:roles/storage.objectViewer"],"availableResource":"//storage.googleapis.com/projects/_/buckets/example-bucket"}]}}`
	if r.Get("options") != want {
		t.Fatalf("options\n%s\nwant\n%s", r.Get("options"), want)
	}

	ro := clientWith(t, f, gcs.StaticToken(tok))
	var ge *gcs.Error
	if _, err := ro.Stat(ctx, "sites/a/x"); err != nil {
		t.Fatal(err)
	}
	if _, err := ro.Stat(ctx, "other/y"); !errors.As(err, &ge) || ge.Status != http.StatusForbidden {
		t.Fatal(err)
	}
	if err := ro.List(ctx, "sites/a/", "/", func(gcs.Object) error { return nil }, nil); err != nil {
		t.Fatal(err)
	}
	if err := ro.List(ctx, "", "/", func(gcs.Object) error { return nil }, nil); !errors.As(err, &ge) || ge.Status != 403 {
		t.Fatal(err)
	}
	if _, err := ro.Put(ctx, "sites/a/new", strings.NewReader("n"), 1, gcs.PutOptions{IfGenerationMatch: ptr(int64(0))}); !errors.As(err, &ge) || ge.Status != 403 {
		t.Fatal(err)
	}

	tok, _, err = gcs.Downscope(ctx, nil, "source", f.Bucket, "sites/a/", true)
	if err != nil {
		t.Fatal(err)
	}
	rw := clientWith(t, f, gcs.StaticToken(tok))
	if _, err := rw.Put(ctx, "sites/a/new", strings.NewReader("n"), 1, gcs.PutOptions{IfGenerationMatch: ptr(int64(0))}); err != nil {
		t.Fatal(err)
	}
	if _, err := rw.Put(ctx, "sites/b/new", strings.NewReader("n"), 1, gcs.PutOptions{IfGenerationMatch: ptr(int64(0))}); !errors.As(err, &ge) || ge.Status != 403 {
		t.Fatal(err)
	}
	if err := rw.Delete(ctx, "other/y", nil); !errors.As(err, &ge) || ge.Status != 403 {
		t.Fatal(err)
	}
	if !strings.Contains(f.STSRequests()[1].Get("options"), "roles/storage.objectUser") {
		t.Fatal("write is not objectUser")
	}

	// the whole bucket: no condition
	tok, _, err = gcs.Downscope(ctx, nil, "source", f.Bucket, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.STSRequests()[2].Get("options"), "availabilityCondition") {
		t.Fatal("a condition for the whole bucket")
	}
	if _, err := clientWith(t, f, gcs.StaticToken(tok)).Stat(ctx, "other/y"); err != nil {
		t.Fatal(err)
	}

	// a quote in the prefix stays inside the CEL string
	if _, _, err := gcs.Downscope(ctx, nil, "source", f.Bucket, `it's\/`, false); err != nil {
		t.Fatal(err)
	}
	if p, _, _ := f.Boundary(mustToken(t, f, `it's\/`)); p != `it's\/` {
		t.Fatalf("prefix %q", p)
	}

	for _, p := range []string{"sites", "a\nb/", "\x01/"} {
		if _, _, err := gcs.Downscope(ctx, nil, "source", f.Bucket, p, false); err == nil {
			t.Errorf("prefix %q accepted", p)
		}
	}
	if _, _, err := gcs.Downscope(ctx, nil, "source", "Bad Bucket", "", false); err == nil {
		t.Fatal("bad bucket accepted")
	}
	if _, _, err := gcs.Downscope(ctx, nil, "wrong", f.Bucket, "", false); err == nil {
		t.Fatal("a wrong source token was exchanged")
	}
	if _, _, err := gcs.Downscope(ctx, nil, "", f.Bucket, "", false); err == nil {
		t.Fatal("no source token")
	}
	n := len(f.STSRequests())
	f.Fail(gcstest.OpSTS, 2, 503)
	if _, _, err := gcs.Downscope(ctx, nil, "source", f.Bucket, "", false); err != nil {
		t.Fatal(err)
	}
	if len(f.STSRequests()) != n+1 || f.Calls(gcstest.OpSTS) != n+3 {
		t.Fatal("not retried", f.Calls(gcstest.OpSTS))
	}
}

func mustToken(t *testing.T, f *gcstest.Fake, prefix string) string {
	tok, _, err := gcs.Downscope(context.Background(), nil, "source", f.Bucket, prefix, false)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestAccessBoundaryEscapes(t *testing.T) {
	s, err := gcs.AccessBoundary("example-archive", `a'b\c/`, true)
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		AccessBoundary struct {
			AccessBoundaryRules []struct {
				AvailabilityCondition struct{ Expression string }
			}
		}
	}
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	e := v.AccessBoundary.AccessBoundaryRules[0].AvailabilityCondition.Expression
	if !strings.Contains(e, `objects/a\'b\\c/')`) || !strings.Contains(e, `startsWith('a\'b\\c/')`) {
		t.Fatal(e)
	}
}

func TestDownscopeNeedsCloudPlatformScope(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	ctx := context.Background()
	for scope, ok := range map[string]bool{gcs.ScopeReadWrite: false, gcs.ScopeCloudPlatform: true} {
		ts, err := gcs.ServiceAccountKey(f.ServiceAccountKeyJSON(), scope)
		if err != nil {
			t.Fatal(err)
		}
		src, err := ts.Token(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := gcs.Downscope(ctx, nil, src, f.Bucket, "a/", true); (err == nil) != ok {
			t.Errorf("scope %s: %v", scope, err)
		}
	}
}
