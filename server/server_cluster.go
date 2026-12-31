package chserver

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/api/jobs/schedule"
	"github.com/pohcee/procy-server/server/api/session"
	"github.com/pohcee/procy-server/server/cluster"
	notificationsSQLite "github.com/pohcee/procy-server/server/notifications/repository/sqlite"
	"github.com/pohcee/procy-server/server/vault"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// newScheduleManager returns the schedule manager. Standalone it holds the schedules of ctx's tenant, as always. In
// a cluster it holds the schedules of every active tenant, every node runs them, and each run is claimed first so it
// starts on one node only.
func newScheduleManager(ctx context.Context, c cluster.Coordinator, log *logger.Logger, p schedule.Provider, runner schedule.JobRunner, timeoutSec int) (*schedule.Manager, error) {
	if !c.Clustered() {
		return schedule.New(ctx, log, p, runner, timeoutSec)
	}
	m := schedule.NewManager(ctx, runner, p, log, timeoutSec)
	m.SetClaimer(c)
	tenants, err := c.Tenants(ctx)
	if err != nil {
		m.Stop()
		return nil, err
	}
	for _, tid := range tenants {
		if err := m.Load(tenant.WithID(ctx, tid)); err != nil {
			m.Stop()
			return nil, err
		}
	}
	return m, nil
}

// runClusterNotificationsCleanup deletes old notifications of every tenant on one node at a time. Standalone the
// API listener's cleaner does it.
func (s *Server) runClusterNotificationsCleanup(ctx context.Context) {
	if !s.cluster.Clustered() {
		return
	}
	cleanable, ok := s.repos.Notifications.(notificationsSQLite.Cleanable)
	if !ok {
		return
	}
	keep := s.config.Notifications.LogStorageDuration
	task := taskFunc(func(ctx context.Context) error {
		return cleanable.DeleteBefore(ctx, time.Now().Add(-keep).UTC())
	})
	go runPeriodic(ctx, s.cluster, s.Logger.Fork("notifications cleaner"), "notifications-cleanup", task, s.config.Notifications.CleanupInterval)
}

// cacheWatcher keeps what this node caches in step with the changes every node makes (the change feed). A refresh
// that fails is tried again (refreshFailedAgain): the feed doesn't report the change a second time.
type cacheWatcher struct {
	log       *logger.Logger
	cluster   cluster.Coordinator
	clients   clientRefresher
	sessions  *session.Cache
	schedules scheduleReloader
	vaultKeys vault.KeyProvider
	// afterClients is told of clients that were refreshed after their change was passed on: it saw the older state
	afterClients cluster.Watcher

	failed     failedRefreshes
	startAgain sync.Once
}

// clientRefresher is the cache of clients (clients.ClientRepository).
type clientRefresher interface {
	Refresh(ctx context.Context, id string) error
	Reload(ctx context.Context) error
}

// scheduleReloader holds the running schedules (schedule.Manager).
type scheduleReloader interface {
	Reload(ctx context.Context, id string) error
	Load(ctx context.Context) error
}

// keyForgetter is a vault key provider that caches keys (vaultkms.Provider).
type keyForgetter interface {
	Forget(tid tenant.ID)
	ForgetAll()
}

// watchCluster registers the server's caches with the cluster. Standalone it does nothing.
func (s *Server) watchCluster() {
	if !s.cluster.Clustered() {
		return
	}
	w := &cacheWatcher{
		log:       s.Logger.Fork("cluster"),
		cluster:   s.cluster,
		vaultKeys: s.vaultKeys,
	}
	if repo := s.clientService.GetRepo(); repo != nil {
		w.clients = repo
	}
	if s.scheduleManager != nil {
		w.schedules = s.scheduleManager
	}
	if s.apiListener != nil {
		w.sessions = s.apiListener.apiSessions
	}
	services := s.settingsServices()
	if len(services) > 0 {
		w.afterClients = services
	}
	s.cluster.Watch(w)
	if s.publicPortsWatcher != nil {
		s.cluster.Watch(s.publicPortsWatcher)
	}
	if s.accessNoter != nil {
		s.cluster.Watch(s.accessNoter)
	}
	if len(services) > 0 {
		s.cluster.Watch(services) // after w: they read the clients w refreshed
	}
}

