package doors

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/clientconfig"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/tenant"
)

const marker = "INVOICE-MARKER"

func payloadWithMarker(n int) []byte {
	b := bytes.Repeat([]byte("order-lines "), n/12+1)[:n]
	copy(b[n/2:], marker)
	return b
}

// An echo through both clients: one activity row for the entry, bytes metered once, for the entry client.
func TestDoorEndToEnd(t *testing.T) {
	h := newHarness(t)
	p := h.pair("d1")

	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	msg := payloadWithMarker(64 << 10)
	roundTrip(t, c.conn, msg)
	require.NoError(t, c.conn.CloseWrite())
	_, err = io.ReadAll(c.conn)
	require.NoError(t, err, "half-close passes through both clients")
	_ = c.conn.Close()

	rows := h.endedRows(1)
	require.Len(t, rows, 1)
	r := rows[0]
	assert.Equal(t, tunnelactivity.ProtocolDoor, r.Protocol)
	assert.Equal(t, testTenant, r.TenantID)
	assert.Equal(t, p.entry.id, r.ClientID)
	assert.Equal(t, "d1", r.TunnelID)
	assert.Equal(t, 0, r.LocalPort)
	assert.Equal(t, "", r.Scheme)
	assert.Equal(t, p.echo.addr+" via "+p.exit.id+"-name", r.Remote)
	assert.Equal(t, "192.0.2.31", r.SourceIP)
	assert.Equal(t, 40000, r.SourcePort)
	assert.Equal(t, tunnelactivity.StatusAllowed, r.Status)
	assert.Equal(t, tunnelactivity.EncryptionDevice, r.Encryption)
	assert.Equal(t, "", r.Username)
	assert.Greater(t, r.BytesToDevice, int64(len(msg)))
	assert.Greater(t, r.BytesToUser, int64(len(msg)))

	// the exit got the door's ID, the entry's name and the record's key, and never an address
	p.exit.mu.Lock()
	require.Len(t, p.exit.exitOpens, 1)
	assert.Equal(t, sharedoors.ExitOpen{V: 1, DoorID: "d1", EntryName: p.entry.id + "-name", ConnectionID: r.Key}, p.exit.exitOpens[0],
		"an exit before doors set from the server gets no address")
	p.exit.mu.Unlock()

	h.meter.Sample(context.Background())
	require.NoError(t, h.meter.Flush(context.Background()))
	byClient := map[string]map[metering.Metric]int64{}
	for _, rec := range h.usage.recs {
		assert.Equal(t, testTenant, rec.Tenant)
		for _, d := range rec.Deltas {
			if byClient[d.Client] == nil {
				byClient[d.Client] = map[metering.Metric]int64{}
			}
			byClient[d.Client][d.Metric] += d.Value
		}
	}
	assert.Equal(t, r.BytesToDevice, byClient[p.entry.id][metering.TunnelBytesToDevice])
	assert.Equal(t, r.BytesToUser, byClient[p.entry.id][metering.TunnelBytesToUser])
	assert.NotContains(t, byClient, p.exit.id, "the exit's bytes are not metered again")
}

// recordingOpener records every byte the relay copies to and from the exit.
type recordingOpener struct {
	ExitOpener
	seen *capture
}

func (o recordingOpener) OpenExit(ctx context.Context, d Door, source netip.Addr, req sharedoors.ExitOpen) (io.ReadWriteCloser, error) {
	rwc, err := o.ExitOpener.OpenExit(ctx, d, source, req)
	if err != nil {
		return nil, err
	}
	return recordingStream{rwc, o.seen}, nil
}

type recordingStream struct {
	io.ReadWriteCloser
	seen *capture
}

func (s recordingStream) Read(p []byte) (int, error) {
	n, err := s.ReadWriteCloser.Read(p)
	_, _ = s.seen.Write(p[:n])
	return n, err
}

func (s recordingStream) Write(p []byte) (int, error) {
	_, _ = s.seen.Write(p)
	return s.ReadWriteCloser.Write(p)
}

func (s recordingStream) CloseWrite() error {
	return s.ReadWriteCloser.(interface{ CloseWrite() error }).CloseWrite()
}

