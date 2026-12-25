package chserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io/fs"
	"maps"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/recordings/blobstore"
	"github.com/pohcee/procy-server/server/remotesession"
)

type recordedDesktopAPI struct {
	*desktopAPI
	dir string
}

// newRecordedDesktopAPI is a desktop API whose desktops must be recorded, kept in a directory, with "viewer" and
// "blind" as in newRecordingAPI.
func newRecordedDesktopAPI(t *testing.T) *recordedDesktopAPI {
	dir := filepath.Join(t.TempDir(), "desktops")
	a := newDesktopAPI(t, func(c *chconfig.Config) {
		c.Recordings.DesktopStore, c.Recordings.DesktopDirectory = chconfig.DesktopStoreDirectory, dir
	})
	a.users.mu.Lock()
	a.users.groups["viewer"] = []string{"viewer", "commands"}
	a.users.permissions["viewer"] = []string{users.PermissionRecordings}
	a.users.groups["blind"] = []string{"blind"}
	a.users.permissions["blind"] = []string{users.PermissionRecordings}
	a.users.mu.Unlock()
	var st struct {
		Desktop desktopRecordingSettings `json:"desktop"`
	}
	require.Eventually(t, func() bool {
		require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings/settings", nil), &st))
		return st.Desktop.CanTurnOn
	}, 30*time.Second, 20*time.Millisecond, "the store passes its check")
	assert.Equal(t, recordings.Off, st.Desktop.Mode, "off by default")
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodPut, "/recordings/settings",
		map[string]any{"mode": "off", "retention_days": 30, "desktop_mode": "required"}), &st))
	assert.Equal(t, recordings.Required, st.Desktop.Mode)
	a.create("vault", "c1", desktopCredential())
	return &recordedDesktopAPI{desktopAPI: a, dir: dir}
}

// draw sends a screen of one color, as guacd does.
func (a *recordedDesktopAPI) draw(r, g, b int) {
	a.guacd.Send("rect", "0", "0", "0", "1024", "768")
	a.guacd.Send("cfill", "14", "0", fmt.Sprint(r), fmt.Sprint(g), fmt.Sprint(b), "255")
	a.guacd.Send("sync", "2", "2")
}

type picturesPage struct {
	Events []recordings.Picture `json:"events"`
	Gaps   []recordings.Gap     `json:"gaps"`
	Next   int                  `json:"next"`
	Done   bool                 `json:"done"`
}

func (a *recordedDesktopAPI) pictures(user, id string) (picturesPage, string) {
	a.t.Helper()
	var all picturesPage
	var raw strings.Builder
	for from := 0; ; {
		body := a.ok(http.StatusOK, user, http.MethodGet, fmt.Sprintf("/recordings/%s/pictures?from=%d", id, from), nil)
		raw.Write(body)
		var page picturesPage
		require.NoError(a.t, json.Unmarshal(body, &page))
		all.Events = append(all.Events, page.Events...)
		all.Gaps = append(all.Gaps, page.Gaps...)
		if page.Done {
			return all, raw.String()
		}
		require.Greater(a.t, page.Next, from)
		from = page.Next
	}
}

// screens returns the color at the center of each whole picture.
func screens(t *testing.T, events []recordings.Picture) (out [][3]int) {
	t.Helper()
	for _, ev := range events {
		if ev.K == "screen" {
			img, err := jpeg.Decode(bytes.NewReader(ev.Img))
			require.NoError(t, err)
			r, g, b, _ := img.At(ev.W/2, ev.H/2).RGBA()
			out = append(out, [3]int{int(r >> 8), int(g >> 8), int(b >> 8)})
		}
	}
	return out
}

func near(c [3]int, r, g, b int) bool {
	d := func(x, y int) int { return max(x-y, y-x) }
	return d(c[0], r)+d(c[1], g)+d(c[2], b) <= 24
}

// inOrder says whether the colors are among the whole pictures, in this order.
func inOrder(got [][3]int, colors ...[3]int) bool {
	for _, g := range got {
		if len(colors) > 0 && near(g, colors[0][0], colors[0][1], colors[0][2]) {
			colors = colors[1:]
		}
	}
	return len(colors) == 0
}

