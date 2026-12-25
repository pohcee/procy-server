package cloudstorage_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cloudstorage/storetest"
	"github.com/pohcee/procy-server/share/storage"
)

// fakeShared is shared storage that may move, fill up or be turned off.
type fakeShared struct {
	mu    sync.Mutex
	place *cloudstorage.SharedPlace
	mints []string
}

func (f *fakeShared) set(bucket, prefix string, full bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if bucket == "" {
		f.place = nil
		return
	}
	f.place = &cloudstorage.SharedPlace{Name: "Shared storage", Bucket: bucket, Prefix: prefix, Full: full,
		Token: func(_ context.Context, folders []string, write bool) (storage.Token, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			name := fmt.Sprintf("shared-%s/%s%v-%v", bucket, prefix, folders, write)
			f.mints = append(f.mints, name)
			return storage.Token{AccessToken: name, Expires: time.Now().Add(time.Hour)}, nil
		}}
}

func (f *fakeShared) DevicePlace(context.Context) (*cloudstorage.SharedPlace, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.place, nil
}

func newSharedHarness(t *testing.T) (*harness, *fakeShared) {
	t.Helper()
	h := newHarness(t)
	sh := &fakeShared{}
	svc, err := cloudstorage.NewService(context.Background(), cloudstorage.Options{Store: h.store, Vault: h.vault,
		Devices: h.devs, Pusher: h.pusher, Google: h.google, Shared: sh, Debounce: 20 * time.Millisecond})
	require.NoError(t, err)
	h.svc = svc
	return h, sh
}

func TestSharedLocationInPut(t *testing.T) {
	h, sh := newSharedHarness(t)
	sh.set("example-shared", "shared/", false)
	up := storetest.InFolder(storetest.NewCopy("c1", cloudstorage.SharedID), "devices/web-01/")
	require.NoError(t, h.store.InsertCopy(ctxA, up))
	down := storetest.InFolder(storetest.NewCopy("c1", cloudstorage.SharedID), "common/")
	down.Direction, down.Deletions = storage.Download, storage.DeletionsKeep
	require.NoError(t, h.store.InsertCopy(ctxA, down))
	other := storetest.NewCopy("c1", h.loc.ID) // an ordinary location beside it
	require.NoError(t, h.store.InsertCopy(ctxA, other))

	require.NoError(t, h.svc.Push(ctxA, "c1"))
	put := h.pusher.last().Put
	require.Len(t, put.Locations, 2)
	var shared storage.Location
	for _, l := range put.Locations {
		if l.ID == cloudstorage.SharedID {
			shared = l
		}
	}
	assert.Equal(t, storage.Location{ID: cloudstorage.SharedID, Kind: "gcs", Bucket: "example-shared", Prefix: "shared/",
		Access: storage.AccessKey}, shared, "resolved, and no Full for a client before StorageVersion 2")
	require.Len(t, put.Copies, 3)
	for _, c := range put.Copies {
		if c.ID == up.ID {
			assert.Equal(t, cloudstorage.SharedID, c.LocationID)
			assert.Equal(t, "devices/web-01/", c.Prefix)
		}
	}
	secrets := h.open(t, put.Sealed)
	assert.Equal(t, "shared-example-shared/shared/[devices/web-01/]-true", secrets.Tokens[storage.TokenKey(cloudstorage.SharedID, true)].AccessToken,
		"limited to the folders of the device's items")
	assert.Equal(t, "shared-example-shared/shared/[common/]-false", secrets.Tokens[storage.TokenKey(cloudstorage.SharedID, false)].AccessToken)

	// full: a client that knows it is told; every client gets read-only tokens
	sh.set("example-shared", "shared/", true)
	h.devs.set("c1", func() cloudstorage.Device { d := h.devs.get("c1"); d.StorageVersion = storage.VersionFull; return d }())
	require.NoError(t, h.svc.Push(ctxA, "c1"))
	put = h.pusher.last().Put
	for _, l := range put.Locations {
		if l.ID == cloudstorage.SharedID {
			assert.True(t, l.Full)
		}
	}
	secrets = h.open(t, put.Sealed)
	assert.Equal(t, "shared-example-shared/shared/[devices/web-01/]-false", secrets.Tokens[storage.TokenKey(cloudstorage.SharedID, true)].AccessToken)

	// moved: the next put has the new place (the device's index is of its bucket and folder: a fresh one)
	sh.set("example-elsewhere", "", false)
	require.NoError(t, h.svc.Push(ctxA, "c1"))
	for _, l := range h.pusher.last().Put.Locations {
		if l.ID == cloudstorage.SharedID {
			assert.Equal(t, "example-elsewhere", l.Bucket)
			assert.False(t, l.Full)
		}
	}

	// off: the items are left out, saying why
	sh.set("", "", false)
	require.NoError(t, h.svc.Push(ctxA, "c1"))
	put = h.pusher.last().Put
	require.Len(t, put.Copies, 1)
	assert.Equal(t, other.ID, put.Copies[0].ID)
	st, err := h.store.ListStatus(ctxA, "c1")
	require.NoError(t, err)
	n := 0
	for _, s := range st {
		if s.ID == up.ID || s.ID == down.ID {
			assert.True(t, strings.Contains(string(s.Accept), "shared storage is off"), string(s.Accept))
			n++
		}
	}
	assert.Equal(t, 2, n)
}

func TestSharedChangedPushesItsDevices(t *testing.T) {
	h, sh := newSharedHarness(t)
	sh.set("example-shared", "", false)
	require.NoError(t, h.store.InsertCopy(ctxA, storetest.InFolder(storetest.NewCopy("c1", cloudstorage.SharedID), "devices/web-01/")))
	h.svc.SharedChanged(ctxA)
	require.Eventually(t, func() bool { return h.pusher.count() == 1 }, 5*time.Second, 10*time.Millisecond)
}