// Everything the relay copied, and the service's log at debug level, lack the marker that went through.
func TestRelaySeesNoContents(t *testing.T) {
	seen := &capture{}
	h := newHarness(t, func(o *ServiceOptions) {
		o.Opener = recordingOpener{ExitOpener: &LocalOpener{Clients: o.Clients}, seen: seen}
	})
	p := h.pair("d1")
	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	roundTrip(t, c.conn, payloadWithMarker(256<<10))
	_ = c.conn.Close()
	h.endedRows(1)

	assert.Contains(t, string(p.echo.seen.bytes()), marker, "the marker reached the target")
	assert.Greater(t, len(seen.bytes()), 2*256<<10, "the relay copied it both ways")
	assert.NotContains(t, string(seen.bytes()), marker)
	log, err := os.ReadFile(h.logFile)
	require.NoError(t, err)
	assert.NotContains(t, string(log), marker)
}

func requireRejected(t *testing.T, err error, reason ssh.RejectionReason, msg string) {
	t.Helper()
	var refused *ssh.OpenChannelError
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, reason, refused.Reason)
	assert.Equal(t, msg, refused.Message)
}

// Each refused, with nothing sent to the exit client.
func TestDoorRefused(t *testing.T) {
	h := newHarness(t)
	p := h.pair("d1")
	exitKey, target := p.exit.key.Fingerprint(), p.echo.addr

	off := p.door
	off.ID, off.Enabled = "off", false
	h.store.put(off)
	otherOrg := p.door
	otherOrg.ID, otherOrg.TenantID = "other-org", "t2"
	h.store.put(otherOrg)
	otherClient := h.connect(testTenant, "other", takesDoors)
	notMine := p.door
	notMine.ID, notMine.EntryClientID = "not-mine", otherClient.id
	h.store.put(notMine)

	for name, open := range map[string]func() (*entryConn, error){
		"unknown door":               func() (*entryConn, error) { return p.entry.open("nope", "192.0.2.31", exitKey, target) },
		"door off":                   func() (*entryConn, error) { return p.entry.open("off", "192.0.2.31", exitKey, target) },
		"another organization's":     func() (*entryConn, error) { return p.entry.open("other-org", "192.0.2.31", exitKey, target) },
		"another client's, same org": func() (*entryConn, error) { return p.entry.open("not-mine", "192.0.2.31", exitKey, target) },
		"source outside the list":    func() (*entryConn, error) { return p.entry.open("d1", "198.51.100.7", exitKey, target) },
		"mapped source outside":      func() (*entryConn, error) { return p.entry.open("d1", "::ffff:198.51.100.7", exitKey, target) },
		"an address as data": func() (*entryConn, error) {
			return p.entry.openRaw([]byte("127.0.0.1:22"), exitKey, target, false)
		},
		"another version": func() (*entryConn, error) {
			b, _ := json.Marshal(sharedoors.EntryOpen{V: sharedoors.VersionFailover + 1, DoorID: "d1", SourceIP: "192.0.2.31"})
			return p.entry.openRaw(b, exitKey, target, false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := open()
			var refused *ssh.OpenChannelError
			require.ErrorAs(t, err, &refused)
		})
	}
	assert.Equal(t, int32(0), p.exit.channels.Load(), "nothing was sent to the exit client")
	assert.Equal(t, int32(0), p.echo.dials.Load())

	// a source in the list, also as an IPv4-mapped address, gets through
	c, err := p.open("::ffff:192.0.2.31")
	require.NoError(t, err)
	_ = c.conn.Close()

	// the refused source is recorded as denied on the door
	rows := h.endedRows(2)
	var denied []tunnelactivity.Connection
	for _, r := range rows {
		if r.Status == tunnelactivity.StatusDenied {
			denied = append(denied, r)
		}
	}
	require.Len(t, denied, 1)
	assert.Equal(t, "198.51.100.7", denied[0].SourceIP)
	assert.Equal(t, 2, denied[0].Attempts)
}

