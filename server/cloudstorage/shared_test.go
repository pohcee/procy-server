package cloudstorage_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cloudstorage/storetest"
	"github.com/pohcee/procy-server/server/sharedstorage"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// fakeShared is shared storage that may move, fill up or be turned off.
type fakeShared struct {
	mu    sync.Mutex
	place *cloudstorage.SharedPlace
	mints []string
	wrote []int64
	procy bool
}

func (f *fakeShared) InProcy(context.Context) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.procy
}

func (f *fakeShared) DeviceWrote(_ context.Context, n int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.wrote = append(f.wrote, n)
}

func (f *fakeShared) written() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int64(nil), f.wrote...)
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

	// full: a client before StorageVersion 2 can't be told, so its token is read only
	sh.set("example-shared", "shared/", true)
	require.NoError(t, h.svc.Push(ctxA, "c1"))
	secrets = h.open(t, h.pusher.last().Put.Sealed)
	assert.Equal(t, "shared-example-shared/shared/[devices/web-01/]-false", secrets.Tokens[storage.TokenKey(cloudstorage.SharedID, true)].AccessToken)

	// a client that knows it is told, and keeps its write token: it holds uploads itself, and its deletions (two-way
	// copies, cloud drives) still free space
	h.devs.set("c1", func() cloudstorage.Device { d := h.devs.get("c1"); d.StorageVersion = storage.VersionFull; return d }())
	require.NoError(t, h.svc.Push(ctxA, "c1"))
	put = h.pusher.last().Put
	for _, l := range put.Locations {
		if l.ID == cloudstorage.SharedID {
			assert.True(t, l.Full)
		}
	}
	secrets = h.open(t, put.Sealed)
	assert.Equal(t, "shared-example-shared/shared/[devices/web-01/]-true", secrets.Tokens[storage.TokenKey(cloudstorage.SharedID, true)].AccessToken)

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

// I4: what devices upload into shared storage counts at once (the increase of each item's uploaded bytes, or its
// total when the client started again); other locations' uploads and downloads don't.
func TestDeviceCopyBytesCountTowardSharedStorage(t *testing.T) {
	h, sh := newSharedHarness(t)
	sh.set("example-shared", "", false)
	up := storetest.InFolder(storetest.NewCopy("c1", cloudstorage.SharedID), "devices/web-01/")
	require.NoError(t, h.store.InsertCopy(ctxA, up))
	other := storetest.NewCopy("c1", h.loc.ID)
	require.NoError(t, h.store.InsertCopy(ctxA, other))
	d := storetest.NewDrive("c1", cloudstorage.SharedID, "S:")
	require.NoError(t, h.store.InsertDrive(ctxA, d))
	report := func(shared, elsewhere, drive int64) {
		h.svc.Report(ctxA, "c1", storage.Report{
			Copies: []storage.CopyStatus{{ID: up.ID, UploadedBytes: shared, DownloadedBytes: 999},
				{ID: other.ID, UploadedBytes: elsewhere}},
			Drives: []storage.DriveStatus{{ID: d.ID, UploadedB: drive}}})
	}
	report(100, 1000, 5)
	report(250, 5000, 5)
	report(40, 0, 7) // the client started again
	report(40, 0, 7) // nothing new
	assert.Equal(t, []int64{105, 150, 42}, sh.written())
}

