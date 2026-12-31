package chserver

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"runtime"
	"time"

	"go.etcd.io/bbolt"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sync/errgroup"

	rportplus "github.com/pohcee/procy-server/plus"
	alertingcap "github.com/pohcee/procy-server/plus/capabilities/alerting"
	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/acme"
	"github.com/pohcee/procy-server/server/api/jobs"
	"github.com/pohcee/procy-server/server/api/jobs/schedule"
	"github.com/pohcee/procy-server/server/api/session"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/billing"
	"github.com/pohcee/procy-server/server/caddy"
	servercaps "github.com/pohcee/procy-server/server/capabilities"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/clients/targeting"
	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/jobrunner"
	"github.com/pohcee/procy-server/server/languages"
	"github.com/pohcee/procy-server/server/library"
	"github.com/pohcee/procy-server/server/membership"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/monitoring"
	"github.com/pohcee/procy-server/server/notifications"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/operatoraccess"
	"github.com/pohcee/procy-server/server/ports"
	"github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/scheduler"
	"github.com/pohcee/procy-server/server/signup"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/server/vault"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/capabilities"
	"github.com/pohcee/procy-server/share/files"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
	"github.com/pohcee/procy-server/share/ws"
)

const (
	cleanupMeasurementsInterval  = time.Minute * 2
	cleanupAPISessionsInterval   = time.Hour
	cleanupJobsInterval          = time.Hour
	pruneLibraryVersionsInterval = 24 * time.Hour
	LogNumGoRoutinesInterval     = time.Minute * 2

	DefaultMaxClientDBConnections = 50

	// warning: do not increase this value without careful testing. bbolt doesn't seem to like too many concurrent
	// read/write workers.
	maxAlertingWorkers = 2
)

// Server represents a rport service
type Server struct {
	*logger.Logger
	clientListener      *ClientListener
	apiListener         *APIListener
	config              *chconfig.Config
	clientService       clients.ClientService
	clientAuthProvider  clientsauth.Provider
	jobProvider         JobProvider
	clientGroupProvider cgroups.ClientGroupProvider
	monitoringService   monitoring.Service
	// repos is the storage of every domain; storageClosers close the SQLite files no repository closes.
	repos           *Repositories
	storageClosers  []func() error
	uiJobWebSockets ws.WebSocketCache // used to push job result to UI
	fileGrants      *dispatch.FileGrants
	// dispatcher does all work on clients (ServerOpts.Dispatcher, or the local one)
	dispatcher dispatch.Dispatcher
	// localDispatcher works on the clients connected to this process
	localDispatcher dispatch.Dispatcher
	// peer is ServerOpts.Peer
	peer            PeerNode
	jobsDoneChannel *jobrunner.DoneChannels // used for sequential command execution to know when command is finished
	jobRunner       *jobrunner.Runner
	libraryManager  *library.Manager
	libraryLog      *logger.Logger
	// builtinsSynced are the tenants whose built-in library entries were synced at start (in a cluster)
	builtinsSynced  map[tenant.ID]bool
	auditLog        *auditlog.AuditLog
	capabilities    *models.Capabilities
	scheduleManager *schedule.Manager
	filesAPI        files.FileAPI
	plusManager     rportplus.Manager
	caddyServer     *caddy.Server
	acme            *acme.Acme
	alertingService alertingcap.Service
	monitoringQueue monitoring.MeasurementSaver
	// meter counts the usage (ServerOpts.Metering); nil: off
	meter *metering.Meter
	// enforcer applies the transfer policies (ServerOpts.Billing); nil: off
	enforcer *billing.Enforcer
	// billingOpts is ServerOpts.Billing
	billingOpts *BillingOpts
	// capabilitiesOverride is ServerOpts.Capabilities; nil reports the computed capabilities.
	capabilitiesOverride func(servercaps.Capabilities) servercaps.Capabilities
	// vaultKeys is ServerOpts.VaultKeys; nil uses the vault passphrase.
	vaultKeys vault.KeyProvider
	// cluster is ServerOpts.Cluster, or cluster.Standalone.
	cluster cluster.Coordinator
	// signup is ServerOpts.Signup; nil: off
	signup *signup.Service
	// activity records the connections to this server's tunnels; nil: off
	activity *tunnelactivity.Recorder
	// activityStore is tunnel_activity.db when the server opened it (standalone)
	activityStore *tunnelactivity.SQLiteStore
	// doors serves tunnels between devices ([doors] enabled); nil: off
	doors *doors.Service
	// peerDoors is doors as other nodes of the cluster call it; nil: off, or no client listener
	peerDoors doors.Node
	// cloudStorage sends devices their cloud storage settings ([cloud_storage] enabled, a process with the vault and
	// the store); nil: off here. storageEvents passes the client listener's events to it once it is made.
	cloudStorage  *cloudstorage.Service
	storageEvents *storageEvents
	// settingsEvents passes the client listener's connects to the device profiles service once it is made
	settingsEvents *settingsEvents
	// portUse records which public ports this server's tunnels open and use (with the tunnel activity); nil: off
	portUse *portuse.Counter
	// publicPorts closes, on this process, what an organization's public ports no longer allow (setupPublicPorts);
	// nil: the setting isn't enforced (every organization open)
	publicPorts *publicports.ProcessEnforcer
	// publicPortsWatcher applies the setting's changes of every node (a cluster); nil standalone
	publicPortsWatcher *publicports.Watcher
	// accessNoter records the memberships of devices at their connect, off the connect's path; nil without access
	// requests
	accessNoter *accessrequests.Noter
	// accessRequestsSweepEvery is how often the access requests sweep runs (ServerOpts.AccessRequestsSweepEvery)
	accessRequestsSweepEvery time.Duration
}

