package postgres

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// refusing is a connector that fails with err the first n times (always, if n is negative).
type refusing struct {
	driver.Connector
	err   error
	n     int
	calls int
}

type noConn struct{ driver.Conn }

func (r *refusing) Connect(context.Context) (driver.Conn, error) {
	r.calls++
	if r.n < 0 || r.calls <= r.n {
		return nil, r.err
	}
	return noConn{}, nil
}

func busy(code string) error { return fmt.Errorf("failed to connect: %w", &pgconn.PgError{Code: code}) }

func TestConnectWaitsForAFreeSlot(t *testing.T) {
	for _, code := range []string{"53300", "57P03"} {
		r := &refusing{err: busy(code), n: 3}
		start := time.Now()
		conn, err := patientConnector{Connector: r, retryFor: 5 * time.Second}.Connect(context.Background())
		require.NoError(t, err, code)
		assert.Equal(t, noConn{}, conn)
		assert.Equal(t, 4, r.calls)
		assert.GreaterOrEqual(t, time.Since(start), 175*time.Millisecond, "at least half of 50 + 100 + 200 ms")
	}
}

func TestConnectGivesUp(t *testing.T) {
	r := &refusing{err: busy("53300"), n: -1}
	start := time.Now()
	_, err := patientConnector{Connector: r, retryFor: 300 * time.Millisecond}.Connect(context.Background())
	assert.ErrorIs(t, err, r.err, "the server's answer, not a timeout")
	assert.Less(t, time.Since(start), 2*time.Second)
	assert.Greater(t, r.calls, 1)
}

func TestConnectFailsAtOnceOtherwise(t *testing.T) {
	for _, err := range []error{busy("28P01"), errors.New("connection refused")} {
		r := &refusing{err: err, n: -1}
		_, got := patientConnector{Connector: r, retryFor: time.Minute}.Connect(context.Background())
		assert.Equal(t, err, got)
		assert.Equal(t, 1, r.calls)
	}
}

func TestConnectEndsWithTheContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	r := &refusing{err: busy("53300"), n: -1}
	start := time.Now()
	_, err := patientConnector{Connector: r, retryFor: time.Minute}.Connect(ctx)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.ErrorIs(t, err, r.err)
	assert.Less(t, time.Since(start), 5*time.Second)
}
