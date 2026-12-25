package chserver

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/cloudstorage"
	cloudstoragetest "github.com/pohcee/procy-server/server/cloudstorage/storetest"
	"github.com/pohcee/procy-server/server/notifications"
	"github.com/pohcee/procy-server/server/procystorage"
	"github.com/pohcee/procy-server/server/sharedstorage"
	"github.com/pohcee/procy-server/share/i18n"
	"github.com/pohcee/procy-server/share/refs"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
	"github.com/pohcee/procy-server/share/tenant"
)

type sentMails struct {
	got []notifications.NotificationData
}

func (s *sentMails) Dispatch(_ context.Context, id refs.Identifiable, n notifications.NotificationData) (refs.Identifiable, error) {
	s.got = append(s.got, n)
	return id, nil
}

// Administrators with an email address get the mail, each in their language; others don't.
func TestProcyStorageMailsAdmins(t *testing.T) {
	sent := &sentMails{}
	m := procyStorageMailer{
		users: func(ctx context.Context) ([]*users.User, error) {
			tid, err := tenant.FromContext(ctx)
			require.NoError(t, err)
			assert.Equal(t, tenant.ID("org-a"), tid)
			return []*users.User{
				{Username: "ada@example.com", Groups: []string{users.Administrators}},
				{Username: "root", TwoFASendTo: "root@example.com", Groups: []string{users.Administrators}},
				{Username: "noaddress", Groups: []string{users.Administrators}},
				{Username: "member@example.com", Groups: []string{"ops"}},
			}, nil
		},
		lang: func(_ context.Context, username string) i18n.Lang {
			if username == "root" {
				return i18n.German
			}
			return ""
		},
		d: sent,
	}
	require.NoError(t, m.MailAdmins(context.Background(), "org-a", func(l i18n.Lang) (string, string) {
		return "subject " + string(l), "body"
	}))
	require.Len(t, sent.got, 2)
	assert.Equal(t, []string{"ada@example.com"}, sent.got[0].Recipients)
	assert.Equal(t, "subject en", sent.got[0].Subject)
	assert.Equal(t, []string{"root@example.com"}, sent.got[1].Recipients)
	assert.Equal(t, "subject de", sent.got[1].Subject)
	assert.Equal(t, string(notifications.TargetMail), sent.got[0].Target)
}

// A deleted organization's Procy storage folder is scheduled for deletion with its rows; what Procy storage does is in
// the organization's audit log.
func TestProcyStorageOnOrganizationDeletion(t *testing.T) {
	a := newCredentialsAPI(t, func(c *chconfig.Config) {
		c.CloudStorage = chconfig.CloudStorageConfig{Enabled: true, TokenLifetime: time.Hour, PushInterval: 30 * time.Minute,
			StatusRetention: 30 * 24 * time.Hour, ProcyBucket: "example-procy", ProcyPrefix: "orgs/", ProcyDefaultLimit: "10GB"}
	})
	require.NotNil(t, a.repos.ProcyStorage, "a store with procy_bucket")
	ctx := storageTestCtx()
	if a.al.features != nil {
		on, limit, err := procyFeatures{a.al.features}.ProcyStorage(ctx, tenant.Default)
		require.NoError(t, err)
		assert.True(t, on, "a server without operators: on")
		assert.Nil(t, limit, "the default limit")
	}
	require.NoError(t, a.al.beforeDeleteOrganization(ctx, tenant.Default), "without Procy storage: nothing to do")

	f := gcstest.New(t)
	cfg := procystorage.Config{Bucket: f.Bucket, Prefix: "orgs/", DefaultLimit: 10 << 30}
	svc, err := procystorage.NewService(procystorage.Options{Config: cfg, Store: a.repos.ProcyStorage, Source: procyTestSource{cfg},
		Bucket: procystorage.GCSBucket{C: f.Client(t)}, Audit: procyStorageAudit{al: a.al}, Log: testLog})
	require.NoError(t, err)
	a.al.procyStorage = svc
	f.PutObject("orgs/default/a.txt", []byte("x"), time.Now())

	require.NoError(t, svc.ScheduleDeletion(ctx, tenant.Default, procystorage.ReasonTurnedOff))
	var found bool
	for _, e := range (&storageTestAPI{credentialsAPI: a}).storageAudit() {
		if e.Application == procystorage.AuditApplication && e.Action == procystorage.ActionDeleteSchedule {
			found = true
			assert.Equal(t, "procy-storage", e.Username)
			assert.Equal(t, "default", e.ID)
		}
	}
	assert.True(t, found, "audit-logged")

	require.NoError(t, a.al.beforeDeleteOrganization(ctx, tenant.Default))
	st, err := a.repos.ProcyStorage.Get(ctx, tenant.Default)
	require.NoError(t, err)
	assert.Equal(t, procystorage.ReasonOrganizationDeleted, st.DeleteReason)
	require.NotNil(t, st.DeleteAfter)
}

