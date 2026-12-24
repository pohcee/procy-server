package dispatch

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

func resumeLocal(t *testing.T, resumeVersion int) (*Local, *channelConn) {
	t.Helper()
	d, conn, _, _ := newSessionLocal(t, session.Version, deviceKey)
	c, err := d.clients.GetByID(tenant.WithID(context.Background(), "org-a"), "c1")
	require.NoError(t, err)
	c.ResumeVersion = resumeVersion
	conn.result = []byte(`{"ok":true,"resume":true}`)
	return d, conn
}

// A session is made resumable only when this process routes attachments and the device holds streams.
func TestLocalSessionResumable(t *testing.T) {
	ctx := tenant.WithID(context.Background(), "org-a")
	for name, c := range map[string]struct {
		serve   bool
		version int
		want    bool
	}{"both": {true, 1, true}, "process off": {false, 1, false}, "device without": {true, 0, false}} {
		t.Run(name, func(t *testing.T) {
			d, conn := resumeLocal(t, c.version)
			d.SetResume(c.serve)
			s, err := d.OpenSession(ctx, "c1", sessionReq(false))
			require.NoError(t, err)
			defer s.Close()
			assert.Equal(t, c.want, s.Resume)
			var cr session.ChannelRequest
			require.NoError(t, json.Unmarshal([]byte(conn.targets[0]), &cr))
			assert.Equal(t, c.want, cr.Resume)
			_, ok := s.ReadWriteCloser.(interface{ CloseWrite() error })
			assert.True(t, ok, "it can still be half-closed")
		})
	}
	d, _ := resumeLocal(t, 0)
	d.SetResume(true)
	att := sessionReq(false)
	att.ResumeOf = "first"
	_, err := d.OpenSession(ctx, "c1", att)
	assert.ErrorIs(t, err, ErrResumeUnknown)
}

func sentDrops(t *testing.T, conn *channelConn) (string, []session.Drop) {
	t.Helper()
	name, wantReply, payload := conn.InputSendRequest()
	if name == "" {
		return "", nil
	}
	assert.False(t, wantReply)
	var ds session.Drops
	require.NoError(t, json.Unmarshal(payload, &ds))
	return name, ds.Drops
}

// A drop goes only to a device that holds streams; with a person, only for streams opened here for that person.
func TestLocalDropHeld(t *testing.T) {
	ctx := tenant.WithID(context.Background(), "org-a")
	drop := []session.Drop{{ConnectionID: "conn-1", Code: "access_lost"}}

	d, conn := resumeLocal(t, 0)
	require.NoError(t, d.DropHeld(ctx, "c1", "", drop))
	name, _ := sentDrops(t, conn)
	assert.Empty(t, name, "nothing is sent to a device without resuming")

	d, conn = resumeLocal(t, 1)
	d.SetResume(true)
	assert.ErrorIs(t, d.DropHeld(tenant.WithID(context.Background(), "org-b"), "c1", "", drop), ErrClientNotConnected)
	require.NoError(t, d.DropHeld(ctx, "c1", "", drop))
	name, got := sentDrops(t, conn)
	assert.Equal(t, session.DropRequest, name)
	assert.Equal(t, drop, got)

	// a person's drop: only streams known to be theirs
	d, conn = resumeLocal(t, 1)
	d.SetResume(true)
	s, err := d.OpenSession(ctx, "c1", sessionReq(false))
	require.NoError(t, err)
	require.True(t, s.Resume)
	require.True(t, <-s.ResumeResult(), "the device's result passes through")
	require.NoError(t, d.DropHeld(ctx, "c1", "mallory", drop))
	name, _ = sentDrops(t, conn)
	assert.Empty(t, name, "another person can't drop it")
	require.NoError(t, d.DropHeld(ctx, "c1", "jason", []session.Drop{{ConnectionID: "unknown", Code: "access_lost"}}))
	name, _ = sentDrops(t, conn)
	assert.Empty(t, name, "a stream not known here isn't dropped for a person")
	require.NoError(t, d.DropHeld(ctx, "c1", "jason", drop))
	name, got = sentDrops(t, conn)
	assert.Equal(t, session.DropRequest, name)
	assert.Equal(t, drop, got)
	require.NoError(t, s.Close())

	// an attachment counts for its stream
	att := sessionReq(false)
	att.ResumeOf, att.ConnectionID = "first", "conn-2"
	a, err := d.OpenSession(ctx, "c1", att)
	require.NoError(t, err)
	defer a.Close()
	<-a.ResumeResult()
	require.NoError(t, d.DropHeld(ctx, "c1", "jason", []session.Drop{{ConnectionID: "first", Code: "access_lost"}}))
	name, got = sentDrops(t, conn)
	assert.Equal(t, session.DropRequest, name)
	assert.Equal(t, "first", got[0].ConnectionID)
}

// A session whose device result didn't say ok vouches for nobody.
func TestLocalOwnerOnlyFromAnOKResult(t *testing.T) {
	ctx := tenant.WithID(context.Background(), "org-a")
	drop := []session.Drop{{ConnectionID: "conn-1", Code: "access_lost"}}
	for _, result := range []string{`{"ok":false,"code":"unreachable"}`, `{"ok":true}`, ""} {
		d, conn := resumeLocal(t, 1)
		d.SetResume(true)
		conn.result = nil
		if result != "" {
			conn.result = []byte(result)
		}
		s, err := d.OpenSession(ctx, "c1", sessionReq(false))
		require.NoError(t, err)
		assert.False(t, <-s.ResumeResult(), result)
		require.NoError(t, d.DropHeld(ctx, "c1", "jason", drop))
		name, _ := sentDrops(t, conn)
		assert.Empty(t, name, result)
		_ = s.Close()
	}
}

func TestStreamOwnersBounded(t *testing.T) {
	var o streamOwners
	now := time.Now()
	o.init()
	o.now = func() time.Time { return now }
	s := &clienttunnel.Session{}
	release, ok := o.add(streamKey{"t", "c", "s1"}, "p", s)
	require.True(t, ok)
	assert.Len(t, o.owned("t", "c", "p", []session.Drop{{ConnectionID: "s1"}}), 1)
	assert.Empty(t, o.owned("t", "c", "q", []session.Drop{{ConnectionID: "s1"}}))
	assert.Empty(t, o.owned("t2", "c", "p", []session.Drop{{ConnectionID: "s1"}}), "another tenant")
	release()
	now = now.Add(streamOwnersKeep + 2*streamOwnersSweep)
	_, _ = o.add(streamKey{"t", "c", "s2"}, "p", s)
	assert.Empty(t, o.owned("t", "c", "p", []session.Drop{{ConnectionID: "s1"}}), "forgotten after the keep time")

	// full: nothing more is recorded
	for i := 0; len(o.m) < streamOwnersMax; i++ {
		o.m[streamKey{"t", "c", string(rune(i))}] = &streamOwner{person: "p", open: map[*clienttunnel.Session]struct{}{s: {}}}
	}
	_, ok = o.add(streamKey{"t", "c", "new"}, "p", s)
	assert.False(t, ok)
	assert.LessOrEqual(t, len(o.m), streamOwnersMax)
}
