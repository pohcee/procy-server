package chserver

import (
	"context"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/recordings/blobstore"
)

// desktopStore is where desktop recordings will be kept ([recordings] desktop_store), and whether it passed its check.
type desktopStore struct {
	store blobstore.Store
	mu    sync.Mutex
	// problem is why the store can't be used; nil: it passed its check, or the check is still running.
	problem error
	checked bool
}

// Problem returns why the store can't be used, and false while it is being checked.
func (d *desktopStore) Problem() (error, bool) { //nolint:revive // the error is the value asked for
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.problem, d.checked
}

func (d *desktopStore) setProblem(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.problem, d.checked = err, true
}

// desktopStoreCheckTimeout bounds the check at start, retries included.
const desktopStoreCheckTimeout = 3 * time.Minute

// initDesktopStore opens the store of desktop recordings if remote desktops run here and one is configured, and checks
// in the background that it can be written, read and deleted. Desktops are recorded only once it passed.
func (al *APIListener) initDesktopStore(ctx context.Context) {
	c := al.config.Recordings
	if al.guacd == nil || c.DesktopStore == chconfig.DesktopStoreNone || c.DesktopStore == "" {
		return
	}
	where := c.DesktopDirectory
	if c.DesktopStore == chconfig.DesktopStoreGCS {
		where = "bucket " + c.DesktopBucket
	}
	s, err := blobstore.Open(c.DesktopStore, c.DesktopDirectory, c.DesktopBucket)
	al.desktopStore = &desktopStore{store: s}
	if err != nil {
		al.desktopStore.setProblem(err)
		al.Errorf("DESKTOP RECORDINGS CAN'T BE STORED in %s: %v. Desktops can't be recorded on this server.", where, err)
		return
	}
	al.initDesktopRecordings()
	cluster := al.config.Storage.IsPostgres()
	if cluster && c.DesktopStore == chconfig.DesktopStoreDirectory {
		al.Infof("desktop recordings are kept in %s: every node must use this same shared directory", where)
	}
	go func() {
		cctx, cancel := context.WithTimeout(ctx, desktopStoreCheckTimeout)
		defer cancel()
		err := blobstore.Check(cctx, s)
		if err == nil && cluster {
			err = blobstore.Announce(cctx, s, al.config.Cluster.NodeID, time.Now())
		}
		al.desktopStore.setProblem(err)
		switch {
		case err != nil && ctx.Err() == nil:
			al.Errorf("DESKTOP RECORDINGS CAN'T BE STORED in %s: %v. Desktops can't be recorded on this server until "+
				"it is fixed and the server restarted.", where, err)
		case err == nil:
			al.Debugf("the store of desktop recordings in %s passed its check", where)
		}
	}()
}
