// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package gcstest_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

// an add-only token adds and reads objects, and can't replace or delete them.
func TestAddOnlyToken(t *testing.T) {
	ctx := context.Background()
	f := gcstest.New(t)
	f.PutObject("a/old", []byte("old"), time.Time{})
	o := f.Options()
	o.Tokens = gcs.StaticToken(f.ScopedToken(gcs.Rule{Prefix: "a/", Write: true, AddOnly: true}))
	c, err := gcs.New(o)
	if err != nil {
		t.Fatal(err)
	}
	zero := int64(0)
	if _, err := c.Put(ctx, "a/new", bytes.NewReader([]byte("x")), 1, gcs.PutOptions{IfGenerationMatch: &zero}); err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, err := c.Stat(ctx, "a/old"); err != nil {
		t.Fatalf("read: %v", err)
	}
	if _, err := c.Put(ctx, "a/old", bytes.NewReader([]byte("y")), 1, gcs.PutOptions{IfGenerationMatch: &zero}); !errors.Is(err, gcs.ErrPrecondition) {
		t.Errorf("add over an object: %v, want the precondition's error", err)
	}
	if _, err := c.Put(ctx, "a/old", bytes.NewReader([]byte("y")), 1, gcs.PutOptions{}); !forbidden(err) {
		t.Errorf("replace: %v", err)
	}
	up, err := c.StartUpload(ctx, "a/old", 1, gcs.PutOptions{})
	if err == nil {
		_, err = up.Send(ctx, bytes.NewReader([]byte("y")), nil)
	}
	if !forbidden(err) {
		t.Errorf("replace in a resumable upload: %v", err)
	}
	if err := c.Delete(ctx, "a/old", nil); !forbidden(err) {
		t.Errorf("delete: %v", err)
	}
	if b, _, _ := f.Object("a/old"); string(b) != "old" {
		t.Errorf("a/old is %q", b)
	}
}

func forbidden(err error) bool {
	var ge *gcs.Error
	return errors.As(err, &ge) && ge.Status == 403
}

// the fake's STS makes add-only tokens of the boundary gcs sends.
func TestAddOnlySTS(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	tok, _, err := gcs.DownscopeRules(context.Background(), nil, "source", f.Bucket,
		[]gcs.Rule{{Prefix: "a/", Write: true, AddOnly: true}})
	if err != nil {
		t.Fatal(err)
	}
	rules, ok := f.Rules(tok)
	if !ok || len(rules) != 1 || !rules[0].AddOnly || !rules[0].Write {
		t.Fatalf("%+v", rules)
	}
}