// An exit that doesn't take doors gets no channel at all. The code says whether it is too old, or new enough with its
// doors off or without a readable device.key.
func TestExitWithoutDoors(t *testing.T) {
	h := newHarness(t)
	entry := h.connect(testTenant, "entry", takesDoors)
	on := &clientconfig.Config{Doors: clientconfig.DoorsConfig{Enabled: true}}
	want := map[string]string{}
	for _, tc := range []struct {
		name    string
		version string
		connect int
		config  *clientconfig.Config
		code    string
	}{
		{"openrport", "0.9.14", 0, nil, CodeExitOld},
		{"step 1 client", "0.32.0", 1, nil, CodeExitOld},
		{"doors off", "0.33.0", 1, &clientconfig.Config{}, CodeExitNotReady},
		{"release candidate", "0.33.0-rc.1", 1, nil, CodeExitNotReady},
		{"unreadable key", "0.33.0", 0, on, CodeExitNotReady},
		{"from source, doors off", "0.0.0-src", 1, nil, CodeExitNotReady},
		{"from source, unreadable key", "0.0.0-src", 0, on, CodeExitNotReady},
		{"unknown version", "", 0, nil, CodeExitOld},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := noDoors
			r.Version, r.ConnectVersion, r.ClientConfiguration = tc.version, tc.connect, tc.config
			exit := h.connect(testTenant, "exit-"+tc.name, r)
			echo := newEcho(t)
			id := "door-" + tc.name
			want[id] = tc.code
			h.store.put(Door{ID: id, EntryClientID: entry.id, ExitClientID: exit.id, Listen: "192.0.2.20:1",
				Target: echo.addr, Sources: []string{"192.0.2.31"}, Enabled: true})
			_, err := entry.open(id, "192.0.2.31", exit.key.Fingerprint(), echo.addr)
			requireRejected(t, err, ssh.ConnectionFailed, tc.code)
			assert.Equal(t, int32(0), exit.channels.Load())
		})
	}
	for _, r := range h.endedRows(len(want)) {
		assert.Equal(t, tunnelactivity.StatusFailed, r.Status)
		assert.Equal(t, want[r.TunnelID], r.Reason, r.TunnelID)
	}
}

// Failures are recorded with the code of procy-door-result.
func TestDoorFailures(t *testing.T) {
	h := newHarness(t, func(o *ServiceOptions) { o.Limits.SetupTimeout = 500 * time.Millisecond })

	t.Run("exit offline", func(t *testing.T) {
		p := h.pair("offline")
		h.clients.remove(testTenant, p.exit.id)
		_, err := p.open("192.0.2.31")
		requireRejected(t, err, ssh.ConnectionFailed, CodeExitOffline)
	})
	t.Run("target refusing", func(t *testing.T) {
		p := h.pair("unreachable")
		closed := newEcho(t)
		p.exit.allowExit("127.0.0.1:1", p.entry)
		_ = closed
		_, err := p.entry.open("unreachable", "192.0.2.31", p.exit.key.Fingerprint(), "127.0.0.1:1")
		require.Error(t, err)
	})
	t.Run("wrong key", func(t *testing.T) {
		p := h.pair("wrong-key")
		_, err := p.entry.open("wrong-key", "192.0.2.31", newKey(t).Fingerprint(), p.echo.addr)
		require.Error(t, err)
		assert.Equal(t, int32(0), p.echo.dials.Load())
	})
	t.Run("not configured", func(t *testing.T) {
		p := h.pair("not-configured")
		p.exit.mu.Lock()
		p.exit.exits = map[string][]string{}
		p.exit.mu.Unlock()
		_, err := p.open("192.0.2.31")
		require.Error(t, err)
		assert.Equal(t, int32(0), p.echo.dials.Load())
	})
	t.Run("no result", func(t *testing.T) {
		p := h.pair("no-result")
		data, _ := json.Marshal(sharedoors.EntryOpen{V: 1, DoorID: "no-result", SourceIP: "192.0.2.31", SourcePort: 1})
		c, err := p.entry.openRaw(data, p.exit.key.Fingerprint(), p.echo.addr, false)
		require.NoError(t, err)
		assert.True(t, ended(c.conn, 3*time.Second), "the setup ends after setup_timeout without a result")
	})

	rows := h.endedRows(5)
	reasons := map[string]string{}
	for _, r := range rows {
		assert.Equal(t, tunnelactivity.StatusFailed, r.Status, r.TunnelID)
		reasons[r.TunnelID] = r.Reason
	}
	assert.Equal(t, map[string]string{
		"offline":        CodeExitOffline,
		"unreachable":    "unreachable",
		"wrong-key":      "wrong_key",
		"not-configured": sharedoors.CodeNotConfigured,
		"no-result":      CodeNoResult,
	}, reasons)
}