type ServerOpts struct {
	FilesAPI    files.FileAPI
	PlusManager rportplus.Manager
	// Repositories, when set, replaces the storage of the domains whose field is set; nil fields (or a nil
	// Repositories) get the SQLite implementation in the data directory.
	Repositories *Repositories
	// SkipMigrations opens the SQLite files without migrating them and refuses to start unless every one is at the
	// latest version (run "rportd migrate" first). Files the server creates while running (the vault on init, the
	// audit log after a rotation) are migrated regardless.
	SkipMigrations bool
	// Dispatcher, when set, does the work on clients (commands, scripts, tunnels, uploads) instead of
	// dispatch.Local, which uses the connections of the clients connected to this server.
	Dispatcher dispatch.Dispatcher
	// HeldChecker, when set, checks the streams devices of this process hold detached (a device process: the peer
	// node's hub, which asks api processes). Else a process that serves the API checks them itself.
	HeldChecker dispatch.HeldChecker
	// Capabilities, when set, adjusts the capabilities reported by GET /api/v1/status.
	// It receives the capabilities computed from the config and returns the ones to report.
	Capabilities func(servercaps.Capabilities) servercaps.Capabilities
	// TenantResolver, when set, resolves the tenant of each API request before authentication
	// (#34); nil means tenant.DefaultResolver (every request belongs to the default tenant). It must
	// not trust unauthenticated input beyond choosing which tenant's users and sessions
	// authentication runs against: authentication still has to succeed in that tenant.
	TenantResolver tenant.Resolver
	// DisableClientListener runs an API-only server: the client listener is not built or started
	// and the client connection status check does not run. Everything else (the API, the client
	// service, the job runner) is built as usual.
	DisableClientListener bool
	// VaultKeys, when set, gives the key that encrypts the vault values of each tenant instead of the passphrase an
	// admin gives through the API (#34). The vault then needs no initialisation, init, unlock and lock answer 409,
	// and GET /api/v1/status reports the vault_passphrase capability as false.
	VaultKeys vault.KeyProvider
	// Operator, when set, serves the platform operator API (/api/v1/operator) to the administrators of the system
	// tenant (Postgres nodes). Nil: no operator API, as on standalone servers.
	Operator operator.Service
	// Memberships, when set, lets a login belong to several organizations (Postgres nodes): the login response
	// lists them, GET /me/organizations and POST /me/organization (switch) and POST /organization/members
	// (invite) exist. Nil: one organization per login and none of these routes, as on standalone servers.
	Memberships membership.Service
	// OperatorAccess, when set (Postgres nodes), sends the notices that tell an organization's administrators of a
	// platform operator who gained access to it, and marks the operators in its member list. Nil: none, as on
	// standalone servers (they have no operators).
	OperatorAccess operatoraccess.Backend
	// Cluster, when set, is how the server shares its database with other nodes: background work runs for every
	// active tenant on one node at a time, scheduled runs are claimed, and what the server caches follows the
	// changes other nodes make. nil means cluster.Standalone (the default tenant, everything runs here).
	Cluster cluster.Coordinator
	// ClientSessions, when set, records the client connections in the cluster's session registry.
	ClientSessions dispatch.Sessions
	// Peer, when set, runs the parts of a cluster process that pass work on clients between processes.
	Peer PeerNode
	// TunnelHostInTunnels sets [server] tunnel_host on each tunnel this server opens (tunnel_host), so that links
	// to a tunnel name the node holding it.
	TunnelHostInTunnels bool
	// Metering, when set, counts each tenant's usage (tunnel, upload and API bytes, jobs, connected devices) and
	// serves the usage API (Postgres with [metering] enabled). nil: no metering, as on standalone servers.
	Metering *MeteringOpts
	// Billing, when set, applies billing plans and limits (Postgres with [billing] enabled): tunnels are throttled
	// and new tunnels and uploads refused at an organization's hard transfer cap, and the billing API is served.
	// nil: no billing, as on standalone servers.
	Billing *BillingOpts
	// Doors, when set ([doors] enabled in a cluster), is how the doors service reads the doors without
	// Repositories.Doors, and reaches the other nodes. nil: one server, or no peer calls.
	Doors *DoorsOpts
	// CloudStorage, when set, brings the parts of cloud storage a node of a cluster has ([cloud_storage] enabled):
	// the device store of a device process, the Google client. nil: as one server.
	CloudStorage *CloudStorageOpts
	// DeviceTenants, when set, lets devices of every tenant connect: the client listener finds each device's tenant
	// from its client auth id and refuses devices of tenants that are not active or have reached their client limit
	// (#34). nil: devices belong to the default tenant.
	DeviceTenants DeviceTenants
	// Signup, when set, serves self-service signup, organization export and deletion (Postgres with [signup]
	// enabled) and runs its upkeep (expiring signups, deleting organizations whose hold ended) on one node at a time.
	// nil: none of it, as on standalone servers.
	Signup *signup.Service
	// SignInPolicies, when set (Postgres), stores the sign-in policy of memberships and organizations ([oidc]).
	SignInPolicies oidc.Policies
	// OrganizationLanguages, when set (Postgres), stores the organizations' default languages (the language of
	// emails to members who chose none). nil: none, as on standalone servers.
	OrganizationLanguages languages.Store
	// LoginRecorder, when set (Postgres), records when members last signed in (the operator console).
	LoginRecorder LoginRecorder
	// ClientMover, when set (Postgres), moves clients between organizations (POST /clients/{id}/move and the
	// operator route). nil: no such routes, as on standalone servers.
	ClientMover ClientMover
	// AccessRequestsNow and AccessRequestsSweepEvery, when set, replace the access requests' clock (time.Now) and
	// how often their sweep runs (accessRequestsSweepEvery): for tests of a cluster.
	AccessRequestsNow        func() time.Time
	AccessRequestsSweepEvery time.Duration
}

