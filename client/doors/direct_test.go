package doors

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/direct"
	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/session"
)

// newLinks are direct links as in the process that has them, without a STUN server.
func newLinks(t *testing.T) session.Links {
	n, err := direct.NewNet(nil, direct.Port{}, nil)
	require.NoError(t, err)
	p, err := direct.NewPeers(n)
	require.NoError(t, err)
	t.Cleanup(func() {
		p.Close()
		n.Close()
	})
	return p
}

func lastPath(t *testing.T, ch *fakeChannel) (last session.PathReport) {
	t.Helper()
	ch.waitClosed(t, 10*time.Second)
	for {
		select {
		case last = <-ch.paths:
		default:
			return last
		}
	}
}

func TestEntryDirect(t *testing.T) {
	msg := bytes.Repeat([]byte("INVOICE-MARKER "), 100_000)
	e := newEntryEnv(t)
	e.m.UseLinks(newLinks(t))
	e.exit.links = newLinks(t)
	e.m.Connected(e.conn, doors.Version)
	d := e.def()
	d.Path = session.PathDirect
	require.Equal(t, doors.StateListening, e.put(t, d).Doors[0].State)
	for range 2 {
		require.True(t, bytes.Equal(msg, lanEcho(t, e.listen, msg)))
		ch := e.conn.lastChannel(t)
		assert.True(t, ch.result(t).OK)
		assert.Equal(t, session.PathReport{Path: session.PathDirect, Sent: int64(len(msg)), Received: int64(len(msg))}, lastPath(t, ch))
		assert.Less(t, ch.written.Load(), int64(20_000), "the bytes don't go through the server")
	}

	// the server ends a connection as before
	c := dialLAN(t, e.listen)
	_, err := c.Write([]byte("x"))
	require.NoError(t, err)
	_, err = c.Read(make([]byte, 1))
	require.NoError(t, err)
	_ = e.conn.lastChannel(t).Close()
	_, err = c.Read(make([]byte, 1))
	require.Error(t, err)
}

func TestEntryWithoutADirectWay(t *testing.T) {
	e := newEntryEnv(t)
	e.m.UseLinks(newLinks(t)) // the exit has none: its Procy is older, or refuses
	e.m.Connected(e.conn, doors.Version)
	d := e.def()
	d.Path = session.PathDirectFirst
	e.put(t, d)
	assert.Equal(t, "hello", string(lanEcho(t, e.listen, []byte("hello"))))
	ch := e.conn.lastChannel(t)
	assert.True(t, ch.result(t).OK)
	assert.Equal(t, session.PathReport{Path: session.PathRelay, Why: session.CodeDirectRefused}, lastPath(t, ch))

	d.Path = session.PathDirect
	e.put(t, d)
	assert.True(t, lanClosed(t, e.listen))
	assert.Equal(t, session.Result{Code: session.CodeDirectRefused}, e.conn.lastChannel(t).result(t))
}