// I3: a device whose token of shared storage in Procy storage can't be made is told so in general words: never the
// operators' account nor Google's answer.
func TestDeviceProblemHidesProcyAccount(t *testing.T) {
	h := newHarness(t)
	shared, err := sharedstorage.NewService(sharedstorage.Options{Store: sharedstorage.NewSQLiteStore(h.db, quiet),
		Locations: h.store, Procy: failingProcy{}, Log: quiet})
	require.NoError(t, err)
	_, err = shared.Set(ctxA, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy}, "root")
	require.NoError(t, err)
	h.svc, err = cloudstorage.NewService(context.Background(), cloudstorage.Options{Store: h.store, Vault: h.vault,
		Devices: h.devs, Pusher: h.pusher, Google: h.google, Shared: shared, Debounce: 20 * time.Millisecond, Log: quiet})
	require.NoError(t, err)
	require.NoError(t, h.store.InsertCopy(ctxA, storetest.InFolder(storetest.NewCopy("c1", cloudstorage.SharedID), "devices/web-01/")))
	require.NoError(t, h.svc.Push(ctxA, "c1"))
	st, err := h.store.ListStatus(ctxA, "c1")
	require.NoError(t, err)
	found := false
	for _, s := range st {
		if s.Kind == cloudstorage.KindDevice {
			found = true
			v := cloudstorage.DeviceViewOf("c1", h.devs.get("c1"), &s)
			assert.Contains(t, v.PushError, "Procy storage can't")
			assert.NotContains(t, v.PushError, "operator-sa")
			assert.NotContains(t, v.PushError, "PERMISSION_DENIED")
		}
	}
	assert.True(t, found)
}

// failingProcy is Procy storage whose own account can't get a token.
type failingProcy struct{}

func (failingProcy) Token(context.Context) (string, error) {
	return "", errors.New("operator-sa@procy-prod.iam.gserviceaccount.com: Google says 403 PERMISSION_DENIED")
}
func (failingProcy) Bucket() string              { return "example-procy" }
func (failingProcy) Prefix(tid tenant.ID) string { return "orgs/" + string(tid) + "/" }
func (failingProcy) Usage(context.Context, tenant.ID) (*sharedstorage.ProcyUsage, error) {
	return &sharedstorage.ProcyUsage{LimitBytes: 10}, nil
}
func (failingProcy) ScheduleDeletion(context.Context, tenant.ID) error { return nil }
func (failingProcy) CancelDeletion(context.Context, tenant.ID) error   { return nil }
func (failingProcy) Wrote(context.Context, tenant.ID, int64)           {}

// B: in Procy storage, what devices report of their items in shared storage never shows the operators' service
// account nor Google's words (they are logged on the server); items of the organization's own locations keep them.
func TestDeviceReportHidesProcyDetails(t *testing.T) {
	h, sh := newSharedHarness(t)
	sh.set("example-procy", "orgs/t/", false)
	sh.procy = true
	up := storetest.InFolder(storetest.NewCopy("c1", cloudstorage.SharedID), "devices/web-01/")
	require.NoError(t, h.store.InsertCopy(ctxA, up))
	other := storetest.NewCopy("c1", h.loc.ID)
	require.NoError(t, h.store.InsertCopy(ctxA, other))
	d := storetest.NewDrive("c1", cloudstorage.SharedID, "S:")
	require.NoError(t, h.store.InsertDrive(ctxA, d))
	const google = `gcs: put "orgs/t/devices/web-01/a.txt": 403 operator-sa@procy-prod.iam.gserviceaccount.com does ` +
		`not have storage.objects.create access to the Google Cloud Storage object. (the credentials lack a permission on the bucket)`
	h.svc.Report(ctxA, "c1", storage.Report{
		Copies: []storage.CopyStatus{
			{ID: up.ID, State: storage.StateError, Message: "3 files failed: " + google,
				Errors: []storage.PathError{{Path: "a.txt", Message: google}, {Path: "b.txt", Message: "open b.txt: permission denied"}}},
			{ID: other.ID, State: storage.StateError, Message: google}},
		Drives: []storage.DriveStatus{{ID: d.ID, State: "error", Message: "uploads fail: sa-2@x-1.iam.gserviceaccount.com denied"}}})
	sts, err := h.store.ListStatus(ctxA, "c1")
	require.NoError(t, err)
	seen := 0
	for _, st := range sts {
		info := string(st.Info)
		switch st.ID {
		case up.ID, d.ID:
			seen++
			assert.NotContains(t, info, "gserviceaccount.com", st.ID)
			assert.NotContains(t, info, "does not have", st.ID)
			assert.Contains(t, info, cloudstorage.ProcyHidden, st.ID)
		case other.ID:
			seen++
			assert.Contains(t, info, "operator-sa@procy-prod.iam.gserviceaccount.com", "the organization's own location")
		}
	}
	assert.Equal(t, 3, seen)
	v := cloudstorage.StatusView(cloudstorage.KindCopy, statusOf(sts, up.ID), h.devs.get("c1"))
	require.NotNil(t, v.Copy)
	require.Len(t, v.Copy.Errors, 2)
	assert.Equal(t, `gcs: put "orgs/t/devices/web-01/a.txt": 403 `+cloudstorage.ProcyHidden, v.Copy.Errors[0].Message,
		"what failed and Google's status are kept")
	assert.Equal(t, "open b.txt: permission denied", v.Copy.Errors[1].Message, "the device's own words stay")
}

