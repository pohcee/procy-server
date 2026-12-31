package dispatch

import (
	"encoding/json"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/test"
)

func TestLocalDirectOffer(t *testing.T) {
	offer := introduce.OfferRequest{Token: "t", Offers: []string{"v=0"}}
	send := func(version int, reply string) (*introduce.Answer, *recordingConn, error) {
		conn := &recordingConn{ConnMock: test.NewConnMock(), reply: []byte(reply)}
		cl := clients.New(t).ID("c1").Logger(testLog).Connection(conn).Build()
		cl.DirectVersion = version
		d, _ := newLocal(t, cl)
		a, err := d.DirectOffer(defaultCtx(), "c1", offer)
		return a, conn, err
	}
	a, conn, err := send(1, `{"status":503,"body":{"code":"busy"}}`)
	require.NoError(t, err)
	assert.Equal(t, 503, a.Status)
	assert.JSONEq(t, `{"code":"busy"}`, string(a.Body))
	assert.Equal(t, []string{introduce.RequestType}, conn.types)
	var sent introduce.OfferRequest
	require.NoError(t, json.Unmarshal(conn.payload, &sent))
	assert.Equal(t, offer, sent)

	for _, bad := range []string{"", "{}", `{"status":7,"body":{}}`, "no"} {
		_, _, err = send(1, bad)
		assert.Error(t, err, bad)
	}

	// nothing to a client without direct connections, or before them
	_, conn, err = send(0, `{"status":200,"body":{}}`)
	assert.ErrorIs(t, err, ErrDirectUnsupported)
	assert.Empty(t, conn.types)
}

// brokenConn is a connection that has ended while its client is still listed.
type brokenConn struct{ *test.ConnMock }

func (brokenConn) SendRequest(string, bool, []byte) (bool, []byte, error) { return false, nil, io.EOF }

func TestLocalDirectBrokenConnection(t *testing.T) {
	cl := clients.New(t).ID("c1").Logger(testLog).Connection(brokenConn{test.NewConnMock()}).Build()
	cl.DirectVersion = 1
	d, _ := newLocal(t, cl)
	_, err := d.DirectOffer(defaultCtx(), "c1", introduce.OfferRequest{Token: "t", Offers: []string{"v=0"}})
	assert.ErrorIs(t, err, ErrClientNotConnected)
	assert.ErrorIs(t, err, io.EOF)
}

func TestLocalPutDirect(t *testing.T) {
	conn := &recordingConn{ConnMock: test.NewConnMock(), reply: []byte(`{"state":"ready","target":"127.0.0.1:80"}`)}
	cl := clients.New(t).ID("c1").Logger(testLog).Connection(conn).Build()
	cl.DirectVersion = 1
	d, _ := newLocal(t, cl)
	st, err := d.PutDirect(defaultCtx(), "c1", introduce.Settings{Target: "127.0.0.1:80", STUN: []string{"stun.example.com:3478"}})
	require.NoError(t, err)
	assert.Equal(t, introduce.StateReady, st.State)
	assert.JSONEq(t, `{"target":"127.0.0.1:80","stun":["stun.example.com:3478"]}`, string(conn.payload))
	_, err = d.DirectCheck(defaultCtx(), "c1")
	require.NoError(t, err)
	assert.Equal(t, []string{introduce.PutRequest, introduce.CheckRequest}, conn.types)
	cl.DirectVersion = 0
	_, err = d.PutDirect(defaultCtx(), "c1", introduce.Settings{})
	assert.ErrorIs(t, err, ErrDirectUnsupported)
}