// watchers are several, told one after the other.
type watchers []cluster.Watcher

func (ws watchers) OnChanges(ctx context.Context, changes []cluster.Change) {
	for _, w := range ws {
		w.OnChanges(ctx, changes)
	}
}

func (ws watchers) OnReset(ctx context.Context) {
	for _, w := range ws {
		w.OnReset(ctx)
	}
}

// ordered returns changes with each (tenant, entity, key) once (the watcher re-reads the database, so the last of
// several is as good as all), session revocations first.
func ordered(changes []cluster.Change) []cluster.Change {
	type key struct{ tenant, entity, key string }
	seen := make(map[key]bool, len(changes))
	sessions := []cluster.Change{}
	rest := make([]cluster.Change, 0, len(changes))
	for i := len(changes) - 1; i >= 0; i-- {
		c := changes[i]
		k := key{string(c.Tenant), c.Entity, c.Key}
		if seen[k] {
			continue
		}
		seen[k] = true
		if c.Entity == cluster.EntityAPISessions {
			sessions = append(sessions, c)
		} else {
			rest = append(rest, c)
		}
	}
	reverse(sessions)
	reverse(rest)
	return append(sessions, rest...)
}

func reverse(cs []cluster.Change) {
	for i, j := 0, len(cs)-1; i < j; i, j = i+1, j-1 {
		cs[i], cs[j] = cs[j], cs[i]
	}
}

func (w *cacheWatcher) OnChanges(ctx context.Context, changes []cluster.Change) {
	failing := false
	for _, c := range ordered(changes) {
		switch c.Entity {
		case cluster.EntityClients, cluster.EntitySchedules:
			k := refreshKey{entity: c.Entity, tenant: c.Tenant, key: c.Key}
			w.failed.changed(k)
			if failing {
				// the database may be away: don't make the feed (session revocations) wait for every one
				w.again(ctx, k, 0)
				continue
			}
			if err := w.refresh(ctx, k); err != nil {
				failing = true
				w.log.Errorf("change of %s %q in tenant %s: %v; trying again", c.Entity, c.Key, c.Tenant, err)
				w.again(ctx, k, 1)
			}
		case cluster.EntityAPISessions:
			if c.Op != cluster.OpDelete || w.sessions == nil {
				continue
			}
			id, err := strconv.ParseInt(c.Key, 10, 64)
			if err != nil {
				w.log.Errorf("change of %s %q in tenant %s: %v", c.Entity, c.Key, c.Tenant, err)
				continue
			}
			w.sessions.Forget(c.Tenant, id)
		case cluster.EntityVaultWrappedKeys:
			if f, ok := w.vaultKeys.(keyForgetter); ok {
				f.Forget(c.Tenant)
			}
		}
	}
}

func (w *cacheWatcher) OnReset(ctx context.Context) {
	if w.sessions != nil {
		w.sessions.ForgetAll()
	}
	if f, ok := w.vaultKeys.(keyForgetter); ok {
		f.ForgetAll()
	}
	for _, entity := range []string{cluster.EntityClients, cluster.EntitySchedules} {
		all := refreshKey{entity: entity}
		w.failed.changed(all)
		if err := w.refresh(ctx, all); err != nil {
			w.log.Errorf("reload %s: %v; trying again", entity, err)
			w.again(ctx, all, 1)
		}
	}
}

// reloadSchedules loads the schedules of every active tenant; a tenant whose schedules can't be loaded is tried again
// on its own.
func (w *cacheWatcher) reloadSchedules(ctx context.Context) error {
	tenants, err := w.cluster.Tenants(ctx)
	if err != nil {
		return err
	}
	for _, tid := range tenants {
		k := refreshKey{entity: cluster.EntitySchedules, tenant: tid}
		if err := w.refresh(ctx, k); err != nil {
			w.log.Errorf("reload schedules of tenant %s: %v; trying again", tid, err)
			w.again(ctx, k, 1)
		}
	}
	return nil
}
