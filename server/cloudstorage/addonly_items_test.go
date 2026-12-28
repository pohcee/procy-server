package cloudstorage_test

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cloudstorage/storetest"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

// bucketWith is a client of the fake's bucket with token tok.
func bucketWith(t *testing.T, f *gcstest.Fake, tok storage.Token) *gcs.Client {
	t.Helper()
	o := f.Options()
	o.Tokens, o.Attempts = gcs.StaticToken(tok.AccessToken), 1
	c, err := gcs.New(o)
	require.NoError(t, err)
	return c
}

// Each item of an add-only location gets a location of its own with its folder, and tokens for that folder only: a
// device's backup can't list, read or add in another device's folder of the same location.
func TestAddOnlyTokensPerItem(t *testing.T) {
	h, f, svc := procyHarness(t)
	h.devs.set("c2", cloudstorage.Device{Found: true, Connected: true, Name: "db-02", StorageVersion: storage.VersionBackup,
		SecretsKey: h.devs.get("c1").SecretsKey})
	l := storetest.NewAddOnly("Vault", f.Bucket)
	l.Secret = "enc:" + string(f.ServiceAccountKeyJSON())
	require.NoError(t, h.store.InsertLocation(ctxA, l))
	ba := storetest.NewBackup("c1", l.ID, "web-01/nightly/", 6)
	require.NoError(t, h.store.Backups().InsertBackup(ctxA, ba))
	bb := storetest.NewBackup("c2", l.ID, "db-02/nightly/", 6)
	require.NoError(t, h.store.Backups().InsertBackup(ctxA, bb))
	d := storetest.DriveInFolder(storetest.NewDrive("c1", l.ID, "/mnt/public"), "public/")
	d.ReadOnly = true
	require.NoError(t, h.store.InsertDrive(ctxA, d))

	require.NoError(t, svc.Push(ctxA, "c1"))
	put := h.pusher.last().Put
	backupLoc, driveLoc := cloudstorage.ItemLocationID(l.ID, ba.ID), cloudstorage.ItemLocationID(l.ID, d.ID)
	assert.ElementsMatch(t, []storage.Location{
		{ID: backupLoc, Kind: "gcs", Bucket: f.Bucket, Prefix: "procy/web-01/nightly/", Access: storage.AccessKey},
		{ID: driveLoc, Kind: "gcs", Bucket: f.Bucket, Prefix: "procy/public/", Access: storage.AccessKey},
	}, put.Locations)
	require.Len(t, put.Copies, 1)
	assert.Equal(t, backupLoc, put.Copies[0].LocationID)
	assert.Equal(t, "", put.Copies[0].Prefix, "the object names stay the same")
	require.Len(t, put.Drives, 1)
	assert.Equal(t, driveLoc, put.Drives[0].LocationID)
	assert.Equal(t, "", put.Drives[0].Prefix)
	secrets := h.open(t, put.Sealed)
	assert.Len(t, secrets.Tokens, 2)
	tokA := secrets.Tokens[storage.TokenKey(backupLoc, true)]
	ro := secrets.Tokens[storage.TokenKey(driveLoc, false)]
	rules, ok := f.Rules(ro.AccessToken)
	require.True(t, ok)
	assert.Equal(t, []gcs.Rule{{Prefix: "procy/public/"}}, rules, "a read-only drive reads only its folder")

	require.NoError(t, svc.Push(ctxA, "c2"))
	put2 := h.pusher.last().Put
	tokB := h.open(t, put2.Sealed).Tokens[storage.TokenKey(cloudstorage.ItemLocationID(l.ID, bb.ID), true)]
	require.NotEmpty(t, tokB.AccessToken)
	assert.NotEqual(t, tokA.AccessToken, tokB.AccessToken, "a token per folder")

	// the same token again while it is valid
	require.NoError(t, svc.Push(ctxA, "c1"))
	assert.Equal(t, tokA.AccessToken, h.open(t, h.pusher.last().Put.Sealed).Tokens[storage.TokenKey(backupLoc, true)].AccessToken)

	f.PutObject("procy/db-02/nightly/2026-12-28/db.bak", []byte("theirs"), time.Time{})
	ctx := context.Background()
	a := bucketWith(t, f, tokA)
	none := func(gcs.Object) error { return nil }
	assert.Error(t, a.List(ctx, "procy/db-02/nightly/", "", none, nil), "list B's folder")
	assert.Error(t, a.List(ctx, "procy/", "", none, nil), "list the whole location")
	if rc, err := a.Read(ctx, "procy/db-02/nightly/2026-12-28/db.bak", 0, 0, -1); err == nil {
		_, err = io.ReadAll(rc)
		_ = rc.Close()
		assert.Error(t, err, "read in B's folder")
	}
	zero := int64(0)
	_, err := a.Put(ctx, "procy/db-02/nightly/2026-12-29/db.bak", bytes.NewReader([]byte("x")), 1, gcs.PutOptions{IfGenerationMatch: &zero})
	assert.Error(t, err, "add in B's folder")
	_, _, ok = f.Object("procy/db-02/nightly/2026-12-29/db.bak")
	assert.False(t, ok)

	// its own folder works
	_, err = a.Put(ctx, "procy/web-01/nightly/2026-12-28/db.bak", bytes.NewReader([]byte("mine")), 4, gcs.PutOptions{IfGenerationMatch: &zero})
	require.NoError(t, err)
	var names []string
	require.NoError(t, a.List(ctx, "procy/web-01/nightly/", "", func(o gcs.Object) error {
		names = append(names, o.Name)
		return nil
	}, nil))
	assert.Equal(t, []string{"procy/web-01/nightly/2026-12-28/db.bak"}, names)
	rc, err := a.Read(ctx, "procy/web-01/nightly/2026-12-28/db.bak", 0, 0, -1)
	require.NoError(t, err)
	data, err := io.ReadAll(rc)
	_ = rc.Close()
	require.NoError(t, err)
	assert.Equal(t, "mine", string(data))
	_, err = a.Put(ctx, "procy/web-01/nightly/2026-12-28/db.bak", bytes.NewReader([]byte("new")), 3, gcs.PutOptions{})
	assert.Error(t, err, "still add-only")

	// B works in its own folder only
	b := bucketWith(t, f, tokB)
	assert.Error(t, b.List(ctx, "procy/web-01/nightly/", "", none, nil))
	assert.NoError(t, b.List(ctx, "procy/db-02/nightly/", "", none, nil))
}

// An item of a location that isn't add-only is sent as before: the location itself, the item's folder in it.
func TestOrdinaryLocationUnchanged(t *testing.T) {
	h := newHarness(t)
	c := storetest.NewCopy("c1", h.loc.ID)
	require.NoError(t, h.store.InsertCopy(ctxA, c))
	require.NoError(t, h.svc.Push(ctxA, "c1"))
	put := h.pusher.last().Put
	require.Len(t, put.Locations, 1)
	assert.Equal(t, h.loc.ID, put.Locations[0].ID)
	assert.Equal(t, h.loc.Prefix, put.Locations[0].Prefix)
	require.Len(t, put.Copies, 1)
	assert.Equal(t, h.loc.ID, put.Copies[0].LocationID)
	assert.Equal(t, c.Prefix, put.Copies[0].Prefix)
	assert.Contains(t, h.open(t, put.Sealed).Tokens, storage.TokenKey(h.loc.ID, true))
}