type procyTestSource struct{ cfg procystorage.Config }

func (s procyTestSource) Token(context.Context) (string, error) { return "t", nil }
func (s procyTestSource) Bucket() string                        { return s.cfg.Bucket }
func (s procyTestSource) Prefix(tid tenant.ID) string           { return s.cfg.OrgPrefix(tid) }

// Shared storage reaches Procy storage through sharedProcy: usage, written bytes and the deletion of the folder.
func TestSharedProcy(t *testing.T) {
	a := newCredentialsAPI(t, func(c *chconfig.Config) {
		c.CloudStorage = chconfig.CloudStorageConfig{Enabled: true, TokenLifetime: time.Hour, PushInterval: 30 * time.Minute,
			StatusRetention: 30 * 24 * time.Hour, ProcyBucket: "example-procy", ProcyPrefix: "orgs/", ProcyDefaultLimit: "10GB"}
	})
	require.NotNil(t, a.repos.ProcyStorage)
	ctx := storageTestCtx()
	f := gcstest.New(t)
	cfg := procystorage.Config{Bucket: f.Bucket, Prefix: "orgs/", DefaultLimit: 1000}
	svc, err := procystorage.NewService(procystorage.Options{Config: cfg, Store: a.repos.ProcyStorage, Source: procyTestSource{cfg},
		Bucket: procystorage.GCSBucket{C: f.Client(t)}, Audit: procyStorageAudit{al: a.al}, Log: testLog})
	require.NoError(t, err)
	p := sharedProcy{svc: svc, log: testLog}

	assert.Equal(t, f.Bucket, p.Bucket())
	assert.Equal(t, "orgs/default/", p.Prefix(tenant.Default))
	u, err := p.Usage(ctx, tenant.Default)
	require.NoError(t, err)
	assert.Equal(t, int64(1000), u.LimitBytes)
	assert.False(t, u.Full)

	p.Wrote(ctx, tenant.Default, 1500)
	u, err = p.Usage(ctx, tenant.Default)
	require.NoError(t, err)
	assert.Equal(t, int64(1500), u.Bytes)
	assert.True(t, u.Full, "over the limit")

	f.PutObject("orgs/default/a.txt", []byte("x"), time.Now())
	require.NoError(t, p.ScheduleDeletion(ctx, tenant.Default))
	st, err := a.repos.ProcyStorage.Get(ctx, tenant.Default)
	require.NoError(t, err)
	assert.Equal(t, procystorage.ReasonTurnedOff, st.DeleteReason)
	require.NoError(t, p.CancelDeletion(ctx, tenant.Default))
	u, err = p.Usage(ctx, tenant.Default)
	require.NoError(t, err)
	assert.Nil(t, u.DeleteAfter, "back to Procy storage: kept")

	// shared storage set up before Procy storage gets it afterwards
	require.NotNil(t, a.al.shared)
	assert.False(t, a.al.shared.service.ProcyOffered())
	a.al.shared.service.SetProcy(p, svc.Enabled, "")
	assert.True(t, a.al.shared.service.ProcyOffered())
}

