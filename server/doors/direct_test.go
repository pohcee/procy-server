package doors

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/session"
)

// The path goes only to an entry that knows it, and a tunnel that only goes directly to no other.
func TestSyncPath(t *testing.T) {
	h := newHarness(t)
	takesDirect := takesDoors
	takesDirect.DirectVersion = 1
	exit := h.connect(testTenant, "exit", takesDirect)
	for name, c := range map[string]struct {
		req  int
		want map[string]string
	}{
		"new": {1, map[string]string{"relay": "", "first": session.PathDirectFirst, "only": session.PathDirect}},
		"old": {0, map[string]string{"relay": "", "first": ""}},
	} {
		req := takesDoors
		req.DirectVersion = c.req
		entry := h.connect(testTenant, name, req)
		for id, path := range map[string]string{"relay": session.PathRelay, "first": session.PathDirectFirst, "only": session.PathDirect} {
			h.store.put(Door{ID: id, EntryClientID: name, ExitClientID: exit.id, Listen: "192.0.2.20:1", Target: "127.0.0.1:1",
				Sources: []string{"192.0.2.31"}, Enabled: true, Path: path})
		}
		h.svc.Sync(tenantCtx(), name)
		require.Equal(t, 1, entry.putCount(), name)
		got := map[string]string{}
		for _, d := range entry.puts[0].Doors {
			got[d.ID] = d.Path
		}
		assert.Equal(t, c.want, got, name)
		if name == "old" {
			_, err := entry.open("only", "192.0.2.31", exit.key.Fingerprint(), "127.0.0.1:1")
			requireRejected(t, err, ssh.Prohibited, CodeNotAllowed)
		}
	}
	assert.Zero(t, exit.channels.Load())
}

// What the entry says went directly is in the activity, not metered.
func TestDirectReported(t *testing.T) {
	h := newHarness(t)
	p := h.pair("d1")
	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	report := func(r session.PathReport) {
		b, _ := json.Marshal(r)
		_, err := c.ch.SendRequest(session.PathRequest, false, b)
		require.NoError(t, err)
	}
	assert.Zero(t, h.svc.directOf(p.door, p.entry.id))
	report(session.PathReport{Path: session.PathDirect, Sent: 10, Received: 20})
	require.Eventually(t, func() bool { return h.svc.directOf(p.door, p.entry.id) == 1 }, 5*time.Second, 5*time.Millisecond)
	report(session.PathReport{Path: session.PathDirect, Sent: 1 << 30, Received: 2 << 30})
	_ = c.conn.Close()
	rows := h.endedRows(1)
	assert.Equal(t, tunnelactivity.PathDirect, rows[0].Path)
	assert.Greater(t, rows[0].BytesToDevice, int64(1<<30))
	assert.Greater(t, rows[0].BytesToUser, int64(2<<30))
	h.meter.Sample(t.Context())
	require.NoError(t, h.meter.Flush(t.Context()))
	for _, rec := range h.usage.recs {
		for _, d := range rec.Deltas {
			assert.Less(t, d.Value, int64(1<<20), d.Metric)
		}
	}
	assert.Zero(t, h.svc.directOf(p.door, p.entry.id))
}

func TestStatusDirectOnly(t *testing.T) {
	d, v := groupViews()
	d.Path = session.PathDirect
	s := ComputeDoorStatus(d, v, bothListening())
	assert.Equal(t, StatusEntryNeedsUpdate, s.Status, "none of them can")
	for id, c := range v {
		c.DirectVersion = 1
		v[id] = c
	}
	old := v["db2"]
	old.DirectVersion = 0
	v["db2"] = old
	replies := bothListening()
	replies["app1"] = EntryReply{Reply: listening, Open: 2, OpenDirect: 2}
	s = ComputeDoorStatus(d, v, replies)
	assert.Equal(t, StatusDegraded, s.Status)
	assert.Contains(t, s.Detail, "dc-b")
	assert.Equal(t, 2, s.OpenDirect)
	d.Path = session.PathDirectFirst
	assert.Equal(t, StatusListening, ComputeDoorStatus(d, v, replies).Status, "it goes through the server")

	one := d
	one.Path, one.EntryClientIDs, one.ExitClientIDs = session.PathDirect, nil, nil
	one.EntryClientID, one.ExitClientID = "app1", "db2"
	st, detail := status(one, v["app1"], v["db2"], listening)
	assert.Equal(t, StatusExitNeedsUpdate, st)
	assert.Contains(t, detail, FirstClientDirect)
}
