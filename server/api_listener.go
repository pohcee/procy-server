package chserver

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/sync/errgroup"

	"github.com/gorilla/mux"
	"github.com/jpillora/requestlog"

	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/acme"
	"github.com/pohcee/procy-server/server/agentaccess"
	"github.com/pohcee/procy-server/server/auditlog"
	servercaps "github.com/pohcee/procy-server/server/capabilities"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/connect"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/drivelist"
	"github.com/pohcee/procy-server/server/features"
	"github.com/pohcee/procy-server/server/jobrunner"
	"github.com/pohcee/procy-server/server/knownhosts"
	"github.com/pohcee/procy-server/server/languages"
	"github.com/pohcee/procy-server/server/library"
	"github.com/pohcee/procy-server/server/membership"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/monitoring"
	"github.com/pohcee/procy-server/server/notifications"
	"github.com/pohcee/procy-server/server/notifications/channels/rmailer"
	"github.com/pohcee/procy-server/server/notifications/channels/scriptRunner"
	"github.com/pohcee/procy-server/server/notifications/channels/toLog"
	notificationsSQLite "github.com/pohcee/procy-server/server/notifications/repository/sqlite"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/operatoraccess"
	"github.com/pohcee/procy-server/server/preferences"
	"github.com/pohcee/procy-server/server/procystorage"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/remotedesktop"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/server/signup"
	"github.com/pohcee/procy-server/server/sshkeys"

	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/api/jobs/schedule"
	"github.com/pohcee/procy-server/server/api/session"
	"github.com/pohcee/procy-server/server/api/uploads"
	"github.com/pohcee/procy-server/server/billing"
	"github.com/pohcee/procy-server/server/clients/storedtunnels"
	"github.com/pohcee/procy-server/server/pairing"
	"github.com/pohcee/procy-server/server/publicports"

	rportplus "github.com/pohcee/procy-server/plus"
	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/api/message"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/bearer"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/server/vault"

	extperm "github.com/pohcee/procy-server/plus/capabilities/extendedpermission"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/enums"
	"github.com/pohcee/procy-server/share/files"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/random"
	"github.com/pohcee/procy-server/share/security"
	"github.com/pohcee/procy-server/share/tenant"
	"github.com/pohcee/procy-server/share/ws"
)

const (
	DefaultMaxCheckPortTimeout = time.Minute
)

// APIListenerOptions are what the API listener (the API and the web UI) needs from the rest of the
// server. Every field is required except Fingerprint, PlusManager (used only with rport-plus),
// Capabilities, and Acme (required only when [api] enable_acme is set).
type APIListenerOptions struct {
	Config *chconfig.Config
	// Fingerprint is the server's SSH host key fingerprint, shown to API users.
	Fingerprint string
	// Repositories is the storage; every field the API uses must be set.
	Repositories  *Repositories
	ClientService clients.ClientService
	// AccessRequestsNow is the access requests' clock (nil: time.Now); tests move it.
	AccessRequestsNow func() time.Time
	// Dispatcher does the work on clients.
	Dispatcher dispatch.Dispatcher
	// JobRunner runs the commands, scripts and library entries the API starts.
	JobRunner *jobrunner.Runner
	Library   *library.Manager
	Schedules *schedule.Manager
	AuditLog  *auditlog.AuditLog
	// Monitoring answers the metrics queries.
	Monitoring  monitoring.Service
	Files       files.FileAPI
	PlusManager rportplus.Manager
	Acme        *acme.Acme
	// UIJobStreams are the UI websockets job results are streamed to; the client listener must get
	// the same cache.
	UIJobStreams *ws.WebSocketCache
	// Capabilities, when set, adjusts the capabilities reported by GET /api/v1/status.
	Capabilities func(servercaps.Capabilities) servercaps.Capabilities
	// TenantResolver resolves the tenant of each API request before authentication (#34); nil
	// means tenant.DefaultResolver (standalone).
	TenantResolver tenant.Resolver
	// VaultKeys gives the key that encrypts the vault values; nil: the passphrase given through the API.
	VaultKeys vault.KeyProvider
	// Operator, when set, serves the operator API; nil: no operator routes.
	Operator operator.Service
	// Memberships, when set, serves the organization routes of logins in several organizations; nil: none.
	Memberships membership.Service
	// OperatorAccess, when set (a server with operators), sends the operator access notices and marks the operators
	// in the member list; nil: none.
	OperatorAccess operatoraccess.Backend
	// Usage, when set (usage metering on), serves GET /usage and the operator usage routes, and reports the usage
	// capability.
	Usage metering.Reader
	// Meter, when set, counts the bytes of the API responses (usage metering).
	Meter *metering.Meter
	// Billing, when set ([billing] enabled), serves GET /billing and the operator billing routes, refuses tunnels
	// and uploads at the hard transfer cap and reports the billing capability.
	Billing *BillingAPI
	// NoNotificationsCleaner leaves deleting old notifications to the server (per tenant, in a cluster).
	NoNotificationsCleaner bool
	// Signup, when set, serves the signup routes, organization export and deletion, and their operator routes.
	Signup *signup.Service
	// SignInPolicies, when set (Postgres), stores the sign-in method of memberships and the organizations' OIDC
	// requirement; nil: standalone, every user may use both.
	SignInPolicies oidc.Policies
	// OrganizationLanguages, when set (Postgres), stores the organizations' default languages and serves
	// /organization/language; nil: none, the emails of a member who chose no language are in English.
	OrganizationLanguages languages.Store
	// OIDCClient, when set, is the HTTP client OIDC sign-in reaches the provider with (tests).
	OIDCClient *http.Client
	// LoginRecorder, when set (Postgres), records when members last signed in.
	LoginRecorder LoginRecorder
	// ClientMover, when set (Postgres), serves POST /clients/{id}/move; nil: no such route.
	ClientMover ClientMover
	// Doors, with [doors] enabled, gives the doors' status and syncs their entry clients; nil: the status from what
	// the devices reported only.
	Doors DoorsService
	// CloudStorage, with [cloud_storage] enabled and Repositories.CloudStorage, brings what the cloud storage service
	// needs besides the listener's own (nil: the defaults, Google itself (cloudstorage.GCS) and one server).
	CloudStorage *CloudStorageAPIOptions
	// Cluster is the server's (nil: standalone).
	Cluster cluster.Coordinator
}