func (a *recordedDesktopAPI) finished(kind string) recordings.Recording {
	a.t.Helper()
	var list []recordings.Recording
	require.Eventually(a.t, func() bool {
		require.NoError(a.t, json.Unmarshal(a.ok(http.StatusOK, "viewer", http.MethodGet, "/recordings?kind="+kind, nil), &list))
		return len(list) == 1 && list[0].State != recordings.StateRecording
	}, 20*time.Second, 20*time.Millisecond)
	return list[0]
}

func TestRecordedDesktop(t *testing.T) {
	a := newRecordedDesktopAPI(t)
	secret := "hunter2 is the password"
	b64 := base64.StdEncoding.EncodeToString([]byte(secret))

	p, _ := a.dial("tunnels", "")
	p.send(openDesktop())
	ready := p.next("", "ready")
	assert.Equal(t, remotesession.RecordRequired, ready["recording"])
	assert.Equal(t, remotesession.DesktopRecordedNotice, ready["notice"], "told before anything is shown")
	p.next("4.sync,1.1,1.1;")

	a.draw(200, 30, 30)
	// what the desktop sends that isn't drawing, and what the person types
	a.guacd.Send("clipboard", "7", "text/plain")
	a.guacd.Send("blob", "7", b64)
	a.guacd.Send("end", "7")
	a.guacd.Send("audio", "8", "audio/L16;rate=44100,channels=2")
	a.guacd.Send("blob", "8", b64)
	a.guacd.Send("end", "8")
	p.typed("9.clipboard,1.3,10.text/plain;4.blob,1.3," + fmt.Sprint(len(b64)) + "." + b64 + ";3.end,1.3;")
	p.typed("3.key,2.97,1.1;3.key,2.97,1.0;5.mouse,3.300,3.200,1.0;")
	a.guacd.Send("sync", "3", "3")
	p.next("4.sync,1.3,1.3;")
	time.Sleep(1500 * time.Millisecond) // a picture each second
	a.draw(30, 30, 200)
	p.next("4.sync,1.2,1.2;")
	time.Sleep(1500 * time.Millisecond)
	p.send(map[string]any{"type": "disconnect"})
	p.next("", "exit")

	r := a.finished(recordings.KindDesktop)
	assert.Equal(t, recordings.StateComplete, r.State)
	assert.Equal(t, ready["session_id"], r.SessionID)
	assert.True(t, r.Required)
	var terminals []recordings.Recording
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "viewer", http.MethodGet, "/recordings", nil), &terminals))
	assert.Empty(t, terminals, "the default list is of terminals, for web UIs that know only them")

	var one map[string]any
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "viewer", http.MethodGet, "/recordings/"+r.ID, nil), &one))
	assert.Equal(t, recordings.KindDesktop, one["kind"])
	assert.Equal(t, recordings.IntegrityVerified, one["integrity"])
	assert.EqualValues(t, 1, one["pictures_per_second"])

	// downloaded as a video, by administrators
	code, _ := a.do("root", http.MethodPost, "/recordings/"+r.ID+"/download", map[string]any{"format": "cast"})
	assert.Equal(t, http.StatusBadRequest, code, "a desktop is no terminal")
	code, _ = a.do("viewer", http.MethodPost, "/recordings/"+r.ID+"/download", map[string]any{"format": "webm"})
	assert.Equal(t, http.StatusForbidden, code)
	a.ok(http.StatusNoContent, "root", http.MethodPost, "/recordings/"+r.ID+"/download", map[string]any{"format": "webm"})

	page, raw := a.pictures("viewer", r.ID)
	assert.Empty(t, page.Gaps)
	got := screens(t, page.Events)
	assert.True(t, inOrder(got, [3]int{200, 30, 30}, [3]int{30, 30, 200}), "%v", got)
	var last recordings.Picture
	for _, ev := range page.Events {
		assert.Contains(t, []string{"screen", "tiles", "pointer", "place"}, ev.K)
		if ev.K == "place" {
			last = ev
		}
	}
	assert.Equal(t, 300, last.X, "the person's pointer")
	assert.NotContains(t, raw, secret)
	assert.NotContains(t, raw, b64)

	// what is stored, opened: neither clipboard nor sound nor keys
	rec, err := a.al.recordings.Get(storageTestCtx(), r.ID)
	require.NoError(t, err)
	key, err := a.al.vaultManager.Decrypt(storageTestCtx(), rec.DataKey)
	require.NoError(t, err)
	parts, err := a.al.recordings.DesktopParts(storageTestCtx(), r.ID)
	require.NoError(t, err)
	require.NotEmpty(t, parts)
	for _, part := range parts {
		plain, err := a.al.recordings.Blobs().ReadTagged(storageTestCtx(), key, r.ID, part.Seq, part.Tag)
		require.NoError(t, err)
		for _, s := range []string{secret, b64, "clipboard", "audio", "3.key"} {
			assert.False(t, bytes.Contains(plain, []byte(s)), s)
		}
	}

	code, _ = a.do("viewer", http.MethodGet, "/recordings/"+r.ID+"/events", nil)
	assert.Equal(t, http.StatusConflict, code)
	for _, path := range []string{"", "/pictures", "/index"} {
		code, _ = a.do("blind", http.MethodGet, "/recordings/"+r.ID+path, nil)
		assert.Equal(t, http.StatusNotFound, code, path)
	}
	code, _ = a.do("tunnels", http.MethodGet, "/recordings/"+r.ID+"/pictures", nil)
	assert.Equal(t, http.StatusForbidden, code, "replay needs its permission")

	var started []string
	for _, e := range a.recordingAudit() {
		if e.Application == auditlog.ApplicationClientRecording && e.Action == auditlog.ActionStart {
			started = append(started, e.Request)
		}
	}
	require.Len(t, started, 1)
	assert.Contains(t, started[0], `"kind":"desktop"`)

	// deleting takes the files
	code, _ = a.do("tunnels", http.MethodDelete, "/recordings/"+r.ID, nil)
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = a.do("root", http.MethodDelete, "/recordings/"+r.ID, nil)
	assert.Equal(t, http.StatusNoContent, code)
	files := 0
	_ = filepath.WalkDir(a.dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(p, r.ID) {
			files++
		}
		return nil
	})
	assert.Zero(t, files)
}