// Procy storage tells whether an organization uses it from shared storage's settings: on, in Procy storage.
func TestSharedOnInProcy(t *testing.T) {
	a := newCredentialsAPI(t, func(c *chconfig.Config) {
		c.CloudStorage = chconfig.CloudStorageConfig{Enabled: true, TokenLifetime: time.Hour, PushInterval: 30 * time.Minute,
			StatusRetention: 30 * 24 * time.Hour, ProcyBucket: "example-procy", ProcyPrefix: "orgs/", ProcyDefaultLimit: "10GB"}
	})
	ctx := storageTestCtx()
	f := gcstest.New(t)
	cfg := procystorage.Config{Bucket: f.Bucket, Prefix: "orgs/", DefaultLimit: 1000}
	svc, err := procystorage.NewService(procystorage.Options{Config: cfg, Store: a.repos.ProcyStorage, Source: procyTestSource{cfg},
		Bucket: procystorage.GCSBucket{C: f.Client(t)}, Log: testLog})
	require.NoError(t, err)
	require.NotNil(t, a.al.shared)
	a.al.shared.service.SetProcy(sharedProcy{svc: svc, log: testLog}, svc.Enabled, "")
	on := sharedOnInProcy(a.al.shared.service)
	got, err := on(context.Background(), tenant.Default)
	require.NoError(t, err)
	assert.False(t, got, "never set up")
	_, err = a.al.shared.service.Set(ctx, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy}, "admin")
	require.NoError(t, err)
	got, err = on(context.Background(), tenant.Default)
	require.NoError(t, err)
	assert.True(t, got)
	_, err = a.al.shared.service.Set(ctx, sharedstorage.Update{Enabled: false, Place: sharedstorage.PlaceProcy, Confirm: true}, "admin")
	require.NoError(t, err)
	got, err = on(context.Background(), tenant.Default)
	require.NoError(t, err)
	assert.False(t, got, "turned off")
}

// I4: what a device's copy uploads into shared storage in Procy storage counts toward the limit at once: the
// organization is found full before the next measurement.
func TestDeviceCopyBytesFlipFullEarly(t *testing.T) {
	a := newCredentialsAPI(t, func(c *chconfig.Config) {
		c.CloudStorage = chconfig.CloudStorageConfig{Enabled: true, TokenLifetime: time.Hour, PushInterval: 30 * time.Minute,
			StatusRetention: 30 * 24 * time.Hour, ProcyBucket: "example-procy", ProcyPrefix: "orgs/", ProcyDefaultLimit: "10GB"}
	})
	ctx := storageTestCtx()
	f := gcstest.New(t)
	cfg := procystorage.Config{Bucket: f.Bucket, Prefix: "orgs/", DefaultLimit: 1000}
	svc, err := procystorage.NewService(procystorage.Options{Config: cfg, Store: a.repos.ProcyStorage, Source: procyTestSource{cfg},
		Bucket: procystorage.GCSBucket{C: f.Client(t)}, Log: testLog})
	require.NoError(t, err)
	shared, err := sharedstorage.NewService(sharedstorage.Options{Store: a.repos.SharedStorage, Locations: a.repos.CloudStorage,
		Procy: sharedProcy{svc: svc, log: testLog}, Log: testLog})
	require.NoError(t, err)
	cs, err := cloudstorage.NewService(ctx, cloudstorage.Options{Store: a.repos.CloudStorage, Vault: a.al.vaultManager,
		Devices: storageDevices{a.al.clientService}, Pusher: &recordingDispatcher{}, Shared: shared, Log: testLog})
	require.NoError(t, err)
	_, err = shared.Set(ctx, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy}, "root")
	require.NoError(t, err)
	c := storetestCopy("c1")
	require.NoError(t, a.repos.CloudStorage.InsertCopy(ctx, c))

	cs.Report(ctx, "c1", storage.Report{Copies: []storage.CopyStatus{{ID: c.ID, UploadedBytes: 600}}})
	st, err := svc.Status(ctx, tenant.Default)
	require.NoError(t, err)
	assert.Equal(t, int64(600), st.Bytes)
	assert.False(t, st.Full)
	cs.Report(ctx, "c1", storage.Report{Copies: []storage.CopyStatus{{ID: c.ID, UploadedBytes: 1100}}})
	st, err = svc.Status(ctx, tenant.Default)
	require.NoError(t, err)
	assert.Equal(t, int64(1100), st.Bytes)
	assert.True(t, st.Full, "full before the next measurement")
}

func storetestCopy(clientID string) *cloudstorage.Copy {
	c := cloudstoragetest.NewCopy(clientID, cloudstorage.SharedID)
	c.Prefix = "devices/name of c1/"
	return c
}