// apiServices holds the options under the names the handler code uses.
type apiServices struct {
	config               *chconfig.Config
	clientService        clients.ClientService
	clientAuthProvider   clientsauth.Provider
	jobProvider          JobProvider
	clientGroupProvider  cgroups.ClientGroupProvider
	monitoringService    monitoring.Service
	dispatcher           dispatch.Dispatcher
	grace                dispatch.Grace // see activeClient
	jobRunner            *jobrunner.Runner
	libraryManager       *library.Manager
	scheduleManager      *schedule.Manager
	auditLog             *auditlog.AuditLog
	filesAPI             files.FileAPI
	plusManager          rportplus.Manager
	uiJobWebSockets      *ws.WebSocketCache
	capabilitiesOverride func(servercaps.Capabilities) servercaps.Capabilities
}

type APIListener struct {
	*logger.Logger
	errResponseLogger *logger.Logger

	// attributeSends are the sends of changed tags and labels to devices still running (sendAttributesToDevice)
	attributeSends sync.WaitGroup

	*apiServices

	// uploads serves the upload routes; made with the router
	uploads *uploads.Handler
	// operatorAPI serves the operator routes; nil without APIListenerOptions.Operator
	operatorAPI *operator.Handler
	// features are the operator-enabled features of the organizations; nil without Repositories.Features
	features *features.Service
	// featureOps is the operator API's service the features routes find organizations with; nil on a standalone server
	featureOps operator.Service
	// notifier emails the logins added or invited to an organization (the signup mailer); nil without [signup]
	notifier membership.Notifier
	// operatorAccess: nil without APIListenerOptions.OperatorAccess (standalone)
	operatorAccess *operatorAccess
	// memberships: logins in several organizations; nil without APIListenerOptions.Memberships (standalone)
	memberships membership.Service
	// usage reads the usage for GET /usage; nil: metering off
	usage metering.Reader
	// tunnelActivity reads the organization's tunnel connections (Repositories.TunnelActivity); nil: no routes
	tunnelActivity tunnelactivity.Reader
	// accessRequests decides access requests, and is the client service's access gate (Repositories.AccessRequests);
	// nil: no routes, no gate
	accessRequests *accessrequests.Manager
	// agentAccess runs AI agents' calls of published tools (Repositories.AgentAccess); nil: none.
	agentAccess *agentaccess.Service
	// accessRequestsNow is the access requests' clock (nil: time.Now); tests move it
	accessRequestsNow func() time.Time
	// accessRequestsVersionCheck tells whether a node of an earlier release runs (cluster), which wouldn't check
	// approvals; nil: one node
	accessRequestsVersionCheck publicports.NodesChecker
	accessRequestsGrantCheck   devicesUngranted
	// publicPorts is the organization's public ports setting (Repositories.PublicPorts); nil: no routes, no check
	publicPorts *publicPortsAPI
	// direct introduces browsers to devices (Repositories.DirectConnections); nil: no routes
	direct *directAPI
	// signupAPI serves the signup routes; nil without APIListenerOptions.Signup
	signupAPI *signup.Handler
	// signup is APIListenerOptions.Signup (signup through an [oidc] provider); nil without it
	signup *signup.Service
	// billing serves GET /billing; nil: billing off
	billing *BillingAPI
	// meter counts the API bytes; nil: metering off
	meter *metering.Meter
	// oidcLogin is OIDC sign-in; nil without [oidc] enabled
	oidcLogin *oidcLogin
	// oidcSMTP mails confirmation codes and link notices through [smtp] (oidcMail); nil without a usable [smtp]
	oidcSMTP signup.Mailer
	// cliLogin is the CLI sign-in ("procy login"); nil when the storage has no OIDC store
	cliLogin *cliLogin
	// signInPolicies stores the sign-in policy; nil: standalone
	signInPolicies oidc.Policies
	// loginRecorder records full sign-ins; nil: standalone
	loginRecorder LoginRecorder
	policyCache   signInPolicyCache
	// clientMover moves clients between organizations; nil: standalone
	clientMover ClientMover

	fingerprint       string
	apiSessions       *session.Cache
	router            *mux.Router
	httpServer        *chshare.HTTPServer
	requestLogOptions *requestlog.Options
	accessLogFile     io.WriteCloser
	insecureForTests  bool
	// tenantResolver resolves the tenant of each API request; nil means tenant.DefaultResolver (standalone).
	tenantResolver tenant.Resolver
	bannedUsers    *security.BanList
	bannedIPs      *security.MaxBadAttemptsBanList
	twoFASrv       TwoFAService

	testDone chan bool // is used only in tests to be able to wait until async task is done

	userService   UserService
	vaultManager  *vault.Manager
	tokenManager  *authorization.Manager
	storedTunnels *storedtunnels.Manager
	// doors serves /doors; nil without [doors] enabled or Repositories.Doors: no routes
	doors *doorsAPI
	// storage serves /storage and /clients/{id}/storage; nil without [cloud_storage] enabled or a store: no routes
	storage *storageAPI
	// deviceProfiles keeps settings of devices and sends them; nil without a store: no routes
	deviceProfiles *deviceprofiles.Service
	// shared serves /shared-storage; nil without cloud storage or Repositories.SharedStorage: no routes
	shared *sharedStorageAPI
	// procyStorage is Procy storage ([cloud_storage] procy_bucket); nil without it. Set by Server.setupProcyStorage.
	procyStorage *procystorage.Service
	// credentials manages the credentials of clients; nil without Repositories.Credentials: no routes
	credentials *credentials.Service
	// remoteSessions are the browser terminals, and knownHosts the SSH host keys they remember; nil without
	// Repositories.Credentials and KnownHosts: no route
	remoteSessions *remotesession.Manager
	// people's connections (api_handler_connect.go)
	connectOptions connect.Options
	connectStopper *connect.Stopper
	heldSlots      heldSlots // the held checks running here
	// driveStore is the list of drives that the processes of a cluster share; nil with a single one
	driveStore drivelist.Store
	// guacd opens remote desktops; nil if it isn't configured.
	guacd      *remotedesktop.Guacd
	knownHosts knownhosts.Store
	// preferences stores the users' preferences (Repositories.Preferences); nil: no routes
	preferences preferences.Store
	// orgLanguages stores the organizations' default languages; nil: no routes
	orgLanguages languages.Store
	// languages finds the language of an email to a member
	languages *languages.Resolver
	// recordings records browser terminals and replays them; nil without Repositories.Recordings or remoteSessions:
	// nothing is recorded, no routes
	recordings *recordings.Service
	// stopRecordings stops the sweeps of recordings and waits for them; nil without recordings.
	stopRecordings func()
	// views remembers recent replays, so that one viewing is one audit entry
	views *recentViews
	// desktopStore keeps the pictures of desktop recordings; nil without remote desktops or a store
	desktopStore *desktopStore
	// sshKeys manages the users' personal SSH keys; nil without Repositories.SSHKeys or remoteSessions: no routes
	sshKeys *sshkeys.Service
	// sshKeySigns limits how often a key signs for the command line
	sshKeySigns signLimiter
	pairing     *pairing.Service

	notificationsStorage   notifications.Repository
	notificationsProcessor notifications.Processor
	notificationsCleaner   notificationsSQLite.Closeable

	mu sync.RWMutex
}