type refuseTransfer struct{}

func (refuseTransfer) Allow(tenant.ID) error { return errors.New("at the cap") }

func TestDoorLimits(t *testing.T) {
	t.Run("max connections", func(t *testing.T) {
		h := newHarness(t, func(o *ServiceOptions) { o.Limits = Limits{MaxConnections: 3, NewPerSecond: 1000, Burst: 1000} })
		p := h.pair("d1")
		var open []*entryConn
		for i := 0; i < 3; i++ {
			c, err := p.open("192.0.2.31")
			require.NoError(t, err)
			open = append(open, c)
		}
		_, err := p.open("192.0.2.31")
		requireRejected(t, err, ssh.ResourceShortage, CodeLimit)
		assert.Equal(t, 3, h.svc.Open(p.door))
		_ = open[0].conn.Close()
		require.Eventually(t, func() bool { return h.svc.Open(p.door) == 2 }, 3*time.Second, 10*time.Millisecond)
		c, err := p.open("192.0.2.31")
		require.NoError(t, err)
		_ = c.conn.Close()
	})
	t.Run("default is 100", func(t *testing.T) {
		h := newHarness(t)
		p := h.pair("d1")
		// synced: else the 100 opens at once are reads of a door the entry wasn't given, which have a smaller burst
		h.svc.Sync(tenantCtx(), p.entry.id)
		var wg sync.WaitGroup
		errs := make(chan error, 100)
		conns := make(chan *entryConn, 100)
		for i := 0; i < 100; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c, err := p.open("192.0.2.31")
				errs <- err
				if err == nil {
					conns <- c
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			require.NoError(t, err)
		}
		_, err := p.open("192.0.2.31")
		requireRejected(t, err, ssh.ResourceShortage, CodeLimit)
		close(conns)
		for c := range conns {
			_ = c.conn.Close()
		}
	})
	t.Run("rate and burst", func(t *testing.T) {
		h := newHarness(t, func(o *ServiceOptions) { o.Limits = Limits{NewPerSecond: 1, Burst: 2} })
		p := h.pair("d1")
		for i := 0; i < 2; i++ {
			c, err := p.open("192.0.2.31")
			require.NoError(t, err)
			_ = c.conn.Close()
		}
		_, err := p.open("192.0.2.31")
		requireRejected(t, err, ssh.ResourceShortage, CodeLimit)
		time.Sleep(1100 * time.Millisecond)
		c, err := p.open("192.0.2.31")
		require.NoError(t, err)
		_ = c.conn.Close()
	})
	t.Run("refused sources count against the rate", func(t *testing.T) {
		h := newHarness(t, func(o *ServiceOptions) { o.Limits = Limits{NewPerSecond: 1, Burst: 2} })
		p := h.pair("d1")
		for i := 0; i < 2; i++ {
			_, err := p.open("198.51.100.7")
			requireRejected(t, err, ssh.Prohibited, CodeNotAllowed)
		}
		for i := 0; i < 3; i++ { // beyond the rate: refused as a limit, not checked further
			_, err := p.open("198.51.100.7")
			requireRejected(t, err, ssh.ResourceShortage, CodeLimit)
		}
		_, err := p.open("192.0.2.31")
		requireRejected(t, err, ssh.ResourceShortage, CodeLimit)
		var reasons []string
		for _, r := range h.endedRows(2) {
			reasons = append(reasons, fmt.Sprintf("%s %s %d", r.SourceIP, r.Reason, r.Attempts))
		}
		assert.ElementsMatch(t, []string{"198.51.100.7 source not allowed 5", "192.0.2.31 door limit: new_per_second 1"}, reasons)
	})
	t.Run("transfer limit", func(t *testing.T) {
		h := newHarness(t, func(o *ServiceOptions) { o.Transfer = refuseTransfer{} })
		p := h.pair("d1")
		_, err := p.open("192.0.2.31")
		requireRejected(t, err, ssh.Prohibited, CodeTransferLimit)
		assert.Equal(t, int32(0), p.exit.channels.Load())
	})
	t.Run("a probe that leaves frees its slot", func(t *testing.T) {
		h := newHarness(t, func(o *ServiceOptions) { o.Limits = Limits{MaxConnections: 1} })
		p := h.pair("d1")
		data, _ := json.Marshal(sharedoors.EntryOpen{V: 1, DoorID: "d1", SourceIP: "192.0.2.31", SourcePort: 1})
		ch, reqs, err := p.entry.conn.OpenChannel(sharedoors.ChannelEntry, data)
		require.NoError(t, err)
		go ssh.DiscardRequests(reqs)
		_ = ch.Close()
		require.Eventually(t, func() bool { return h.svc.Open(p.door) == 0 }, 3*time.Second, 10*time.Millisecond)
		c, err := p.open("192.0.2.31")
		require.NoError(t, err)
		_ = c.conn.Close()
	})
	t.Run("a silent probe ends at setup_timeout", func(t *testing.T) {
		h := newHarness(t, func(o *ServiceOptions) { o.Limits = Limits{SetupTimeout: 300 * time.Millisecond} })
		p := h.pair("d1")
		data, _ := json.Marshal(sharedoors.EntryOpen{V: 1, DoorID: "d1", SourceIP: "192.0.2.31", SourcePort: 1})
		ch, reqs, err := p.entry.conn.OpenChannel(sharedoors.ChannelEntry, data)
		require.NoError(t, err)
		go ssh.DiscardRequests(reqs)
		start := time.Now()
		_, err = io.ReadAll(ch) // the server closes it
		require.NoError(t, err)
		assert.Less(t, time.Since(start), 2*time.Second)
		require.Eventually(t, func() bool { return h.svc.Open(p.door) == 0 }, time.Second, 10*time.Millisecond)
		rows := h.endedRows(1)
		assert.Equal(t, CodeNoResult, rows[0].Reason)
	})
}