func TestRecordedDesktopThatResumes(t *testing.T) {
	a := newRecordedDesktopAPI(t)
	p, _ := a.dial("tunnels", "")
	p.send(openDesktop())
	ready := p.next("", "ready")
	p.next("4.sync,1.1,1.1;")
	a.draw(200, 30, 30)
	p.next("4.sync,1.2,1.2;")
	time.Sleep(1500 * time.Millisecond)
	require.NoError(t, p.conn.Close()) // the network went away

	q, _ := a.dial("tunnels", "")
	q.send(map[string]any{"type": "resume", "session_id": ready["session_id"], "token": ready["resume_token"],
		"desktop": map[string]any{"width": 1024, "height": 768}})
	again := q.next("", "ready")
	assert.Equal(t, true, again["resumed"])
	assert.Equal(t, remotesession.RecordRequired, again["recording"])
	q.next("4.sync,1.1,1.1;")
	a.draw(30, 30, 200)
	q.next("4.sync,1.2,1.2;")
	time.Sleep(1500 * time.Millisecond)
	q.send(map[string]any{"type": "disconnect"})
	q.next("", "exit")

	r := a.finished(recordings.KindDesktop)
	assert.Equal(t, recordings.StateComplete, r.State)
	page, _ := a.pictures("viewer", r.ID)
	assert.Empty(t, page.Gaps)
	got := screens(t, page.Events)
	assert.True(t, inOrder(got, [3]int{200, 30, 30}, [3]int{30, 30, 200}), "the same recording goes on with the new screen: %v", got)
}