func (al *APIListener) Log() (l *logger.Logger) {
	al.mu.RLock()
	defer al.mu.RUnlock()

	return al.Logger
}

type UserService interface {
	GetAll(ctx context.Context) ([]*users.User, error)
	GetByUsername(ctx context.Context, username string) (*users.User, error)
	Change(ctx context.Context, user *users.User, username string) error
	// RemovePassword: users.APIService.RemovePassword.
	RemovePassword(ctx context.Context, username string) error
	Delete(ctx context.Context, username string) error
	ExistGroups(ctx context.Context, groups []string) error
	GetProviderType() enums.ProviderSource
	ListGroups(ctx context.Context) ([]users.Group, error)
	GetGroup(ctx context.Context, name string) (users.Group, error)
	UpdateGroup(ctx context.Context, name string, g users.Group) (users.Group, error)
	DeleteGroup(ctx context.Context, name string) error
	CheckPermission(ctx context.Context, user *users.User, permission string) error
	SupportsGroupPermissions() bool
	GetEffectiveUserPermissions(ctx context.Context, user *users.User) (map[string]bool, error)
	GetEffectiveUserExtendedPermissions(ctx context.Context, user *users.User) ([]extperm.PermissionParams, []extperm.PermissionParams)
}

// NewAPIListener returns the API listener. It needs no client listener: work on clients goes
// through o.Dispatcher. ctx is the server context; it carries the tenant that startup work (the
// session cache) runs in.
func NewAPIListener(ctx context.Context, o APIListenerOptions) (*APIListener, error) {
	if _, err := tenant.FromContext(ctx); err != nil {
		return nil, fmt.Errorf("api listener: %w", err)
	}
	switch {
	case o.Config == nil:
		return nil, errors.New("api listener: Config is required")
	case o.Repositories == nil:
		return nil, errors.New("api listener: Repositories is required")
	case o.ClientService == nil:
		return nil, errors.New("api listener: ClientService is required")
	case o.Dispatcher == nil:
		return nil, errors.New("api listener: Dispatcher is required")
	case o.JobRunner == nil:
		return nil, errors.New("api listener: JobRunner is required")
	case o.Library == nil:
		return nil, errors.New("api listener: Library is required")
	case o.Schedules == nil:
		return nil, errors.New("api listener: Schedules is required")
	case o.AuditLog == nil:
		return nil, errors.New("api listener: AuditLog is required")
	case o.Files == nil:
		return nil, errors.New("api listener: Files is required")
	case o.Monitoring == nil:
		return nil, errors.New("api listener: Monitoring is required")
	case o.UIJobStreams == nil:
		return nil, errors.New("api listener: UIJobStreams is required")
	case o.Config.API.EnableAcme && o.Acme == nil:
		return nil, errors.New("api listener: Acme is required with enable_acme")
	}
	uiStreams := o.UIJobStreams
	fingerprint := o.Fingerprint

	config := o.Config

	if config.Server.CheckPortTimeout > DefaultMaxCheckPortTimeout {
		return nil, fmt.Errorf("'check_port_timeout' can not be more than %s", DefaultMaxCheckPortTimeout)
	}

	vaultLogger := logger.NewLogger("vault", config.Logging.LogOutput, config.Logging.LogLevel)

	repos := o.Repositories

	notificationsLogger := logger.NewLogger("server", config.Logging.LogOutput, config.Logging.LogLevel).Fork("notifications")

	store := repos.Notifications
	scriptConsumer := scriptRunner.NewConsumer(notificationsLogger.Fork("scriptrunner"), config.Notifications.NotificationScriptDir)

	notificationConsumers := []notifications.Consumer{scriptConsumer, mailConsumer(config, notificationsLogger)}

	notificationProcessor := notifications.NewProcessor(notificationsLogger, store, notificationConsumers...)
	var notificationsCleaner notificationsSQLite.Closeable
	if cleanable, ok := store.(notificationsSQLite.Cleanable); ok && !o.NoNotificationsCleaner {
		notificationLogger := logger.NewLogger("cleaner", config.Logging.LogOutput, logger.LogLevelInfo)
		notificationsCleaner = notificationsSQLite.StartCleaner(ctx, notificationLogger, cleanable, config.Notifications.LogStorageDuration, config.Notifications.CleanupInterval)
	} else if !ok {
		notificationsLogger.Debugf("the notifications repository does not delete old entries; the cleaner is not started")
	}

	tokenManager := authorization.NewManager(repos.APITokens)

	userService := users.NewAPIServiceFromConfig(ctx, repos.Users, config)

	var HTTPServerOptions []chshare.ServerOption
	if config.API.CertFile != "" && config.API.KeyFile != "" {
		HTTPServerOptions = []chshare.ServerOption{chshare.WithTLS(config.API.CertFile, config.API.KeyFile, security.TLSConfig(config.API.TLSMin))}
	}
	// no need for TLS on the api listener when using caddy for API access
	if config.CaddyEnabled() && config.Caddy.APIReverseProxyEnabled() {
		HTTPServerOptions = nil
	}

	if config.API.EnableAcme {
		o.Acme.AddHost(config.API.BaseURL)
		tlsConfig := o.Acme.ApplyTLSConfig(security.TLSConfig(config.API.TLSMin))
		HTTPServerOptions = []chshare.ServerOption{
			chshare.WithTLS("", "", tlsConfig),
		}
	}

	allog := logger.NewLogger("api-listener", config.Logging.LogOutput, config.Logging.LogLevel)
	a := &APIListener{
		apiServices: &apiServices{
			config:               config,
			clientService:        o.ClientService,
			clientAuthProvider:   repos.ClientAuth,
			jobProvider:          repos.Jobs,
			clientGroupProvider:  repos.ClientGroups,
			monitoringService:    o.Monitoring,
			dispatcher:           o.Dispatcher,
			grace:                dispatch.DefaultGrace,
			jobRunner:            o.JobRunner,
			libraryManager:       o.Library,
			scheduleManager:      o.Schedules,
			auditLog:             o.AuditLog,
			filesAPI:             o.Files,
			plusManager:          o.PlusManager,
			uiJobWebSockets:      uiStreams,
			capabilitiesOverride: o.Capabilities,
		},
		Logger:                 allog,
		fingerprint:            fingerprint,
		httpServer:             chshare.NewHTTPServer(int(config.API.MaxRequestBytes), allog, HTTPServerOptions...),
		requestLogOptions:      config.InitRequestLogOptions(),
		bannedUsers:            security.NewBanList(time.Duration(config.API.UserLoginWait) * time.Second),
		userService:            userService,
		vaultManager:           vault.NewManagerWithKeyProvider(repos.Vault, &vault.Aes256PassManager{}, o.VaultKeys, vaultLogger),
		tokenManager:           tokenManager,
		storedTunnels:          storedtunnels.New(repos.StoredTunnels),
		notificationsStorage:   store,
		notificationsProcessor: notificationProcessor,
		notificationsCleaner:   notificationsCleaner,
		tenantResolver:         o.TenantResolver,
		memberships:            o.Memberships,
		usage:                  o.Usage,
		tunnelActivity:         repos.TunnelActivity,
		meter:                  o.Meter,
		billing:                o.Billing,
		signInPolicies:         o.SignInPolicies,
		loginRecorder:          o.LoginRecorder,
		clientMover:            o.ClientMover,
		preferences:            repos.Preferences,
		orgLanguages:           o.OrganizationLanguages,
		languages: &languages.Resolver{Preferences: repos.Preferences, Organizations: o.OrganizationLanguages,
			Log: allog.Fork("languages")},
		publicPorts:       newPublicPortsAPI(repos),
		direct:            newDirectAPI(repos),
		accessRequestsNow: o.AccessRequestsNow,
	}
	a.initCredentials(repos)
	a.initOperatorAccess(o.OperatorAccess, config)
	a.initAccessRequests(repos)
	a.initAgentAccess(repos)
	a.initDoors(ctx, repos, o.Doors)
	a.initCloudStorage(ctx, repos, o.CloudStorage)
	a.initDeviceProfiles(ctx, repos, o.Cluster)
	a.initDirectDevices(ctx, repos, o.Cluster)
	a.initRemoteSessions(ctx, repos)
	a.initRecordings(ctx, repos)
	a.initFeatures(repos, o.Operator)
	a.initSSHKeys(repos, userService, o.Memberships, o.Operator)
	if err := a.initOIDC(repos, o.OIDCClient); err != nil {
		return nil, err
	}

	a.errResponseLogger = allog.Fork("error-response")
	operatorMounts, err := a.initSignup(o)
	if err != nil {
		return nil, err
	}
	if o.Operator != nil {
		var ob billing.OperatorService
		var plans *billing.Plans
		if o.Billing != nil {
			ob, plans = o.Billing.Operator, o.Billing.Plans
		}
		egress, database, object := config.MeteringRates()
		costs := operator.NewCosts(egress, database, object, config.Metering.FixedMonthlyCosts)
		a.operatorAPI = operator.NewHandler(operator.Options{Service: o.Operator, Usage: o.Usage, Costs: costs, Billing: ob, Plans: plans, CurrentUser: a.getUserModelForAuth, Respond: a.responder(), Mounts: operatorMounts,
			OIDCEnabled: a.oidcLogin != nil, Signup: o.Signup != nil, Notifier: notifierOf(o.Signup), PortUse: repos.PortUse,
			WakeNotices: a.wakeOperatorAccess})
	}

	logGroupPermissionsNotice(userService, a.Logger)

	if config.Pairing.Enabled {
		a.initPairing()
		a.Logger.Infof("built-in pairing service enabled, codes are valid for %s", config.Pairing.CodeTTL)
	}

	if config.API.IsTwoFAOn() {
		var msgSrv message.Service
		switch config.API.TwoFATokenDelivery {
		case "pushover":
			msgSrv = message.NewPushoverService(config.Pushover.APIToken)
		case "smtp":
			msgSrv, err = message.NewSMTPService(
				config.SMTP.Server,
				config.SMTP.AuthUsername,
				config.SMTP.AuthPassword,
				config.SMTP.SenderEmail,
				config.SMTP.Secure,
			)
			if err != nil {
				return nil, fmt.Errorf("failed to init smtp service: %v", err)
			}
		default:
			if _, err := exec.LookPath(config.API.TwoFATokenDelivery); err == nil {
				msgSrv = message.NewScriptService(
					config.API.TwoFATokenDelivery,
					config.API.TwoFASendToType,
					config.API.TwoFASendToRegexCompiled,
				)
			} else {
				msgSrv = message.NewURLService(config.API.TwoFATokenDelivery, config.API.BaseURL)
			}
		}

		a.twoFASrv = NewTwoFAService(
			config.API.TwoFATokenTTLSeconds,
			config.API.TwoFASendTimeout,
			userService,
			msgSrv,
		)
		a.twoFASrv.Language = a.languages.User
		userService.DeliverySrv = msgSrv
		a.Logger.Infof("2FA is enabled via using %s", config.API.TwoFATokenDelivery)
	}

	if config.API.TotPEnabled {
		a.twoFASrv = NewTwoFAService(
			config.API.TwoFATokenTTLSeconds,
			config.API.TwoFASendTimeout,
			userService,
			nil,
		)
		a.Logger.Infof("2FA is enabled via an Authenticator app")
	}

	if config.API.MaxFailedLogin > 0 && config.API.BanTime > 0 {
		a.bannedIPs = security.NewMaxBadAttemptsBanList(
			config.API.MaxFailedLogin,
			time.Duration(config.API.BanTime)*time.Second,
			a.Logger,
		)
	}

	if config.API.AccessLogFile != "" {
		accessLogFile, err := os.OpenFile(config.API.AccessLogFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			return nil, err
		}
		a.accessLogFile = accessLogFile
	}

	a.apiSessions, err = session.NewCache(ctx, bearer.DefaultTokenLifetime, cleanupAPISessionsInterval, repos.APISessions, nil)
	if err != nil {
		return nil, err
	}

	a.initRouter()

	return a, nil
}

