package dispatch

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/share/devicesettings"
	"github.com/pohcee/procy-server/share/test"
)

func TestLocalPutSettings(t *testing.T) {
	off := false
	put := devicesettings.Put{Monitoring: &devicesettings.Monitoring{Enabled: &off}}
	conn := &recordingConn{ConnMock: test.NewConnMock(), reply: []byte(`{"ok":true,"monitoring":{"interval_s":60}}`)}
	cl := clients.New(t).ID("c1").Logger(testLog).Connection(conn).Build()
	cl.SettingsVersion = devicesettings.Version
	d, _ := newLocal(t, cl)
	reply, err := d.PutSettings(defaultCtx(), "c1", put)
	require.NoError(t, err)
	assert.Equal(t, 60, reply.Monitoring.IntervalS)
	assert.Equal(t, []string{devicesettings.PutRequest}, conn.types)
	var sent devicesettings.Put
	require.NoError(t, json.Unmarshal(conn.payload, &sent))
	assert.Equal(t, put, sent)

	// nothing to a client before settings, or one that refuses them
	for _, v := range []int{0, devicesettings.Refused} {
		conn := &recordingConn{ConnMock: test.NewConnMock(), reply: []byte(`{}`)}
		cl := clients.New(t).ID("c1").Logger(testLog).Connection(conn).Build()
		cl.SettingsVersion = v
		d, _ := newLocal(t, cl)
		_, err := d.PutSettings(defaultCtx(), "c1", put)
		assert.ErrorIs(t, err, ErrSettingsUnsupported)
		assert.Empty(t, conn.types)
	}
}
