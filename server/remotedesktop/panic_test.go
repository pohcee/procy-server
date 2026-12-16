package remotedesktop

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/contain"
	"github.com/pohcee/procy-server/share/logger"
)

func newLog(t *testing.T) (*logger.Logger, func() string) {
	path := t.TempDir() + "/log"
	output := logger.NewLogOutput(path)
	require.NoError(t, output.Start())
	t.Cleanup(output.Shutdown)
	return logger.NewLogger("test", output, logger.LogLevelDebug), func() string {
		text, err := os.ReadFile(path)
		require.NoError(t, err)
		return string(text)
	}
}

func TestInstancesAreRestartedAfterAPanic(t *testing.T) {
	log, logged := newLog(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var restarts, asked atomic.Int32
	p := &pool{ctx: ctx, log: log, since: time.Now(), retryEvery: 20 * time.Millisecond, changed: make(chan struct{}),
		slots: []*slot{{Instance: Instance{Address: "127.0.0.1:1"}}, {Instance: Instance{Address: "127.0.0.1:2"}}}}
	p.renewed = func(_ context.Context, i Instance) error {
		if i.Address == "127.0.0.1:1" && restarts.Add(1) <= 3 {
			panic("hunter2")
		}
		return nil
	}
	start := time.Now()
	go p.renew(p.slots[0])
	go p.renew(p.slots[1])
	first, err := p.lease(ctx)
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:2", first.address, "the other one goes on")
	second, err := p.lease(ctx)
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:1", second.address)
	assert.EqualValues(t, 4, restarts.Load())
	assert.GreaterOrEqual(t, time.Since(start), 60*time.Millisecond, "with pauses")
	assert.Equal(t, 1, strings.Count(logged(), "panic: "), logged())
	assert.NotContains(t, logged(), "hunter2")

	// Asking those that wait goes on too.
	second.release()
	waits := func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.slots[0].state == slotFresh && !p.asking
	}
	require.Eventually(t, waits, 5*time.Second, time.Millisecond)
	assert.True(t, p.available(ctx, time.Now(), nil))
	for n := range int32(2) {
		later := time.Now().Add(time.Duration(n+1) * (availableFor + time.Second))
		assert.True(t, p.available(ctx, later, func(Instance) error { asked.Add(1); panic("hunter2") }))
		require.Eventually(t, func() bool { return asked.Load() == n+1 && restarts.Load() == 6+n && waits() }, 5*time.Second, time.Millisecond)
	}
}

type brokenDevice struct {
	io.ReadWriteCloser
	read, write bool
}

func (d brokenDevice) Read(p []byte) (int, error) {
	if d.read {
		panic("hunter2")
	}
	return d.ReadWriteCloser.Read(p)
}

func (d brokenDevice) Write(p []byte) (int, error) {
	if d.write {
		panic("hunter2")
	}
	return d.ReadWriteCloser.Write(p)
}

func TestPanicEndsOneDesktop(t *testing.T) {
	for name, dial := range map[string]DialFunc{
		"dial": func(context.Context) (io.ReadWriteCloser, error) { panic("hunter2") },
		"read": func(context.Context) (io.ReadWriteCloser, error) {
			a, b := net.Pipe()
			go func() { _, _ = io.Copy(io.Discard, b) }()
			return brokenDevice{a, true, false}, nil
		},
		"write": func(context.Context) (io.ReadWriteCloser, error) {
			a, b := net.Pipe()
			go func() { _, _ = io.Copy(io.Discard, b) }()
			return brokenDevice{a, false, true}, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newInstances(t, 2)
			other, err := s.connect(t.Context())
			require.NoError(t, err)
			require.Eventually(t, func() bool { return len(s.manager.Restarts()) == 2 }, 5*time.Second, time.Millisecond)
			var crashes atomic.Int32
			_, err = s.g.Connect(t.Context(), dial, Login{Username: "anna", Password: "pw", Fingerprint: "sha256:00"},
				Options{Crashed: func(*contain.Panic) { crashes.Add(1) }})
			require.Error(t, err)
			assert.EqualValues(t, 1, crashes.Load())
			require.Eventually(t, func() bool { return len(s.manager.Restarts()) == 3 }, 5*time.Second, time.Millisecond)
			_, err = s.connect(t.Context())
			require.NoError(t, err)
			assert.NoError(t, other.write(appendInstruction(nil, "nop")))
		})
	}
}

type brokenContext struct{ context.Context }

func (brokenContext) Deadline() (time.Time, bool) { panic("hunter2") }

// The caller recovers from this one, but nobody else would give the instance back.
func TestPanicBeforeADesktopStarts(t *testing.T) {
	released := make(chan struct{})
	g := New(Config{Address: "127.0.0.1:1", BridgeHost: "127.0.0.1"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	g.pool = &pool{ctx: ctx, log: g.c.Log, changed: make(chan struct{}), slots: []*slot{{state: slotFresh, works: true}},
		renewed: func(context.Context, Instance) error { close(released); return errors.New("no") }, retryEvery: time.Hour}
	require.Panics(t, func() { // when guacd is dialed
		_, _ = g.Connect(brokenContext{ctx}, nil, Login{Username: "a", Password: "b", Fingerprint: "c"}, Options{})
	})
	select {
	case <-released:
	case <-time.After(5 * time.Second):
		t.Error("the instance isn't restarted")
	}
}