func (al *APIListener) Start(ctx context.Context, addr string) error {
	al.Infof("API Listening on %s...", addr)

	err := al.httpServer.GoListenAndServe(ctx, addr, al.router)
	if err != nil {
		return err
	}
	al.startOperatorAccess(ctx)

	return nil
}

func (al *APIListener) Wait() error {
	if al.httpServer == nil {
		return nil
	}
	return al.httpServer.Wait()
}

func (al *APIListener) Close() error {
	al.Log().Debugf("closing APIListener...")
	al.CloseRemoteSessions()

	g := &errgroup.Group{}
	if al.httpServer != nil {
		g.Go(al.httpServer.Close)
	}
	if al.accessLogFile != nil {
		g.Go(al.accessLogFile.Close)
	}

	if al.vaultManager != nil {
		g.Go(al.vaultManager.Close)
	}

	if al.apiSessions != nil {
		g.Go(al.apiSessions.Close)
	}

	if al.uploads != nil {
		g.Go(al.uploads.Close)
	}

	// the notices' worker queues notifications: it stops first
	al.stopOperatorAccess()
	g.Go(al.notificationsStorage.Close)
	g.Go(al.notificationsProcessor.Close)

	err := g.Wait()

	al.Log().Debugf("APIListener closed")
	return err
}

