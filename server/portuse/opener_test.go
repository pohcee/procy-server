package portuse

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/tenant"
)

// fakeBoth is a Writer that also takes openers.
type fakeBoth struct {
	fakeWriter
	omu     sync.Mutex
	openers [][]OpenerItem
	oerr    error
}

func (w *fakeBoth) WriteOpeners(_ context.Context, items []OpenerItem) error {
	w.omu.Lock()
	defer w.omu.Unlock()
	if w.oerr != nil {
		return w.oerr
	}
	w.openers = append(w.openers, append([]OpenerItem(nil), items...))
	return nil
}

func ctxOf(id tenant.ID) context.Context { return tenant.WithID(context.Background(), id) }

func TestOpenersAddUpAndKeepTheLatest(t *testing.T) {
	w := &fakeBoth{}
	r := New(Options{NodeID: "n1", Writer: w})
	ctx := context.Background()
	r.Opened(ctx, Open{Tenant: "acme", Port: 20123, Protocol: "tcp", ClientID: "c1", OpenedBy: OpenedByAPI, Username: "backup-bot",
		ACLClass: "no_list", At: t0})
	r.Opened(ctx, Open{Tenant: "acme", Port: 20123, Protocol: "tcp", ClientID: "c1", OpenedBy: OpenedByAPI, Username: "backup-bot",
		ACLClass: "", At: t0.Add(time.Hour)})
	r.Opened(ctx, Open{Tenant: "acme", Port: 20200, Protocol: "tcp", ClientID: "c2", OpenedBy: OpenedByDevice, At: t0})
	r.Flush(ctx)

	require.Len(t, w.openers, 1)
	byPort := map[int]OpenerItem{}
	for _, it := range w.openers[0] {
		byPort[it.Port] = it
		assert.NotEmpty(t, it.Key)
	}
	bot := byPort[20123]
	assert.Equal(t, "backup-bot", bot.Username)
	assert.EqualValues(t, 2, bot.Times)
	assert.Equal(t, t0.Add(time.Hour), bot.LastOpenedAt)
	assert.Equal(t, "", bot.ACLClass, "the latest open's")
	own := byPort[20200]
	assert.Equal(t, "", own.Username)
	assert.Equal(t, OpenedByDevice, own.OpenedBy)
	// port use is counted as before
	require.Len(t, w.writes, 1)
	assert.Len(t, w.writes[0], 2)
}

// A remote refused at connect (public ports) opened nothing: an opener with Refused, no port use.
func TestRefusedOpenIsAnOpenerOnly(t *testing.T) {
	w := &fakeBoth{}
	r := New(Options{Writer: w})
	r.Opened(context.Background(), Open{Tenant: "acme", Port: 20200, Protocol: "tcp", ClientID: "c2", OpenedBy: OpenedByDevice,
		ACLClass: "no_list", Refused: "ERR_CODE_PUBLIC_PORTS_OFF", At: t0})
	r.Flush(context.Background())
	assert.Empty(t, w.writes)
	require.Len(t, w.openers, 1)
	assert.Equal(t, "ERR_CODE_PUBLIC_PORTS_OFF", w.openers[0][0].Refused)
}

// A writer without openers (a store of the previous kind) still gets port use; a failing opener store keeps them for
// the next flush, and never blocks a tunnel.
func TestOpenersWithoutOrFailingStore(t *testing.T) {
	plain := &fakeWriter{}
	r := New(Options{Writer: plain})
	r.Opened(context.Background(), Open{Tenant: "acme", Port: 20123, Protocol: "tcp", Username: "jason", At: t0})
	r.Flush(context.Background())
	require.Len(t, plain.writes, 1)

	w := &fakeBoth{oerr: errors.New("down")}
	r = New(Options{Writer: w})
	done := make(chan struct{})
	go func() {
		r.Opened(context.Background(), Open{Tenant: "acme", Port: 20123, Protocol: "tcp", Username: "jason", At: t0})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Opened blocked")
	}
	r.Flush(context.Background())
	assert.Empty(t, w.openers)
	w.omu.Lock()
	w.oerr = nil
	w.omu.Unlock()
	r.Flush(context.Background())
	require.Len(t, w.openers, 1)
	assert.EqualValues(t, 1, w.openers[0][0].Times)
}

func TestSQLiteOpeners(t *testing.T) {
	s := newSQLiteStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	r := New(Options{Writer: s})
	for i := 0; i < 2; i++ {
		r.Opened(ctx, Open{Tenant: "acme", Port: 20123, Protocol: "tcp", ClientID: "c1", OpenedBy: OpenedByAPI, Username: "backup-bot",
			ACLClass: "no_list", At: now.Add(-time.Duration(2-i) * time.Hour)})
		r.Flush(ctx)
	}
	r.Opened(ctx, Open{Tenant: "acme", Port: 20200, Protocol: "udp", ClientID: "c2", OpenedBy: OpenedByDevice, ACLClass: "too_wide",
		Refused: "ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE", At: now.Add(-3 * 24 * time.Hour)})
	r.Opened(ctx, Open{Tenant: "beta", Port: 20300, Protocol: "tcp", ClientID: "b1", OpenedBy: OpenedByAPI, Username: "ida", At: now})
	r.Flush(ctx)

	got, err := s.Openers(ctxOf("acme"), now.Add(-30*24*time.Hour))
	require.NoError(t, err)
	require.Len(t, got, 2, "only the tenant's")
	byPort := map[int]Opener{}
	for _, o := range got {
		byPort[o.Port] = o
	}
	assert.Equal(t, Opener{Username: "backup-bot", ClientID: "c1", Port: 20123, Protocol: "tcp", OpenedBy: OpenedByAPI,
		ACLClass: "no_list", Times: 2, LastOpenedAt: now.Add(-time.Hour)}, byPort[20123], "two opens add up, the latest time")
	assert.Equal(t, Opener{ClientID: "c2", Port: 20200, Protocol: "udp", OpenedBy: OpenedByDevice, ACLClass: "too_wide",
		Refused: "ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE", Times: 1, LastOpenedAt: now.Add(-3 * 24 * time.Hour)}, byPort[20200])

	got, err = s.Openers(ctxOf("acme"), now.Add(-2*24*time.Hour))
	require.NoError(t, err)
	assert.Len(t, got, 1, "since")

	_, err = s.Openers(context.Background(), now)
	assert.ErrorIs(t, err, tenant.ErrMissing)

	// the recorder's write prunes what is older than OpenerRetention
	r.Opened(ctx, Open{Tenant: "acme", Port: 20400, Protocol: "tcp", Username: "old", At: now.Add(-OpenerRetention - time.Hour)})
	r.Flush(ctx)
	got, err = s.Openers(ctxOf("acme"), time.Time{})
	require.NoError(t, err)
	assert.Len(t, got, 2, "the old one is gone")
}