// What a device process stored (it can't tell where shared storage is) is hidden when it is read.
func TestHideProcyStatus(t *testing.T) {
	const google = `gcs: delete "x": 403 sa@p-1.iam.gserviceaccount.com does not have storage.objects.delete access.`
	v := cloudstorage.ItemStatus{State: storage.StateError, Message: google,
		Copy:  &storage.CopyStatus{Message: google, Errors: []storage.PathError{{Path: "x", Message: google}}},
		Drive: &storage.DriveStatus{Message: "x " + google}}
	h := cloudstorage.HideProcyStatus(v)
	assert.Equal(t, `gcs: delete "x": 403 `+cloudstorage.ProcyHidden, h.Message)
	assert.Equal(t, `gcs: delete "x": 403 `+cloudstorage.ProcyHidden, h.Copy.Message)
	assert.Equal(t, `gcs: delete "x": 403 `+cloudstorage.ProcyHidden, h.Copy.Errors[0].Message)
	assert.Equal(t, `x gcs: delete "x": 403 `+cloudstorage.ProcyHidden, h.Drive.Message)
	assert.Equal(t, google, v.Copy.Errors[0].Message, "the original isn't changed")
	assert.Equal(t, "nothing to hide", cloudstorage.HideProcyMessage("nothing to hide"))
	assert.Equal(t, "gcs: metadata token: 403 "+cloudstorage.ProcyHidden,
		cloudstorage.HideProcyMessage("gcs: metadata token: 403 Forbidden"))
	assert.Equal(t, "upload: "+cloudstorage.ProcyHidden, cloudstorage.HideProcyMessage("upload: denied to a-b@c-d.iam.gserviceaccount.com"))
}

func statusOf(sts []cloudstorage.Status, id string) *cloudstorage.Status {
	for i := range sts {
		if sts[i].ID == id {
			return &sts[i]
		}
	}
	return nil
}

// While full, a device with a writable cloud drive in shared storage still gets a read-only token: the procy helper
// of device cloud drives doesn't know Location.Full yet and would upload freely with a write token.
func TestSharedFullDriveKeepsReadOnlyToken(t *testing.T) {
	h, sh := newSharedHarness(t)
	sh.set("example-shared", "", true)
	h.devs.set("c1", func() cloudstorage.Device { d := h.devs.get("c1"); d.StorageVersion = storage.VersionFull; return d }())
	require.NoError(t, h.store.InsertCopy(ctxA, storetest.InFolder(storetest.NewCopy("c1", cloudstorage.SharedID), "devices/web-01/")))
	d := storetest.NewDrive("c1", cloudstorage.SharedID, "S:")
	require.True(t, d.Writes())
	require.NoError(t, h.store.InsertDrive(ctxA, d))
	require.NoError(t, h.svc.Push(ctxA, "c1"))
	secrets := h.open(t, h.pusher.last().Put.Sealed)
	assert.True(t, strings.HasSuffix(secrets.Tokens[storage.TokenKey(cloudstorage.SharedID, true)].AccessToken, "-false"))

	sh.set("example-shared", "", false)
	require.NoError(t, h.svc.Push(ctxA, "c1"))
	secrets = h.open(t, h.pusher.last().Put.Sealed)
	assert.True(t, strings.HasSuffix(secrets.Tokens[storage.TokenKey(cloudstorage.SharedID, true)].AccessToken, "-true"))
}
