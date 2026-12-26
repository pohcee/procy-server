package sharedstorage_test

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

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/server/sharedstorage"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// fakeGoogle names its tokens after what they are for and remembers every downscoping.
type fakeGoogle struct {
	mu        sync.Mutex
	keys      []string
	downs     []down
	deleted   []sharedstorage.Deleted
	restored  []string
	keyTokens int
	// shorts are the short-lived tokens made: "<account> by <source> for <lifetime>"
	shorts       []string
	shortErr     error
	downErr      error
	listErr      error
	restoreErr   error
	lastShortExp time.Time
	now          func() time.Time
}

type down struct {
	source, bucket string
	grants         []sharedstorage.Grant
}

func (g *fakeGoogle) KeyToken(_ context.Context, key []byte) (string, string, time.Time, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.keys = append(g.keys, string(key))
	g.keyTokens++
	return "source-of-" + string(key), "sa-of-" + string(key), time.Now().Add(time.Hour), nil
}

func (g *fakeGoogle) ShortToken(_ context.Context, source, account string, lifetime time.Duration) (string, time.Time, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.shortErr != nil {
		return "", time.Time{}, g.shortErr
	}
	g.shorts = append(g.shorts, fmt.Sprintf("%s by %s for %s", account, source, lifetime))
	now := time.Now()
	if g.now != nil {
		now = g.now()
	}
	g.lastShortExp = now.Add(lifetime - time.Minute) // a minute less: the answer's expiry wins
	return "short-" + account, g.lastShortExp, nil
}

func (g *fakeGoogle) Downscope(_ context.Context, source, bucket string, grants []sharedstorage.Grant) (string, time.Time, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.downErr != nil {
		return "", time.Time{}, g.downErr
	}
	g.downs = append(g.downs, down{source, bucket, append([]sharedstorage.Grant(nil), grants...)})
	return fmt.Sprintf("token-%d", len(g.downs)), time.Now().Add(time.Hour), nil
}

func (g *fakeGoogle) ListDeleted(_ context.Context, _, _, prefix string) ([]sharedstorage.Deleted, error) {
	if g.listErr != nil {
		return nil, g.listErr
	}
	var out []sharedstorage.Deleted
	for _, d := range g.deleted {
		if strings.HasPrefix(d.Name, prefix) {
			out = append(out, d)
		}
	}
	return out, nil
}

func (g *fakeGoogle) Restore(_ context.Context, source, bucket, name string, generation int64) error {
	if g.restoreErr != nil {
		return g.restoreErr
	}
	g.restored = append(g.restored, fmt.Sprintf("%s %s/%s#%d", source, bucket, name, generation))
	return nil
}

func (g *fakeGoogle) last() down {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.downs[len(g.downs)-1]
}

// fakeLocations are locations, copies and drives in memory.
type fakeLocations struct {
	locs   map[string]*cloudstorage.Location
	copies []cloudstorage.Copy
	drives []cloudstorage.Drive
}

func (f *fakeLocations) ListLocations(context.Context) ([]cloudstorage.Location, error) {
	var out []cloudstorage.Location
	for _, l := range f.locs {
		out = append(out, *l)
	}
	return out, nil
}

func (f *fakeLocations) GetLocation(_ context.Context, id string) (*cloudstorage.Location, error) {
	return f.locs[id], nil
}

func (f *fakeLocations) LocationUses(_ context.Context, id string) ([]cloudstorage.Use, error) {
	var out []cloudstorage.Use
	for _, c := range f.copies {
		if c.LocationID == id {
			out = append(out, cloudstorage.Use{Kind: cloudstorage.KindCopy, ID: c.ID, ClientID: c.ClientID})
		}
	}
	for _, d := range f.drives {
		if d.LocationID == id {
			out = append(out, cloudstorage.Use{Kind: cloudstorage.KindDrive, ID: d.ID, ClientID: d.ClientID})
		}
	}
	return out, nil
}

func (f *fakeLocations) ListCopies(context.Context, string) ([]cloudstorage.Copy, error) {
	return f.copies, nil
}
func (f *fakeLocations) ListDrives(context.Context, string) ([]cloudstorage.Drive, error) {
	return f.drives, nil
}

type fakeVault struct{}

func (fakeVault) Decrypt(_ context.Context, s string) ([]byte, error) {
	return []byte(strings.TrimPrefix(s, "enc:")), nil
}

// fakeProcy is Procy storage with a switchable full flag.
type fakeProcy struct {
	mu        sync.Mutex
	full      bool
	failUsage error
	failDel   error
	tokenErr  error
	scheduled map[tenant.ID]bool
	wrote     int64
}

func (p *fakeProcy) Token(context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tokenErr != nil {
		return "", p.tokenErr
	}
	return "procy-source", nil
}
func (p *fakeProcy) Bucket() string              { return "example-procy" }
func (p *fakeProcy) Prefix(tid tenant.ID) string { return "orgs/" + string(tid) + "/" }
func (p *fakeProcy) Usage(context.Context, tenant.ID) (*sharedstorage.ProcyUsage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failUsage != nil {
		return nil, p.failUsage
	}
	return &sharedstorage.ProcyUsage{Bytes: 5, LimitBytes: 10, Full: p.full}, nil
}

func (p *fakeProcy) ScheduleDeletion(_ context.Context, tid tenant.ID) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failDel != nil {
		return p.failDel
	}
	p.scheduled[tid] = true
	return nil
}