var ErrTooManyRequests = errors.New("too many requests, please try later")
var ErrThatPasswordHasExpired = errors.New("password has expired, please change your password")
var ErrCantLoadThatToken = errors.New("there was a problem accessing that token with the provided prefix")
var ErrPrefixNotFound = errors.New("there is no token with that prefix")
var ErrInvalidScopeOfThatToken = errors.New("the scope of the provided token is not authorized for this operation")
var ErrThatTokenHasExpired = errors.New("the provided token has expired")

// mailConsumer sends mail notifications through [smtp], or only logs them without a usable [smtp] (an error when
// one is configured but can't be used; device processes and servers without email have none).
func mailConsumer(config *chconfig.Config, notificationsLogger *logger.Logger) notifications.Consumer {
	smtpConfig, err := rmailer.ConfigFromSMTPConfig(config.SMTP)
	if err == nil {
		smtpLogger := notificationsLogger.Fork("smtp")
		smtpLogger.Debugf("using smtp config: %v", smtpConfig)
		return rmailer.NewConsumer(rmailer.NewRMailer(smtpConfig, smtpLogger), smtpLogger)
	}
	if config.SMTP.Server == "" {
		notificationsLogger.Debugf("no [smtp] server: mail notifications are only logged")
	} else {
		notificationsLogger.Errorf("failed to bootstrap smtp notifications: %v", err)
	}
	// consume mail notifications even if mailer is not available
	return toLog.NewLogConsumer(notificationsLogger.Fork("smtp undeliverable"), notifications.TargetMail)
}