func TestRequiredDesktopRecordingFailsHalfway(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("needs Unix modes that bind the user")
	}
	a := newRecordedDesktopAPI(t)
	p, _ := a.dial("tunnels", "")
	p.send(openDesktop())
	p.next("", "ready")
	p.next("4.sync,1.1,1.1;")
	a.draw(200, 30, 30)
	p.next("4.sync,1.2,1.2;")

	// the store can't be written any more
	var dirs []string
	_ = filepath.WalkDir(a.dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	for _, d := range dirs {
		require.NoError(t, os.Chmod(d, 0o500))
	}
	t.Cleanup(func() {
		for _, d := range dirs {
			_ = os.Chmod(d, 0o700)
		}
	})
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for i := range 60 {
			select {
			case <-stop:
				return
			case <-time.After(time.Second):
			}
			a.draw(i, 100, 100)
		}
	}()
	f := p.next("", "exit")
	assert.Equal(t, remotesession.ReasonRecordingFailed, f["reason"])
	r := a.finished(recordings.KindDesktop)
	assert.Equal(t, recordings.StateFailed, r.State)
	var failed []string
	require.Eventually(t, func() bool {
		failed = nil
		for _, e := range a.recordingAudit() {
			if e.Application == auditlog.ApplicationClientRecording && e.Action == auditlog.ActionFailed {
				failed = append(failed, e.Response)
			}
		}
		return len(failed) > 0
	}, 10*time.Second, 50*time.Millisecond)
	require.Len(t, failed, 1)
	assert.Contains(t, failed[0], `"required":true`)
	assert.Contains(t, failed[0], `"message":"The recording could not be stored."`)
}

func TestRequiredDesktopRecordingThatCantStart(t *testing.T) {
	a := newRecordedDesktopAPI(t)
	a.al.recordings.SetDesktopStore(nil, nil)
	p, _ := a.dial("tunnels", "")
	p.send(openDesktop())
	f := p.next("", "error")
	assert.Equal(t, remotesession.CodeRecordingUnavailable, f["code"])
	assert.Contains(t, f["message"], "remote desktops")
	assert.Empty(t, p.out, "nothing of the desktop was shown")
}