func (p *fakeProcy) CancelDeletion(_ context.Context, tid tenant.ID) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failDel != nil {
		return p.failDel
	}
	p.scheduled[tid] = false
	return nil
}

func (p *fakeProcy) Wrote(_ context.Context, _ tenant.ID, n int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.wrote += n
}

type fixture struct {
	svc     *sharedstorage.Service
	store   sharedstorage.Store
	google  *fakeGoogle
	locs    *fakeLocations
	procy   *fakeProcy
	on      bool // the operator turned Procy storage on
	changed int
	now     time.Time
	ctx     context.Context
}

var (
	alice = sharedstorage.Person{Username: "alice", Groups: []string{"staff", "reports"}}
	bob   = sharedstorage.Person{Username: "bob", Groups: []string{"visitors"}}
	root  = sharedstorage.Person{Username: "root", Groups: []string{"Administrators"}, Admin: true}
)

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{store: newSQLite(t), google: &fakeGoogle{}, on: true, now: time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC),
		ctx: repotest.Ctx(repotest.TenantA), procy: &fakeProcy{scheduled: map[tenant.ID]bool{}},
		locs: &fakeLocations{locs: map[string]*cloudstorage.Location{
			"own":    {ID: "own", Name: "Own bucket", Bucket: "example-archive", Prefix: "procy/", Access: storage.AccessKey, Secret: "enc:KEY"},
			"device": {ID: "device", Name: "Device access", Bucket: "example-device", Access: storage.AccessDevice},
		}}}
	svc, err := sharedstorage.NewService(sharedstorage.Options{Store: f.store, Locations: f.locs, Vault: fakeVault{},
		Google: f.google, Procy: f.procy, Log: quiet, Now: func() time.Time { return f.now },
		ProcyEnabled: func(context.Context, tenant.ID) (bool, error) { return f.on, nil },
		Changed:      func(context.Context) { f.changed++ }})
	require.NoError(t, err)
	f.svc = svc
	f.google.now = func() time.Time { return f.now }
	return f
}

func (f *fixture) set(t *testing.T, u sharedstorage.Update) *sharedstorage.Changed {
	t.Helper()
	c, err := f.svc.Set(f.ctx, u, "root")
	require.NoError(t, err)
	return c
}

func (f *fixture) inOwnBucket(t *testing.T) {
	t.Helper()
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceLocation, LocationID: "own", Folder: "shared"})
	require.NoError(t, f.store.ReplaceRules(f.ctx, []sharedstorage.Rule{
		{Group: "staff", Folder: "", Access: sharedstorage.Read},
		{Group: "reports", Folder: "reports/", Access: sharedstorage.Write},
	}))
}

func (f *fixture) open(t *testing.T, p sharedstorage.Person, readOnly bool) *sharedstorage.Session {
	t.Helper()
	s, err := f.svc.OpenSession(f.ctx, p, "laptop", "S:", readOnly, nil)
	require.NoError(t, err)
	return s
}

func apiCode(err error) string {
	var e errors2.APIError
	if errors.As(err, &e) {
		return e.ErrCode
	}
	return ""
}

func TestTokenReadOnlyRules(t *testing.T) {
	f := newFixture(t)
	f.inOwnBucket(t)
	s := f.open(t, alice, false)
	tok, err := f.svc.Token(f.ctx, alice, s.ID, false)
	require.NoError(t, err)
	assert.Equal(t, "example-archive", tok.Bucket)
	assert.Equal(t, "procy/shared/", tok.Root)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "", Write: false}, {Prefix: "reports/", Write: true}}, tok.Rules)
	assert.False(t, tok.Full)
	d := f.google.last()
	assert.Equal(t, "short-sa-of-KEY", d.source, "minted from a 15-minute token of the location key's account")
	assert.Equal(t, []string{"sa-of-KEY by source-of-KEY for 15m0s"}, f.google.shorts,
		"the key (decrypted by the vault) signs in, then asks for its short-lived token")
	assert.Equal(t, "example-archive", d.bucket)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "procy/shared/", Write: false}, {Prefix: "procy/shared/reports/", Write: true}},
		d.grants, "absolute folders; the read-only rule is a read-only (objectViewer) rule of the boundary")

	// a second token in a moment signs in with the key once only
	_, err = f.svc.Token(f.ctx, alice, s.ID, false)
	require.NoError(t, err)
	assert.Equal(t, 1, f.google.keyTokens)
}

func TestTokenReadOnlyAsked(t *testing.T) {
	f := newFixture(t)
	f.inOwnBucket(t)
	s := f.open(t, alice, false)
	tok, err := f.svc.Token(f.ctx, alice, s.ID, true)
	require.NoError(t, err)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "", Write: false}}, tok.Rules, "reports/ is inside the read folder")

	ro := f.open(t, alice, true) // a read-only session
	tok, err = f.svc.Token(f.ctx, alice, ro.ID, false)
	require.NoError(t, err)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "", Write: false}}, tok.Rules)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "procy/shared/", Write: false}}, f.google.last().grants)
}