// lookupUser is used to get the user on every request in auth middleware
func (al *APIListener) lookupUser(r *http.Request, isBearerOnly bool) (authorized bool, username string, err error) {
	if !isBearerOnly {
		if basicUser, basicPwd, basicAuthProvided := r.BasicAuth(); basicAuthProvided {
			return al.handleBasicAuth(r.Context(), r.Method, r.URL.Path, basicUser, basicPwd)
		}
	}

	if bearerToken, bearerAuthProvided := bearer.GetBearerToken(r); bearerAuthProvided {
		isAuthorized, token, err := al.checkBearerToken(r, bearerToken)
		if err != nil {
			return isAuthorized, "", err
		}
		if token == nil {
			return false, "", nil
		}

		return isAuthorized, token.AppClaims.Username, nil
	}

	// case when no auth method is provided
	if al.isUserBanned(r.Context(), "") {
		return false, "", ErrTooManyRequests
	}

	return false, "", nil
}

// handleBasicAuth checks username and password against either user's password or token
func (al *APIListener) handleBasicAuth(ctx context.Context, httpverb, urlpath, username, password string) (authorized bool, name string, err error) {
	if al.isUserBanned(ctx, username) {
		return false, username, ErrTooManyRequests
	}
	return al.checkBasicAuth(ctx, httpverb, urlpath, username, password)
}

// checkBasicAuth is handleBasicAuth for users who may be banned for failed logins.
func (al *APIListener) checkBasicAuth(ctx context.Context, httpverb, urlpath, username, password string) (authorized bool, name string, err error) {
	if username == "" {
		return false, "", nil
	}

	user, err := al.userService.GetByUsername(ctx, username)
	if err != nil {
		return false, username, fmt.Errorf("failed to get user: %w", err)
	}
	if user == nil {
		return false, username, nil
	}

	// skip basic auth with password when 2fa is enabled
	if !al.config.API.IsTwoFAOn() && !al.config.API.TotPEnabled {
		if verifyPassword(user.Password, password) {
			// an expired password must be changed first; API tokens (below) are separate credentials and keep
			// working, as for members who sign in with single sign-on and never use their password
			if user.PasswordExpired != nil && *user.PasswordExpired {
				return false, username, ErrThatPasswordHasExpired
			}
			if al.passwordAllowed(ctx, username) == nil {
				return true, username, nil
			}
			// the right password where OIDC is required: refused, but no failed login (no ban that would also
			// stop the user's API tokens)
			return false, username, bearer.ErrStaleSession
		}
	}

	// only check token if we have one saved == I can't know if I have the token for this operation until I check the prefix inside the db
	//   only check token if the prefix gives notificationsSQLite a match with the db
	// TODO: this type of tokens "User tokens", meant to be used by scripts - used in place of the password at each request - should be renamed "passwords" or "long lived passwords" or "encrypted long lived passwords"
	prefix, password, err := authorization.Extract(password)
	if err != nil {
		return false, username, nil
	}
	userToken, err := al.tokenManager.Get(ctx, username, prefix)
	if err != nil {
		return false, username, err
	}

	if userToken != nil {
		if userToken.ExpiresAt != nil {
			if userToken.ExpiresAt.Before(time.Now()) {
				return false, username, nil
			}
		}
		tokenOk := verifyPassword(userToken.Token, password)
		if tokenOk {
			switch userToken.Scope {
			case authorization.APITokenRead:
				if httpverb == "GET" && !strings.Contains(urlpath, "/ws") {
					return true, username, nil
				}
			case authorization.APITokenReadWrite:
				return true, username, nil
			case authorization.APITokenClientsAuth:
				if isClientsAuthRoute(urlpath) {
					return true, username, nil
				}
			}
			return false, username, ErrInvalidScopeOfThatToken
		}
	}

	return false, username, nil
}

