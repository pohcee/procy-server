package chclient

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/models"
)

// resultConn is a connection to a server that takes results. A broken one loses what is sent; with breakOnResult it
// breaks when a result was sent, before the server confirms it.
type resultConn struct {
	ssh.Conn
	mu            sync.Mutex
	broken        bool
	breakOnResult bool
	results       []string
}

func (c *resultConn) SendRequest(name string, _ bool, payload []byte) (bool, []byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.broken {
		return false, nil, errors.New("connection ended")
	}
	if name == comm.RequestTypeCmdResult {
		c.results = append(c.results, string(payload))
		c.broken = c.breakOnResult
	}
	return true, nil, nil
}

func (c *resultConn) got() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.results...)
}

func quickResultPauses(t *testing.T) {
	t.Helper()
	first, longest := resultPauseFirst, resultPauseLongest
	resultPauseFirst, resultPauseLongest = time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { resultPauseFirst, resultPauseLongest = first, longest })
}

func TestResultBeforeTheConnectionIsHandedOver(t *testing.T) {
	c := &Client{Logger: testLog}
	conn := &resultConn{}
	require.NoError(t, c.deliverResult(context.Background(), conn, []byte("r")))
	assert.Equal(t, []string{"r"}, conn.got())
}

func TestResultWaitsForTheNextConnection(t *testing.T) {
	quickResultPauses(t)
	c := &Client{Logger: testLog}
	next := &resultConn{}
	delivered := make(chan error, 1)
	go func() { delivered <- c.deliverResult(context.Background(), &resultConn{broken: true}, []byte("r")) }()

	select {
	case err := <-delivered:
		t.Fatalf("delivered without a connection: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	c.setConn(next)
	require.NoError(t, <-delivered)
	assert.Equal(t, []string{"r"}, next.got())
}

func TestUnconfirmedResultIsSentAgain(t *testing.T) {
	quickResultPauses(t)
	c := &Client{Logger: testLog}
	first, next := &resultConn{breakOnResult: true}, &resultConn{}
	c.setConn(first)
	delivered := make(chan error, 1)
	go func() { delivered <- c.deliverResult(context.Background(), first, []byte("r")) }()
	require.Eventually(t, func() bool { return len(first.got()) == 1 }, time.Second, time.Millisecond)
	c.setConn(next)
	require.NoError(t, <-delivered)
	assert.Equal(t, []string{"r"}, next.got())
}

// breakingConn breaks with every result, as a new connection each time would.
type breakingConn struct {
	ssh.Conn
	sent int
}

func (c *breakingConn) SendRequest(name string, _ bool, _ []byte) (bool, []byte, error) {
	if name == comm.RequestTypeCmdResult {
		c.sent++
		return true, nil, nil
	}
	return false, nil, errors.New("connection ended")
}

func TestResultThatBreaksEveryConnectionIsGivenUp(t *testing.T) {
	quickResultPauses(t)
	conn := &breakingConn{}
	err := (&Client{Logger: testLog}).deliverResult(context.Background(), conn, []byte("r"))
	require.ErrorContains(t, err, "given up")
	assert.Equal(t, maxBrokenDeliveries, conn.sent)
}

func TestDeliveryEndsWithTheClient(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := (&Client{Logger: testLog}).deliverResult(ctx, nil, []byte("r"))
	require.ErrorIs(t, err, context.Canceled)
}

func TestLargeResultIsCutToFit(t *testing.T) {
	for name, out := range map[string]string{
		"plain":           strings.Repeat("a", 4<<20),
		"several bytes":   strings.Repeat("é€", 1<<20),
		"escaped in json": strings.Repeat("\x00\"", 1<<20),
	} {
		t.Run(name, func(t *testing.T) {
			job := models.Job{JID: "j", Status: models.JobStatusSuccessful, Result: &models.JobResult{StdOut: out, StdErr: "short"}}
			data, err := encodeResult(job, maxResultSize)
			require.NoError(t, err)
			assert.LessOrEqual(t, len(data), maxResultSize)
			assert.Greater(t, len(data), maxResultSize-100, "as much as fits is kept")

			var got models.Job
			require.NoError(t, json.Unmarshal(data, &got))
			assert.True(t, strings.HasPrefix(out, got.Result.StdOut))
			assert.True(t, utf8.ValidString(got.Result.StdOut))
			assert.Equal(t, "short", got.Result.StdErr)
			assert.Equal(t, models.JobStatusSuccessful, got.Status)
			assert.Contains(t, got.Error, "output too large to send back: cut to the first")
			assert.Equal(t, out, job.Result.StdOut, "the job itself is unchanged")
		})
	}
}

func TestResultThatFitsIsNotChanged(t *testing.T) {
	job := models.Job{JID: "j", Result: &models.JobResult{StdOut: strings.Repeat("a", 200_000)}}
	want, err := json.Marshal(job)
	require.NoError(t, err)
	got, err := encodeResult(job, maxResultSize)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
}

type failingWriter struct{ calls int }

func (w *failingWriter) Write([]byte) (int, error) {
	w.calls++
	return 0, errors.New("connection ended")
}

// A command whose output is watched live goes on when the connection ends.
func TestOutputStreamDoesNotFailTheCommand(t *testing.T) {
	w := &failingWriter{}
	s := &outputStream{to: w}
	for range 3 {
		n, err := s.Write([]byte("abc"))
		require.NoError(t, err)
		assert.Equal(t, 3, n)
	}
	assert.Equal(t, 1, w.calls)
}