// put_doors goes out on Sync (connect), on Changed and on the timer; the reply is kept; never to DoorsVersion 0.
func TestSyncOnConnectChangeAndTimer(t *testing.T) {
	h := newHarness(t)
	tick := make(chan time.Time)
	h.svc.tick = tick
	ctx, cancel := context.WithCancel(tenant.WithID(context.Background(), testTenant))
	defer cancel()
	go h.svc.Run(ctx)

	p := h.pair("d1")
	p.entry.putReply = func(put sharedoors.Put) sharedoors.PutReply {
		var r sharedoors.PutReply
		for _, d := range put.Doors {
			r.Doors = append(r.Doors, sharedoors.Status{ID: d.ID, State: sharedoors.StateListening})
		}
		return r
	}
	off := p.door
	off.ID, off.Enabled = "d0", false
	h.store.put(off)

	h.svc.Sync(ctx, p.entry.id)
	require.Equal(t, 1, p.entry.putCount())
	p.entry.mu.Lock()
	assert.Equal(t, sharedoors.Put{Doors: []sharedoors.Definition{{ID: "d1", Name: "door d1", Listen: p.door.Listen,
		Target: p.echo.addr, Sources: []string{"192.0.2.0/24"}, ExitName: p.exit.id + "-name",
		Exits:          []sharedoors.Exit{{ID: p.exit.id, Name: p.exit.id + "-name", Key: p.exit.key.Fingerprint()}},
		MaxConnections: 100}}}, p.entry.puts[0],
		"only enabled doors; the exit's key only as it reported it, which the entry checks against its own config")
	p.entry.mu.Unlock()
	assert.Equal(t, &sharedoors.Status{ID: "d1", State: sharedoors.StateListening}, h.svc.Reply(p.door))
	assert.Equal(t, 0, p.exit.putCount(), "the exit isn't the entry of any door")

	h.svc.Changed(ctx, "d1")
	assert.Equal(t, 2, p.entry.putCount())

	tick <- time.Now()
	require.Eventually(t, func() bool { return p.entry.putCount() == 3 }, 2*time.Second, 10*time.Millisecond)

	old := h.connect(testTenant, "old", noDoors)
	h.store.put(Door{ID: "d-old", EntryClientID: old.id, ExitClientID: p.exit.id, Listen: "192.0.2.20:1",
		Target: p.echo.addr, Sources: []string{"192.0.2.31"}, Enabled: true})
	h.svc.Sync(ctx, old.id)
	h.svc.Changed(ctx, "d-old")
	tick <- time.Now()
	time.Sleep(100 * time.Millisecond)
	assert.Equal(t, 0, old.putCount())
	assert.Equal(t, int32(0), old.channels.Load())
}

