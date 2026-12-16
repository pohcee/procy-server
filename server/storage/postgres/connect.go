package postgres

import (
	"context"
	"database/sql/driver"
	"errors"
	"math/rand"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// How long a new connection is tried for when Postgres has no room for it or is just starting, and the pauses in
// between: they double from connectPauseMin to connectPauseMax, and each is cut by a random part of up to a half, so
// processes refused at the same moment don't come back at the same moment.
const (
	connectRetryFor = 10 * time.Second
	connectPauseMin = 50 * time.Millisecond
	connectPauseMax = time.Second
)

// SQLSTATEs of a server that can't take a connection now, but soon.
const (
	tooManyConnections = "53300"
	cannotConnectNow   = "57P03"
)

// patientConnector opens connections as the connector it wraps does, and tries again for a while when the server
// says that it can't take one now. Every other failure is returned at once, as is the end of the context.
type patientConnector struct {
	driver.Connector
	retryFor time.Duration
}

func (c patientConnector) Connect(ctx context.Context) (driver.Conn, error) {
	deadline := time.Now().Add(c.retryFor)
	for pause := connectPauseMin; ; pause = min(2*pause, connectPauseMax) {
		conn, err := c.Connector.Connect(ctx)
		if err == nil || !isBusy(err) {
			return conn, err
		}
		wait := pause - time.Duration(rand.Int63n(int64(pause/2)+1)) //nolint:gosec // G404: only spreads the retries
		if time.Now().Add(wait).After(deadline) {
			return nil, err
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, errors.Join(ctx.Err(), err)
		case <-timer.C:
		}
	}
}

func isBusy(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == tooManyConnections || pgErr.Code == cannotConnectNow)
}