// TestRecordedDesktopWithGuacd records a real desktop through a real guacd, through the server's websocket, and checks
// the replay. It runs only with RPORT_TEST_GUACD (host:port of guacd 1.6, on this machine's network) and RPORT_TEST_RDP
// (host:port of an RDP server without NLA whose account desk has the password Desk-Pass-1).
func TestRecordedDesktopWithGuacd(t *testing.T) {
	guacd, rdp := os.Getenv("RPORT_TEST_GUACD"), os.Getenv("RPORT_TEST_RDP")
	if guacd == "" || rdp == "" {
		t.Skip("RPORT_TEST_GUACD and RPORT_TEST_RDP are not set")
	}
	dir := filepath.Join(t.TempDir(), "desktops")
	a := newTerminalAPI(t, func(c *chconfig.Config) {
		c.RemoteDesktop = chconfig.RemoteDesktopConfig{GuacdAddress: guacd, BridgeAddress: "127.0.0.1"}
		c.Recordings.DesktopStore, c.Recordings.DesktopDirectory = chconfig.DesktopStoreDirectory, dir
	})
	a.device.addr = rdp
	a.setOS("c1", "linux")
	a.users.mu.Lock()
	a.users.groups["viewer"] = []string{"viewer", "commands"}
	a.users.permissions["viewer"] = []string{users.PermissionRecordings}
	a.users.mu.Unlock()
	var st struct {
		Desktop desktopRecordingSettings `json:"desktop"`
	}
	require.Eventually(t, func() bool {
		require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings/settings", nil), &st))
		return st.Desktop.CanTurnOn
	}, 30*time.Second, 20*time.Millisecond)
	a.ok(http.StatusOK, "root", http.MethodPut, "/recordings/settings",
		map[string]any{"mode": "off", "retention_days": 30, "desktop_mode": "required"})
	a.create("vault", "c1", credentials.Input{Type: credentials.TypeRDP, Username: "desk", Label: "Desk",
		SecretKind: credentials.SecretPassword, Password: "Desk-Pass-1", Settings: credentials.Settings{Security: "tls"}})

	p, _ := a.dial("tunnels", "")
	p.send(openDesktop())
	ready := p.next("", "ready")
	require.Equal(t, remotesession.RecordRequired, ready["recording"])
	// use it for 25 s: the pointer in circles, now and then a click on the desktop
	start := time.Now()
	for i := 0; time.Since(start) < 25*time.Second; i++ {
		x, y := 512+int(300*math.Cos(float64(i)/10)), 384+int(250*math.Sin(float64(i)/10))
		mask := 0
		if i%50 == 0 {
			mask = 1
		}
		p.typed(fmt.Sprintf("5.mouse,%d.%d,%d.%d,1.%d;", len(fmt.Sprint(x)), x, len(fmt.Sprint(y)), y, mask))
		time.Sleep(50 * time.Millisecond)
	}
	p.send(map[string]any{"type": "disconnect"})
	p.next("", "exit")

	var list []recordings.Recording
	require.Eventually(t, func() bool {
		require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "viewer", http.MethodGet, "/recordings?kind=desktop", nil), &list))
		return len(list) == 1 && list[0].State != recordings.StateRecording
	}, 20*time.Second, 50*time.Millisecond)
	r := list[0]
	var one map[string]any
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "viewer", http.MethodGet, "/recordings/"+r.ID, nil), &one))
	t.Logf("recording: %v parts, %v bytes stored, integrity %v, state %v", one["parts"], one["stored_bytes"], one["integrity"], one["state"])
	assert.Equal(t, recordings.StateComplete, r.State)
	assert.Equal(t, recordings.IntegrityVerified, one["integrity"])
	assert.GreaterOrEqual(t, one["parts"], float64(2))

	var all []recordings.Picture
	for from := 0; ; {
		var page picturesPage
		require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "viewer", http.MethodGet,
			fmt.Sprintf("/recordings/%s/pictures?from=%d", r.ID, from), nil), &page))
		assert.Empty(t, page.Gaps)
		all = append(all, page.Events...)
		if page.Done {
			break
		}
		from = page.Next
	}
	kinds := map[string]int{}
	var last recordings.Picture
	for _, ev := range all {
		kinds[ev.K]++
		if ev.K == "screen" {
			last = ev
		}
	}
	t.Logf("events: %v", kinds)
	require.Positive(t, kinds["screen"])
	assert.Positive(t, kinds["place"], "the pointer moved")
	img, err := jpeg.Decode(bytes.NewReader(last.Img))
	require.NoError(t, err)
	assert.Equal(t, last.W, img.Bounds().Dx())
	assert.Equal(t, last.H, img.Bounds().Dy())
	// a desktop, not an empty screen: more than one color
	colors := map[[3]uint32]bool{}
	for y := 0; y < last.H; y += 16 {
		for x := 0; x < last.W; x += 16 {
			r, g, b, _ := img.At(x, y).RGBA()
			colors[[3]uint32{r >> 12, g >> 12, b >> 12}] = true
		}
	}
	t.Logf("last whole picture %dx%d, %d colors sampled", last.W, last.H, len(colors))
	assert.Greater(t, len(colors), 2)
	if out := os.Getenv("RPORT_TEST_PICTURE"); out != "" {
		require.NoError(t, os.WriteFile(out, last.Img, 0o600)) //nolint:gosec // G703: where the person running it asked
	}
}

// clusterStores is what the live nodes of a cluster publish about their stores of desktop recordings.
type clusterStores struct {
	mu        sync.Mutex
	published map[string]string
	err       error
	reads     int
}

func (c *clusterStores) NodesUpdating(context.Context, string) (bool, error) { return false, nil }
func (c *clusterStores) DevicesUngranted(context.Context) (bool, error)      { return false, nil }

func (c *clusterStores) PublishDesktopStore(_ context.Context, node, id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	c.published[node] = id
	return nil
}

func (c *clusterStores) DesktopStores(context.Context, time.Duration) (map[string]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reads++
	if c.err != nil {
		return nil, c.err
	}
	return maps.Clone(c.published), nil
}

// set makes node publish id; "" makes it publish nothing (not live, no store, or an earlier release).
func (c *clusterStores) set(node, id string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if id == "" {
		delete(c.published, node)
	} else {
		c.published[node] = id
	}
	c.err = err
}

