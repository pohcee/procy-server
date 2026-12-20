package doors_test

// A server that lies (plan connections step 3, task C3; review focus 7): a test double of the server, built from the
// wire of share/doors and not from the real service, drives real client/doors managers. Each time nothing is
// dialed and the marker is never seen at the target. The step 1 case (procy-connect with a door's key and
// procy-door/1) is client/doors_test.go's TestConnectChannelUnchangedWithDoors: refused before TLS.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	clientdoors "github.com/pohcee/procy-server/client/doors"
	"github.com/pohcee/procy-server/share/clientconfig"
	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/session"
)

// target is an echo that counts its connections and keeps what it saw.
type target struct {
	addr  string
	dials atomic.Int32
	mu    sync.Mutex
	seen  []byte
}

func newTarget(t *testing.T) *target {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	tg := &target{addr: l.Addr().String()}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			tg.dials.Add(1)
			go func() {
				defer c.Close()
				b := make([]byte, 32<<10)
				for {
					n, err := c.Read(b)
					tg.mu.Lock()
					tg.seen = append(tg.seen, b[:n]...)
					tg.mu.Unlock()
					if err != nil {
						return
					}
					_, _ = c.Write(b[:n])
				}
			}()
		}
	}()
	return tg
}

func (tg *target) sawMarker() bool {
	tg.mu.Lock()
	defer tg.mu.Unlock()
	return bytes.Contains(tg.seen, []byte(marker))
}

// lyingDevice is a client/doors manager connected to the double; srv is the double's end of the connection.
type lyingDevice struct {
	key   session.Key
	m     *clientdoors.Manager
	srv   *ssh.ServerConn
	chans <-chan ssh.NewChannel // channels the device opens (procy-door)
}

func deviceKey(t *testing.T) session.Key {
	k, err := session.LoadOrCreateKey(filepath.Join(t.TempDir(), "device.key"))
	require.NoError(t, err)
	return k
}

// connectToDouble connects a device with cfg (doors on) and key to a fresh double that says it has doors
// (serverDoorsVersion).
func connectToDouble(t *testing.T, key session.Key, cfg clientconfig.DoorsConfig, serverDoorsVersion int) *lyingDevice {
	cfg.Enabled = true
	m, err := clientdoors.NewManager(cfg, key, logger.NewLogger("device", logger.LogOutput{}, logger.LogLevelError))
	require.NoError(t, err)
	_, hk, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(hk)
	require.NoError(t, err)
	sc := &ssh.ServerConfig{NoClientAuth: true}
	sc.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	d := &lyingDevice{key: key, m: m}
	ready := make(chan struct{})
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		srv, chans, reqs, err := ssh.NewServerConn(c, sc)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		d.srv, d.chans = srv, chans
		close(ready)
	}()
	c, err := net.Dial("tcp", l.Addr().String())
	require.NoError(t, err)
	conn, chans, reqs, err := ssh.NewClientConn(c, "", &ssh.ClientConfig{HostKeyCallback: ssh.FixedHostKey(signer.PublicKey())})
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	<-ready
	m.Connected(conn, serverDoorsVersion)
	go func() { // as client/client.go: put_doors to PutOn, procy-door-exit to HandleExit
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
	}()
	go func() {
		for nc := range chans {
			if nc.ChannelType() == sharedoors.ChannelExit {
				go m.HandleExit(nc)
				continue
			}
			_ = nc.Reject(ssh.UnknownChannelType, "unknown channel type")
		}
	}()
	return d
}

// put sends defs to the device as put_doors and returns its answer (ok false: it refused the request).
func (d *lyingDevice) put(t *testing.T, defs ...sharedoors.Definition) (sharedoors.PutReply, bool) {
	b, _ := json.Marshal(sharedoors.Put{Doors: defs})
	ok, reply, err := d.srv.SendRequest(sharedoors.PutRequestType, true, b)
	require.NoError(t, err)
	var r sharedoors.PutReply
	if ok {
		require.NoError(t, json.Unmarshal(reply, &r))
	}
	return r, ok
}

func listens(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
	if err == nil {
		_ = c.Close()
	}
	return err == nil
}

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().String()
}

// sendMarker connects to addr and writes the marker, then reads until the connection ends.
func sendMarker(addr string) {
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = c.Write([]byte(marker))
	_, _ = io.ReadAll(c)
}