func TestTokenAfterRuleRemoved(t *testing.T) {
	f := newFixture(t)
	f.inOwnBucket(t)
	s := f.open(t, alice, false)
	_, err := f.svc.Token(f.ctx, alice, s.ID, false)
	require.NoError(t, err)

	_, _, err = f.svc.SetRules(f.ctx, []sharedstorage.Rule{{Group: "staff", Folder: "", Access: sharedstorage.Read}}, nil)
	require.NoError(t, err)
	tok, err := f.svc.Token(f.ctx, alice, s.ID, false)
	require.NoError(t, err)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "", Write: false}}, tok.Rules, "the next token no longer writes")

	_, _, err = f.svc.SetRules(f.ctx, nil, nil)
	require.NoError(t, err)
	_, err = f.svc.Token(f.ctx, alice, s.ID, false)
	assert.Equal(t, "no_access", apiCode(err))
}

func TestSessionDisconnected410(t *testing.T) {
	f := newFixture(t)
	f.inOwnBucket(t)
	s := f.open(t, alice, false)

	// someone else can't end it, nor ask a token for it
	_, err := f.svc.EndSession(f.ctx, bob, s.ID)
	assert.ErrorIs(t, err, sharedstorage.ErrSessionNotFound)
	_, err = f.svc.Token(f.ctx, bob, s.ID, false)
	assert.ErrorIs(t, err, sharedstorage.ErrSessionNotFound)

	open, err := f.svc.OpenSessions(f.ctx, "")
	require.NoError(t, err)
	assert.Len(t, open, 1)

	was, err := f.svc.EndSession(f.ctx, root, s.ID) // an administrator disconnects it
	require.NoError(t, err)
	assert.Equal(t, "alice", was.Username)
	_, err = f.svc.Token(f.ctx, alice, s.ID, false)
	assert.Equal(t, "session_ended", apiCode(err))
	assert.Equal(t, 410, err.(errors2.APIError).HTTPStatus) //nolint:errorlint // ours
	assert.ErrorIs(t, f.svc.TouchSession(f.ctx, alice, s.ID, 1, 1), sharedstorage.ErrSessionEnded)
	open, err = f.svc.OpenSessions(f.ctx, "")
	require.NoError(t, err)
	assert.Empty(t, open)
	got, _ := f.store.GetSession(f.ctx, s.ID)
	assert.Equal(t, "root", got.EndedBy)

	// a session not heard of for long is stale: still listed, so that an administrator can disconnect it before its
	// computer wakes up and asks a token again
	s2 := f.open(t, alice, false)
	f.now = f.now.Add(sharedstorage.SessionFresh + time.Minute)
	open, err = f.svc.OpenSessions(f.ctx, "")
	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.True(t, open[0].Stale)
	_, err = f.svc.Token(f.ctx, alice, s2.ID, false) // the token is the heartbeat
	require.NoError(t, err)
	open, err = f.svc.OpenSessions(f.ctx, "alice")
	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.False(t, open[0].Stale)
	f.now = f.now.Add(sharedstorage.SessionFresh + time.Minute)
	_, err = f.svc.EndSession(f.ctx, root, s2.ID)
	require.NoError(t, err)
	_, err = f.svc.Token(f.ctx, alice, s2.ID, false)
	assert.Equal(t, "session_ended", apiCode(err), "disconnected while stale")

	// sessions not heard of for longer than they are remembered are gone
	f.open(t, alice, false)
	f.now = f.now.Add(sharedstorage.SessionRetention + time.Minute)
	open, err = f.svc.OpenSessions(f.ctx, "")
	require.NoError(t, err)
	assert.Empty(t, open)
}

func TestTokenLifetime15m(t *testing.T) {
	f := newFixture(t)
	f.inOwnBucket(t)
	s := f.open(t, alice, false)
	tok, err := f.svc.Token(f.ctx, alice, s.ID, false)
	require.NoError(t, err)
	assert.Equal(t, f.google.lastShortExp, tok.ExpiresAt, "when the short-lived token it was made of expires")
	assert.Equal(t, []string{"sa-of-KEY by source-of-KEY for 15m0s"}, f.google.shorts)

	// without a short-lived token (Procy storage without procy_token_account): Google's hour is cut to 15 minutes
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy, Confirm: true})
	tok, err = f.svc.Token(f.ctx, alice, s.ID, false)
	require.NoError(t, err)
	assert.Equal(t, f.now.Add(15*time.Minute), tok.ExpiresAt)
}

func TestTokenFullDropsWrite(t *testing.T) {
	f := newFixture(t)
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy})
	require.NoError(t, f.store.ReplaceRules(f.ctx, []sharedstorage.Rule{{Group: "reports", Folder: "reports/", Access: sharedstorage.Write}}))
	s := f.open(t, alice, false)
	tok, err := f.svc.Token(f.ctx, alice, s.ID, false)
	require.NoError(t, err)
	assert.Equal(t, "example-procy", tok.Bucket)
	assert.Equal(t, "orgs/"+string(repotest.TenantA)+"/", tok.Root)
	assert.Equal(t, "procy-source", f.google.last().source, "Procy storage mints from the server's own account")
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "reports/", Write: true}}, tok.Rules)

	f.procy.full = true
	tok, err = f.svc.Token(f.ctx, alice, s.ID, false)
	require.NoError(t, err)
	assert.True(t, tok.Full)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "reports/", Write: false}}, tok.Rules)

	// what people write counts at once
	require.NoError(t, f.svc.TouchSession(f.ctx, alice, s.ID, 100, 0))
	require.NoError(t, f.svc.TouchSession(f.ctx, alice, s.ID, 150, 10))
	assert.Equal(t, int64(150), f.procy.wrote)
	require.NoError(t, f.svc.TouchSession(f.ctx, alice, s.ID, 150, 10)) // the same totals again (a final report)
	require.NoError(t, f.svc.TouchSession(f.ctx, alice, s.ID, 120, 10)) // lower: never counted back
	assert.Equal(t, int64(150), f.procy.wrote, "reports are totals: each byte counts once")

	// the operator turns Procy storage off: no more tokens
	f.on = false
	_, err = f.svc.Token(f.ctx, alice, s.ID, false)
	var off sharedstorage.FeatureOffError
	require.ErrorAs(t, err, &off)
	assert.Equal(t, "procy_storage", off.Feature)
}

