package pgtest

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/storage/postgres"
)

// Losing is the App database through a connection that can be lost at the worst moment.
type Losing struct {
	DB     *sqlx.DB
	commit atomic.Int32
}

// LoseCommits has the next n commits reach the database, which then carries them out, while the connection ends before
// the answer.
func (l *Losing) LoseCommits(n int) { l.commit.Store(int32(n)) } //nolint:gosec // G115: a few

// Left is how many commits are still to be lost.
func (l *Losing) Left() int { return int(max(l.commit.Load(), 0)) }

// NewLosing connects as d.App does, through a proxy of its own.
func NewLosing(t testing.TB, d *DB) *Losing {
	t.Helper()
	u, err := url.Parse(d.AppURL)
	if err != nil {
		t.Fatal(err)
	}
	target := u.Host
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := &Losing{}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go l.serve(c, target)
		}
	}()
	u.Host = ln.Addr().String()
	l.DB, err = postgres.Open(context.Background(), u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.DB.Close(); ln.Close() })
	return l
}

func (l *Losing) serve(c net.Conn, target string) {
	defer c.Close()
	s, err := net.Dial("tcp", target)
	if err != nil {
		return
	}
	defer s.Close()
	var lost atomic.Bool
	go func() {
		defer c.Close()
		buf := make([]byte, 32<<10)
		for {
			n, err := s.Read(buf)
			if lost.Load() {
				_, _ = io.Copy(io.Discard, s) // until the server is done with it
				return
			}
			if n > 0 {
				if _, err := c.Write(buf[:n]); err != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	buf := make([]byte, 32<<10)
	for {
		n, err := c.Read(buf)
		if n > 0 {
			if bytes.Contains(bytes.ToLower(buf[:n]), []byte("commit\x00")) && l.commit.Add(-1) >= 0 {
				lost.Store(true)
			}
			if _, err := s.Write(buf[:n]); err != nil {
				return
			}
			if lost.Load() {
				time.Sleep(100 * time.Millisecond) // the server commits
				return
			}
		}
		if err != nil {
			return
		}
	}
}
