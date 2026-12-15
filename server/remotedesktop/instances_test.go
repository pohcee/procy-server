package remotedesktop

import (
	"context"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/remotedesktop/rdtest"
	"github.com/pohcee/procy-server/share/logger"
)

func portOf(address string) string {
	_, port, _ := net.SplitHostPort(address)
	return port
}

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

type instancesSetup struct {
	g       *Guacd
	manager *rdtest.Instances
	ports   []string
	bridges []string
	connect func(ctx context.Context) (*Desktop, error)
}

func newInstances(t *testing.T, n int) *instancesSetup {
	manager, addresses := rdtest.NewInstances(t, n)
	s := &instancesSetup{manager: manager}
	m := rdtest.NewMachine(t, "pw")
	c := Config{BridgeHost: "127.0.0.1", RestartSocket: manager.Socket, retryEvery: 20 * time.Millisecond}
	for _, a := range addresses {
		bridge := freePort(t)
		c.Instances = append(c.Instances, Instance{Address: a, BridgePort: bridge})
		s.ports, s.bridges = append(s.ports, portOf(a)), append(s.bridges, strconv.Itoa(bridge))
	}
	s.g = New(c)
	t.Cleanup(s.g.Close)
	s.connect = func(ctx context.Context) (*Desktop, error) {
		return s.g.Connect(ctx, func(ctx context.Context) (io.ReadWriteCloser, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(m.Port())))
		}, Login{Username: "anna", Password: "pw", Fingerprint: m.Fingerprint(), NLA: true}, Options{})
	}
	return s
}

// used returns the ports of the instances that got a sign-in since their last restart.
func (s *instancesSetup) used() (ports []string) {
	for i, p := range s.ports {
		if g := s.manager.Running(p); g != nil && len(g.Connects()) > 0 {
			ports = append(ports, p)
			if c := g.Connects(); len(c) != 1 || c[0]["port"] != s.bridges[i] {
				return append(ports, "more than one desktop, or the bridge of another one")
			}
		}
	}
	return ports
}

// A guacd that had a desktop may have been broken into. It never gets another one's password.
func TestEachDesktopHasAFreshGuacd(t *testing.T) {
	s := newInstances(t, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	require.True(t, s.g.Available(ctx))
	first, err := s.connect(ctx)
	require.NoError(t, err)
	second, err := s.connect(ctx)
	require.NoError(t, err)
	assert.ElementsMatch(t, s.ports, s.used())
	assert.ElementsMatch(t, s.ports, s.manager.Restarts(), "at the start: a server before this one may have used them")

	short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	_, err = s.connect(short)
	require.ErrorIs(t, err, context.DeadlineExceeded, "there is none left")

	release := s.manager.Hold()
	first.Close()
	third := make(chan *Desktop)
	go func() {
		d, err := s.connect(ctx)
		assert.NoError(t, err)
		third <- d
	}()
	select {
	case <-third:
		t.Fatal("it uses a guacd that wasn't restarted")
	case <-time.After(300 * time.Millisecond):
	}
	assert.True(t, s.g.Available(ctx), "also while all are in use")
	release()
	d := <-third
	require.NotNil(t, d)
	assert.ElementsMatch(t, s.ports, s.used())
	assert.Len(t, s.manager.Restarts(), 3)
	d.Close()
	second.Close()
	assert.Eventually(t, func() bool { return len(s.manager.Restarts()) == 5 && len(s.used()) == 0 }, 5*time.Second, 5*time.Millisecond)
}

// Also an instance whose desktop didn't come about is restarted.
func TestFailedDesktopUsesUpItsGuacd(t *testing.T) {
	s := newInstances(t, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	require.True(t, s.g.Available(ctx))
	_, err := s.g.Connect(ctx, func(context.Context) (io.ReadWriteCloser, error) { return nil, io.ErrUnexpectedEOF },
		Login{Username: "anna", Password: "pw", Fingerprint: "sha256:00"}, Options{})
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	assert.Eventually(t, func() bool { return len(s.manager.Restarts()) == 2 }, 5*time.Second, 5*time.Millisecond)
	d, err := s.connect(ctx)
	require.NoError(t, err)
	d.Close()
}

func TestInstancesThatCantBeRestarted(t *testing.T) {
	s := newInstances(t, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	d, err := s.connect(ctx)
	require.NoError(t, err)
	s.manager.Refuse(true)
	d.Close()
	assert.Eventually(t, func() bool { return !s.g.Available(ctx) }, 5*time.Second, 5*time.Millisecond)
	_, err = s.connect(ctx)
	require.ErrorIs(t, err, ErrUnavailable)
	assert.Len(t, s.manager.Restarts(), 1)

	// It is asked for again, and used once the service manager agrees.
	s.manager.Refuse(false)
	assert.Eventually(t, func() bool { return s.g.Available(ctx) }, 5*time.Second, 5*time.Millisecond)
	d, err = s.connect(ctx)
	require.NoError(t, err)
	d.Close()

	g := New(Config{Instances: []Instance{{Address: "127.0.0.1:1"}}, RestartSocket: t.TempDir() + "/none"})
	defer g.Close()
	assert.False(t, g.Available(ctx))
}

// At the first start, the service manager may still be setting the instances up. That isn't an error, and neither is
// what goes wrong because this server stops.
func TestInstancesAndTheLog(t *testing.T) {
	path := t.TempDir() + "/log"
	output := logger.NewLogOutput(path)
	require.NoError(t, output.Start())
	t.Cleanup(output.Shutdown)
	logged := func(text string) func() bool {
		return func() bool {
			log, err := os.ReadFile(path)
			return err == nil && strings.Contains(string(log), text)
		}
	}
	manager, addresses := rdtest.NewInstances(t, 1)
	later := t.TempDir() + "/restart.sock"
	g := New(Config{Instances: []Instance{{Address: addresses[0]}}, RestartSocket: later, BridgeHost: "127.0.0.1",
		Log: logger.NewLogger("test", output, logger.LogLevelDebug), retryEvery: 10 * time.Millisecond})
	require.Eventually(t, logged("isn't there yet"), 5*time.Second, time.Millisecond)
	require.NoError(t, os.Symlink(manager.Socket, later))
	require.Eventually(t, func() bool { return g.Available(context.Background()) }, 5*time.Second, 5*time.Millisecond)
	assert.False(t, logged("error")())

	release := manager.Hold()
	l, err := g.lease(context.Background())
	require.NoError(t, err)
	l.release()
	time.Sleep(50 * time.Millisecond) // it is being restarted
	g.Close()
	release()
	time.Sleep(50 * time.Millisecond)
	assert.False(t, logged("error")())

	g = New(Config{Instances: []Instance{{Address: addresses[0]}}, RestartSocket: t.TempDir(), BridgeHost: "127.0.0.1",
		Log: logger.NewLogger("test", output, logger.LogLevelDebug)})
	defer g.Close()
	assert.Eventually(t, logged("can't be used"), 5*time.Second, 5*time.Millisecond)
}

// One that died while it waited for a desktop is found, and restarted.
func TestDeadInstanceIsFound(t *testing.T) {
	s := newInstances(t, 1)
	ctx := context.Background()
	require.True(t, s.g.Available(ctx))
	s.manager.Running(s.ports[0]).Stop()
	s.g.pool.mu.Lock()
	s.g.pool.askedAt = s.g.now().Add(-availableFor)
	s.g.pool.mu.Unlock()
	s.g.Available(ctx)
	assert.Eventually(t, func() bool { return len(s.manager.Restarts()) == 2 }, 5*time.Second, 5*time.Millisecond)
}