// A: a session of a client that understands "full" (procy 1.16.1+, capability storage_full) keeps its write rules
// while Procy storage is full, so people can still delete to free space (the client refuses new writes itself); the
// answer says storage_full. Older clients get read-only tokens while full, as before.
func TestTokenFullKeepsWriteForCapableClients(t *testing.T) {
	f := newFixture(t)
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy})
	require.NoError(t, f.store.ReplaceRules(f.ctx, []sharedstorage.Rule{{Group: "reports", Folder: "reports/", Access: sharedstorage.Write}}))
	s, err := f.svc.OpenSession(f.ctx, alice, "laptop", "S:", false, []string{"storage_full", "something_new"})
	require.NoError(t, err)
	assert.Equal(t, sharedstorage.Capabilities{sharedstorage.CapStorageFull}, s.Capabilities, "unknown ones are dropped")
	old := f.open(t, alice, false)

	tok, err := f.svc.Token(f.ctx, alice, s.ID, false)
	require.NoError(t, err)
	assert.False(t, tok.StorageFull)

	f.procy.full = true
	tok, err = f.svc.Token(f.ctx, alice, s.ID, false)
	require.NoError(t, err)
	assert.True(t, tok.StorageFull)
	assert.True(t, tok.Full)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "reports/", Write: true}}, tok.Rules, "write kept: deletions work")
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "orgs/" + string(repotest.TenantA) + "/reports/", Write: true}}, f.google.last().grants)

	tok, err = f.svc.Token(f.ctx, alice, old.ID, false)
	require.NoError(t, err)
	assert.True(t, tok.StorageFull)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "reports/", Write: false}}, tok.Rules, "an old client: read only while full")

	tok, err = f.svc.Token(f.ctx, alice, s.ID, true)
	require.NoError(t, err)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "reports/", Write: false}}, tok.Rules, "read only when asked, still")
}

// E: a session's read_only is what the person may do, not only what procy asked: someone whose rules give read
// access only gets a read-only session (as GET /shared-storage/sessions lists it).
func TestSessionReadOnlyFromRules(t *testing.T) {
	f := newFixture(t)
	f.inOwnBucket(t)
	require.NoError(t, f.store.ReplaceRules(f.ctx, []sharedstorage.Rule{
		{Group: "visitors", Folder: "", Access: sharedstorage.Read},
		{Group: "reports", Folder: "reports/", Access: sharedstorage.Write},
	}))
	assert.True(t, f.open(t, bob, false).ReadOnly, "read rules only")
	assert.False(t, f.open(t, alice, false).ReadOnly)
	assert.True(t, f.open(t, alice, true).ReadOnly, "asked")
	assert.False(t, f.open(t, root, false).ReadOnly, "administrators write everything")
	list, err := f.svc.OpenSessions(f.ctx, "bob")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.True(t, list[0].ReadOnly)

	// the rules change: the next token (the heartbeat) brings read_only up to date, both ways
	require.NoError(t, f.store.ReplaceRules(f.ctx, []sharedstorage.Rule{{Group: "visitors", Folder: "", Access: sharedstorage.Write}}))
	tok, err := f.svc.Token(f.ctx, bob, list[0].ID, false)
	require.NoError(t, err)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "", Write: true}}, tok.Rules, "not held read only by the old rules")
	list, err = f.svc.OpenSessions(f.ctx, "bob")
	require.NoError(t, err)
	assert.False(t, list[0].ReadOnly)
	require.NoError(t, f.store.ReplaceRules(f.ctx, []sharedstorage.Rule{{Group: "visitors", Folder: "", Access: sharedstorage.Read}}))
	_, err = f.svc.Token(f.ctx, bob, list[0].ID, false)
	require.NoError(t, err)
	list, err = f.svc.OpenSessions(f.ctx, "bob")
	require.NoError(t, err)
	assert.True(t, list[0].ReadOnly)

	// asked read only stays read only whatever the rules give
	s := f.open(t, root, true)
	assert.True(t, s.ReadOnly)
	tok, err = f.svc.Token(f.ctx, root, s.ID, false)
	require.NoError(t, err)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "", Write: false}}, tok.Rules)
}

func TestNoRulesNoAccess403(t *testing.T) {
	f := newFixture(t)
	f.inOwnBucket(t)
	_, err := f.svc.OpenSession(f.ctx, bob, "desk", "/mnt/shared", false, nil)
	assert.Equal(t, "no_access", apiCode(err))
	assert.Equal(t, 403, err.(errors2.APIError).HTTPStatus) //nolint:errorlint // ours
	g, err := f.svc.Grants(f.ctx, bob)
	require.NoError(t, err)
	assert.Equal(t, "none", sharedstorage.AccessOf(g))

	// administrators have everything without a rule
	s := f.open(t, root, false)
	tok, err := f.svc.Token(f.ctx, root, s.ID, false)
	require.NoError(t, err)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "", Write: true}}, tok.Rules)

	// off: nobody
	f.set(t, sharedstorage.Update{Enabled: false, Place: sharedstorage.PlaceLocation, LocationID: "own", Folder: "shared"})
	_, err = f.svc.Token(f.ctx, root, s.ID, false)
	assert.Equal(t, "shared_storage_off", apiCode(err))
}