// Turning a door off, deleting it or removing a source ends the connections it no longer allows within 1 s; the
// others on the same door stay.
func TestChangedEndsConnections(t *testing.T) {
	h := newHarness(t)
	ctx := tenant.WithID(context.Background(), testTenant)
	p := h.pair("d1")
	a, err := p.open("192.0.2.31")
	require.NoError(t, err)
	b, err := p.open("192.0.2.32")
	require.NoError(t, err)

	narrowed := p.door
	narrowed.Sources = []string{"192.0.2.31/32"}
	h.store.put(narrowed)
	h.svc.Changed(ctx, "d1")
	assert.True(t, ended(b.conn, time.Second), "the source no longer allowed is ended")
	assert.True(t, alive(a.conn, time.Second), "the other stays")

	off := narrowed
	off.Enabled = false
	h.store.put(off)
	h.svc.Changed(ctx, "d1")
	assert.True(t, ended(a.conn, time.Second))

	h.store.put(p.door)
	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	_, _ = h.store.Delete(ctx, "d1")
	h.svc.Changed(ctx, "d1")
	assert.True(t, ended(c.conn, time.Second))
	require.Eventually(t, func() bool { return h.svc.Open(p.door) == 0 }, 2*time.Second, 10*time.Millisecond)

	// a change in another organization's door of the same ID ends nothing here
	h.store.put(p.door)
	d, err := p.open("192.0.2.31")
	require.NoError(t, err)
	h.svc.Changed(tenant.WithID(context.Background(), "t2"), "d1")
	assert.True(t, alive(d.conn, time.Second))
}

// door_denials are recorded as denied rows with their count, only for the sender's own doors, at most 500.
func TestDenials(t *testing.T) {
	h := newHarness(t)
	p := h.pair("d1")
	other := h.connect(testTenant, "other", takesDoors)
	h.store.put(Door{ID: "theirs", EntryClientID: other.id, ExitClientID: p.exit.id, Listen: "192.0.2.20:1",
		Target: p.echo.addr, Sources: []string{"192.0.2.31"}, Enabled: true})
	minute := time.Now().UTC().Truncate(time.Minute).Add(-time.Minute)

	h.svc.HandleDenials(p.entry.client, sharedoors.Denials{Items: []sharedoors.Denial{
		{DoorID: "d1", SourceIP: "198.51.100.7", Minute: minute, Attempts: 50},
		{DoorID: "d1", SourceIP: "", Minute: minute, Attempts: 7}, // the rest of a full message
		{DoorID: "theirs", SourceIP: "198.51.100.8", Minute: minute, Attempts: 3},
		{DoorID: "unknown", SourceIP: "198.51.100.9", Minute: minute, Attempts: 3},
		{DoorID: "d1", SourceIP: "not an address", Minute: minute, Attempts: 3},
		{DoorID: "d1", SourceIP: "198.51.100.10", Minute: minute, Attempts: 0},
	}})
	rows := h.rowsNow()
	require.Len(t, rows, 2)
	got := map[string]tunnelactivity.Connection{}
	for _, r := range rows {
		got[r.SourceIP] = r
		assert.Equal(t, tunnelactivity.StatusDenied, r.Status)
		assert.Equal(t, tunnelactivity.ProtocolDoor, r.Protocol)
		assert.Equal(t, p.entry.id, r.ClientID)
		assert.Equal(t, minute, r.StartedAt)
	}
	assert.Equal(t, 50, got["198.51.100.7"].Attempts)
	assert.Equal(t, 7, got[tunnelactivity.OverflowSource].Attempts)

	// the last item of a capped message, without door and source, is the entry's
	h.svc.HandleDenials(p.entry.client, sharedoors.Denials{Items: []sharedoors.Denial{{Minute: minute, Attempts: 900}}})
	rows = h.rowsNow()
	require.Len(t, rows, 3)
	var rest tunnelactivity.Connection
	for _, r := range rows {
		if r.TunnelID == "" {
			rest = r
		}
	}
	assert.Equal(t, 900, rest.Attempts)
	assert.Equal(t, p.entry.id, rest.ClientID)
	assert.Equal(t, tunnelactivity.OverflowSource, rest.SourceIP)
	assert.Equal(t, tunnelactivity.ProtocolDoor, rest.Protocol)

	many := sharedoors.Denials{}
	for i := 0; i < 600; i++ {
		many.Items = append(many.Items, sharedoors.Denial{DoorID: "d1", SourceIP: fmt.Sprintf("198.51.%d.%d", 100+i/250, i%250),
			Minute: minute, Attempts: 1})
	}
	h.svc.HandleDenials(p.entry.client, many)
	assert.Len(t, h.rowsNow(), 3+sharedoors.MaxDenials)
}

