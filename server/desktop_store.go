package chserver

import (
	"context"
	"slices"
	"strings"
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
	// Of a cluster, by the last check that the live nodes keep their desktop recordings here (checkShared): those that
	// don't, or why it failed. shareChecked is false before the first.
	unshared     []string
	live         int
	shareErr     error
	shareChecked bool
	sharedAt     time.Time
}

// shareCheckEvery is how often a node of a cluster checks that the live nodes keep desktop recordings in its store:
// a node added later may not. GET /recordings/settings and new desktops go by the last answer.
var shareCheckEvery = time.Minute

// Unshared returns the live nodes that keep their recordings somewhere else, by the last check, and whether there was
// one lately.
func (d *desktopStore) Unshared() ([]string, error, bool) { //nolint:revive // the error is a value asked for
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.unshared, d.shareErr, d.shareChecked && time.Since(d.sharedAt) < 2*shareCheckEvery
}

// alone is true if this node shares its store with half of the live nodes or fewer: it is the one that keeps its
// recordings elsewhere, or that can't be told.
func (d *desktopStore) alone() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.shareChecked && d.shareErr == nil && len(d.unshared) > 0 && 2*len(d.unshared) >= d.live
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
			if cluster {
				al.checkSharedEvery(ctx, where)
			}
		}
	}()
}

// checkSharedEvery checks, until ctx ends, that the live nodes of the cluster keep desktop recordings in this node's
// store, and logs a change.
func (al *APIListener) checkSharedEvery(ctx context.Context, where string) {
	t := time.NewTicker(shareCheckEvery)
	defer t.Stop()
	for {
		before, _, _ := al.desktopStore.Unshared()
		al.checkShared(ctx)
		after, err, _ := al.desktopStore.Unshared()
		switch {
		case err != nil && ctx.Err() == nil:
			al.Errorf("checking that the servers share the store of desktop recordings: %v", err)
		case len(after) > 0 && !slices.Equal(before, after):
			what := "Desktops are recorded here, and not on those."
			if al.desktopStore.alone() {
				what = "DESKTOPS ARE NOT RECORDED ON THIS SERVER until it is fixed, and those whose recording is " +
					"required are not opened here."
			}
			al.Errorf("These servers don't keep desktop recordings in %s, as this one does: %s. %s", where,
				strings.Join(after, ", "), what)
		case len(after) == 0 && len(before) > 0:
			al.Infof("the servers share the store of desktop recordings in %s again", where)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// checkShared checks once that the live nodes keep desktop recordings in this node's store.
func (al *APIListener) checkShared(ctx context.Context) {
	lister, ok := al.accessRequestsVersionCheck.(liveAPINodes)
	if !ok {
		return
	}
	nodes, err := lister.LiveAPINodes(ctx)
	var unshared []string
	if err == nil {
		unshared, err = blobstore.Unshared(ctx, al.desktopStore.store, nodes)
	}
	d := al.desktopStore
	d.mu.Lock()
	defer d.mu.Unlock()
	d.unshared, d.live, d.shareErr, d.shareChecked, d.sharedAt = unshared, len(nodes), err, true, time.Now()
}