func TestPlaceChangeConfirm(t *testing.T) {
	f := newFixture(t)
	c := f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy})
	assert.True(t, c.Moved)
	assert.Equal(t, 1, f.changed, "devices get their settings")
	f.locs.copies = []cloudstorage.Copy{{ID: "k1", ClientID: "c1", LocationID: cloudstorage.SharedID, Prefix: "devices/c1/"},
		{ID: "k2", ClientID: "c2", LocationID: "own", Prefix: "elsewhere/"}}
	f.locs.drives = []cloudstorage.Drive{{ID: "d1", ClientID: "c3", LocationID: cloudstorage.SharedID}}
	f.open(t, root, false)
	f.now = f.now.Add(sharedstorage.SessionFresh + time.Minute) // stale: not counted as open
	f.open(t, root, false)

	// renaming isn't moving
	c = f.set(t, sharedstorage.Update{Enabled: true, Name: "Team files", Place: sharedstorage.PlaceProcy})
	assert.False(t, c.Moved)
	assert.Equal(t, 1, f.changed)

	move := sharedstorage.Update{Enabled: true, Name: "Team files", Place: sharedstorage.PlaceLocation, LocationID: "own", Folder: "shared/"}
	_, err := f.svc.Set(f.ctx, move, "root")
	var ce *sharedstorage.ConfirmError
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, sharedstorage.PlaceChange{Copies: 1, Drives: 1, Sessions: 1, SchedulesProcyDeletion: true}, ce.PlaceChange)
	st, _ := f.svc.Settings(f.ctx)
	assert.Equal(t, sharedstorage.PlaceProcy, st.Place, "nothing changed")

	move.Confirm = true
	c, err = f.svc.Set(f.ctx, move, "root")
	require.NoError(t, err)
	assert.True(t, c.Moved)
	assert.Equal(t, 2, f.changed)

	// devices get the new place: copies there start with a fresh index (a device's index is of its bucket and folder)
	p, err := f.svc.DevicePlace(f.ctx)
	require.NoError(t, err)
	require.NotNil(t, p)
	assert.Equal(t, "example-archive", p.Bucket)
	assert.Equal(t, "procy/shared/", p.Prefix)
	assert.Equal(t, "Team files", p.Name)

	// a folder in the location that its own copies use is refused
	move.Folder = "elsewhere/sub/"
	_, err = f.svc.Set(f.ctx, move, "root")
	var overlap *cloudstorage.PrefixOverlapError
	require.ErrorAs(t, err, &overlap)
	assert.Equal(t, "k2", overlap.UsedBy[0].ID)
}

func TestPlaceChangeSchedulesProcyDeletion(t *testing.T) {
	f := newFixture(t)
	tid := repotest.TenantA
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy})
	assert.False(t, f.procy.scheduled[tid])

	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceLocation, LocationID: "own", Confirm: true})
	assert.True(t, f.procy.scheduled[tid], "away from Procy storage")
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy, Confirm: true})
	assert.False(t, f.procy.scheduled[tid], "chosen again: canceled")

	// turning it off schedules too, and off_since says when
	f.set(t, sharedstorage.Update{Enabled: false, Place: sharedstorage.PlaceProcy})
	assert.True(t, f.procy.scheduled[tid])
	st, _ := f.svc.Settings(f.ctx)
	require.NotNil(t, st.OffSince)
	assert.Equal(t, f.now, *st.OffSince)
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy})
	assert.False(t, f.procy.scheduled[tid])
	st, _ = f.svc.Settings(f.ctx)
	assert.Nil(t, st.OffSince)

	// the operator turned it off: it can't be chosen
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceLocation, LocationID: "own", Confirm: true})
	f.on = false
	_, err := f.svc.Set(f.ctx, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy, Confirm: true}, "root")
	var off sharedstorage.FeatureOffError
	require.ErrorAs(t, err, &off)
}

func TestDeviceAccessLocationRejected(t *testing.T) {
	f := newFixture(t)
	for name, u := range map[string]sharedstorage.Update{
		"device access": {Enabled: true, Place: sharedstorage.PlaceLocation, LocationID: "device"},
		"no location":   {Enabled: true, Place: sharedstorage.PlaceLocation, LocationID: "gone"},
		"no place":      {Enabled: true},
		"bad place":     {Enabled: true, Place: "elsewhere"},
		"bad folder":    {Enabled: true, Place: sharedstorage.PlaceProcy, Folder: "../x"},
		"bad name":      {Enabled: true, Place: sharedstorage.PlaceProcy, Name: strings.Repeat("n", 101)},
	} {
		_, err := f.svc.Set(f.ctx, u, "root")
		assert.Equal(t, sharedstorage.ErrCodeInvalid, apiCode(err), name)
	}
	// without Procy storage on this server
	svc, err := sharedstorage.NewService(sharedstorage.Options{Store: f.store, Locations: f.locs, Google: f.google})
	require.NoError(t, err)
	assert.False(t, svc.ProcyOffered())
	_, err = svc.Set(f.ctx, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy}, "root")
	assert.Equal(t, sharedstorage.ErrCodeInvalid, apiCode(err))
}

