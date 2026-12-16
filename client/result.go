package chclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/jpillora/backoff"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/models"
)

const (
	// maxResultSize is the largest encoded job result sent. It is a little more than the largest job taken, as the
	// result repeats the job.
	maxResultSize = comm.MaxRequestSize + 8*1024
	// maxBrokenDeliveries is how many connections may break while the same result is being sent before it is given
	// up: the result itself could be what breaks them.
	maxBrokenDeliveries = 5
)

// resultPauseFirst and resultPauseLongest are the pauses between the attempts to deliver a job result.
var (
	resultPauseFirst   = 500 * time.Millisecond
	resultPauseLongest = 10 * time.Second
)

// deliverResult sends an encoded job result to the server and returns once the server has handled it. A command may
// finish while the client isn't connected, or the connection may break with the result on its way: then the result
// waits for the next connection, until ctx ends. arrivedOn is the connection the job came on; it is used as long as
// the client has no other (the job may come, and finish, before the connection loop has handed the connection over).
func (c *Client) deliverResult(ctx context.Context, arrivedOn ssh.Conn, result []byte) error {
	pause := backoff.Backoff{Min: resultPauseFirst, Max: resultPauseLongest, Factor: 2, Jitter: true}
	broken := 0
	for {
		conn := c.getConn()
		if conn == nil {
			conn = arrivedOn
		}
		sent, err := sendResult(conn, result)
		if err == nil {
			return nil
		}
		if sent {
			if broken++; broken >= maxBrokenDeliveries {
				return fmt.Errorf("given up after %d broken connections: %w", broken, err)
			}
		}
		c.Infof("command result not delivered yet, trying again: %v", err)

		timer := time.NewTimer(pause.Duration())
		select {
		case <-ctx.Done():
			timer.Stop()
			return errors.Join(err, ctx.Err())
		case <-timer.C:
		}
	}
}

// sendResult sends result on conn and waits until the server has handled it; sent is whether it left. The server
// doesn't answer results, but it handles the requests of a connection one after the other: its answer to a ping sent
// behind the result says that it is done with the result.
func sendResult(conn ssh.Conn, result []byte) (sent bool, err error) {
	if conn == nil {
		return false, errors.New("not connected")
	}
	if _, _, err := conn.SendRequest(comm.RequestTypeCmdResult, false, result); err != nil {
		return false, err
	}
	if _, _, err := conn.SendRequest(comm.RequestTypePing, true, nil); err != nil {
		return true, fmt.Errorf("connection ended before the server confirmed: %w", err)
	}
	return true, nil
}

// encodeResult encodes a finished job. When it is larger than limit, which no connection carries, the output is cut
// to what fits, and the job's error says so.
func encodeResult(job models.Job, limit int) ([]byte, error) {
	encoded, err := json.Marshal(job)
	if err != nil || len(encoded) <= limit || job.Result == nil {
		return encoded, err
	}
	encodeCut := func(keep int) ([]byte, error) {
		small := job
		small.Result = &models.JobResult{
			StdOut:  cutText(job.Result.StdOut, keep),
			StdErr:  cutText(job.Result.StdErr, keep),
			Summary: cutText(job.Result.Summary, keep),
		}
		if small.Error != "" {
			small.Error += ", "
		}
		small.Error += fmt.Sprintf("output too large to send back: cut to the first %d bytes", keep)
		return json.Marshal(small)
	}
	// the smallest size that doesn't fit; the one before it does
	tooLarge := sort.Search(limit, func(keep int) bool {
		encoded, err := encodeCut(keep)
		return err != nil || len(encoded) > limit
	})
	return encodeCut(max(tooLarge-1, 0))
}

// cutText returns at most the first n bytes of s, without half a character at the end.
func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// outputStream passes a command's output on to the server as it comes. Once that fails, because the connection
// ended, the rest is dropped: an error would end the command, whose whole output is in its result anyway.
type outputStream struct {
	to     io.Writer
	failed error
}

func (s *outputStream) Write(p []byte) (int, error) {
	if s.failed == nil {
		_, s.failed = s.to.Write(p)
	}
	return len(p), nil
}