// isClientsAuthRoute reports whether urlpath is one of the client credential routes a clients-auth token may use:
// the path, not any path containing the text (a client ID, a user name or an organization id may contain
// "clients-auth").
func isClientsAuthRoute(urlpath string) bool {
	rest := strings.TrimPrefix(urlpath, routes.AllRoutesPrefix)
	return rest == "/clients-auth" || strings.HasPrefix(rest, "/clients-auth/")
}

// checkBearerToken authenticates bearerToken for r. A valid one's session is extended and records the access
// (time, user agent, address) in one write.
func (al *APIListener) checkBearerToken(r *http.Request, bearerToken string) (bool, *bearer.TokenContext, error) {
	ctx, uri, method := r.Context(), r.URL.Path, r.Method
	tokenCtx, err := bearer.ParseToken(bearerToken, al.config.API.JWTSecret)
	if err != nil {
		// A malformed, wrongly signed or expired token means "not authenticated": respond
		// 401 (so clients send the user to the login page), not 500. Only an expired one of ours is stale (not a
		// failed login).
		al.Debugf("failed to parse jwt token: %v", err)
		if bearer.IsStale(err) {
			return false, nil, bearer.ErrStaleSession
		}
		return false, nil, nil
	}

	// the user ban stops password guessing; a session that signed in through OIDC isn't locked out by someone
	// guessing the account's password
	if !tokenCtx.AppClaims.IsOIDC() && al.isUserBanned(ctx, tokenCtx.AppClaims.Username) {
		al.Errorf(
			"User %s is banned",
			tokenCtx.AppClaims.Username,
		)
		return false, nil, ErrTooManyRequests
	}

	authorized, apiSession, err := bearer.ValidateBearerToken(
		ctx,
		tokenCtx,
		uri,
		method,
		al.apiSessions,
		al.Logger)
	if err != nil {
		return false, tokenCtx, err
	}
	if authorized {
		// a password session ends once its organization (or the member) requires OIDC sign-in; like an expired
		// session it is not a failed login (no ban)
		allowed, err := al.sessionAllowed(ctx, tokenCtx.AppClaims)
		if err != nil {
			return false, tokenCtx, err
		}
		if !allowed {
			return false, nil, bearer.ErrStaleSession
		}
		access := bearer.Access{At: time.Now(), UserAgent: r.UserAgent(), RemoteAddr: r.RemoteAddr}
		if err := bearer.TouchSession(ctx, al.apiSessions, apiSession, access); err != nil {
			// the request is authenticated: a failed bookkeeping write is logged, not answered with an error
			al.Errorf("Failed to update the login session: %v", err)
		}
	}
	return authorized, tokenCtx, nil
}

const htpasswdBcryptPrefix = "$2y$"

// validateCredentials returns true if given credentials belong to a user with access to the API.
func (al *APIListener) validateCredentials(ctx context.Context, username, password string, skipPasswordValidation bool) (bool, *users.User, error) {
	if username == "" {
		return false, nil, nil
	}

	user, err := al.userService.GetByUsername(ctx, username)
	if err != nil {
		return false, nil, fmt.Errorf("failed to get user: %w", err)
	}

	if al.shouldCreateMissingUser(user, skipPasswordValidation) {
		pswd, err := random.UUID4()
		if err != nil {
			return false, nil, err
		}
		user = &users.User{
			Username: username,
			Password: pswd,
		}
		if al.config.API.DefaultUserGroup != "" {
			user.Groups = []string{al.config.API.DefaultUserGroup}
		}
		// nobody knows the password
		err = al.userService.Change(users.AsOwner(ctx, users.Owner{}), user, "")
		if err != nil {
			return false, user, fmt.Errorf("failed to create missing user: %v", err)
		}
	}

	if user == nil {
		return false, user, nil
	}

	if skipPasswordValidation {
		return true, user, nil
	}

	return verifyPassword(user.Password, password), user, nil
}

