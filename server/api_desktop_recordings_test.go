package chserver

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/recordings"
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

// screens returns the colour at the centre of each whole picture.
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

// inOrder says whether the colours are among the whole pictures, in this order.
func inOrder(got [][3]int, colours ...[3]int) bool {
	for _, g := range got {
		if len(colours) > 0 && near(g, colours[0][0], colours[0][1], colours[0][2]) {
			colours = colours[1:]
		}
	}
	return len(colours) == 0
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

	code, _ := a.do("viewer", http.MethodGet, "/recordings/"+r.ID+"/events", nil)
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