// A node of a cluster of two refuses desktop recordings only when the other publishes another store and the choice
// falls on that one: not when the other publishes nothing (just started, its store failed its check, no store, an
// earlier release, or replaced). The settings warn when stores differ, from a check that is not made at each request.
func TestDesktopStoreNotShared(t *testing.T) {
	a := newRecordedDesktopAPI(t)
	ctx := context.Background()
	own, err := blobstore.ID(ctx, a.al.desktopStore.store)
	require.NoError(t, err)
	a.al.desktopStore.mu.Lock()
	a.al.desktopStore.id = own
	a.al.desktopStore.mu.Unlock()
	a.al.config.Cluster.NodeID = "node-a"
	cluster := &clusterStores{published: map[string]string{}}
	a.al.accessRequestsVersionCheck = cluster

	settings := func() desktopRecordingSettings {
		var st struct {
			Desktop desktopRecordingSettings `json:"desktop"`
		}
		require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "root", http.MethodGet, "/recordings/settings", nil), &st))
		return st.Desktop
	}
	records := func(what string) {
		t.Helper()
		p, _ := a.dial("tunnels", "")
		p.send(openDesktop())
		p.next("", "ready")
		assert.False(t, a.al.desktopStore.alone(), what)
	}
	refuses := func(what string) {
		t.Helper()
		p, _ := a.dial("tunnels", "")
		p.send(openDesktop())
		f := p.next("", "error")
		assert.Equal(t, remotesession.CodeRecordingUnavailable, f["code"], what)
		assert.Empty(t, p.out, "nothing of the desktop was shown")
	}

	// the other node publishes nothing: just started, its store failing, none, 0.37, or gone
	for range 5 {
		st := settings()
		assert.Empty(t, st.Unavailable, st.UnavailableMessage)
	}
	assert.Equal(t, 1, cluster.reads, "compared once, then from the last answer")
	records("the other publishes nothing")

	// the other really keeps them elsewhere: exactly one of the two records, and both warn
	smaller, larger := strings.Repeat("0", 32), strings.Repeat("f", 32)
	for _, other := range []string{smaller, larger} {
		cluster.set("node-b", other, nil)
		a.al.checkShared(ctx)
		published, _ := cluster.DesktopStores(ctx, 0)
		bRecords, bOthers := judgeStores("node-b", other, published)
		assert.Equal(t, []string{"node-a"}, bOthers)
		assert.NotEqual(t, bRecords, !a.al.desktopStore.alone(), "exactly one side records")
		st := settings()
		assert.Equal(t, desktopStoreNotShared, st.Unavailable)
		assert.Contains(t, st.UnavailableMessage, "node-b")
		if other == smaller {
			refuses("the tie falls on the other's store")
		} else {
			records("the tie falls on this one's store")
		}
	}

	// the database doesn't answer: the last answer stands, both ways
	cluster.set("node-b", smaller, nil)
	a.al.checkShared(ctx)
	cluster.set("node-b", smaller, errors.New("the database is gone"))
	a.al.checkShared(ctx)
	refuses("still, after a failed check")
	cluster.set("node-b", "", nil)
	a.al.checkShared(ctx)
	cluster.set("node-b", "", errors.New("the database is gone"))
	a.al.checkShared(ctx)
	records("still, after a failed check")

	// node-b replaced by node-c, which sees this store; node-b is no longer live
	cluster.set("node-b", "", nil)
	cluster.set("node-c", own, nil)
	a.al.checkShared(ctx)
	assert.Empty(t, settings().Unavailable)
	records("the replacement shares the store")

	// two against one: the one refuses, the two record
	cluster.set("node-c", "", nil)
	cluster.set("node-b", smaller, nil)
	cluster.set("node-d", smaller, nil)
	a.al.checkShared(ctx)
	refuses("most nodes see another store")
	published, _ := cluster.DesktopStores(ctx, 0)
	bRecords, _ := judgeStores("node-b", smaller, published)
	assert.True(t, bRecords)
}