// NewServer creates and returns a new rport server
func NewServer(ctx context.Context, config *chconfig.Config, opts *ServerOpts) (_ *Server, err error) {
	// Standalone: everything the server starts belongs to the single, invisible default tenant.
	ctx = tenant.WithID(ctx, tenant.Default)

	// X-Forwarded-For is only believed from these proxies; see share.RemoteIP.
	chshare.SetTrustedProxies(config.API.ParsedTrustedProxies)

	s := &Server{
		Logger:          logger.NewLogger("server", config.Logging.LogOutput, config.Logging.LogLevel),
		config:          config,
		uiJobWebSockets: ws.NewWebSocketCache(),
		fileGrants:      dispatch.NewFileGrants(),
		jobsDoneChannel: jobrunner.NewDoneChannels(),

		accessRequestsSweepEvery: cmp.Or(opts.AccessRequestsSweepEvery, accessRequestsSweepEvery),
	}

	s.acme = acme.New(s.Logger.Fork("acme"), config.Server.DataDir, config.Server.AcmeHTTPPort)
	if config.Server.InternalTunnelProxyConfig.EnableAcme {
		s.acme.AddHost(config.Server.InternalTunnelProxyConfig.Host)
	}

	filesAPI := opts.FilesAPI
	s.plusManager = opts.PlusManager
	s.capabilitiesOverride = opts.Capabilities
	s.vaultKeys = opts.VaultKeys
	s.cluster = opts.Cluster
	s.signup = opts.Signup
	if s.cluster == nil {
		s.cluster = cluster.Standalone{}
	}

	if rportplus.IsPlusEnabled(config.PlusConfig) {
		licCap := s.plusManager.GetLicenseCapabilityEx()
		if licCap == nil {
			return nil, errors.New("failed to get license info capability from rport-plus")
		}

		licCap.SetLicenseInfoAvailableNotifier(s.HandlePlusLicenseInfoAvailable)

		alertingCap := s.plusManager.GetAlertingCapabilityEx()
		if alertingCap != nil {
			s.alertingService, err = s.StartPlusAlertingService(alertingCap, config.Server.DataDir)
			if err != nil {
				return nil, err
			}
			s.Infof("Alerting capability enabled")
		} else {
			s.Infof("Alerting capability not available")
		}
	}

	privateKey, err := initPrivateKey(config.Server.KeySeed)
	if err != nil {
		return nil, err
	}
	fingerprint := chshare.FingerprintKey(privateKey.PublicKey())
	s.Infof("Fingerprint %s", fingerprint)

	s.Infof("data directory path: %q", config.Server.DataDir)
	if config.Server.DataDir == "" {
		return nil, errors.New("data directory cannot be empty")
	}

	// create --data-dir path if not exist
	if makedirErr := filesAPI.MakeDirAll(config.Server.DataDir); makedirErr != nil {
		return nil, fmt.Errorf("failed to create data dir %q: %v", config.Server.DataDir, makedirErr)
	}

	// store fingerprint in file
	fingerprintFile := path.Join(config.Server.DataDir, "rportd-fingerprint.txt")
	if err := filesAPI.Write(fingerprintFile, fingerprint); err != nil {
		// juts log it and proceed
		s.Errorf("Failed to store fingerprint %q in file %q: %v", fingerprint, fingerprintFile, err)
	}

	repos, storage, err := openSQLiteRepositories(ctx, config, opts.Repositories, opts.SkipMigrations, s.Logger)
	if err != nil {
		return nil, err
	}
	// a later startup step failing closes what the storage opened (never the repositories that were given)
	defer func() {
		if err != nil {
			if closeErr := storage.closeAll(); closeErr != nil {
				s.Errorf("failed to close storage after failed startup: %v", closeErr)
			}
		}
	}()
	s.repos = repos
	s.storageClosers = storage.shutdown
	s.activityStore = storage.tunnelActivity

	s.jobProvider = repos.Jobs
	s.clientGroupProvider = repos.ClientGroups

	// even if monitoring disabled, always create the monitoring service to support queries of past data etc
	s.monitoringService = monitoring.NewService(repos.Monitoring, s.Logger.Fork("monitoring"))

	s.monitoringQueue = monitoring.NewMeasurementQueuing(ctx, s.Logger.Fork("measurements-queue"), s.monitoringService, 10000)

	s.clientService, err = clients.InitClientService(
		ctx,
		&s.config.Server.InternalTunnelProxyConfig,
		ports.NewPortDistributor(config.AllowedPorts()),
		repos.Clients,
		keepDisconnectedClients(config),
		s.Logger,
		s.acme,
	)
	if err != nil {
		return nil, err
	}

	if opts.Metering != nil {
		s.meter = s.newMeter(opts.Metering, !opts.DisableClientListener)
		if p, ok := s.clientService.(*clients.ClientServiceProvider); ok {
			p.SetMeter(s.meter)
		}
	}
	s.setupTunnelActivity(!opts.DisableClientListener)
	s.billingOpts = opts.Billing
	s.pauseSchedulesWhileReadOnly(opts.Billing)
	s.setupBilling(opts.Billing)
	if s.enforcer != nil {
		if p, ok := s.clientService.(*clients.ClientServiceProvider); ok {
			p.SetTunnelRates(s.enforcer)
		}
	}
	s.localDispatcher = s.newLocalDispatcher()
	s.dispatcher = opts.Dispatcher
	if s.dispatcher == nil {
		s.dispatcher = s.localDispatcher
	}
	if p, ok := s.clientService.(*clients.ClientServiceProvider); ok && opts.TunnelHostInTunnels {
		p.SetTunnelHostInTunnels(true)
	}

	if rportplus.IsPlusEnabled(config.PlusConfig) {
		licCapEx := s.plusManager.GetLicenseCapabilityEx()
		s.clientService.SetPlusLicenseInfoCap(licCapEx)
		s.clientService.SetPlusAlertingServiceCap(s.alertingService)
	}

	auditLogLogger := logger.NewLogger("auditlog", config.Logging.LogOutput, config.Logging.LogLevel)
	s.auditLog, err = auditlog.New(ctx, auditLogLogger, s.clientService, s.config.API.AuditLog, repos.AuditLog)
	if err != nil {
		return nil, err
	}

	s.clientAuthProvider = repos.ClientAuth

	s.settingsEvents = &settingsEvents{}
	s.capabilities = capabilities.NewServerCapabilities(&config.Monitoring)
	if err = s.setupDoors(ctx, opts.Doors); err != nil {
		return nil, err
	}

	if !opts.DisableClientListener {
		s.clientListener, err = NewClientListener(ClientListenerOptions{
			Config:        config,
			PrivateKey:    privateKey,
			ClientService: s.clientService,
			ClientAuth:    s.clientAuthProvider,
			AuditLog:      s.auditLog,
			Jobs:          s.jobProvider,
			JobsDone:      s.jobsDoneChannel,
			UIJobStreams:  &s.uiJobWebSockets,
			FileGrants:    s.fileGrants,
			Measurements:  s.monitoringQueue,
			PlusManager:   s.plusManager,
			Capabilities:  s.capabilities,
			Sessions:      opts.ClientSessions,
			DeviceTenants: opts.DeviceTenants,
			Meter:         s.meter,
			Doors:         s.clientDoors(),
			Storage:       s.clientStorage(ctx, opts.CloudStorage),
			Settings:      s.settingsEvents,
			HeldChecker:   func() dispatch.HeldChecker { return s.heldChecker(opts.HeldChecker) },
		})
		if err != nil {
			return nil, err
		}
	}

	s.filesAPI = filesAPI

	s.libraryLog = logger.NewLogger("library", config.Logging.LogOutput, config.Logging.LogLevel)
	s.libraryManager, s.builtinsSynced, err = openLibrary(ctx, repos.Library, s.libraryLog, s.cluster, s.runsAPIWork())
	if err != nil {
		return nil, err
	}
	if s.clientListener != nil {
		lm, dispatcher, log := s.libraryManager, s.dispatcher, s.clientListener.log()
		s.clientListener.OnJobResult(func(ctx context.Context, job *models.Job) {
			refreshUpdatesAfterOSUpdates(ctx, job, lm.Get, dispatcher.RefreshUpdatesStatus, log)
		})
	}

	s.jobRunner, err = jobrunner.New(jobrunner.Options{
		Jobs:       repos.Jobs,
		Dispatcher: s.dispatcher,
		Targets:    targeting.Resolver{Clients: s.clientService, Groups: repos.ClientGroups},
		Library:    s.libraryManager,
		Config:     config,
		Done:       s.jobsDoneChannel,
		Logger:     logger.NewLogger("jobs", config.Logging.LogOutput, config.Logging.LogLevel),
	})
	if err != nil {
		return nil, err
	}

	s.scheduleManager, err = newScheduleManager(ctx, s.cluster, s.Logger, repos.Schedules, s.jobRunner, config.Server.RunRemoteCmdTimeoutSec)
	if err != nil {
		return nil, err
	}
	// a later startup step failing stops the schedules (the storage is closed by the defer above)
	defer func() {
		if err != nil {
			s.scheduleManager.Stop()
		}
	}()
	s.scheduleManager.SetLibrary(s.libraryManager, s.jobProvider)
	s.libraryManager.SetReferenceChecker(s.scheduleManager)

	// built even when [api] address is empty (then it is not started): notifications are processed in it
	s.apiListener, err = NewAPIListener(ctx, APIListenerOptions{
		Config:        config,
		Fingerprint:   fingerprint,
		Repositories:  repos,
		ClientService: s.clientService,
		Dispatcher:    s.dispatcher,
		JobRunner:     s.jobRunner,
		Library:       s.libraryManager,
		Schedules:     s.scheduleManager,
		AuditLog:      s.auditLog,
		Monitoring:    s.monitoringService,
		Files:         s.filesAPI,
		PlusManager:   s.plusManager,
		Acme:          s.acme,
		UIJobStreams:  &s.uiJobWebSockets,
		Capabilities:  s.capabilitiesOverride,
		// nil means time.Now
		AccessRequestsNow: opts.AccessRequestsNow,
		// nil means tenant.DefaultResolver
		TenantResolver:        opts.TenantResolver,
		VaultKeys:             s.vaultKeys,
		Operator:              opts.Operator,
		Memberships:           opts.Memberships,
		OperatorAccess:        opts.OperatorAccess,
		Usage:                 usageReader(opts.Metering),
		Signup:                opts.Signup,
		SignInPolicies:        opts.SignInPolicies,
		OrganizationLanguages: opts.OrganizationLanguages,
		LoginRecorder:         opts.LoginRecorder,
		ClientMover:           opts.ClientMover,
		Meter:                 s.meter,
		Doors:                 s.apiDoors(),
		CloudStorage:          s.cloudStorageAPI(opts.CloudStorage),
		Cluster:               s.cluster,
		Billing:               s.billingAPI(opts.Billing),
		// in a cluster old notifications are deleted per tenant by a leased task (Run)
		NoNotificationsCleaner: s.cluster.Clustered(),
	})
	if err != nil {
		return nil, err
	}
	s.setBillingProviderNotifier(opts.Billing)
	s.setupCloudStorage()
	s.setupDeviceProfiles()
	s.setupProcyStorage(opts)

	if s.config.CaddyEnabled() {
		cfg := s.config
		caddyLog := logger.NewLogger("caddy", cfg.Logging.LogOutput, cfg.Logging.LogLevel)

		baseConfig, err := cfg.WriteCaddyBaseConfig(&cfg.Caddy)
		if err != nil {
			return nil, err
		}

		caddy.HostDomainSocket = baseConfig.GlobalSettings.AdminSocket

		s.caddyServer = caddy.NewCaddyServer(&cfg.Caddy, caddyLog)
		s.clientService.SetCaddyAPI(s.caddyServer)
	}

	// every tunnel this process opens is checked against its organization's public ports; the watcher is made here
	// so that it subscribes with the other caches
	portsMax, perr := publicports.ParseMode(config.PublicPorts.Max)
	if perr != nil {
		portsMax = publicports.Open // config validation sets it; a Config built in code may leave it empty
	}
	s.setupPublicPorts(repos.PublicPorts, portsMax)
	s.setupPortGuard(repos)
	s.setupStateFlusher()

	// from here on the caches follow the changes other nodes make
	s.watchCluster()
	if s.cloudStorage != nil {
		s.cluster.Watch(s.cloudStorage)
	}

	if err := s.bindPeer(opts.Peer); err != nil {
		return nil, err
	}

	if s.alertingService != nil {
		tid, err := tenant.FromContext(ctx)
		if err != nil {
			return nil, err
		}
		// The alerting plugin may dispatch with a context of its own; it runs for the server's tenant.
		dispatcher := notifications.WithTenantFallback(notifications.NewDispatcher(s.apiListener.notificationsStorage), tid)
		s.alertingService.Run(ctx, config.Notifications.NotificationScriptDir, dispatcher, maxAlertingWorkers)
	}
	return s, nil
}

