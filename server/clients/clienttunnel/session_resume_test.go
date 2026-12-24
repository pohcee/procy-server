package clienttunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/session"
)

var resumeDevice = DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey, ResumeVersion: session.ResumeVersion}

// channelRequest decodes what the device got, refusing fields it doesn't know (a device of v0.1.0 decodes leniently;
// this is the strict check that nothing else was sent).
func channelRequest(t *testing.T, data []byte) session.ChannelRequest {
	t.Helper()
	var cr session.ChannelRequest
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	require.NoError(t, dec.Decode(&cr))
	return cr
}

// A channel says resume only when the device said ResumeVersion and this process routes attachments; otherwise its
// data is byte for byte as before.
func TestSessionResumeOnlyWhenAllSay(t *testing.T) {
	req := target(t, greetAndEcho)
	for name, c := range map[string]struct {
		dev       DeviceConnect
		resumable bool
		want      bool
	}{
		"all":                 {resumeDevice, true, true},
		"node doesn't route":  {resumeDevice, false, false},
		"device without it":   {DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey}, true, false},
		"device without key":  {DeviceConnect{Version: session.Version, ResumeVersion: 1}, true, false},
		"device before steps": {DeviceConnect{ResumeVersion: 1, DeviceKey: testDeviceKey}, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			d := newRecordingDevice(t, echoConnect(session.Result{OK: true, Resume: c.want}))
			r := sessionRequest(req, testPersonKey, false)
			r.Resumable = c.resumable
			s, err := OpenSession(context.Background(), d.conn, c.dev, r, StreamOptions{})
			require.NoError(t, err)
			defer s.Close()
			assert.Equal(t, c.want, s.Resume)
			chs := d.channels()
			require.Len(t, chs, 1)
			if chs[0].Type != session.ChannelType {
				return // plain
			}
			cr := channelRequest(t, chs[0].Data)
			assert.Equal(t, c.want, cr.Resume)
			assert.Empty(t, cr.ResumeOf)
			if !c.want {
				before, err := json.Marshal(struct {
					V            int    `json:"v"`
					ALPN         string `json:"alpn"`
					Person       string `json:"person"`
					PersonKey    string `json:"person_key"`
					Target       string `json:"target"`
					ConnectionID string `json:"connection_id"`
				}{cr.V, cr.ALPN, cr.Person, cr.PersonKey, cr.Target, cr.ConnectionID})
				require.NoError(t, err)
				assert.Equal(t, string(before), string(chs[0].Data), "the channel of v0.1.0, byte for byte")
			}
		})
	}
}

// The device's result says whether the connection became resumable; ResumeResult gives it once it arrives.
func TestSessionResumeResult(t *testing.T) {
	req := target(t, nil)
	for name, c := range map[string]struct {
		result session.Result
		want   bool
	}{
		"resumable":       {session.Result{OK: true, Resume: true}, true},
		"not resumable":   {session.Result{OK: true}, false},
		"refused":         {session.Result{OK: false, Code: session.CodeWrongKey, Resume: true}, false},
		"result of today": {session.Result{OK: true}, false},
	} {
		t.Run(name, func(t *testing.T) {
			d := newRecordingDevice(t, echoConnect(c.result))
			r := sessionRequest(req, testPersonKey, false)
			r.Resumable = true
			s, err := OpenSession(context.Background(), d.conn, resumeDevice, r, StreamOptions{})
			require.NoError(t, err)
			defer s.Close()
			select {
			case got := <-s.ResumeResult():
				assert.Equal(t, c.want, got)
			case <-time.After(5 * time.Second):
				t.Fatal("no result")
			}
		})
	}

	// a session that isn't resumable has none
	d := newRecordingDevice(t, echoConnect(session.Result{OK: true}))
	s, err := OpenSession(context.Background(), d.conn, resumeDevice, sessionRequest(req, testPersonKey, false), StreamOptions{})
	require.NoError(t, err)
	defer s.Close()
	got, ok := <-s.ResumeResult()
	assert.False(t, ok || got)

	// a device that closes without a result
	d = newRecordingDevice(t, func(ch ssh.NewChannel) {
		c, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		_ = c.Close()
	})
	r := sessionRequest(req, testPersonKey, false)
	r.Resumable = true
	s, err = OpenSession(context.Background(), d.conn, resumeDevice, r, StreamOptions{})
	require.NoError(t, err)
	defer s.Close()
	select {
	case got, ok := <-s.ResumeResult():
		assert.False(t, ok || got)
	case <-time.After(5 * time.Second):
		t.Fatal("not closed")
	}
}

