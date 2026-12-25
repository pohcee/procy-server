package cloudstorage

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/nacl/box"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/repotest"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

type countingPusher struct {
	mu   sync.Mutex
	sent []string
}

func (p *countingPusher) PutStorage(_ context.Context, clientID string, req dispatch.StoragePut) (*storage.PutReply, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = append(p.sent, clientID)
	return &storage.PutReply{}, nil
}

func (p *countingPusher) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.sent)
}

type oneDevice struct{ key string }

func (d oneDevice) Device(context.Context, string) (cloudstorage.Device, error) {
	return cloudstorage.Device{Found: true, Connected: true, Name: "web-01", StorageVersion: 1, SecretsKey: d.key}, nil
}

type tenantsA struct{ cluster.Standalone }

func (tenantsA) Tenants(context.Context) ([]tenant.ID, error) { return []tenant.ID{repotest.TenantA}, nil }
func (tenantsA) Clustered() bool                              { return true }

// The cluster path: a device process (device role, no vault) hears a device connect and writes a push request; the
// api processes take it, one of them only, and send the device its settings.
func TestDeviceProcessEventReachesAPIProcess(t *testing.T) {
	d, s := newDB(t)
	addItems(ctxA, t, s)
	pub, _, err := box.GenerateKey(rand.Reader)
	require.NoError(t, err)
	devices := oneDevice{key: base64.StdEncoding.EncodeToString(pub[:])}

	life, cancel := context.WithCancel(context.Background())
	defer cancel()
	relay := &cloudstorage.Relay{Reports: NewDeviceStore(d.Device), Requests: NewDeviceStore(d.Device), Life: life}

	pusher := &countingPusher{}
	var apis []*cloudstorage.Service
	for range 2 {
		svc, err := cloudstorage.NewService(life, cloudstorage.Options{Store: s, Claimer: s, Devices: devices, Pusher: pusher,
			Cluster: tenantsA{}, Debounce: 10 * time.Millisecond})
		require.NoError(t, err)
		apis = append(apis, svc)
	}

	relay.Connected(ctxA, "c1")
	require.Eventually(t, func() bool {
		for _, a := range apis {
			a.Sweep(life)
		}
		return pusher.count() > 0
	}, 10*time.Second, 50*time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	assert.Equal(t, 1, pusher.count(), "one api process took the request")
	left, err := s.PendingPushes(ctxA)
	require.NoError(t, err)
	assert.Empty(t, left)
}
