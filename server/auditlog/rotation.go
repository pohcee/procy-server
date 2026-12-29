package auditlog

import (
	"context"
	"database/sql"
	"os"
	"path"
	"sync"
	"time"

	"github.com/pohcee/procy-server/db/sqlite"

	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/query"
)

const (
	sqliteFilename  = "auditlog.db"
	rotatedFilename = "auditlog.2006-01-02.db"
)

type RotationProvider struct {
	ctx               context.Context
	loopDone          chan struct{}
	logger            *logger.Logger
	period            time.Duration
	ticker            *time.Ticker
	dataDir           string
	dataSourceOptions sqlite.DataSourceOptions

	mtx    sync.RWMutex
	sqlite *SQLiteProvider
}

var _ Provider = (*RotationProvider)(nil)

// NewRotationProvider opens (and migrates) auditlog.db in dataDir and rotates it every period, until ctx is done or
// Close. Every file it opens or creates is migrated to the latest version.
func NewRotationProvider(ctx context.Context, l *logger.Logger, period time.Duration, dataDir string, dataSourceOptions sqlite.DataSourceOptions) (*RotationProvider, error) {
	sqlite, err := openSQLiteProvider(dataDir, dataSourceOptions)
	if err != nil {
		return nil, err
	}

	r := &RotationProvider{
		ctx:      ctx,
		loopDone: make(chan struct{}),
		logger:   l,
		period:   period,
		dataDir:  dataDir,
		// reopening after a rotation uses the same options as the first open
		dataSourceOptions: dataSourceOptions,
		sqlite:            sqlite,
		ticker:            time.NewTicker(period),
	}
	err = r.rotateIfNeeded(ctx)
	if err != nil {
		r.ticker.Stop()
		// a failed rotation may have closed the file already or left none open
		if r.sqlite != nil {
			_ = r.sqlite.Close()
		}
		return nil, err
	}

	go r.rotationLoop()

	return r, nil
}

func (r *RotationProvider) rotationLoop() {
	defer close(r.loopDone)
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-r.ticker.C:
			err := r.rotate()
			if err != nil {
				r.logger.Errorf("Could not rotate auditlog: %v", err)
			}
		}
	}
}

func (r *RotationProvider) rotate() error {
	r.mtx.Lock()
	defer r.mtx.Unlock()

	err := r.sqlite.Close()
	if err != nil {
		return err
	}

	sqliteFn := path.Join(r.dataDir, sqliteFilename)
	rotatedFn := path.Join(r.dataDir, time.Now().Format(rotatedFilename))
	err = os.Rename(sqliteFn, rotatedFn)
	if err != nil {
		return err
	}

	r.sqlite, err = openSQLiteProvider(r.dataDir, r.dataSourceOptions)
	if err != nil {
		return err
	}

	return nil
}

func (r *RotationProvider) rotateIfNeeded(ctx context.Context) error {
	oldest, err := r.sqlite.OldestTimestamp(ctx)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}

	if time.Since(oldest) > r.period {
		return r.rotate()
	}

	return nil
}

func (r *RotationProvider) Save(ctx context.Context, e *Entry) error {
	r.mtx.RLock()
	defer r.mtx.RUnlock()
	return r.sqlite.Save(ctx, e)
}
func (r *RotationProvider) List(ctx context.Context, l *query.ListOptions) ([]*Entry, error) {
	r.mtx.RLock()
	defer r.mtx.RUnlock()
	return r.sqlite.List(ctx, l)
}
func (r *RotationProvider) Count(ctx context.Context, l *query.ListOptions) (int, error) {
	r.mtx.RLock()
	defer r.mtx.RUnlock()
	return r.sqlite.Count(ctx, l)
}
func (r *RotationProvider) Values(ctx context.Context, username string) (Values, error) {
	r.mtx.RLock()
	defer r.mtx.RUnlock()
	return r.sqlite.Values(ctx, username)
}
func (r *RotationProvider) Close() error {
	r.mtx.Lock()
	defer r.mtx.Unlock()
	r.ticker.Stop()
	return r.sqlite.Close()
}