// An attachment goes only to a device that holds streams, through a process that routes them, encrypted; else nothing
// is opened and it is ErrResumeUnknown.
func TestSessionAttachment(t *testing.T) {
	req := target(t, nil)
	t.Run("sent", func(t *testing.T) {
		d := newRecordingDevice(t, echoConnect(session.Result{OK: true, Resume: true}))
		r := sessionRequest(req, testPersonKey, false)
		r.Resumable, r.ResumeOf, r.ConnectionID = true, "0123456789abcdef0123456789abcdef", "conn-2"
		s, err := OpenSession(context.Background(), d.conn, resumeDevice, r, StreamOptions{})
		require.NoError(t, err)
		defer s.Close()
		assert.True(t, s.Resume)
		cr := channelRequest(t, d.channels()[0].Data)
		assert.False(t, cr.Resume)
		assert.Equal(t, "0123456789abcdef0123456789abcdef", cr.ResumeOf)
		assert.Equal(t, "conn-2", cr.ConnectionID)
	})
	for name, c := range map[string]struct {
		dev       DeviceConnect
		resumable bool
		personKey string
		resumeOf  string
	}{
		"device without it":  {DeviceConnect{Version: session.Version, DeviceKey: testDeviceKey}, true, testPersonKey, "abc"},
		"old device":         {DeviceConnect{}, true, testPersonKey, "abc"},
		"node doesn't route": {resumeDevice, false, testPersonKey, "abc"},
		"no person key":      {resumeDevice, true, "", "abc"},
		"bad id":             {resumeDevice, true, testPersonKey, "a b"},
		"long id":            {resumeDevice, true, testPersonKey, string(bytes.Repeat([]byte("a"), 65))},
	} {
		t.Run(name, func(t *testing.T) {
			d := newRecordingDevice(t, echoConnect(session.Result{OK: true, Resume: true}))
			r := sessionRequest(req, c.personKey, false)
			r.Resumable, r.ResumeOf = c.resumable, c.resumeOf
			s, err := OpenSession(context.Background(), d.conn, c.dev, r, StreamOptions{})
			assert.ErrorIs(t, err, ErrResumeUnknown)
			assert.Nil(t, s)
			time.Sleep(20 * time.Millisecond)
			assert.Empty(t, d.channels())
		})
	}
	t.Run("device holds none", func(t *testing.T) {
		d := newRecordingDevice(t, func(ch ssh.NewChannel) { _ = ch.Reject(ssh.ConnectionFailed, "procy-resume: unknown") })
		r := sessionRequest(req, testPersonKey, false)
		r.Resumable, r.ResumeOf = true, "abc"
		_, err := OpenSession(context.Background(), d.conn, resumeDevice, r, StreamOptions{})
		assert.ErrorIs(t, err, ErrResumeUnknown)
	})
}

// holdingDevice accepts a channel, sends result, echoes, and keeps the channel open until the server closes it (the
// device holds the stream after the drop of its attachment), or closes it itself when close is set.
func holdingDevice(result session.Result, deviceEnds bool) func(ssh.NewChannel) {
	return func(ch ssh.NewChannel) {
		s, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		b, _ := json.Marshal(result)
		_, _ = s.SendRequest(session.ResultRequest, false, b)
		buf := make([]byte, 5)
		if _, err := io.ReadFull(s, buf); err == nil {
			_, _ = s.Write(buf)
		}
		if deviceEnds {
			_ = s.CloseWrite()
			_ = s.Close()
			return
		}
		_, _ = io.Copy(io.Discard, s)
	}
}

