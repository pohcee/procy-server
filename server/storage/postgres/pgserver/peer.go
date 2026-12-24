package pgserver

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	chserver "github.com/pohcee/procy-server/server"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/peer"
	pgclients "github.com/pohcee/procy-server/server/storage/postgres/clients"
	"github.com/pohcee/procy-server/server/storage/postgres/clientsessions"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// sweepInterval is how often clients stored as connected without a live session are marked disconnected (one node
// per tenant at a time).
const sweepInterval = 30 * time.Second

// processStart is when the process started, as its node's heartbeat reports it.
var processStart = time.Now()

// clusterProcess is the peer side of a Postgres node (chserver.PeerNode): the session tracker of a process with a
// client listener, the peer listener of a process that answers peer calls, the cluster dispatcher of a process that
// makes them, and the sweep of sessions whose node went away.
type clusterProcess struct {
	cfg        *chconfig.Config
	log        *logger.Logger
	coord      cluster.Coordinator
	clients    *pgclients.Store
	registry   *clientsessions.Store
	tracker    *peer.Tracker
	dispatcher *peer.Dispatcher
	auth       *peer.Auth
	client     *peer.Client
	// held passes the held checks of this process's devices to api processes (a process with a client listener);
	// heldChecker is this process's own (one that serves the API), which it offers the device processes
	held        *peer.HeldHub
	heldChecker dispatch.HeldChecker

	server *peer.Server
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

var _ chserver.PeerNode = (*clusterProcess)(nil)

// peerAuth returns the peer authentication of [cluster], checking that this process's certificate is for its node
// and carries the roles its storage role needs.
func peerAuth(cfg *chconfig.Config) (*peer.Auth, error) {
	cl := cfg.Cluster
	if cl.PeerSecretFile != "" {
		return peer.NewInsecureSecretAuth(cl.PeerSecret), nil
	}
	auth, err := peer.NewTLSAuth(cl.TrustDomain, cl.CAFile, cl.CertFile, cl.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("[cluster]: %w", err)
	}
	id, err := auth.Identity()
	if err != nil {
		return nil, fmt.Errorf("[cluster] cert_file: %w", err)
	}
	if id.NodeID != cl.NodeID {
		return nil, fmt.Errorf("[cluster] cert_file is for node %q, but node_id is %q", id.NodeID, cl.NodeID)
	}
	var need []peer.Role
	if cfg.Storage.Role != chconfig.StorageRoleDevice {
		need = append(need, peer.RoleAPI)
	}
	if cfg.Storage.Role != chconfig.StorageRoleAPI {
		need = append(need, peer.RoleDevice)
	}
	for _, r := range need {
		if !id.Roles[r] {
			return nil, fmt.Errorf("[cluster] cert_file has no %q role, which [storage] role = %q needs", r, cfg.Storage.Role)
		}
	}
	return auth, nil
}

// newClusterProcess sets up opts for the cluster: the session registry for a process with a client listener and,
// with peer calls on, the cluster dispatcher (several client listener nodes can then share the database, and api
// processes claim scheduled runs, since they reach every client).
func newClusterProcess(cfg *chconfig.Config, db *sqlx.DB, coord cluster.Coordinator, opts *chserver.ServerOpts) (*clusterProcess, error) {
	registry := clientsessions.New(db)
	p := &clusterProcess{
		cfg:     cfg,
		log:     logger.NewLogger("cluster-peer", cfg.Logging.LogOutput, cfg.Logging.LogLevel),
		coord:   coord,
		clients: pgclients.New(db, nil), registry: registry,
	}
	hasListener := cfg.Storage.Role != chconfig.StorageRoleAPI
	if hasListener {
		p.tracker = peer.NewTracker(registry, peer.NodeInfo{
			NodeID: cfg.Cluster.NodeID, Region: cfg.Cluster.Region, PeerAddress: cfg.Cluster.PeerAddress,
			Version: chshare.BuildVersion, Roles: []string{cfg.Storage.Role}, StartedAt: processStart,
		}, 0, 0, p.log.Fork("sessions"))
		opts.ClientSessions = p.tracker
	}
	if !cfg.Cluster.PeerEnabled() {
		return p, nil
	}
	auth, err := peerAuth(cfg)
	if err != nil {
		return nil, err
	}
	p.auth = auth
	client := peer.NewClient(auth)
	p.client = client
	if hasListener && resumeOn(cfg) {
		p.held = peer.NewHeldHub()
		if cfg.Storage.Role == chconfig.StorageRoleDevice {
			opts.HeldChecker = p.held // the device process can't run the checks itself (its database role)
		}
	}
	if cfg.Storage.Role != chconfig.StorageRoleDevice {
		p.dispatcher = peer.NewDispatcher(registry, client, cfg.Cluster.NodeID, p.log.Fork("dispatch"))
		opts.Dispatcher = p.dispatcher
	}
	opts.TunnelHostInTunnels = hasListener
	p.addDoors(db, opts, client)
	return p, nil
}

// addDoors lets the doors service of opts reach the other nodes, with [doors] enabled: the exit clients connected to
// them from a process with a client listener, the nodes of the entry clients from one that serves the API.
func (p *clusterProcess) addDoors(db *sqlx.DB, opts *chserver.ServerOpts, client *peer.Client) {
	if !p.cfg.Doors.Enabled {
		return
	}
	if opts.Doors == nil {
		opts.Doors = &chserver.DoorsOpts{}
	}
	node := p.cfg.Cluster.NodeID
	if p.cfg.Storage.Role != chconfig.StorageRoleDevice {
		holds := node
		if p.cfg.Storage.Role == chconfig.StorageRoleAPI {
			holds = "" // the devices of its node are connected to another process, which has the same node ID
		}
		opts.Doors.Cluster = peer.NewDoorsCluster(p.registry, client, holds, p.log.Fork("doors"))
	}
	switch p.cfg.Storage.Role {
	case chconfig.StorageRoleDevice:
		opts.Doors.Remote = peer.NewDoorOpener(clientsessions.NewDeviceLocator(db), client, node)
	case chconfig.StorageRoleAPI: // no entry clients here
	default:
		opts.Doors.Remote = peer.NewDoorOpener(p.registry, client, node)
	}
}

func (p *clusterProcess) Bind(b chserver.PeerBinding) error {
	if p.dispatcher != nil {
		repo := b.Clients.GetRepo()
		p.dispatcher.Bind(peer.Binding{
			Local:             b.Local,
			HasClientListener: b.HasClientListener,
			UIJobStreams:      b.UIJobStreams,
			JobsDone:          b.JobsDone,
			Jobs:              b.Jobs,
			// the change feed brings the tunnels too; refreshing at once answers the next request right
			Refresh: repo.Refresh,
			JustConnected: func(ctx context.Context, clientID string) bool {
				c, err := repo.GetByID(ctx, clientID)
				return err == nil && c != nil && justConnected(ctx, c, p.registry)
			},
		})
	}
	p.heldChecker = b.HeldChecker
	if p.auth != nil && b.HasClientListener {
		s, err := peer.NewServer(peer.ServerOptions{
			Auth:         p.auth,
			Local:        b.Local,
			UIJobStreams: b.UIJobStreams,
			UploadDir:    filepath.Join(p.cfg.GetUploadDir(), "peer"),
			// the api process applied [api] max_filepush_size already; the same bound here
			MaxUploadBytes: p.cfg.API.MaxFilePushSize,
			Doors:          b.Doors,
			Held:           p.held,
			Log:            p.log.Fork("listener"),
		})
		if err != nil {
			return err
		}
		p.server = s
	}
	return nil
}

// renewals is the part of the session registry justConnected uses.
type renewals interface {
	SinceRenewal(ctx context.Context, clientID string, lease time.Duration) (ago time.Duration, found bool, err error)
}

// justConnected reports whether c, which can't be reached now, was connected until a moment ago. The
// registry isn't asked about clients that are long offline, so a run on many of them stays fast.
func justConnected(ctx context.Context, c *clientdata.Client, r renewals) bool {
	if !c.IsConnected() && !c.DisconnectedWithin(dispatch.RecentlyConnected) {
		return false
	}
	// No session: it ended just now; if c is still shown connected, the news is on its way. A session: its node
	// stopped without ending it, some time after it last renewed it. That may be longer ago than c shows: the sweep
	// marks such a client disconnected as of the time of the sweep.
	ago, found, err := r.SinceRenewal(ctx, c.GetID(), peer.DefaultSessionLease)
	return err != nil || !found || ago < dispatch.RecentlyConnected+peer.DefaultRenewInterval
}

func (p *clusterProcess) Start(ctx context.Context) error {
	if p.server != nil {
		if err := p.server.Start(p.cfg.Cluster.PeerListenAddress()); err != nil {
			return err
		}
	}
	ctx, p.cancel = context.WithCancel(ctx)
	if p.tracker != nil {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			p.tracker.Run(ctx)
		}()
	}
	if p.heldChecker != nil && p.client != nil && resumeOn(p.cfg) {
		skip := "" // an api process: its node's devices are in another process
		if p.cfg.Storage.Role != chconfig.StorageRoleAPI {
			skip = p.cfg.Cluster.NodeID // checked in this process
		}
		sub := peer.NewHeldSubscriber(p.registry, p.client, p.heldChecker, skip, p.log.Fork("held"))
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			sub.Run(ctx)
		}()
	}
	// only with peer calls: without them (phase 2) one listener node owns the connection state, and nodes of an
	// earlier release record no sessions, so a rolling upgrade must not mark their clients disconnected
	if p.cfg.Storage.Role != chconfig.StorageRoleDevice && p.cfg.Cluster.PeerEnabled() {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			p.sweep(ctx)
		}()
	}
	return nil
}