func (s *Server) HandlePlusLicenseInfoAvailable() {
	s.Logger.Debugf("received license info from rport-plus")

	if s.clientListener != nil && s.clientService != nil {
		// the listener context is the server context; it is nil until the listener has started (no clients yet)
		if ctx := s.clientListener.getCtx(); ctx != nil {
			s.clientService.UpdateClientStatus(ctx)
		}
	}
}

func (s *Server) StartPlusAlertingService(alertingCap alertingcap.CapabilityEx,
	dataDir string) (as alertingcap.Service, err error) {
	opts := bbolt.DefaultOptions
	// TODO: (rs):  previously the page size was being set in the wrong place. we still need to
	// performance test with larger page sizes, such as the below.
	// opts.PageSize = 1024 * 64
	bdb, err := bbolt.Open(dataDir+"/alerts.boltdb", 0600, opts)
	if err != nil {
		return nil, err
	}

	err = alertingCap.Init(bdb)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize the alerting service: %w", err)
	}

	as = alertingCap.GetService()

	err = as.LoadDefaultRuleSet()
	if err != nil {
		s.Infof("failed to load latest ruleset: %v", err)
	}

	return as, nil
}

// keepDisconnectedClients is how long disconnected clients are kept, or nil when they are kept forever (purging is
// disabled).
func keepDisconnectedClients(config *chconfig.Config) *time.Duration {
	if config.Server.PurgeDisconnectedClients {
		return &config.Server.KeepDisconnectedClients
	}
	return nil
}

