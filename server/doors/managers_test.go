package doors

import (
	"encoding/json"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	clientdoors "github.com/pohcee/procy-server/client/doors"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/session"
)

// managed connects a device served by a real client/doors manager with cfg, as client/client.go does: put_doors to
// PutOn, procy-door-exit to HandleExit, every other channel refused.
func (h *harness) managed(id string, key session.Key, cfg clientconfig.DoorsConfig) *device {
	h.t.Helper()
	cfg.Enabled = true
	return h.manager(id, key, cfg, takesDoors, sharedoors.Version)
}

// fromServer connects a real client whose file has no doors and which takes them from the server.
func (h *harness) fromServer(id string) *device {
	h.t.Helper()
	return h.manager(id, newKey(h.t), clientconfig.DoorsConfig{FromServer: true}, takesManaged, sharedoors.VersionManaged)
}

func (h *harness) manager(id string, key session.Key, cfg clientconfig.DoorsConfig, req chshare.ConnectionRequest, server int) *device {
	h.t.Helper()
	m, err := clientdoors.NewManager(cfg, key, logger.NewLogger(id, logger.LogOutput{}, logger.LogLevelError))
	require.NoError(h.t, err)
	m.AllowTargets(func(target string) ([]string, bool, error) { return []string{target}, true, nil })
	return h.connectKey(testTenant, id, req, key, func(conn ssh.Conn, chans <-chan ssh.NewChannel, reqs <-chan *ssh.Request) {
		m.Connected(conn, server)
		go func() {
			for nc := range chans {
				if nc.ChannelType() == sharedoors.ChannelExit {
					go m.HandleExit(nc)
					continue
				}
				_ = nc.Reject(ssh.UnknownChannelType, "unknown channel type")
			}
		}()
		for r := range reqs {
			if r.Type != sharedoors.PutRequestType {
				_ = r.Reply(false, nil)
				continue
			}
			var p sharedoors.Put
			_ = json.Unmarshal(r.Payload, &p)
			reply, err := m.PutOn(conn, p)
			if err != nil {
				_ = r.Reply(false, []byte(err.Error()))
				continue
			}
			b, _ := json.Marshal(reply)
			_ = r.Reply(true, b)
		}
		m.Disconnected(conn)
	})
}

// Two real client/doors managers through the service: the entry listens after Sync, an echo goes through, and the
// activity row is the entry's.
func TestDoorEndToEndManagers(t *testing.T) {
	h := newHarness(t)
	echo := newEcho(t)
	entryKey, exitKey := newKey(t), newKey(t)
	listenPort := freePort(t)
	listen := "127.0.0.1:" + strconv.Itoa(listenPort)

	exit := h.managed("exit", exitKey, clientconfig.DoorsConfig{Exit: []clientconfig.DoorExit{
		{Target: echo.addr, EntryKeys: []string{entryKey.Fingerprint()}}}})
	entry := h.managed("entry", entryKey, clientconfig.DoorsConfig{Entry: []clientconfig.DoorEntry{
		{Listen: listen, Target: echo.addr, ExitKey: exitKey.Fingerprint()}}})
	door := Door{TenantID: testTenant, ID: "d1", Name: "d1", EntryClientID: entry.id, Listen: listen,
		Sources: []string{"127.0.0.0/8"}, ExitClientID: exit.id, Target: echo.addr, Enabled: true}
	h.store.put(door)

	h.svc.Sync(tenantCtx(), entry.id)
	assert.Equal(t, &sharedoors.Status{ID: "d1", State: sharedoors.StateListening}, h.svc.Reply(door))

	c, err := net.DialTimeout("tcp", listen, 5*time.Second)
	require.NoError(t, err)
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	msg := payloadWithMarker(1 << 20)
	go func() { _, _ = c.Write(msg) }()
	got := make([]byte, len(msg))
	_, err = io.ReadFull(c, got)
	require.NoError(t, err)
	assert.Equal(t, msg, got)
	_ = c.Close()

	rows := h.endedRows(1)
	require.Len(t, rows, 1)
	assert.Equal(t, "allowed", string(rows[0].Status))
	assert.Equal(t, "127.0.0.1", rows[0].SourceIP)
	assert.Greater(t, rows[0].BytesToDevice, int64(len(msg)))

	// the door turned off: the entry stops listening
	door.Enabled = false
	h.store.put(door)
	h.svc.Changed(tenantCtx(), "d1")
	_, err = net.DialTimeout("tcp", listen, time.Second)
	assert.Error(t, err)
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func echoThrough(t *testing.T, listen string) {
	t.Helper()
	c, err := net.DialTimeout("tcp", listen, 5*time.Second)
	require.NoError(t, err)
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	_, err = c.Write([]byte("INVOICE"))
	require.NoError(t, err)
	got := make([]byte, 7)
	_, err = io.ReadFull(c, got)
	require.NoError(t, err)
	assert.Equal(t, "INVOICE", string(got))
}