func TestDeletedList(t *testing.T) {
	f := newFixture(t)
	f.inOwnBucket(t)
	at := f.now.Add(-time.Hour)
	f.google.deleted = []sharedstorage.Deleted{
		{Name: "procy/shared/reports/q4.xlsx", Size: 10, Generation: 7, DeletedAt: at, HardDeleteAt: at.Add(7 * 24 * time.Hour)},
		{Name: "procy/shared/notes.txt", Size: 3, Generation: 9, DeletedAt: at},
		{Name: "procy/other/x.txt", Size: 3, Generation: 1, DeletedAt: at},
	}
	list, err := f.svc.ListDeleted(f.ctx, "")
	require.NoError(t, err)
	require.Len(t, list, 2, "only shared storage's")
	assert.Equal(t, "reports/q4.xlsx", list[0].Name, "relative to its root")
	list, err = f.svc.ListDeleted(f.ctx, "reports")
	require.NoError(t, err)
	require.Len(t, list, 1)
	_, err = f.svc.ListDeleted(f.ctx, "../other")
	assert.Equal(t, sharedstorage.ErrCodeInvalid, apiCode(err))

	require.NoError(t, f.svc.Restore(f.ctx, "reports/q4.xlsx", 7))
	assert.Equal(t, []string{"source-of-KEY example-archive/procy/shared/reports/q4.xlsx#7"}, f.google.restored)
	for _, bad := range []struct {
		name string
		gen  int64
	}{{"", 1}, {"a/", 1}, {"../x", 1}, {"x", 0}} {
		assert.Error(t, f.svc.Restore(f.ctx, bad.name, bad.gen), bad.name)
	}
}

func TestDeviceGrants(t *testing.T) {
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "devices/a/", Write: true}, {Prefix: "devices/b/", Write: true}},
		sharedstorage.DeviceGrants([]string{"devices/b/", "devices/a/", "devices/a/x/"}, true))
	var many []string
	for i := range 11 {
		many = append(many, fmt.Sprintf("f%d/", i))
	}
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "", Write: false}}, sharedstorage.DeviceGrants(many, false),
		"more than a token takes, with nothing in common: the whole of shared storage")
	var mine []string
	for i := range 11 {
		mine = append(mine, fmt.Sprintf("devices/web-01/f%d/", i))
	}
	mine = append(mine, "devices/web-01x/")
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "devices/", Write: true}}, sharedstorage.DeviceGrants(mine, true),
		"more than a token takes: the deepest folder around them")
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "devices/web-01/", Write: true}}, sharedstorage.DeviceGrants(mine[:11], true))

	f := newFixture(t)
	f.inOwnBucket(t)
	p, err := f.svc.DevicePlace(f.ctx)
	require.NoError(t, err)
	tok, err := p.Token(f.ctx, []string{"devices/c1/"}, true)
	require.NoError(t, err)
	assert.NotEmpty(t, tok.AccessToken)
	assert.Equal(t, []sharedstorage.Grant{{Prefix: "procy/shared/devices/c1/", Write: true}}, f.google.last().grants)

	f.set(t, sharedstorage.Update{Enabled: false, Place: sharedstorage.PlaceLocation, LocationID: "own", Folder: "shared"})
	p, err = f.svc.DevicePlace(f.ctx)
	require.NoError(t, err)
	assert.Nil(t, p, "off")
}

func TestDevicePlaceFailureIsNotOff(t *testing.T) {
	f := newFixture(t)
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy})
	f.procy.failUsage = errors.New("database unreachable")
	_, err := f.svc.DevicePlace(f.ctx)
	require.Error(t, err, "a passing failure fails the push (devices keep their drives) instead of saying off")
	f.procy.failUsage = nil
	f.on = false
	p, err := f.svc.DevicePlace(f.ctx)
	require.NoError(t, err)
	assert.Nil(t, p, "turned off by the operator: settled")
}

func TestProcyDeletionFailures(t *testing.T) {
	f := newFixture(t)
	f.set(t, sharedstorage.Update{Enabled: false, Place: sharedstorage.PlaceProcy})
	f.procy.failDel = errors.New("database unreachable")
	_, err := f.svc.Set(f.ctx, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy}, "root")
	require.Error(t, err, "a deletion that can't be canceled leaves the settings off")
	st, _ := f.svc.Settings(f.ctx)
	assert.False(t, st.Enabled)
}

// M8: a change saved whose Procy storage deletion can't be scheduled succeeds (the hourly job schedules it).
func TestProcyScheduleFailureAfterSave(t *testing.T) {
	f := newFixture(t)
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy})
	f.procy.failDel = errors.New("database unreachable")
	c, err := f.svc.Set(f.ctx, sharedstorage.Update{Enabled: false, Place: sharedstorage.PlaceProcy, Confirm: true}, "root")
	require.NoError(t, err, "saved: the hourly job schedules the deletion")
	assert.False(t, c.New.Enabled)
	assert.True(t, c.Moved)
	st, _ := f.svc.Settings(f.ctx)
	assert.False(t, st.Enabled)
	assert.Equal(t, 2, f.changed, "devices told")
}