func initPrivateKey(seed string) (ssh.Signer, error) {
	// generate private key (optionally using seed)
	key, err := chshare.GenerateKey(seed)
	if err != nil {
		return nil, fmt.Errorf("failed to generate key seed: %s", err)
	}
	// convert into ssh.PrivateKey
	private, err := ssh.ParsePrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("failed to parse key: %s", err)
	}
	return private, nil
}

// runsAPIWork reports whether this process runs the background work that belongs to the API side: the cleanups of
// jobs, API sessions, measurements, notifications and library versions, the purge of disconnected clients and the
// sync of the built-in library entries. A device process ([storage] role = "device") runs none of it: it holds no
// lease and has no access to what these tasks change; the api processes of the cluster run them.
// newLocalDispatcher is the dispatcher of the clients connected to this process.
func (s *Server) newLocalDispatcher() *dispatch.Local {
	local := dispatch.NewLocal(s.clientService, s.fileGrants, s.Logger.Fork("dispatch"))
	local.SetMeter(s.meter)
	local.SetResume(s.config.Connect.Resume && !s.config.Connect.Disabled)
	if s.enforcer != nil {
		local.SetTransferGuard(s.enforcer)
	}
	return local
}

// heldChecker checks the streams this process's devices hold: given (a device process), else the API's own checks
// when this process serves the API.
func (s *Server) heldChecker(given dispatch.HeldChecker) dispatch.HeldChecker {
	if given != nil {
		return given
	}
	if s.runsAPIWork() && s.apiListener != nil {
		return s.apiListener
	}
	return nil
}