// PeerAddr is the address the peer listener listens on, "" without one.
func (p *clusterProcess) PeerAddr() string {
	if p.server == nil {
		return ""
	}
	return p.server.Addr()
}

func (p *clusterProcess) Close() error {
	if p.cancel != nil {
		p.cancel()
	}
	var err error
	if p.server != nil {
		err = p.server.Close()
	}
	p.wg.Wait()
	return err
}

// sweep marks the clients disconnected whose session ended without the node saying so (it stopped, or lost the
// database long enough for the lease to run out).
func (p *clusterProcess) sweep(ctx context.Context) {
	tick := time.NewTicker(sweepInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		tenants, err := p.coord.Tenants(ctx)
		if err != nil {
			p.log.Errorf("session sweep: %v", err)
			continue
		}
		for _, tid := range tenants {
			ok, err := p.coord.Lease(ctx, "client-session-sweep", tid, 2*sweepInterval)
			if err != nil || !ok {
				continue
			}
			n, err := p.clients.MarkLostSessionsDisconnected(tenant.WithID(ctx, tid))
			switch {
			case err != nil && !errors.Is(err, context.Canceled):
				p.log.Errorf("session sweep of tenant %s: %v", tid, err)
			case n > 0:
				p.log.Infof("tenant %s: %d clients without a live session marked disconnected", tid, n)
			}
		}
	}
}

// resumeOn: the process routes attachments of resumable connections ([connect] resume).
func resumeOn(cfg *chconfig.Config) bool {
	return cfg.Connect.Resume && !cfg.Connect.Disabled
}
