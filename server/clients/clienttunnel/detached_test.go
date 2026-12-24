package clienttunnel

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/session"
)

// The device's connection to the server drops (the device reconnects and holds the stream), the most common
// detach: the record says detached, although x/crypto/ssh ends the channel with io.EOF as at the device's own end.
func TestDetachedWhenDeviceConnectionDrops(t *testing.T) {
	req := target(t, nil)
	d := newRecordingDevice(t, holdingDevice(session.Result{OK: true, Resume: true}, false))
	rec, w, act := sessionActivity(req)
	r := sessionRequest(req, testPersonKey, false)
	r.Resumable = true
	s, err := OpenSession(context.Background(), d.conn, resumeDevice, r, StreamOptions{Activity: act})
	require.NoError(t, err)
	<-s.ResumeResult()
	_, _ = s.Write([]byte("12345"))
	_, _ = io.ReadFull(s, make([]byte, 5))
	_ = d.cl.Close() // the device's connection breaks
	_, err = io.ReadAll(s)
	assert.ErrorIs(t, err, ErrDeviceConnectionLost, "a cut isn't a normal end")
	_ = s.Close()
	var ended []tunnelactivity.Connection
	require.Eventually(t, func() bool { ended = w.ended(rec); return len(ended) == 1 }, 3*time.Second, 10*time.Millisecond)
	assert.Equal(t, "detached", ended[0].Reason)
}