func (s *Server) runsAPIWork() bool {
	return s.config.Storage.Role != chconfig.StorageRoleDevice
}

// Run is responsible for starting the rport service
func (s *Server) Run(ctx context.Context) error {
	ctx = tenant.WithID(ctx, tenant.Default)
	// the feed starts where the coordinator took its head, before the caches were loaded
	go func() {
		if err := s.cluster.Run(ctx); err != nil && ctx.Err() == nil {
			s.Errorf("cluster: %v", err)
		}
	}()
	if err := s.Start(ctx); err != nil {
		return err
	}

	s.acme.Start()

	s.runBilling(ctx, s.billingOpts)

	if s.meter != nil {
		go s.meter.Run(ctx)
		s.Infof("usage metering is on: counts are written every %s", s.config.Metering.FlushInterval)
	}
	s.runTunnelActivity(ctx)
	s.runPublicPorts(ctx)
	s.runSTUN(ctx)
	s.runDoors(ctx)
	s.runCloudStorage(ctx)
	s.runDeviceProfiles(ctx)
	s.runProcyStorage(ctx)

	// TODO(m-terel): add graceful shutdown of background task
	if s.clientListener != nil {
		// Run a task to Check the client connections status by sending and receiving pings
		clientsStatusCheckTask := NewClientsStatusCheckTask(
			s.Logger,
			s.clientService.GetRepo(),
			s.config.Server.CheckClientsConnectionInterval,
			s.config.Server.CheckClientsConnectionTimeout,
		)
		go scheduler.Run(ctx, s.Logger.Fork(fmt.Sprintf("task %T", clientsStatusCheckTask)), clientsStatusCheckTask, s.config.Server.CheckClientsConnectionInterval)
		s.Infof("Task to check the clients connection status will run with interval %v", s.config.Server.CheckClientsConnectionInterval)
	}

	if s.runsAPIWork() {
		if s.config.Server.PurgeDisconnectedClients {
			s.Infof("Period to keep disconnected clients is set to %v", s.config.Server.KeepDisconnectedClients)
			go runPeriodic(ctx, s.cluster, s.Logger, "clients-purge", clients.NewCleanupTask(s.Logger, s.clientService.GetRepo()), s.config.Server.PurgeDisconnectedClientsInterval)
			s.Infof("Task to purge disconnected clients will run with interval %v", s.config.Server.PurgeDisconnectedClientsInterval)
		} else {
			s.Debugf("Task to purge disconnected clients disabled")
		}

		if s.config.Monitoring.Enabled {
			var cleaningPeriod time.Duration
			if s.config.Monitoring.DataStorageDays > 0 {
				s.Infof("Period to keep measurements will be %d day(s)", s.config.Monitoring.DataStorageDays)
				cleaningPeriod = time.Hour * 24 * time.Duration(s.config.Monitoring.DataStorageDays)
			} else {
				s.Infof("Period to keep measurements will be %s", s.config.Monitoring.DataStorageDuration)
				cleaningPeriod = s.config.Monitoring.GetDataStorageDuration()
			}

			monitoringCleanupTask := monitoring.NewCleanupTask(s.Logger, s.monitoringService, cleaningPeriod)
			go runPeriodic(ctx, s.cluster, s.Logger.Fork(fmt.Sprintf("task %T", monitoringCleanupTask)), "monitoring-cleanup", monitoringCleanupTask, cleanupMeasurementsInterval)
			s.Infof("Task to cleanup measurements will run with interval %v", cleanupMeasurementsInterval)
		} else {
			s.Infof("Measurement disabled")
		}

		sessionsCleanupTask := session.NewCleanupTask(s.apiListener.apiSessions)
		go runPeriodic(ctx, s.cluster, s.Logger.Fork(fmt.Sprintf("task %T", sessionsCleanupTask)), "sessions-cleanup", sessionsCleanupTask, cleanupAPISessionsInterval)
		s.Infof("Task to cleanup expired api sessions will run with interval %v", cleanupAPISessionsInterval)

		jobsCleanupTask := jobs.NewCleanupTask(s.jobProvider, s.config.Server.JobsMaxResults)
		go runPeriodic(ctx, s.cluster, s.Logger.Fork(fmt.Sprintf("task %T", jobsCleanupTask)), "jobs-cleanup", jobsCleanupTask, cleanupJobsInterval)
		s.Infof("Task to cleanup jobs will run with interval %v", cleanupJobsInterval)

		if keep, days := s.config.Library.KeepVersions, s.config.Library.KeepVersionsDays; keep > 0 || days > 0 {
			libraryPruneTask := library.NewPruneTask(s.libraryManager, keep, days, s.Logger)
			go runPeriodic(ctx, s.cluster, s.Logger.Fork(fmt.Sprintf("task %T", libraryPruneTask)), "library-prune", libraryPruneTask, pruneLibraryVersionsInterval)
			s.Infof("Task to prune old library versions will run with interval %v", pruneLibraryVersionsInterval)
		}

		if s.apiListener.accessRequests != nil {
			go runPeriodic(ctx, s.cluster, s.Logger.Fork("access requests"), "access-requests-sweep",
				taskFunc(s.apiListener.sweepAccessRequests), s.accessRequestsSweepEvery)
		}
		if s.apiListener.agentAccess != nil {
			go runPeriodic(ctx, s.cluster, s.Logger.Fork("agent access"), "agent-access-sweep",
				taskFunc(s.apiListener.sweepAgentAccess), agentAccessSweepEvery)
		}

		s.runClusterNotificationsCleanup(ctx)
		go followBuiltins(ctx, s.repos.Library, s.libraryLog, s.cluster, s.builtinsSynced)

		if s.signup != nil {
			go runGlobalPeriodic(ctx, s.cluster, s.Logger.Fork("signup"), "signup-upkeep", s.signup.Upkeep, signupUpkeepInterval)
			s.Infof("self-service signup is on")
		}
	} else {
		s.Infof("device process: background work (cleanups, purge of disconnected clients) runs on the api processes")
	}

	// Only on debug mode, log the number of running go routines
	if s.config.Logging.LogLevel == logger.LogLevelDebug {
		go func() {
			for {
				s.Logger.Debugf("Number of running go routines: %d", runtime.NumGoroutine())
				time.Sleep(LogNumGoRoutinesInterval)
			}
		}()
	}

	err := s.Wait()

	s.Debugf("stopping the server")

	// allow time for go-routines (and the caddy server) to process their cancellations
	time.Sleep(250 * time.Millisecond)

	s.Close()

	// a little more time for everything to settle on shutdown
	time.Sleep(500 * time.Millisecond)

	return err
}

