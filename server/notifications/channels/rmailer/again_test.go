package rmailer_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/notifications/channels/rmailer"
)

// script is what a fake SMTP server answers to each step; an empty answer closes the connection instead, "hang" never
// answers. The steps are greeting, EHLO, MAIL, RCPT, DATA, "." (the end of the message), RSET and QUIT.
type script map[string]string

// scriptedSMTP returns the port of a server that follows s (250 where s has nothing) and counts the messages it took.
func scriptedSMTP(t *testing.T, s script) (port int, taken *atomic.Int32) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	taken = &atomic.Int32{}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c, taken)
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, taken
}

func (s script) serve(c net.Conn, taken *atomic.Int32) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	answer := func(step, standard string) bool {
		a, ok := s[step]
		if !ok {
			a = standard
		}
		if a == "hang" {
			_, _ = c.Read(make([]byte, 1))
			return false
		}
		if a == "" {
			return false
		}
		_, err := c.Write([]byte(a + "\r\n"))
		return err == nil
	}
	if !answer("greeting", "220 fake") {
		return
	}
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		step, _, _ := strings.Cut(strings.ToUpper(strings.TrimSpace(line)), " ")
		standard := "250 ok"
		if step == "DATA" {
			standard = "354 go on"
		}
		if !answer(step, standard) {
			return
		}
		if step != "DATA" || s["DATA"] != "" {
			continue
		}
		for line != ".\r\n" {
			if line, err = r.ReadString('\n'); err != nil {
				return
			}
		}
		// taken before the answer, as a server that loses the connection then has
		taken.Add(1)
		if !answer(".", "250 queued") {
			return
		}
	}
}

func sendTo(port int, secure bool, timeout time.Duration) error {
	m := rmailer.NewRMailer(rmailer.Config{Host: "127.0.0.1", Port: port, Domain: "example.com", From: "procy@example.com", TLS: secure}, testLog)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return m.Send(ctx, []string{"ann@example.com"}, "hi", rmailer.ContentTypeTextPlain, "hello")
}

// Only a mail the server certainly didn't accept, for a reason that may pass, may be sent again.
func TestNotSentErrorOnlyWhenTheMailWasNotAccepted(t *testing.T) {
	const (
		no    = "no"    // never again
		yes   = "yes"   // again
		later = "later" // again, and once more after minutes: the server said "not now"
	)
	for name, tc := range map[string]struct {
		script script
		want   string
	}{
		"too busy at the greeting":         {script{"greeting": "421 too busy"}, later},
		"refused at the greeting":          {script{"greeting": "554 go away"}, no},
		"closed at the greeting":           {script{"greeting": ""}, yes},
		"no greeting in time":              {script{"greeting": "hang"}, yes},
		"closed at EHLO":                   {script{"EHLO": ""}, yes},
		"closed at MAIL":                   {script{"MAIL": ""}, yes},
		"not now at MAIL":                  {script{"MAIL": "451 try later"}, later},
		"sender refused":                   {script{"MAIL": "550 no"}, no},
		"greylisted":                       {script{"RCPT": "450 greylisted"}, later},
		"unknown recipient":                {script{"RCPT": "550 unknown"}, no},
		"closed at RCPT":                   {script{"RCPT": ""}, yes},
		"not now at DATA":                  {script{"DATA": "452 full"}, later},
		"closed after DATA":                {script{"DATA": ""}, no},
		"closed after the message":         {script{".": ""}, no},
		"no answer to the message in time": {script{".": "hang"}, no},
		"not now after the message":        {script{".": "451 try later"}, later},
		"message refused":                  {script{".": "554 spam"}, no},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			port, _ := scriptedSMTP(t, tc.script)
			err := sendTo(port, false, 2*time.Second)
			require.Error(t, err)
			var notSent *rmailer.NotSentError
			got := no
			if errors.As(err, &notSent) {
				got = yes
				if _, ok := notSent.NextTry(3); ok {
					got = later
				}
			}
			assert.Equal(t, tc.want, got, err)
		})
	}

	t.Run("nothing listens", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		port := l.Addr().(*net.TCPAddr).Port
		require.NoError(t, l.Close())
		var notSent *rmailer.NotSentError
		assert.ErrorAs(t, sendTo(port, false, 2*time.Second), &notSent)
	})

	t.Run("a certificate that isn't trusted", func(t *testing.T) {
		srv := httptest.NewUnstartedServer(nil)
		srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
		srv.StartTLS()
		defer srv.Close()
		err := sendTo(srv.Listener.Addr().(*net.TCPAddr).Port, true, 2*time.Second)
		require.ErrorContains(t, err, "certificate")
		var notSent *rmailer.NotSentError
		assert.False(t, errors.As(err, &notSent), err)
	})
}

// A mail the server accepted is sent, however the connection ends: reported as failed, it would be sent twice.
func TestAcceptedMailIsSentWhateverFollows(t *testing.T) {
	for name, s := range map[string]script{
		"closed at RSET":  {"RSET": ""},
		"not now at RSET": {"RSET": "421 bye"},
		"closed at QUIT":  {"QUIT": ""},
	} {
		t.Run(name, func(t *testing.T) {
			port, taken := scriptedSMTP(t, s)
			assert.NoError(t, sendTo(port, false, 2*time.Second))
			assert.EqualValues(t, 1, taken.Load())
		})
	}
}

func TestNextTryPauses(t *testing.T) {
	port, _ := scriptedSMTP(t, script{"greeting": ""})
	var notSent *rmailer.NotSentError
	require.ErrorAs(t, sendTo(port, false, 2*time.Second), &notSent)
	pause, ok := notSent.NextTry(1)
	assert.True(t, ok)
	assert.GreaterOrEqual(t, pause, 10*time.Second)
	assert.LessOrEqual(t, pause, 13*time.Second)
	pause, ok = notSent.NextTry(2)
	assert.True(t, ok)
	assert.GreaterOrEqual(t, pause, 20*time.Second)
	_, ok = notSent.NextTry(3)
	assert.False(t, ok, "three tries")
	_, ok = notSent.NextTry(0)
	assert.False(t, ok)
}
