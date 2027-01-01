package directconn

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

func TestOutlook(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) *time.Time { a := now.Add(-d); return &a }
	yes, no := true, false
	on := &Client{ID: "on", Connected: true, Version: 2}
	for name, c := range map[string]struct {
		client        *Client
		check         *Check
		age           time.Duration
		state, reason string
	}{
		"never checked":              {on, nil, 0, DirectUnknown, ReasonNotChecked},
		"offline":                    {&Client{Version: 2}, &Check{SamePort: &yes}, 0, DirectUnknown, ReasonOffline},
		"an old client":              {&Client{Connected: true}, nil, 0, DirectUnlikely, ReasonUpdateNeeded},
		"out of date":                {on, &Check{SamePort: &yes}, 4 * time.Hour, DirectUnknown, ReasonNotChecked},
		"a good router":              {on, &Check{STUN: &yes, SamePort: &yes}, 0, DirectWorks, ""},
		"another router":             {on, &Check{STUN: &yes, SamePort: &no}, 0, DirectDepends, ReasonNetwork},
		"no UDP":                     {on, &Check{STUN: &no}, 0, DirectUnlikely, ReasonDeviceUDP},
		"no UDP but it worked":       {on, &Check{STUN: &no, LastDirect: ago(time.Hour)}, 0, DirectWorks, ""},
		"UDP blocked since":          {on, &Check{STUN: &no, LastDirect: ago(time.Hour), LastFailed: ago(time.Minute)}, 0, DirectUnlikely, ReasonDeviceUDP},
		"no UDP, worked since":       {on, &Check{STUN: &no, LastDirect: ago(time.Minute), LastFailed: ago(time.Hour / 2)}, 0, DirectDepends, ReasonMixed},
		"a forwarded port":           {on, &Check{STUN: &no, PortReached: &yes}, 0, DirectWorks, ""},
		"it failed":                  {on, &Check{STUN: &yes, SamePort: &yes, LastFailed: ago(time.Minute)}, 0, DirectUnlikely, ReasonFailed},
		"a failure expires":          {on, &Check{STUN: &yes, SamePort: &yes, LastFailed: ago(2 * time.Hour)}, 0, DirectWorks, ""},
		"for some it works":          {on, &Check{LastDirect: ago(time.Hour), LastFailed: ago(time.Minute)}, 0, DirectDepends, ReasonMixed},
		"the device refuses":         {on, &Check{Result: ResultUnavailable, Reason: ReasonRefused, SamePort: &yes}, 0, DirectUnlikely, ReasonRefused},
		"its program doesn't matter": {on, &Check{Result: ResultUnavailable, Reason: ReasonProgram, SamePort: &yes}, 0, DirectWorks, ""},
	} {
		r := Report{Checked: c.check, CheckedAt: now.Add(-c.age)}
		o := OutlookOf(c.client, r, now)
		assert.Equal(t, [2]string{c.state, c.reason}, [2]string{o.State, o.Reason}, name)
	}
}

func TestServiceKeepsTheStatusOfDevicesThatUseIt(t *testing.T) {
	w, s, st := newWorld(t)
	yes := true
	at := time.Now().UTC().Truncate(time.Second)
	w.state = introduce.State{State: introduce.StateOff, STUN: &yes, SamePort: &yes, LastFailed: &at}
	reported := func() Report {
		r, err := st.Reports(orgCtx, "on")
		require.NoError(t, err)
		return r["on"]
	}
	// nobody in the organization connects directly: no device is asked
	s.Changed(tenant.Default, "on")
	eventually(t, func() bool { return len(w.puts("on")) == 1 }, "sent")
	s.all(tenant.Default, true)
	time.Sleep(50 * time.Millisecond)
	assert.Nil(t, reported().Checked)

	// a tunnel with another device does
	s.o.Uses = func(context.Context) (map[string]bool, error) { return map[string]bool{"on": true}, nil }
	s.all(tenant.Default, true)
	eventually(t, func() bool { return reported().Checked != nil }, "checked")
	assert.Equal(t, DirectUnlikely, s.Outlook(orgCtx, "on").State)

	// what the device forgot with a restart stays
	w.mu.Lock()
	w.state.LastFailed = nil
	w.mu.Unlock()
	_, err := s.Check(orgCtx, "on")
	require.NoError(t, err)
	require.NotNil(t, reported().Checked.LastFailed)
	assert.True(t, at.Equal(*reported().Checked.LastFailed))

	// the organization's default is enough, for every device
	s.o.Uses = nil
	assert.False(t, s.InUse(orgCtx)(Device{ClientID: "on"}))
	_, err = st.Set(orgCtx, Setting{ProcyPath: session.PathDirectFirst}, "jason")
	require.NoError(t, err)
	assert.True(t, s.InUse(orgCtx)(Device{ClientID: "on"}))
}

func TestTriedAsksOnce(t *testing.T) {
	_, s, _ := newWorld(t)
	for range 5 {
		s.Tried(orgCtx, "on")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	assert.Len(t, s.soon, 1)
	assert.WithinDuration(t, time.Now().Add(soonAfter), s.soon[deviceKey{tenant.Default, "on"}], 5*time.Second)
}

func TestApplications(t *testing.T) {
	const key2 = "3p7bfXt9wbTTW2HC7OQ1Nz-DQ8hbeGdNrfx-FG-IK08"
	app := Application{ID: "viewer", Name: "Viewer", Keys: []Key{{ID: "v1", Key: testKey}}, Origins: []string{"https://App.example.com/"},
		Targets: []string{"127.0.0.1:8090"}, Path: session.PathRelay, Enabled: true}
	base := Setting{Keys: []Key{{ID: "own", Key: key2}}, Origins: []string{}}
	s, err := base.WithApplication(app)
	require.NoError(t, err)
	assert.Equal(t, session.PathDirectFirst, s.Application("viewer").Path)
	assert.True(t, s.Allows("https://app.example.com"))
	assert.Empty(t, base.Applications, "the other value stays")

	// the keys of one tunnel don't open another
	byApp, byHand := Device{Web: &Web{Application: "viewer"}}, Device{Web: &Web{}}
	assert.Equal(t, "v1", s.KeysOf(byApp)[0].ID)
	assert.Equal(t, "own", s.KeysOf(byHand)[0].ID)

	// off, it lets nobody in
	app.Enabled = false
	off, err := s.WithApplication(app)
	require.NoError(t, err)
	assert.Empty(t, off.KeysOf(byApp))
	assert.False(t, off.Allows("https://app.example.com"))
	assert.Empty(t, s.WithoutApplication("viewer").KeysOf(byApp))

	taken := app
	taken.ID = "second"
	_, err = s.WithApplication(taken)
	require.Error(t, err, "a key ID of another application")
	_, err = Normalize(Setting{Keys: []Key{{ID: "v1", Key: key2}}, Applications: s.Applications})
	require.Error(t, err, "and the organization's own")
	for name, change := range map[string]func(*Application){
		"id":       func(a *Application) { a.ID = "No spaces" },
		"name":     func(a *Application) { a.Name = "a\nb" },
		"no keys":  func(a *Application) { a.Keys = nil },
		"3 keys":   func(a *Application) { a.Keys = make([]Key, 3) },
		"target":   func(a *Application) { a.Targets = []string{"192.0.2.1:80"} },
		"no place": func(a *Application) { a.Targets = nil },
		"origin":   func(a *Application) { a.Origins = []string{"*"} },
		"path":     func(a *Application) { a.Path = "sideways" },
	} {
		a := app
		change(&a)
		_, err := base.WithApplication(a)
		assert.Error(t, err, name)
	}
}