// setupPortGuard refuses every public port this process starts to a device that needs approved access requests
// (accessrequests.PortGuard), reading the policies from repos.AccessRequests, or in a device process
// repos.AccessPolicies, and records at each connect which of those groups the device matches.
func (s *Server) setupPortGuard(repos *Repositories) {
	p, ok := s.clientService.(*clients.ClientServiceProvider)
	if !ok || repos.ClientGroups == nil {
		return
	}
	var src accessrequests.GatingSource
	switch {
	case repos.AccessRequests != nil:
		src = repos.AccessRequests
	case repos.AccessPolicies != nil:
		src = repos.AccessPolicies
	default:
		return
	}
	guard := accessrequests.NewPortGuard(src, repos.ClientGroups, s.Logger.Fork("access-requests"))
	p.SetPortGuard(guard.Refuse)
	// a device's memberships of groups that need approval are recorded at its connect, as it reported itself, by a
	// few workers; the organizations without a policy cost nothing until one is turned on (here, or on any node
	// through the change feed: watchCluster)
	s.accessNoter = accessrequests.NewNoter(guard, 0, 0)
	p.SetConnectNoter(s.accessNoter.Note)
	if s.apiListener != nil && s.apiListener.accessRequests != nil {
		s.apiListener.accessRequests.OnPolicyChange(s.accessNoter.PolicyChanged)
	}
}

// setupStateFlusher makes a close of a tunnel wait until the database has it, on a device process (its coordinator
// ships the outbox: clients.StateFlusher).
func (s *Server) setupStateFlusher() {
	p, ok := s.clientService.(*clients.ClientServiceProvider)
	f, isFlusher := s.cluster.(clients.StateFlusher)
	if ok && isFlusher {
		p.SetStateFlusher(f)
	}
}

// setupPublicPorts checks every tunnel this process starts against its organization's public ports, read from store
// and capped by maxMode ([public_ports] max), and closes what a change no longer allows: through the change feed in
// a cluster, through EnforcePorts standalone. Each tunnel it closes is in the audit log (client.tunnel delete,
// reason public_ports). Without a store nothing is checked. Call it once the client service is made, before
// watchCluster.
func (s *Server) setupPublicPorts(store publicports.Store, maxMode publicports.Mode) {
	p, ok := s.clientService.(*clients.ClientServiceProvider)
	if store == nil || !ok {
		return
	}
	log := s.Logger.Fork("public-ports")
	policy := publicports.NewPolicy(store, maxMode, log)
	if seesNoChanges(s.cluster) {
		policy.DontCache() // nobody tells this process of a change: each port it opens is checked against the store
	}
	p.SetPublicPorts(policy)
	p.SetPortsClosed(func(ctx context.Context, c *clientdata.Client, closed publicports.Closed) {
		if s.auditLog == nil {
			return
		}
		s.auditLog.Entry(auditlog.ApplicationClientTunnel, auditlog.ActionDelete).
			WithContext(ctx).
			WithClient(c).
			WithID(closed.TunnelID).
			WithRequest(map[string]string{"reason": clienttunnel.EndPublicPorts}).
			Save()
	})
	s.publicPorts = p.PortsEnforcer() // the one the API's EnforcePorts uses: one retry per tenant
	if s.cluster.Clustered() && !seesNoChanges(s.cluster) {
		s.publicPortsWatcher = publicports.NewWatcher(s.publicPorts, log)
	}
}