// M5: what a person with read access only reports writing isn't counted (their writes fail).
func TestReadOnlyPersonWritesNotCounted(t *testing.T) {
	f := newFixture(t)
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy})
	require.NoError(t, f.store.ReplaceRules(f.ctx, []sharedstorage.Rule{
		{Group: "visitors", Folder: "", Access: sharedstorage.Read},
		{Group: "reports", Folder: "reports/", Access: sharedstorage.Write},
	}))
	s := f.open(t, bob, false)
	require.NoError(t, f.svc.TouchSession(f.ctx, bob, s.ID, 1<<30, 0))
	assert.Zero(t, f.procy.wrote)
	a := f.open(t, alice, false)
	require.NoError(t, f.svc.TouchSession(f.ctx, alice, a.ID, 10, 0))
	assert.Equal(t, int64(10), f.procy.wrote)
}

// I3: in Procy storage, failures of Google or of the server's account reach the organization as a generic passing
// failure: never the operators' account nor Google's words.
func TestProcyFailuresHidden(t *testing.T) {
	const secret = "operator-sa@procy-prod.iam.gserviceaccount.com: Google says 403 PERMISSION_DENIED"
	f := newFixture(t)
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy})
	require.NoError(t, f.store.ReplaceRules(f.ctx, []sharedstorage.Rule{{Group: "reports", Folder: "reports/", Access: sharedstorage.Write}}))
	s := f.open(t, alice, false)
	hidden := func(t *testing.T, err error) {
		t.Helper()
		require.Error(t, err)
		var passing *sharedstorage.PassingError
		require.ErrorAs(t, err, &passing)
		assert.NotContains(t, err.Error(), "operator-sa")
		assert.NotContains(t, err.Error(), "PERMISSION_DENIED")
	}
	f.procy.tokenErr = errors.New(secret)
	_, err := f.svc.Token(f.ctx, alice, s.ID, false)
	hidden(t, err)
	_, err = f.svc.ListDeleted(f.ctx, "")
	hidden(t, err)
	hidden(t, f.svc.Restore(f.ctx, "reports/a", 3))
	p, err := f.svc.DevicePlace(f.ctx)
	require.NoError(t, err)
	_, err = p.Token(f.ctx, []string{"devices/"}, true)
	hidden(t, err)
	f.procy.tokenErr = nil

	f.google.downErr = errors.New("limiting the token: " + secret)
	_, err = f.svc.Token(f.ctx, alice, s.ID, false)
	hidden(t, err)
	_, err = p.Token(f.ctx, []string{"devices/"}, true)
	hidden(t, err)
	f.google.downErr = nil

	f.google.listErr = errors.New(secret)
	_, err = f.svc.ListDeleted(f.ctx, "")
	hidden(t, err)
	f.google.listErr = nil
	f.google.restoreErr = errors.New(secret)
	hidden(t, f.svc.Restore(f.ctx, "reports/a", 3))

	// the organization's own location: its own account's problems are its administrators' to see
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceLocation, LocationID: "own", Folder: "shared", Confirm: true})
	f.google.restoreErr = errors.New("sa-of-KEY: Google says 403")
	err = f.svc.Restore(f.ctx, "reports/a", 3)
	assert.Contains(t, err.Error(), "sa-of-KEY")
}

func TestSameBucketOtherLocation(t *testing.T) {
	f := newFixture(t)
	f.locs.locs["backups"] = &cloudstorage.Location{ID: "backups", Bucket: "example-archive", Prefix: "procy/shared/backups/",
		Access: storage.AccessKey, Secret: "enc:KEY"}
	_, err := f.svc.Set(f.ctx, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceLocation, LocationID: "own", Folder: "shared"}, "root")
	var overlap *cloudstorage.PrefixOverlapError
	require.ErrorAs(t, err, &overlap)
	assert.Equal(t, "backups", overlap.UsedBy[0].ID)
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceLocation, LocationID: "own", Folder: "team"})

	// a location made later at shared storage's folder is refused too
	err = f.svc.OverlapsShared(f.ctx, cloudstorage.Location{ID: "new", Bucket: "example-archive", Prefix: "procy/team/x/"})
	require.ErrorAs(t, err, &overlap)
	require.NoError(t, f.svc.OverlapsShared(f.ctx, cloudstorage.Location{ID: "new", Bucket: "example-archive", Prefix: "procy/other/"}))
	require.NoError(t, f.svc.OverlapsShared(f.ctx, cloudstorage.Location{ID: "new", Bucket: "example-else", Prefix: ""}))
}

func TestReadOnlySessionWritesNotCounted(t *testing.T) {
	f := newFixture(t)
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy})
	s := f.open(t, root, true)
	require.NoError(t, f.svc.TouchSession(f.ctx, root, s.ID, 1<<50, 0))
	assert.Zero(t, f.procy.wrote)
	w := f.open(t, root, false)
	require.NoError(t, f.svc.TouchSession(f.ctx, root, w.ID, 1<<50, 0))
	assert.Equal(t, int64(sharedstorage.MaxReportedBytes), f.procy.wrote, "one report adds at most this much")
}