// The activity: an attachment's record says resume_of:<stream>; a record whose connection ended while the device
// holds the stream says detached; a stream ended for good (MarkFinal) or by the device doesn't.
func TestSessionResumeActivity(t *testing.T) {
	req := target(t, nil)
	run := func(t *testing.T, resumeOf string, deviceEnds, final bool) tunnelactivity.Connection {
		d := newRecordingDevice(t, holdingDevice(session.Result{OK: true, Resume: true}, deviceEnds))
		rec, w, act := sessionActivity(req)
		r := sessionRequest(req, testPersonKey, false)
		r.Resumable, r.ResumeOf = true, resumeOf
		s, err := OpenSession(context.Background(), d.conn, resumeDevice, r, StreamOptions{Activity: act})
		require.NoError(t, err)
		<-s.ResumeResult()
		_, _ = s.Write([]byte("12345"))
		_, _ = io.ReadFull(s, make([]byte, 5))
		if deviceEnds {
			_, _ = io.ReadAll(s)
		}
		if final {
			s.MarkFinal()
		}
		require.NoError(t, s.Close())
		var ended []tunnelactivity.Connection
		require.Eventually(t, func() bool { ended = w.ended(rec); return len(ended) == 1 }, 3*time.Second, 10*time.Millisecond)
		assert.Equal(t, tunnelactivity.StatusAllowed, ended[0].Status)
		assert.EqualValues(t, 5, ended[0].BytesToDevice)
		return ended[0]
	}
	assert.Equal(t, "detached", run(t, "", false, false).Reason)
	assert.Equal(t, "detached; resume_of:abc", run(t, "abc", false, false).Reason)
	assert.Equal(t, "resume_of:abc", run(t, "abc", false, true).Reason)
	assert.Equal(t, "", run(t, "", false, true).Reason)
	assert.Equal(t, "", run(t, "", true, false).Reason, "the device ended it: a clean end")
	assert.Equal(t, "resume_of:abc", run(t, "abc", true, false).Reason)
}

// Session's JSON with Resume, and without it as before.
func TestSessionResumeJSON(t *testing.T) {
	b, err := json.Marshal(Session{Encrypted: true, DeviceKey: "SHA256:d", Resume: true})
	require.NoError(t, err)
	assert.JSONEq(t, `{"encrypted":true,"device_key":"SHA256:d","reason":"","resume":true}`, string(b))
	b, err = json.Marshal(Session{Encrypted: true, DeviceKey: "SHA256:d"})
	require.NoError(t, err)
	assert.Equal(t, `{"encrypted":true,"device_key":"SHA256:d","reason":""}`, string(b))

	b, err = json.Marshal(SessionRequest{StreamRequest: StreamRequest{Host: "h", Port: 1}, ResumeOf: "abc", Resumable: true})
	require.NoError(t, err)
	assert.Contains(t, string(b), `"resume_of":"abc"`)
	assert.NotContains(t, string(b), "resumable")
	b, err = json.Marshal(SessionRequest{StreamRequest: StreamRequest{Host: "h", Port: 1}, Resumable: true})
	require.NoError(t, err)
	assert.NotContains(t, string(b), "resume")

	// an api process before it reads the session of a new node
	var old struct {
		Encrypted bool   `json:"encrypted"`
		DeviceKey string `json:"device_key"`
		Reason    string `json:"reason"`
		HalfClose bool   `json:"half_close,omitempty"`
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(`{"encrypted":true,"device_key":"SHA256:d","reason":"","resume":true}`)))
	require.NoError(t, dec.Decode(&old))
	assert.True(t, old.Encrypted)
}