// PublicPortsRecheck is how often a process that sees no change feed (storage role "device") reads every
// organization's public ports again and closes what they no longer allow.
var PublicPortsRecheck = 30 * time.Second

// changeFeedless is a cluster coordinator whose Watch delivers nothing (a device process: its database role can't
// read the change feed).
type changeFeedless interface {
	SeesNoChanges() bool
}

func seesNoChanges(c any) bool {
	f, ok := c.(changeFeedless)
	return ok && f.SeesNoChanges()
}

// runPublicPorts runs the watcher of the setting's changes and, on a process that holds devices, enforces every
// organization once (a [public_ports] max lowered since the last start).
func (s *Server) runPublicPorts(ctx context.Context) {
	if s.publicPorts == nil {
		return
	}
	// an enforcement whose read of the setting fails is retried until it succeeds, while the server runs
	s.publicPorts.SetLifetime(ctx)
	if s.publicPortsWatcher != nil {
		go s.publicPortsWatcher.Run(ctx)
	}
	if s.clientListener == nil {
		return
	}
	if !seesNoChanges(s.cluster) {
		go s.publicPorts.EnforceAll(ctx)
		return
	}
	// no change feed: new ports are checked against the store (Policy.DontCache) and the API closes the tunnels it
	// lists at once (through the peer API); the recheck closes what they missed
	go func() {
		t := time.NewTicker(PublicPortsRecheck)
		defer t.Stop()
		for {
			// a recheck, not a known change: a mode that can't be read now falls back to the last one read
			s.publicPorts.Policy().Expire("")
			s.publicPorts.EnforceAll(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

func usageReader(o *MeteringOpts) metering.Reader {
	if o == nil {
		return nil
	}
	return o.Reader
}

// Start is responsible for kicking off the http server
func (s *Server) Start(ctx context.Context) error {
	var err error
	if s.clientListener != nil {
		s.Logger.Infof("will start server on %s", s.config.Server.ListenAddress)
		err = s.clientListener.Start(ctx, s.config.Server.ListenAddress)
		if err != nil {
			return err
		}
	} else {
		s.Logger.Infof("the client listener is disabled")
	}

	if s.config.API.Address != "" {
		err = s.apiListener.Start(ctx, s.config.API.Address)
	}

	if s.config.CaddyEnabled() {
		err = s.caddyServer.Start(ctx)
	}

	if err == nil && s.peer != nil {
		err = s.peer.Start(ctx)
	}

	return err
}

func (s *Server) Wait() error {
	wg := &errgroup.Group{}
	if s.clientListener != nil {
		wg.Go(s.clientListener.Wait)
	}
	wg.Go(s.apiListener.Wait)
	// if caddy configured then also set up a dependency on the caddy server running
	if s.config.CaddyEnabled() {
		wg.Go(s.caddyServer.Wait)
	}

	return wg.Wait()
}

func (s *Server) Close() error {
	s.Logger.Debugf("closing server")
	// first, while the clients are connected and the audit log takes entries
	s.apiListener.CloseRemoteSessions()
	// before the databases it uses close
	if s.apiListener.stopRecordings != nil {
		s.apiListener.stopRecordings()
	}
	wg := &errgroup.Group{}

	if s.clientListener != nil {
		wg.Go(s.clientListener.Close)
	}
	if s.peer != nil {
		wg.Go(s.peer.Close)
	}
	wg.Go(s.apiListener.Close)
	if s.accessNoter != nil {
		s.accessNoter.Stop()
	}
	if s.config.CaddyEnabled() {
		wg.Go(s.caddyServer.Close)
	}

	wg.Go(s.jobProvider.Close)
	if s.libraryManager != nil {
		wg.Go(s.libraryManager.Close)
	}

	wg.Go(s.clientGroupProvider.Close)
	wg.Go(s.uiJobWebSockets.CloseConnections)

	if s.auditLog != nil {
		wg.Go(s.auditLog.Close)
	}

	wg.Go(s.monitoringQueue.Close)

	// the SQLite files (and the [database] connection) that no repository closes
	for _, closeFn := range s.storageClosers {
		wg.Go(closeFn)
	}

	// TODO: (rs):  should we be shutting down the other plugin capabilities here?
	if s.alertingService != nil {
		s.Debugf("stopping alerting service")
		wg.Go(s.alertingService.Stop)
	}

	err := wg.Wait()
	if err != nil {
		s.Logger.Errorf("error closing server: %v", err)
	}
	// the last counts, once the listeners stopped moving bytes; the database and a device process's outbox are
	// closed only after the server stopped
	_ = s.meter.Close()
	_ = s.activity.Close()
	_ = s.portUse.Close()
	if s.activityStore != nil {
		if closeErr := s.activityStore.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}

	return err
}