// The service refuses to start without what it needs.
func TestNewServiceNeeds(t *testing.T) {
	_, err := NewService(ServiceOptions{})
	assert.Error(t, err)
	_, err = NewService(ServiceOptions{Clients: &memClients{}})
	assert.Error(t, err)
	assert.True(t, strings.HasPrefix(DefaultSetupTimeout.String(), "30s"))
}

// Status has the entry's answer to put_doors and the open connections.
func TestServiceStatus(t *testing.T) {
	h := newHarness(t)
	p := h.pair("d1")
	p.entry.putReply = func(sharedoors.Put) sharedoors.PutReply {
		return sharedoors.PutReply{Doors: []sharedoors.Status{{ID: "d1", State: sharedoors.StateAddressInUse, Detail: "in use"}}}
	}
	h.svc.Sync(tenantCtx(), p.entry.id)
	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	defer c.conn.Close()
	door := p.door
	door.TenantID = ""
	got := h.svc.Status(tenantCtx(), door)
	assert.Equal(t, 1, got.Open)
	want := ComputeStatus(p.door, ClientViewOf(p.entry.client), ClientViewOf(p.exit.client),
		&sharedoors.Status{ID: "d1", State: sharedoors.StateAddressInUse, Detail: "in use"}, 1)
	require.Len(t, got.Devices, 2, "one state for each device")
	assert.Equal(t, want.Status, got.Devices[0].Status)
	assert.Equal(t, 1, got.Devices[0].Open)
	got.Devices = nil
	assert.Equal(t, want, got)
}

// A door moved to another entry, or deleted: the old entry gets its list again (without the door), and its
// connections end.
func TestChangedMovedOrDeleted(t *testing.T) {
	h := newHarness(t)
	p := h.pair("d1")
	h.svc.Sync(tenantCtx(), p.entry.id)
	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	other := h.connect(testTenant, "other", takesDoors)

	moved := p.door
	moved.EntryClientID = other.id
	h.store.put(moved)
	h.svc.Changed(tenantCtx(), "d1")
	assert.True(t, ended(c.conn, time.Second))
	require.Equal(t, 2, p.entry.putCount())
	p.entry.mu.Lock()
	assert.Empty(t, p.entry.puts[1].Doors)
	p.entry.mu.Unlock()
	require.Equal(t, 1, other.putCount())

	_, _ = h.store.Delete(tenantCtx(), "d1")
	h.svc.Changed(tenantCtx(), "d1")
	require.Equal(t, 2, other.putCount())
	other.mu.Lock()
	assert.Empty(t, other.puts[1].Doors)
	other.mu.Unlock()
}

// cachingDevices is a DeviceStore that keeps every door it read until Forget.
type cachingDevices struct {
	*memStore
	kept map[doorKey]*Door
}

func (c *cachingDevices) Door(ctx context.Context, id string) (*Door, error) {
	k := doorKey{testTenant, id}
	if d, ok := c.kept[k]; ok {
		return d, nil
	}
	d, err := c.Get(ctx, id)
	c.kept[k] = d
	return d, err
}

func (c *cachingDevices) EntryDoors(ctx context.Context, id string) ([]Door, error) {
	return StoreDevices{Store: c.memStore}.EntryDoors(ctx, id)
}

func (c *cachingDevices) Forget(tid tenant.ID, doorID string) { delete(c.kept, doorKey{tid, doorID}) }

// A change is never read from the cache of the DeviceStore: the connection ends, and new ones are refused at once.
func TestChangedForgetsTheCachedDoor(t *testing.T) {
	h := newHarness(t, func(o *ServiceOptions) {
		o.Devices = &cachingDevices{memStore: o.Store.(*memStore), kept: map[doorKey]*Door{}}
		o.Store = nil // a device process has no Store
	})
	p := h.pair("d1")
	c, err := p.open("192.0.2.31")
	require.NoError(t, err)
	off := p.door
	off.Enabled = false
	h.store.put(off)
	h.svc.Changed(tenantCtx(), "d1")
	assert.True(t, ended(c.conn, time.Second))
	_, err = p.open("192.0.2.31")
	requireRejected(t, err, ssh.Prohibited, CodeNotAllowed)
}

