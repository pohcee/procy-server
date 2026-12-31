package direct

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sharedirect "github.com/pohcee/procy-server/share/direct"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/logger/logtest"
	"github.com/pohcee/procy-server/share/session"
)

const (
	childEnv  = "DIRECT_TEST_CHILD"
	childSays = "DIRECT_TEST_CHILD_SAYS"
)

func TestMain(m *testing.M) {
	if os.Getenv(childEnv) != "" {
		says := os.Getenv(childSays)
		_, _ = os.Stderr.WriteString(says)
		if strings.Contains(says, "panic") {
			os.Exit(2)
		}
		os.Exit(Child())
	}
	os.Exit(m.Run())
}

func testManager(t *testing.T) *Manager {
	var out logtest.Log
	m, err := newManager("device-1", t.TempDir(), logger.NewLogger("direct", out.Output(), logger.LogLevelDebug), os.Args[0], nil,
		[]string{childEnv + "=1"})
	require.NoError(t, err)
	t.Cleanup(m.Close)
	return m
}

func (m *Manager) process() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.control == nil {
		return 0
	}
	return m.pid
}

func kill(t *testing.T, m *Manager) {
	pid := m.process()
	proc, err := os.FindProcess(pid)
	require.NoError(t, err)
	require.NoError(t, proc.Kill())
	require.Eventually(t, func() bool { return m.process() != pid }, 10*time.Second, time.Millisecond)
}

func code(t *testing.T, a introduce.Answer) string {
	var e sharedirect.Error
	require.NoError(t, json.Unmarshal(a.Body, &e))
	return e.Code
}

func TestProcess(t *testing.T) {
	m := testManager(t)
	ctx := t.Context()
	offer := func() introduce.Answer {
		b, _ := json.Marshal(introduce.OfferRequest{Token: "x", Offers: []string{"v=0"}})
		return m.Offer(ctx, b)
	}

	// nothing to do: no process
	assert.Equal(t, introduce.StateOff, m.Apply(ctx, introduce.Settings{STUN: []string{"192.0.2.1:3478"}}).State)
	assert.Equal(t, sharedirect.CodeNotSetUp, code(t, offer()))
	assert.Zero(t, m.process())
	// but a test needs no tunnel
	b, _ := json.Marshal(introduce.OfferRequest{Test: true, Offers: []string{"v=0"}})
	assert.Equal(t, sharedirect.CodeBadRequest, code(t, m.Offer(ctx, b)))
	assert.Equal(t, sharedirect.CodeNotSetUp, code(t, offer()))

	set := introduce.Settings{Target: "127.0.0.1:9", Keys: map[string]string{"a": "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"}}
	s := m.Apply(ctx, set)
	require.Equal(t, introduce.StateReady, s.State, s.Detail)
	assert.Equal(t, set.Target, s.Target)
	assert.Equal(t, sharedirect.CodeBadRequest, code(t, offer()), "the process itself answered")
	c := m.State(ctx, true)
	require.NotNil(t, c.Program)
	assert.False(t, *c.Program)

	// it comes back with its settings when it dies
	kill(t, m)
	require.Eventually(t, func() bool { return m.process() != 0 }, 30*time.Second, 10*time.Millisecond)
	again := m.State(ctx, false)
	assert.Equal(t, introduce.StateReady, again.State)
	assert.Equal(t, s.Fingerprint, again.Fingerprint)

	set.Target = ""
	assert.Equal(t, introduce.StateOff, m.Apply(ctx, set).State)
	assert.Equal(t, sharedirect.CodeNotSetUp, code(t, offer()))
	m.Close()
	assert.Zero(t, m.process())
	assert.Equal(t, sharedirect.CodeUnavailable, code(t, offer()))
	assert.Equal(t, http.StatusBadGateway, offer().Status)
}

func TestWhyItEnded(t *testing.T) {
	set := introduce.Settings{Target: "127.0.0.1:9", Keys: map[string]string{"a": "11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"}}
	start := func(says string) (m *Manager, reason func() string) {
		var out logtest.Log
		m, err := newManager("device-1", t.TempDir(), logger.NewLogger("direct", out.Output(), logger.LogLevelDebug), os.Args[0], nil,
			[]string{childEnv + "=1", childSays + "=" + says})
		require.NoError(t, err)
		t.Cleanup(m.Close)
		return m, func() string {
			var s string
			require.Eventually(t, func() bool {
				var ok bool
				_, s, ok = strings.Cut(out.String(), "direct connections stopped (")
				s, _, _ = strings.Cut(s, "), starting again")
				return ok
			}, 10*time.Second, time.Millisecond)
			return s
		}
	}

	// killed: what it said before isn't the reason
	m, reason := start("level=INFO msg=\"session made\"\n")
	require.Equal(t, introduce.StateReady, m.Apply(t.Context(), set).State)
	kill(t, m)
	assert.NotContains(t, reason(), "msg=")

	// it says why itself
	m, reason = start("level=INFO msg=\"session made\"\npanic: no\n")
	go m.Apply(t.Context(), set)
	assert.Contains(t, reason(), ": panic: no")
}

func TestLinks(t *testing.T) {
	a, b := testManager(t).Links(), testManager(t).Links()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	link, offers, err := a.Offer(ctx, "b")
	require.NoError(t, err)
	assert.True(t, a.Busy("b"))
	answers, err := b.Answer(ctx, "a", link, offers)
	require.NoError(t, err)
	require.NoError(t, a.Connect(ctx, link, answers))
	assert.Equal(t, link, a.Link("b"))
	assert.True(t, b.Has("a", link))
	assert.False(t, b.Has("somebody", link))
	assert.False(t, a.Busy("b"))

	take, forget := b.Expect("ticket")
	x, err := a.Open(ctx, link, "ticket")
	require.NoError(t, err)
	y, err := take(ctx)
	require.NoError(t, err)
	forget()
	big := strings.Repeat("0123456789abcdef", 1<<16)
	for _, d := range [][2]session.Conn{{x, y}, {y, x}} {
		go func() {
			_, _ = io.Copy(d[0], strings.NewReader(big))
			_ = d[0].CloseWrite()
		}()
		got, err := io.ReadAll(d[1])
		require.NoError(t, err)
		assert.True(t, big == string(got))
	}
	_ = x.Close()
	_ = y.Close()

	// a stream that nobody opens
	take, forget = b.Expect("other")
	short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	_, err = take(short)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	forget()
	z, err := a.Open(ctx, link, "other")
	if err == nil {
		_ = z.(interface{ SetReadDeadline(time.Time) error }).SetReadDeadline(time.Now().Add(20 * time.Second))
		_, err = z.Read(make([]byte, 1))
		var ne net.Error
		if errors, ok := err.(net.Error); ok {
			ne = errors
		}
		assert.False(t, ne != nil && ne.Timeout(), "it stays open")
	}
	require.Error(t, err)

	_, err = a.Open(ctx, "nothing", "ticket")
	require.Error(t, err)
}

func TestNeedsADevice(t *testing.T) {
	_, err := New("", t.TempDir(), nil)
	assert.ErrorContains(t, err, "ID")
}