func TestTooManyGrantsAtTokenTime(t *testing.T) {
	f := newFixture(t)
	f.inOwnBucket(t)
	s := f.open(t, alice, false)
	var rules []sharedstorage.Rule // as if alice joined a group after the rules were saved
	for i := range 11 {
		rules = append(rules, sharedstorage.Rule{Group: "staff", Folder: fmt.Sprintf("f%02d/", i), Access: sharedstorage.Write})
	}
	require.NoError(t, f.store.ReplaceRules(f.ctx, rules))
	_, err := f.svc.Token(f.ctx, alice, s.ID, false)
	var tm *sharedstorage.TooManyRulesError
	require.ErrorAs(t, err, &tm)
	assert.Equal(t, 11, tm.Count)
}

// People's tokens are made of a 15-minute token of the account, so a copied token stops working in 15 minutes: a
// location key whose account may not make one makes shared storage unusable (409) until an administrator grants it.
// Devices' tokens (like their other copies') are not.
func TestPersonTokenShortLived(t *testing.T) {
	f := newFixture(t)
	f.inOwnBucket(t)
	s := f.open(t, alice, false)
	f.google.shortErr = sharedstorage.ErrTokenCreator
	_, err := f.svc.Token(f.ctx, alice, s.ID, false)
	var u sharedstorage.UnusableError
	require.ErrorAs(t, err, &u)
	assert.Contains(t, u.Why, "roles/iam.serviceAccountTokenCreator")
	assert.Contains(t, u.Why, "sa-of-KEY")
	assert.False(t, u.Operators)
	require.ErrorAs(t, f.svc.TokenProblem(f.ctx), &u, "administrators see it in the settings")

	f.google.shortErr = sharedstorage.ErrIAMAPIOff
	_, err = f.svc.Token(f.ctx, alice, s.ID, false)
	require.ErrorAs(t, err, &u)
	assert.Contains(t, u.Why, "iamcredentials.googleapis.com")

	f.google.shortErr = errors.New("Google answered 503")
	_, err = f.svc.Token(f.ctx, alice, s.ID, false)
	require.Error(t, err)
	assert.False(t, sharedstorage.Unusable(err), "a passing failure")

	f.google.shortErr = nil
	tok, err := f.svc.Token(f.ctx, alice, s.ID, false)
	require.NoError(t, err)
	assert.NoError(t, f.svc.TokenProblem(f.ctx), "a token made: the problem is gone")
	assert.Equal(t, f.google.lastShortExp, tok.ExpiresAt, "never later than the short-lived token")
	f.google.shortErr = sharedstorage.ErrTokenCreator

	r, err := f.svc.Resolve(f.ctx)
	require.NoError(t, err)
	_, _, err = f.svc.Mint(f.ctx, r, []sharedstorage.Grant{{Prefix: "devices/"}})
	require.NoError(t, err, "a device's token")
	assert.Equal(t, "source-of-KEY", f.google.last().source)
}

// Procy storage: people's tokens are made of the configured account's 15-minute token; without one, of the
// server's own token.
func TestPersonTokenShortLivedProcy(t *testing.T) {
	f := newFixture(t)
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy})
	require.NoError(t, f.store.ReplaceRules(f.ctx, []sharedstorage.Rule{{Group: "reports", Folder: "reports/", Access: sharedstorage.Write}}))
	s := f.open(t, alice, false)
	_, err := f.svc.Token(f.ctx, alice, s.ID, false)
	require.NoError(t, err)
	assert.Empty(t, f.google.shorts, "no account set")

	f.svc.SetProcy(f.procy, func(context.Context, tenant.ID) (bool, error) { return true, nil }, "tokens@example.iam.gserviceaccount.com")
	_, err = f.svc.Token(f.ctx, alice, s.ID, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"tokens@example.iam.gserviceaccount.com by procy-source for 15m0s"}, f.google.shorts)
	assert.Equal(t, "short-tokens@example.iam.gserviceaccount.com", f.google.last().source)

	f.google.shortErr = sharedstorage.ErrTokenCreator
	_, err = f.svc.Token(f.ctx, alice, s.ID, false)
	var u sharedstorage.UnusableError
	require.ErrorAs(t, err, &u)
	assert.NotContains(t, u.Why, "tokens@", "the operators' account isn't shown to the organization")
	assert.True(t, u.Operators)

	f.google.shortErr = errors.New("Google answered 503: tokens@example.iam.gserviceaccount.com")
	_, err = f.svc.Token(f.ctx, alice, s.ID, false)
	var passing *sharedstorage.PassingError
	require.ErrorAs(t, err, &passing)
	assert.NotContains(t, err.Error(), "tokens@")
}

// I4: what devices upload counts toward Procy storage's limit only while shared storage is on in it.
func TestDeviceWroteCountsInProcy(t *testing.T) {
	f := newFixture(t)
	f.inOwnBucket(t)
	f.svc.DeviceWrote(f.ctx, 100)
	assert.Zero(t, f.procy.wrote, "the organization's own bucket")
	f.set(t, sharedstorage.Update{Enabled: true, Place: sharedstorage.PlaceProcy, Confirm: true})
	f.svc.DeviceWrote(f.ctx, 100)
	f.svc.DeviceWrote(f.ctx, -5)
	f.svc.DeviceWrote(f.ctx, 1<<50)
	assert.Equal(t, int64(100+sharedstorage.MaxReportedBytes), f.procy.wrote)
	f.set(t, sharedstorage.Update{Enabled: false, Place: sharedstorage.PlaceProcy, Confirm: true})
	f.svc.DeviceWrote(f.ctx, 100)
	assert.Equal(t, int64(100+sharedstorage.MaxReportedBytes), f.procy.wrote, "off")
}
