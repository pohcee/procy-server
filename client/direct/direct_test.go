package direct

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/clientconfig"
	sharedirect "github.com/pohcee/procy-server/share/direct"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/logger/logtest"
)

const childEnv = "DIRECT_TEST_CHILD"

func TestMain(m *testing.M) {
	if os.Getenv(childEnv) != "" {
		os.Exit(Child())
	}
	os.Exit(m.Run())
}

func freeAddr(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().String()
}

func code(t *testing.T, a introduce.Answer) string {
	var e sharedirect.Error
	require.NoError(t, json.Unmarshal(a.Body, &e))
	return e.Code
}

func TestProcess(t *testing.T) {
	var out logtest.Log
	log := logger.NewLogger("direct", out.Output(), logger.LogLevelDebug)
	cfg := clientconfig.DirectConfig{
		Enabled: true, Listen: freeAddr(t), Target: "127.0.0.1:9", Keys: []string{"a:11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo"},
	}
	require.NoError(t, cfg.Validate())
	m, err := start(cfg, "device-1", t.TempDir(), log, os.Args[0], nil, []string{childEnv + "=1"})
	require.NoError(t, err)
	defer m.Close()

	ready := func() (p *sharedirect.Program) {
		require.Eventually(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			p = m.program
			return p != nil
		}, 30*time.Second, 10*time.Millisecond)
		return p
	}
	offer := func() introduce.Answer {
		b, _ := json.Marshal(introduce.OfferRequest{Token: "x", Offers: []string{"v=0"}})
		return m.Offer(context.Background(), b)
	}

	p := ready()
	assert.Equal(t, "device-1", p.Device)
	assert.Equal(t, "http://"+cfg.Listen, p.API)
	a := offer()
	assert.NotEqual(t, http.StatusOK, a.Status)
	assert.NotEqual(t, sharedirect.CodeUnavailable, code(t, a), "the process itself answered")

	// it comes back when it dies
	m.mu.Lock()
	pid := m.pid
	m.mu.Unlock()
	proc, err := os.FindProcess(pid)
	require.NoError(t, err)
	require.NoError(t, proc.Kill())
	require.Eventually(t, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.program == nil
	}, 10*time.Second, time.Millisecond)
	assert.Equal(t, sharedirect.CodeUnavailable, code(t, offer()))
	again := ready()
	assert.Equal(t, p.Secret, again.Secret, "programs on the device can keep using it")
	assert.Equal(t, p.Fingerprint, again.Fingerprint)

	m.Close()
	_, err = net.DialTimeout("tcp", cfg.Listen, time.Second)
	assert.Error(t, err, "it is gone with the client")
	assert.Equal(t, sharedirect.CodeUnavailable, code(t, offer()))
}

func TestStartNeedsADevice(t *testing.T) {
	_, err := start(clientconfig.DirectConfig{}, "", t.TempDir(), nil, "", nil, nil)
	assert.ErrorContains(t, err, "ID")
}