// held is what the service keeps of clients: (sync locks, entries of doors, synced clients, replies).
func (s *Service) held() (locks, entries, synced, replies int) {
	s.locksMu.Lock()
	locks = len(s.locks)
	s.locksMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	return locks, len(s.entries), len(s.synced), len(s.replies)
}

// A client that goes away leaves nothing behind: its sync lock, the doors synced to it, its last reply.
func TestClientGoneForgets(t *testing.T) {
	h := newHarness(t)
	ctx := tenantCtx()
	p := h.pair("d1")
	h.svc.Sync(ctx, p.entry.id)
	h.svc.Changed(ctx, "d1")
	locks, entries, synced, replies := h.svc.held()
	assert.Equal(t, 0, locks, "a sync lock is kept only while it is used")
	assert.Equal(t, 1, entries)
	assert.Equal(t, 1, synced)
	assert.Equal(t, 1, replies)

	// connected again elsewhere (or here): the old connection's end forgets nothing
	gone := p.entry.client
	again := h.connect(testTenant, p.entry.id, takesDoors)
	h.svc.ClientGone(gone)
	_, entries, synced, _ = h.svc.held()
	assert.Equal(t, 1, entries)
	assert.Equal(t, 1, synced)

	h.clients.remove(testTenant, again.id)
	_ = again.conn.Close()
	h.svc.ClientGone(again.client)
	locks, entries, synced, replies = h.svc.held()
	assert.Equal(t, [4]int{0, 0, 0, 0}, [4]int{locks, entries, synced, replies})

	// a sync of a client that isn't connected keeps nothing either
	h.svc.Sync(ctx, "never-connected")
	h.svc.Changed(ctx, "d1")
	locks, entries, synced, replies = h.svc.held()
	assert.Equal(t, [4]int{0, 0, 0, 0}, [4]int{locks, entries, synced, replies})
}

// A client's end waits for its running sync, so that the sync can't put back what the end forgot.
func TestClientGoneWaitsForSync(t *testing.T) {
	h := newHarness(t)
	ctx := tenantCtx()
	p := h.pair("d1")
	answer := make(chan struct{})
	asked := make(chan struct{}, 10)
	p.entry.putReply = func(sharedoors.Put) sharedoors.PutReply {
		asked <- struct{}{}
		<-answer
		return sharedoors.PutReply{}
	}
	syncing := make(chan struct{})
	go func() {
		defer close(syncing)
		h.svc.Sync(ctx, p.entry.id)
	}()
	select {
	case <-asked: // the sync holds the client's lock now
	case <-time.After(5 * time.Second):
		t.Fatal("the sync didn't ask the client")
	}
	h.clients.remove(testTenant, p.entry.id)
	goneDone := make(chan struct{})
	go func() {
		defer close(goneDone)
		h.svc.ClientGone(p.entry.client)
	}()
	select {
	case <-goneDone:
		t.Fatal("the end didn't wait for the sync")
	case <-time.After(100 * time.Millisecond):
	}
	close(answer)
	<-syncing
	<-goneDone
	locks, entries, synced, replies := h.svc.held()
	assert.Equal(t, [4]int{0, 0, 0, 0}, [4]int{locks, entries, synced, replies})
}

// Connections the entry refused because too many waited for an exit are recorded with that reason.
func TestBusyDenials(t *testing.T) {
	h := newHarness(t)
	p := h.pair("d1")
	minute := time.Now().UTC().Truncate(time.Minute)
	h.svc.HandleDenials(p.entry.client, sharedoors.Denials{Items: []sharedoors.Denial{
		{DoorID: "d1", SourceIP: "198.51.100.7", Minute: minute, Attempts: 4, Reason: sharedoors.DenialBusy}}})
	rows := h.rowsNow()
	require.Len(t, rows, 1)
	assert.Equal(t, 4, rows[0].Attempts)
	assert.Contains(t, rows[0].Reason, "too many connections waiting")
}