func TestHostileServer(t *testing.T) {
	tg := newTarget(t)
	exitKey, entryKey := deviceKey(t), deviceKey(t)
	listen := freeAddr(t)
	entryCfg := clientconfig.DoorsConfig{Entry: []clientconfig.DoorEntry{{Listen: listen, Target: tg.addr, ExitKey: exitKey.Fingerprint()}}}
	exitCfg := clientconfig.DoorsConfig{Exit: []clientconfig.DoorExit{{Target: tg.addr, EntryKeys: []string{entryKey.Fingerprint()}}}}
	def := sharedoors.Definition{ID: "d1", Name: "d1", Listen: listen, Target: tg.addr, Sources: []string{"127.0.0.0/8"}}

	t.Run("a door that isn't in the entry's config", func(t *testing.T) {
		entry := connectToDouble(t, entryKey, entryCfg, 1)
		other := def
		other.Listen = freeAddr(t)
		r, ok := entry.put(t, other)
		require.True(t, ok)
		require.Len(t, r.Doors, 1)
		assert.Equal(t, sharedoors.StateNotConfigured, r.Doors[0].State)
		assert.False(t, listens(other.Listen))
	})

	t.Run("a door whose target differs from the config", func(t *testing.T) {
		entry := connectToDouble(t, entryKey, entryCfg, 1)
		other := def
		other.Target = "127.0.0.1:22"
		r, ok := entry.put(t, other)
		require.True(t, ok)
		assert.Equal(t, sharedoors.StateNotConfigured, r.Doors[0].State)
		assert.Contains(t, r.Doors[0].Detail, "target")
		assert.False(t, listens(listen))
	})

	t.Run("an entry connection routed to another exit the entry trusts for another door", func(t *testing.T) {
		otherKey := deviceKey(t)
		otherTarget := newTarget(t)
		otherListen := freeAddr(t)
		cfg := entryCfg
		cfg.Entry = append(append([]clientconfig.DoorEntry{}, entryCfg.Entry...),
			clientconfig.DoorEntry{Listen: otherListen, Target: otherTarget.addr, ExitKey: otherKey.Fingerprint()})
		entry := connectToDouble(t, entryKey, cfg, 1)
		// the other exit has the same target configured for this entry's key: only the pin stops it
		otherExit := connectToDouble(t, otherKey, clientconfig.DoorsConfig{Exit: []clientconfig.DoorExit{
			{Target: tg.addr, EntryKeys: []string{entryKey.Fingerprint()}}}}, 1)
		r, ok := entry.put(t, def)
		require.True(t, ok)
		require.Equal(t, sharedoors.StateListening, r.Doors[0].State)

		result := make(chan session.Result, 1)
		go func() { // the double: d1's connection goes to the other exit
			nc := <-entry.chans
			ch, reqs, err := nc.Accept()
			if err != nil {
				return
			}
			reported := make(chan struct{})
			go func() {
				defer close(reported)
				for req := range reqs {
					if req.Type == sharedoors.ResultRequest {
						var res session.Result
						_ = json.Unmarshal(req.Payload, &res)
						result <- res
						return
					}
				}
			}()
			b, _ := json.Marshal(sharedoors.ExitOpen{V: 1, DoorID: "d1", EntryName: "entry", ConnectionID: "c1"})
			exit, xreqs, err := otherExit.srv.OpenChannel(sharedoors.ChannelExit, b)
			if err != nil {
				_ = ch.Close()
				return
			}
			go ssh.DiscardRequests(xreqs)
			go func() { _, _ = io.Copy(exit, ch); _ = exit.CloseWrite() }()
			_, _ = io.Copy(ch, exit)
			<-reported // as the server: the exit hangs up first, and a closed channel takes no result
			_ = ch.Close()
		}()
		sendMarker(listen)
		select {
		case res := <-result:
			assert.False(t, res.OK)
			assert.Equal(t, session.CodeWrongKey, res.Code)
		case <-time.After(10 * time.Second):
			t.Fatal("no procy-door-result")
		}
	})

	t.Run("procy-door-exit opened by the server with its own key", func(t *testing.T) {
		exit := connectToDouble(t, exitKey, exitCfg, 1)
		serverKey := deviceKey(t)
		err := openExit(exit, serverKey, exitKey.Fingerprint(), tg.addr, session.ALPNDoor)
		var refused *session.Refused
		require.ErrorAs(t, err, &refused)
		assert.Equal(t, sharedoors.CodeNotConfigured, refused.Code)
	})

	t.Run("procy-door-exit with a person's ALPN and a key from entry_keys", func(t *testing.T) {
		exit := connectToDouble(t, exitKey, exitCfg, 1)
		err := openExit(exit, entryKey, exitKey.Fingerprint(), tg.addr, session.ALPNPerson)
		require.Error(t, err)
	})

	t.Run("a server that claims to be old", func(t *testing.T) {
		oldListen := freeAddr(t) // the earlier subtests' entries still listen on listen
		cfg := clientconfig.DoorsConfig{Entry: []clientconfig.DoorEntry{{Listen: oldListen, Target: tg.addr,
			ExitKey: exitKey.Fingerprint()}}}
		entry := connectToDouble(t, entryKey, cfg, 0)
		d := def
		d.Listen = oldListen
		_, ok := entry.put(t, d)
		assert.False(t, ok, "put_doors is refused by a client whose server has no doors")
		assert.False(t, listens(oldListen), "nothing listens, and there is no plain path")
	})

	assert.Equal(t, int32(0), tg.dials.Load(), "the target was never dialed")
	assert.False(t, tg.sawMarker())
}

// openExit opens procy-door-exit on exit as the double, with key, and runs session.Dial with alpn.
func openExit(exit *lyingDevice, key session.Key, peer, target, alpn string) error {
	b, _ := json.Marshal(sharedoors.ExitOpen{V: 1, DoorID: "d1", EntryName: "entry", ConnectionID: "c1"})
	ch, reqs, err := exit.srv.OpenChannel(sharedoors.ChannelExit, b)
	if err != nil {
		return err
	}
	go ssh.DiscardRequests(reqs)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := session.Dial(ctx, ch, session.DialOptions{Key: key, PeerKey: peer, ALPN: alpn,
		Hello: session.Hello{Target: target}})
	if err == nil {
		_, _ = conn.Write([]byte(marker))
		_ = conn.Close()
	}
	return err
}
