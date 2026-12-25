package dispatch

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
	"github.com/pohcee/procy-server/share/test"
)

const (
	personKey = "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"
	deviceKey = "SHA256:xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
)

func sessionReq(endToEnd bool) SessionRequest {
	return SessionRequest{StreamRequest: streamReq, Username: "robin", PersonKey: personKey, EndToEnd: endToEnd, ConnectionID: "conn-1"}
}

// newSessionLocal holds one client c1 of org-a, which said connectVersion and key at connect.
func newSessionLocal(t *testing.T, connectVersion int, key string) (*Local, *channelConn, *tunnelactivity.Recorder, *activityWriter) {
	t.Helper()
	conn := &channelConn{ConnMock: test.NewConnMock()}
	cl := clients.New(t).ID("c1").Logger(testLog).Connection(conn).Build()
	cl.Context = tenant.WithID(context.Background(), "org-a")
	cl.ConnectVersion, cl.DeviceKey = connectVersion, key
	repo := clients.NewClientRepository(nil, nil, testLog)
	require.NoError(t, repo.Save(tenant.WithID(context.Background(), "org-a"), cl))
	svc := clients.NewClientService(nil, nil, repo, testLog, nil)
	acts := &activityWriter{}
	rec := tunnelactivity.New(tunnelactivity.Options{NodeID: "node-1", Writer: acts})
	svc.SetTunnelActivity(rec)
	return NewLocal(svc, NewFileGrants(), testLog), conn, rec, acts
}

func TestLocalSessionOldClient(t *testing.T) {
	d, conn, rec, acts := newSessionLocal(t, 0, "")
	ctx := tenant.WithID(context.Background(), "org-a")
	s, err := d.OpenSession(ctx, "c1", sessionReq(false))
	require.NoError(t, err)
	assert.False(t, s.Encrypted)
	assert.Equal(t, "device_old", s.Reason)
	b := make([]byte, 5)
	_, err = io.ReadFull(s, b)
	require.NoError(t, err)
	require.NoError(t, s.Close())
	assert.Equal(t, []string{"rport"}, conn.kinds)
	assert.Equal(t, []string{"127.0.0.1:22"}, conn.targets)

	rec.Flush(context.Background(), true)
	require.NotEmpty(t, acts.cs)
	c := acts.cs[len(acts.cs)-1]
	assert.Equal(t, tenant.ID("org-a"), c.TenantID)
	assert.Equal(t, tunnelactivity.ProtocolConnect, c.Protocol)
	assert.Equal(t, tunnelactivity.EncryptionServer, c.Encryption)
	assert.Equal(t, "robin", c.Username)
	assert.Equal(t, "conn-1", c.Key)

	// with EndToEnd: nothing is opened
	conn.kinds, conn.targets = nil, nil
	_, err = d.OpenSession(ctx, "c1", sessionReq(true))
	assert.ErrorIs(t, err, ErrDeviceOld)
	assert.Empty(t, conn.kinds)
}

func TestLocalSessionUpdatedClient(t *testing.T) {
	d, conn, _, _ := newSessionLocal(t, session.Version, deviceKey)
	ctx := tenant.WithID(context.Background(), "org-a")
	s, err := d.OpenSession(ctx, "c1", sessionReq(true))
	require.NoError(t, err)
	defer s.Close()
	assert.True(t, s.Encrypted)
	assert.Equal(t, deviceKey, s.DeviceKey)
	assert.Equal(t, []string{session.ChannelType}, conn.kinds)
	var cr session.ChannelRequest
	require.NoError(t, json.Unmarshal([]byte(conn.targets[0]), &cr))
	assert.Equal(t, personKey, cr.PersonKey)
	assert.Equal(t, "127.0.0.1:22", cr.Target)
}

func TestLocalSessionErrors(t *testing.T) {
	d, conn, _, _ := newSessionLocal(t, session.Version, deviceKey)
	ctx := tenant.WithID(context.Background(), "org-a")
	_, err := d.OpenSession(tenant.WithID(context.Background(), "org-b"), "c1", sessionReq(false))
	assert.ErrorIs(t, err, ErrClientNotConnected)
	_, err = d.OpenSession(ctx, "unknown", sessionReq(false))
	assert.ErrorIs(t, err, ErrClientNotConnected)

	var ae errors2.APIError
	bad := sessionReq(false)
	bad.Port = 0
	_, err = d.OpenSession(ctx, "c1", bad)
	require.ErrorAs(t, err, &ae)
	assert.Equal(t, http.StatusBadRequest, ae.HTTPStatus)
	bad = sessionReq(false)
	bad.PersonKey = "sha256:x"
	_, err = d.OpenSession(ctx, "c1", bad)
	require.ErrorAs(t, err, &ae)
	assert.Equal(t, http.StatusBadRequest, ae.HTTPStatus)

	d.SetTransferGuard(capGuard{})
	_, err = d.OpenSession(ctx, "c1", sessionReq(false))
	require.ErrorAs(t, err, &ae)
	assert.Equal(t, http.StatusForbidden, ae.HTTPStatus)
	assert.Empty(t, conn.kinds, "nothing was opened")
}