func (al *APIListener) shouldCreateMissingUser(user *users.User, skipPasswordValidation bool) bool {
	if user != nil || !skipPasswordValidation {
		return false
	}
	if al.config.API.CreateMissingUsers {
		return true
	}
	// Plus OAuth without a permitted-user list creates users. Without Plus OAuth enabled this must
	// not apply: IsOAuthPermittedUserList is false then, which used to let header auth create admins.
	return rportplus.IsPlusOAuthEnabled(al.config.PlusConfig) && !rportplus.IsOAuthPermittedUserList(al.config.PlusConfig)
}

func verifyPassword(saved, provided string) bool {
	// an account without a password (OIDC sign-in only) never verifies, not even an empty one
	if saved == "" {
		return false
	}
	// bcrypt hashed password
	if strings.HasPrefix(saved, htpasswdBcryptPrefix) {
		return bcrypt.CompareHashAndPassword([]byte(saved), []byte(provided)) == nil
	}

	// plaintext password, constant time compare is used for security reasons
	return subtle.ConstantTimeCompare([]byte(saved), []byte(provided)) == 1
}

const WebSocketAccessTokenQueryParam = "access_token"

// webSocketToken returns the login token of a websocket's request, or "". Browsers can only give it in the address, where
// logs may keep it; programs send the header.
func webSocketToken(r *http.Request) string {
	if token := r.URL.Query().Get(WebSocketAccessTokenQueryParam); token != "" {
		return token
	}
	token, _ := bearer.GetBearerToken(r)
	return token
}

var (
	errUnauthorized        = errors.New("unauthorized")
	errAccessTokenRequired = errors.New("token required")
)

func (al *APIListener) wsAuth(f http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var authorized bool
		var username string
		var err error

		tokenStr := webSocketToken(r)
		if tokenStr == "" {
			basicUser, basicPwd, basicAuthProvided := r.BasicAuth()

			if basicAuthProvided {
				authorized, username, err = al.handleBasicAuth(r.Context(), r.Method, r.URL.Path, basicUser, basicPwd)
			} else {
				if !al.handleBannedIPs(r, false) {
					return
				}
				al.jsonErrorResponse(w, http.StatusUnauthorized, errAccessTokenRequired)
				return
			}
		} else {
			var token *bearer.TokenContext
			authorized, token, err = al.checkBearerToken(r, tokenStr)
			if authorized && err == nil {
				username = token.AppClaims.Username
			}
		}

		if err != nil {
			if errors.Is(err, ErrTooManyRequests) {
				al.jsonErrorResponse(w, http.StatusTooManyRequests, err)
				return
			}
			if bearer.IsStale(err) {
				// not a failed login: no ban
				al.jsonErrorResponse(w, http.StatusUnauthorized, errUnauthorized)
				return
			}
			if errors.Is(err, ErrThatPasswordHasExpired) {
				// the right password, but expired: sign in and change it (not a server error)
				al.jsonErrorResponseWithTitle(w, http.StatusUnauthorized, err.Error())
				return
			}
			if errors.Is(err, ErrInvalidScopeOfThatToken) {
				// a read-only token: refused, not a server error (code forbidden, as procy reads it)
				al.jsonErrorResponseWithErrCode(w, http.StatusForbidden, "forbidden", err.Error())
				return
			}
			al.jsonErrorResponse(w, http.StatusInternalServerError, err)
			return
		}

		if !al.handleBannedIPs(r, authorized) {
			return
		}

		if !authorized || username == "" {
			al.banUser(r.Context(), username)
			al.jsonErrorResponse(w, http.StatusUnauthorized, errUnauthorized)
			return
		}

		newCtx := api.WithUser(r.Context(), username)
		f.ServeHTTP(w, r.WithContext(newCtx))
	}
}

// logGroupPermissionsNotice tells admins when permission-protected features are limited to Administrators.
func logGroupPermissionsNotice(userService *users.APIService, log *logger.Logger) {
	if userService == nil || userService.Provider == nil {
		return // no API users configured (API disabled)
	}
	if !userService.SupportsGroupPermissions() {
		log.Infof("the configured user store has no group permissions (auth_group_details_table): " +
			"only Administrators can use commands, scripts, tunnels, vault and other permission-protected features")
	}
}

// initSignup builds the signup handler of APIListenerOptions.Signup and returns the operator routes it adds.
func (al *APIListener) initSignup(o APIListenerOptions) ([]func(r *mux.Router), error) {
	if o.Signup == nil {
		return nil, nil
	}
	if o.Operator == nil {
		return nil, errors.New("signup needs the operator API (a server on Postgres)")
	}
	al.signupAPI = signup.NewHandler(o.Signup, al.responder(), al.getUserModelForAuth)
	if al.operatorAccess != nil {
		al.signupAPI.SetOperatorExported(al.operatorExported)
	}
	al.signup = o.Signup
	al.notifier = notifierOf(o.Signup)
	// the blobs of desktop recordings are found from their rows: they go first
	o.Signup.SetBeforeDelete(al.beforeDeleteOrganization)
	return []func(r *mux.Router){al.signupAPI.MountOperator}, nil
}

// notifierOf returns the signup service as the notifier of added and invited logins; nil without [signup] (no
// mailer and no public address for the links).
func notifierOf(s *signup.Service) membership.Notifier {
	if s == nil {
		return nil
	}
	return s
}
