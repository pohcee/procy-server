// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package gcs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

func TestDownscopeRulesBoundary(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	f.RequireToken("source")
	ctx := context.Background()
	f.PutObject("a.txt", []byte("a"), time.Time{})
	f.PutObject("reports/r.txt", []byte("r"), time.Time{})
	f.PutObject("teams/x/t.txt", []byte("t"), time.Time{})

	rules := []gcs.Rule{{Prefix: "", Write: false}, {Prefix: "reports/", Write: true}}
	tok, exp, err := gcs.DownscopeRules(ctx, nil, "source", f.Bucket, rules)
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(exp) < 59*time.Minute {
		t.Fatal(exp)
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
	reqs := f.STSRequests()
	if err := json.Unmarshal([]byte(reqs[len(reqs)-1].Get("options")), &opts); err != nil {
		t.Fatal(err)
	}
	got := opts.AccessBoundary.AccessBoundaryRules
	if len(got) != 2 {
		t.Fatalf("%d rules", len(got))
	}
	if got[0].AvailablePermissions[0] != "inRole:roles/storage.objectViewer" || got[0].AvailabilityCondition != nil ||
		got[0].AvailableResource != "//storage.googleapis.com/projects/_/buckets/example-bucket" {
		t.Fatalf("rule 0: %+v", got[0])
	}
	if got[1].AvailablePermissions[0] != "inRole:roles/storage.objectUser" || got[1].AvailabilityCondition == nil ||
		!strings.Contains(got[1].AvailabilityCondition.Expression,
			"resource.name.startsWith('projects/_/buckets/example-bucket/objects/reports/')") {
		t.Fatalf("rule 1: %+v", got[1])
	}
	if r, ok := f.Rules(tok); !ok || !slices.Equal(r, rules) {
		t.Fatal(r, ok)
	}

	// the fake holds the token to the union of the rules
	c := clientWith(t, f, gcs.StaticToken(tok))
	var ge *gcs.Error
	if _, err := c.Stat(ctx, "teams/x/t.txt"); err != nil {
		t.Fatal(err)
	}
	if err := c.List(ctx, "", "/", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Put(ctx, "reports/new", strings.NewReader("n"), 1, gcs.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Put(ctx, "teams/x/new", strings.NewReader("n"), 1, gcs.PutOptions{}); !errors.As(err, &ge) || ge.Status != http.StatusForbidden {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, "a.txt", nil); !errors.As(err, &ge) || ge.Status != http.StatusForbidden {
		t.Fatal(err)
	}
	// copy: reading from a read rule into a write rule is allowed, the other way not
	if _, err := c.Copy(ctx, "a.txt", 0, "reports/a.txt", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Copy(ctx, "reports/r.txt", 0, "teams/x/r.txt", nil); !errors.As(err, &ge) || ge.Status != http.StatusForbidden {
		t.Fatal(err)
	}

	// one rule gives what Downscope gives, byte for byte
	if _, _, err := gcs.DownscopeRules(ctx, nil, "source", f.Bucket, []gcs.Rule{{Prefix: "sites/a/"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := gcs.Downscope(ctx, nil, "source", f.Bucket, "sites/a/", false); err != nil {
		t.Fatal(err)
	}
	reqs = f.STSRequests()
	if a, b := reqs[len(reqs)-2].Get("options"), reqs[len(reqs)-1].Get("options"); a != b {
		t.Fatalf("%s\n%s", a, b)
	}

	// limits
	var eleven []gcs.Rule
	for i := range 11 {
		eleven = append(eleven, gcs.Rule{Prefix: fmt.Sprintf("f%d/", i)})
	}
	n := len(f.STSRequests())
	if _, _, err := gcs.DownscopeRules(ctx, nil, "source", f.Bucket, eleven); err == nil ||
		!strings.Contains(err.Error(), "at most 10") {
		t.Fatal(err)
	}
	if _, _, err := gcs.DownscopeRules(ctx, nil, "source", f.Bucket, eleven[:10]); err != nil {
		t.Fatal(err)
	}
	if _, _, err := gcs.DownscopeRules(ctx, nil, "source", f.Bucket, nil); err == nil {
		t.Fatal("no rules accepted")
	}
	if _, _, err := gcs.DownscopeRules(ctx, nil, "source", f.Bucket, []gcs.Rule{{Prefix: "no-slash"}}); err == nil {
		t.Fatal("bad prefix accepted")
	}
	if len(f.STSRequests()) != n+1 {
		t.Fatal("invalid rules were sent")
	}
}

func TestListSoftDeleted(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	f.SetNow(func() time.Time { return now })
	f.SetSoftDeleteDays(7)
	first := f.PutObject("docs/a.txt", []byte("one"), time.Time{})
	f.PutObject("docs/a.txt", []byte("two"), time.Time{}) // the first is soft-deleted by the overwrite
	b := f.PutObject("docs/b.txt", []byte("bee"), time.Time{})
	f.PutObject("other/c.txt", []byte("c"), time.Time{})
	if err := c.Delete(ctx, "docs/b.txt", nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, "other/c.txt", nil); err != nil {
		t.Fatal(err)
	}
	f.SetPageSize(1)

	var got []gcs.Object
	err := c.ListSoftDeleted(ctx, "docs/", func(o gcs.Object) error { got = append(got, o); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "docs/a.txt" || got[0].Generation != first.Generation || got[0].Size != 3 ||
		got[1].Name != "docs/b.txt" || got[1].Generation != b.Generation {
		t.Fatalf("%+v", got)
	}
	for _, o := range got {
		if !o.SoftDeleteTime.Equal(now) || !o.HardDeleteTime.Equal(now.Add(7*24*time.Hour)) {
			t.Fatalf("%s: %v %v", o.Name, o.SoftDeleteTime, o.HardDeleteTime)
		}
	}
	if q := f.LastQuery(gcstest.OpList); q.Get("softDeleted") != "true" || q.Get("prefix") != "docs/" ||
		!strings.Contains(q.Get("fields"), "softDeleteTime") {
		t.Fatal(q)
	}
	// a live listing doesn't show them, and live objects have no soft-delete times
	var live []gcs.Object
	if err := c.List(ctx, "docs/", "", func(o gcs.Object) error { live = append(live, o); return nil }, nil); err != nil {
		t.Fatal(err)
	}
	if len(live) != 1 || live[0].Name != "docs/a.txt" || !live[0].SoftDeleteTime.IsZero() {
		t.Fatalf("%+v", live)
	}
	// past the retention they are gone
	now = now.Add(8 * 24 * time.Hour)
	got = nil
	if err := c.ListSoftDeleted(ctx, "", func(o gcs.Object) error { got = append(got, o); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	// without soft delete nothing is kept
	f2 := gcstest.New(t)
	f2.PutObject("x", []byte("x"), time.Time{})
	f2.DeleteObject("x")
	if err := f2.Client(t).ListSoftDeleted(ctx, "", func(o gcs.Object) error {
		t.Fatal(o)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRestore(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ctx := context.Background()
	f.SetSoftDeleteDays(7)
	old := f.PutObject("docs/a.txt", []byte("one"), time.Unix(1_700_000_000, 0))
	if err := c.Delete(ctx, "docs/a.txt", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Stat(ctx, "docs/a.txt"); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatal(err)
	}
	o, err := c.Restore(ctx, "docs/a.txt", old.Generation)
	if err != nil {
		t.Fatal(err)
	}
	if o.Name != "docs/a.txt" || o.Size != 3 || o.Generation <= old.Generation || !o.MTime.Equal(old.MTime) {
		t.Fatalf("%+v", o)
	}
	if q := f.LastQuery(gcstest.OpRestore); q.Get("generation") != fmt.Sprint(old.Generation) ||
		q.Get("ifGenerationMatch") != "0" {
		t.Fatal(q)
	}
	if data := readAll(t, c, "docs/a.txt", 0, 0, -1); string(data) != "one" {
		t.Fatal(string(data))
	}
	// it is no longer soft-deleted
	if err := c.ListSoftDeleted(ctx, "", func(o gcs.Object) error { t.Fatal(o); return nil }); err != nil {
		t.Fatal(err)
	}
	// unknown generation
	if _, err := c.Restore(ctx, "docs/a.txt", 42); !errors.Is(err, gcs.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := c.Restore(ctx, "docs/a.txt", 0); err == nil {
		t.Fatal("generation 0 accepted")
	}

	// restoring over a live object: the live one is soft-deleted in turn
	v1 := f.PutObject("docs/b.txt", []byte("v1"), time.Time{})
	v2 := f.PutObject("docs/b.txt", []byte("v2"), time.Time{})
	if _, err := c.Restore(ctx, "docs/b.txt", v1.Generation); err != nil {
		t.Fatal(err)
	}
	if q := f.LastQuery(gcstest.OpRestore); q.Get("ifGenerationMatch") != fmt.Sprint(v2.Generation) {
		t.Fatal(q)
	}
	if data := readAll(t, c, "docs/b.txt", 0, 0, -1); string(data) != "v1" {
		t.Fatal(string(data))
	}
	var soft []string
	_ = c.ListSoftDeleted(ctx, "docs/b", func(o gcs.Object) error { soft = append(soft, o.Name); return nil })
	if len(soft) != 1 {
		t.Fatal(soft)
	}

	// an answer lost after the restore took effect: the retry finds the restored object
	v := f.PutObject("docs/c.txt", []byte("cee"), time.Time{})
	f.DeleteObject("docs/c.txt")
	f.LoseAnswer(gcstest.OpRestore, 1)
	o, err = c.Restore(ctx, "docs/c.txt", v.Generation)
	if err != nil {
		t.Fatal(err)
	}
	if o.Size != 3 {
		t.Fatalf("%+v", o)
	}
	if n := len(f.Names()); n != 3 {
		t.Fatal(f.Names())
	}

	// a 503 is retried
	v = f.PutObject("docs/d.txt", []byte("dee"), time.Time{})
	f.DeleteObject("docs/d.txt")
	f.Fail(gcstest.OpRestore, 1, 503)
	o, err = c.Restore(ctx, "docs/d.txt", v.Generation)
	if err != nil || o.Size != 3 {
		t.Fatal(o, err)
	}
	if f.Calls(gcstest.OpRestore) < 2 {
		t.Fatal("a 503 was not retried")
	}
}

func TestPrefixSize(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ctx := context.Background()
	f.PutObject("orgs/1/a", make([]byte, 10), time.Time{})
	f.PutObject("orgs/1/b/c", make([]byte, 20), time.Time{})
	f.PutObject("orgs/1/b/d/", nil, time.Time{})
	f.PutObject("orgs/12/x", make([]byte, 1000), time.Time{})
	f.SetPageSize(1)
	bytes, objects, err := c.PrefixSize(ctx, "orgs/1/")
	if err != nil {
		t.Fatal(err)
	}
	if bytes != 30 || objects != 3 {
		t.Fatal(bytes, objects)
	}
	if q := f.LastQuery(gcstest.OpList); q.Get("delimiter") != "" || !strings.Contains(q.Get("fields"), "size") ||
		strings.Contains(q.Get("fields"), "metadata") {
		t.Fatal(q)
	}
	if b, n, err := c.PrefixSize(ctx, "none/"); err != nil || b != 0 || n != 0 {
		t.Fatal(b, n, err)
	}
	f.Fail(gcstest.OpList, 1, 503)
	if b, _, err := c.PrefixSize(ctx, ""); err != nil || b != 1030 {
		t.Fatal(b, err)
	}
}

// RestoreIfAbsent never replaces a live object: the restore is sent with ifGenerationMatch=0, so it fails with
// ErrPrecondition when one exists (atomic, whoever wrote it meanwhile).
func TestRestoreIfAbsent(t *testing.T) {
	f := gcstest.New(t)
	c := f.Client(t)
	ctx := context.Background()
	f.SetSoftDeleteDays(7)
	v1 := f.PutObject("docs/b.txt", []byte("v1"), time.Time{})
	f.PutObject("docs/b.txt", []byte("v2"), time.Time{})
	if _, err := c.RestoreIfAbsent(ctx, "docs/b.txt", v1.Generation); !errors.Is(err, gcs.ErrPrecondition) {
		t.Fatal(err)
	}
	if q := f.LastQuery(gcstest.OpRestore); q.Get("ifGenerationMatch") != "0" {
		t.Fatal(q)
	}
	if data := readAll(t, c, "docs/b.txt", 0, 0, -1); string(data) != "v2" {
		t.Fatal("the live object was replaced:", string(data))
	}

	v := f.PutObject("docs/c.txt", []byte("cee"), time.Time{})
	f.DeleteObject("docs/c.txt")
	o, err := c.RestoreIfAbsent(ctx, "docs/c.txt", v.Generation)
	if err != nil || o.Size != 3 {
		t.Fatal(o, err)
	}
	if q := f.LastQuery(gcstest.OpRestore); q.Get("ifGenerationMatch") != "0" {
		t.Fatal(q)
	}

	// an answer lost after the restore took effect: the retry's 412 is the restored object, success
	v = f.PutObject("docs/d.txt", []byte("dee"), time.Time{})
	f.DeleteObject("docs/d.txt")
	f.LoseAnswer(gcstest.OpRestore, 1)
	if o, err = c.RestoreIfAbsent(ctx, "docs/d.txt", v.Generation); err != nil || o.Size != 3 {
		t.Fatal(o, err)
	}
}
