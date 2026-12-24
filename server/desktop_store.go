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
	// id is the store's ID (blobstore.ID), once it passed its check in a cluster.
	id string
	// Of a cluster, by the last check that answered (checkShared): the live nodes that publish another store's ID, and
	// whether this node records desktops. A check that fails changes neither: a database that doesn't answer for a while
	// doesn't turn recording off.
	others       []string
	refuse       bool
	shareErr     error
	shareChecked bool
	sharedAt     time.Time
}

// shareCheckEvery is how often a node of a cluster publishes its store's ID and compares it with the other nodes': a
// node added later may not share the store. GET /recordings/settings and new desktops go by the last answer.
var shareCheckEvery = time.Minute

// storesFresh is how long a published ID counts: a node that stopped publishing (stopped, or replaced by a release or
// a configuration that records no desktops) counts for nothing after it.
func storesFresh() time.Duration { return 3 * shareCheckEvery }

// desktopStoreIDs publishes and lists the IDs of the stores the nodes of a cluster (Postgres) see.
type desktopStoreIDs interface {
	PublishDesktopStore(ctx context.Context, node, id string) error
	DesktopStores(ctx context.Context, fresh time.Duration) (map[string]string, error)
}

// Unshared returns the live nodes that keep their recordings in another store, by the last check that answered, and
// whether it answered lately. err is why the last check failed, if it did.
func (d *desktopStore) Unshared() ([]string, error, bool) { //nolint:revive // the error is a value asked for
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.others, d.shareErr, d.shareChecked && time.Since(d.sharedAt) < 2*shareCheckEvery
}

// alone is true if the last check that answered found that the nodes with this node's store aren't the ones that
// record: this node's store isn't the one most nodes see.
func (d *desktopStore) alone() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.refuse
}

// judgeStores decides whether node self, which sees the store own, records desktops, from the IDs the live nodes
// published (by node): the nodes with the ID most of them see record, and of a tie those with the smallest ID, so that
// exactly one side records. It also returns the nodes that see another store than own.
func judgeStores(self, own string, published map[string]string) (bool, []string) {
	count := map[string]int{own: 1}
	var others []string
	for n, id := range published {
		if n == self {
			continue
		}
		count[id]++
		if id != own {
			others = append(others, n)
		}
	}
	slices.Sort(others)
	best := own
	for id, c := range count {
		if c > count[best] || c == count[best] && id < best {
			best = id
		}
	}
	return best == own, others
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
			var id string
			if id, err = blobstore.ID(cctx, s); err == nil {
				al.desktopStore.mu.Lock()
				al.desktopStore.id = id
				al.desktopStore.mu.Unlock()
			}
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

// checkSharedEvery publishes, until ctx ends, the ID of this node's store, compares it with what the live nodes of
// the cluster publish, and logs a change.
func (al *APIListener) checkSharedEvery(ctx context.Context, where string) {
	t := time.NewTicker(shareCheckEvery)
	defer t.Stop()
	d := al.desktopStore
	for {
		before, _, _ := d.Unshared()
		refused := d.alone()
		al.checkShared(ctx)
		after, err, _ := d.Unshared()
		refuse := d.alone()
		switch {
		case err != nil && ctx.Err() == nil:
			al.Errorf("comparing the store of desktop recordings with the other servers' (the last answer stands): %v", err)
		case refuse && (!refused || !slices.Equal(before, after)):
			al.Errorf("DESKTOPS ARE NOT RECORDED ON THIS SERVER, and those whose recording is required are not opened "+
				"here: it keeps desktop recordings in %s, and more of the servers keep them in another store, or as many "+
				"and the choice falls on theirs: %s. Make this server use their store.", where, strings.Join(after, ", "))
		case len(after) > 0 && (refused || !slices.Equal(before, after)):
			al.Errorf("These servers keep desktop recordings in another store than %s, as this one does: %s. They don't "+
				"record desktops until that is fixed; this one does.", where, strings.Join(after, ", "))
		case len(after) == 0 && (len(before) > 0 || refused):
			al.Infof("the servers share the store of desktop recordings in %s again", where)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// checkShared publishes once the ID of this node's store and compares it with the live nodes'. A failure keeps the
// last answer.
func (al *APIListener) checkShared(ctx context.Context) {
	ids, ok := al.accessRequestsVersionCheck.(desktopStoreIDs)
	d := al.desktopStore
	if !ok || d == nil {
		return
	}
	d.mu.Lock()
	own := d.id
	d.mu.Unlock()
	if own == "" {
		return
	}
	self := al.config.Cluster.NodeID
	err := ids.PublishDesktopStore(ctx, self, own)
	var published map[string]string
	if err == nil {
		published, err = ids.DesktopStores(ctx, storesFresh())
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.shareErr = err
	if err != nil {
		return
	}
	records, others := judgeStores(self, own, published)
	d.others, d.refuse, d.shareChecked, d.sharedAt = others, !records, true, time.Now()
}
