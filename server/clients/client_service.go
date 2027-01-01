package clients

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	alertingcap "github.com/pohcee/procy-server/plus/capabilities/alerting"
	"github.com/pohcee/procy-server/plus/capabilities/alerting/transformers"
	licensecap "github.com/pohcee/procy-server/plus/capabilities/license"

	"github.com/pohcee/procy-server/server/acme"
	apiErrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/caddy"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/ports"
	"github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/query"
	"github.com/pohcee/procy-server/share/tenant"
)

type ClientService interface {
	SetPlusLicenseInfoCap(licensecap licensecap.CapabilityEx)
	SetPlusAlertingServiceCap(as alertingcap.Service)

	Count(ctx context.Context) int
	CountActive(ctx context.Context) int
	CountDisconnected(ctx context.Context) (int, error)
	GetByID(ctx context.Context, id string) (*clientdata.Client, error)
	GetActiveByID(ctx context.Context, id string) (*clientdata.Client, error)
	GetByGroups(ctx context.Context, groups []*cgroups.ClientGroup) ([]*clientdata.Client, error)
	GetClientsByTag(ctx context.Context, tags []string, operator string, allowDisconnected bool) (clients []*clientdata.Client, err error)
	GetAllByClientID(ctx context.Context, clientID string) []*clientdata.Client
	GetAll(ctx context.Context) []*clientdata.Client
	GetUserClients(ctx context.Context, groups []*cgroups.ClientGroup, user User) []*clientdata.Client
	GetFilteredUserClients(ctx context.Context, user User, filterOptions []query.FilterOption, groups []*cgroups.ClientGroup) ([]*clientdata.CalculatedClient, error)

	PopulateGroupsWithUserClients(ctx context.Context, groups []*cgroups.ClientGroup, user User)
	UpdateClientStatus(ctx context.Context)

	StartClient(
		ctx context.Context, clientAuthID, clientID string, sshConn ssh.Conn, connectedHost string, authMultiuseCreds bool,
		req *chshare.ConnectionRequest, clog *logger.Logger,
	) (*clientdata.Client, error)
	Terminate(ctx context.Context, client *clientdata.Client) error
	ConnectionEnded(ctx context.Context, client *clientdata.Client, conn ssh.Conn) (disconnected bool, err error)
	ForceDelete(ctx context.Context, client *clientdata.Client) error
	DeleteOffline(ctx context.Context, clientID string) error

	SetACL(ctx context.Context, clientID string, allowedUserGroups []string) error
	CheckClientAccess(ctx context.Context, clientID string, user User, groups []*cgroups.ClientGroup) error
	CheckClientsAccess(ctx context.Context, clients []*clientdata.Client, user User, groups []*cgroups.ClientGroup) error
	// CheckClientAccessFor is CheckClientAccess for one kind of use, and returns when an approval it relies on ends.
	CheckClientAccessFor(ctx context.Context, clientID string, user User, groups []*cgroups.ClientGroup, use Use) (time.Time, error)
	CheckClientsAccessFor(ctx context.Context, clients []*clientdata.Client, user User, groups []*cgroups.ClientGroup, use Use) (time.Time, error)
	// CheckClientVisible checks only the user's groups, not the AccessGate: for reading a device's details.
	CheckClientVisible(ctx context.Context, clientID string, user User, groups []*cgroups.ClientGroup) error

	SetUpdatesStatus(ctx context.Context, clientID string, updatesStatus *models.UpdatesStatus) error
	SetLastHeartbeat(ctx context.Context, clientID string, heartbeat time.Time) error
	SetIPAddresses(ctx context.Context, clientID string, IPAddresses *models.IPAddresses) error

	GetRepo() *ClientRepository

	SetCaddyAPI(capi caddy.API)
	StartClientTunnels(ctx context.Context, client *clientdata.Client, remotes []*models.Remote) ([]*clienttunnel.Tunnel, error)
	StartTunnel(c *clientdata.Client, r *models.Remote, acl *clienttunnel.TunnelACL) (*clienttunnel.Tunnel, error)
	FindTunnel(c *clientdata.Client, id string) *clienttunnel.Tunnel
	FindTunnelByRemote(c *clientdata.Client, r *models.Remote) *clienttunnel.Tunnel
	TerminateTunnel(ctx context.Context, c *clientdata.Client, t *clienttunnel.Tunnel, force bool) error
	SetTunnelACL(ctx context.Context, c *clientdata.Client, t *clienttunnel.Tunnel, aclStr *string) error
	OpenStream(ctx context.Context, c *clientdata.Client, req clienttunnel.StreamRequest) (io.ReadWriteCloser, error)
	OpenSession(ctx context.Context, c *clientdata.Client, req clienttunnel.SessionRequest) (*clienttunnel.Session, error)
}

type ClientServiceProvider struct {
	repo              *ClientRepository
	portDistributor   *ports.PortDistributor
	tunnelProxyConfig *clienttunnel.InternalTunnelProxyConfig
	caddyAPI          caddy.API
	// tunnelHostInTunnels: each tunnel records tunnel_host (several nodes, each with its own name)
	tunnelHostInTunnels bool
	logger              *logger.Logger
	acme                *acme.Acme
	alertingService     alertingcap.Service

	licensecap licensecap.CapabilityEx

	// gate is asked after the user's groups gave access (access requests); nil: none
	gate AccessGate
	// portGuard refuses public ports to devices that need approved access requests (nil: none)
	portGuard PortGuard
	// connectNoter is told of each device that connected, as it reported itself (access requests record the groups it
	// matched); nil: none
	connectNoter func(ctx context.Context, client *clientdata.Client)

	// meter counts the tunnels' bytes (usage metering); nil: off
	meter *metering.Meter
	// activity records the tunnels' connections (tunnel activity); nil: off
	activity *tunnelactivity.Recorder
	// portUse records which public ports are opened and used; nil: off
	portUse portuse.Recorder
	// tunnelRates gives the bandwidth of each tunnel connection per tenant (billing limits); nil: unlimited
	tunnelRates TunnelRates
	// portPolicy is each organization's public ports mode, checked where a port opens; nil: every mode is open
	portPolicy *publicports.Policy
	// portsEnforcer enforces portPolicy (one per policy, so that its retries are too)
	portsEnforcer *publicports.ProcessEnforcer
	// portsClosed is told of each tunnel closed because the public ports no longer allow it (the audit log); nil:
	// not told
	portsClosed func(ctx context.Context, c *clientdata.Client, closed publicports.Closed)
	// tunnelLocks hold a *sync.Mutex per client (tenant and id): starting a tunnel, changing its list and closing
	// what the public ports refuse take it, so that a tunnel started during a change is either refused or closed
	tunnelLocks sync.Map
	// afterPortsCheck, in tests, runs in startTunnel between the public ports check and the start
	afterPortsCheck func()
	// beforeConnectSave, in tests, runs in StartClient between the start of the client's tunnels and its save
	beforeConnectSave func()
	// beforeInnerRelease, in tests, runs when a tunnel's HTTPS proxy stopped, before its inner tunnel's port is released
	beforeInnerRelease func(t *clienttunnel.Tunnel)
	// stateFlusher (nil: none) writes what the store keeps for later to the database (SetStateFlusher)
	stateFlusher StateFlusher
	// activitySaveEvery is how often, at most, the activity of a tunnel with an idle timeout is saved while it is
	// used; restoreRetryFor how long a tunnel started again that waits for its device's access check is tried
	activitySaveEvery, restoreRetryFor time.Duration
	// restoreCheckFor, in tests, replaces the const restoreCheckFor
	restoreCheckFor time.Duration
	// clientStarts are the clientStart of each client by tenant and id (lockStart)
	clientStarts sync.Map
	// afterStartLocked, when set, is called with a start's connection once it holds its client's start lock (tests)
	afterStartLocked func(conn ssh.Conn)
	// replacedStopFor overrides replacedStopFor (tests)
	replacedStopFor time.Duration
	// caddyRetryEvery is the first wait before a caddy route not removed is tried again (0: a second; tests)
	caddyRetryEvery time.Duration

	mu sync.RWMutex
}

var OptionsSupportedFilters = map[string]bool{
	"id":                       true,
	"name":                     true,
	"os":                       true,
	"os_arch":                  true,
	"os_family":                true,
	"os_kernel":                true,
	"os_full_name":             true,
	"os_version":               true,
	"os_virtualization_system": true,
	"os_virtualization_role":   true,
	"cpu_family":               true,
	"cpu_model":                true,
	"cpu_model_name":           true,
	"cpu_vendor":               true,
	"num_cpus":                 true,
	"timezone":                 true,
	"hostname":                 true,
	"ipv4":                     true,
	"ipv6":                     true,
	"tags":                     true,
	"labels":                   true,
	"version":                  true,
	"address":                  true,
	"connected_host":           true,
	"client_auth_id":           true,
	"allowed_user_groups":      true,
	"groups":                   true,
	"connection_state":         true,
	"direct":                   true, // answered by the API: it isn't a field of a client
}

var OptionsSupportedSorts = map[string]bool{
	"id":       true,
	"name":     true,
	"os":       true,
	"hostname": true,
	"version":  true,
}

var OptionsSupportedFields = map[string]map[string]bool{
	"clients": {
		"id":                       true,
		"name":                     true,
		"os":                       true,
		"os_arch":                  true,
		"os_family":                true,
		"os_kernel":                true,
		"hostname":                 true,
		"ipv4":                     true,
		"ipv6":                     true,
		"tags":                     true,
		"labels":                   true,
		"version":                  true,
		"address":                  true,
		"connected_host":           true,
		"tunnels":                  true,
		"disconnected_at":          true,
		"last_heartbeat_at":        true,
		"connection_state":         true,
		"client_auth_id":           true,
		"os_full_name":             true,
		"os_version":               true,
		"os_virtualization_system": true,
		"os_virtualization_role":   true,
		"cpu_family":               true,
		"cpu_model":                true,
		"cpu_model_name":           true,
		"cpu_vendor":               true,
		"timezone":                 true,
		"num_cpus":                 true,
		"mem_total":                true,
		"allowed_user_groups":      true,
		"updates_status":           true,
		"ip_addresses":             true,
		"client_configuration":     true,
		"groups":                   true,
		"connections":              true,
	},
}

var OptionsListDefaultFields = map[string][]string{
	"fields[clients]": {
		"id",
		"name",
		"hostname",
	},
}

// NewClientService returns a new instance of client service.
func NewClientService(
	tunnelProxyConfig *clienttunnel.InternalTunnelProxyConfig,
	portDistributor *ports.PortDistributor,
	repo *ClientRepository,
	logger *logger.Logger,
	acme *acme.Acme,
) *ClientServiceProvider {
	csp := &ClientServiceProvider{
		tunnelProxyConfig: tunnelProxyConfig,
		portDistributor:   portDistributor,
		repo:              repo,
		logger:            logger.Fork("client-service"),
		acme:              acme,
		activitySaveEvery: 5 * time.Minute,
		restoreRetryFor:   2 * time.Minute,
	}

	return csp
}

func InitClientService(
	ctx context.Context,
	tunnelProxyConfig *clienttunnel.InternalTunnelProxyConfig,
	portDistributor *ports.PortDistributor,
	store ClientStore,
	keepDisconnectedClients *time.Duration,
	logger *logger.Logger,
	acme *acme.Acme,
) (*ClientServiceProvider, error) {
	repo, err := InitClientRepository(ctx, store, keepDisconnectedClients, logger)
	if err != nil {
		return nil, fmt.Errorf("failed to init Client Repository: %v", err)
	}

	return NewClientService(tunnelProxyConfig, portDistributor, repo, logger, acme), nil
}

func (s *ClientServiceProvider) SetPlusLicenseInfoCap(licensecap licensecap.CapabilityEx) {
	s.licensecap = licensecap
}

func (s *ClientServiceProvider) SetPlusAlertingServiceCap(as alertingcap.Service) {
	s.alertingService = as
	if s.alertingService != nil {
		repo := s.GetRepo()
		repo.SetPostSaveHandlerFn(s.SendClientUpdateToAlerting)
	}
}

func (s *ClientServiceProvider) SendClientUpdateToAlerting(cl *clientdata.Client) {
	// note that the transformer uses the client getters so no need for an explicit lock here
	clientupdate, err := transformers.TransformRportClientToClientUpdate(cl)
	if err != nil {
		s.log().Debugf("unable to transform client update for alerting service")
		return
	}
	err = s.alertingService.PutClientUpdate(clientupdate)
	if err != nil {
		s.log().Debugf("Failed to send client update to the alerting service")
		return
	}
}

func (s *ClientServiceProvider) GetMaxClients() (maxClients int) {
	if s.licensecap != nil {
		maxClients = s.licensecap.GetMaxClients()
	}
	return maxClients
}

func (s *ClientServiceProvider) UpdateClientStatus(ctx context.Context) {
	// only proceed if the plus manager is available and license info has been received
	if s.licensecap == nil || (s.licensecap != nil && !s.licensecap.LicenseInfoAvailable()) {
		return
	}

	s.log().Debugf("updating client status")

	clientList := s.repo.GetAllActiveClients(ctx)

	for i, client := range clientList {
		if i < s.GetMaxClients() {
			client.SetPaused(false, "")
		} else {
			client.SetPaused(true, clientdata.PausedDueToMaxClientsExceeded)
		}
	}
}

func (s *ClientServiceProvider) Count(ctx context.Context) int {
	return s.repo.Count(ctx)
}

func (s *ClientServiceProvider) CountActive(ctx context.Context) int {
	return s.repo.CountActive(ctx)
}

func (s *ClientServiceProvider) CountDisconnected(ctx context.Context) (int, error) {
	return s.repo.CountDisconnected(ctx)
}

func (s *ClientServiceProvider) GetByID(ctx context.Context, id string) (*clientdata.Client, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *ClientServiceProvider) GetActiveByID(ctx context.Context, id string) (*clientdata.Client, error) {
	return s.repo.GetActiveByID(ctx, id)
}

func (s *ClientServiceProvider) GetByGroups(ctx context.Context, groups []*cgroups.ClientGroup) ([]*clientdata.Client, error) {
	if len(groups) == 0 {
		return nil, nil
	}
	if _, err := tenantOf(ctx); err != nil {
		return nil, err
	}

	allClients := s.repo.GetAllClients(ctx)

	var res []*clientdata.Client
	for _, cur := range allClients {
		if cur.BelongsToOneOf(groups) {
			res = append(res, cur)
		}
	}
	return res, nil
}

func (s *ClientServiceProvider) GetClientsByTag(ctx context.Context, tags []string, operator string, allowDisconnected bool) (clients []*clientdata.Client, err error) {
	return s.repo.GetClientsByTag(ctx, tags, operator, allowDisconnected)
}

func (s *ClientServiceProvider) PopulateGroupsWithUserClients(ctx context.Context, groups []*cgroups.ClientGroup, user User) {
	availableClients := s.repo.GetUserClients(ctx, user, groups)
	for _, client := range availableClients {
		clientID := client.GetID()
		for _, curGroup := range groups {
			if client.BelongsTo(curGroup) {
				curGroup.ClientIDs = append(curGroup.ClientIDs, clientID)
			}
		}
	}
	for _, curGroup := range groups {
		sort.Strings(curGroup.ClientIDs)
	}
}

func (s *ClientServiceProvider) GetAllByClientID(ctx context.Context, clientID string) []*clientdata.Client {
	return s.repo.GetAllByClientAuthID(ctx, clientID)
}

func (s *ClientServiceProvider) GetAll(ctx context.Context) []*clientdata.Client {
	return s.repo.GetAllClients(ctx)
}

// ForgetUserGroup removes the user group name from the own list (allowed user groups) of every client of the tenant
// of ctx, obsolete ones too, and returns each client changed with the list it has left.
func (s *ClientServiceProvider) ForgetUserGroup(ctx context.Context, name string) (map[string][]string, error) {
	changed := map[string][]string{}
	for _, c := range s.repo.GetAllWithObsolete(ctx) {
		own := c.GetAllowedUserGroups()
		if !slices.Contains(own, name) {
			continue
		}
		left := slices.DeleteFunc(slices.Clone(own), func(ug string) bool { return ug == name })
		if left == nil {
			left = []string{}
		}
		c.SetAllowedUserGroups(left)
		if err := s.repo.SaveAdmin(ctx, c); err != nil {
			return changed, err
		}
		changed[c.GetID()] = left
	}
	return changed, nil
}

func (s *ClientServiceProvider) GetUserClients(ctx context.Context, groups []*cgroups.ClientGroup, user User) []*clientdata.Client {
	return s.repo.GetUserClients(ctx, user, groups)
}

func (s *ClientServiceProvider) GetFilteredUserClients(ctx context.Context, user User, filterOptions []query.FilterOption, groups []*cgroups.ClientGroup) ([]*clientdata.CalculatedClient, error) {
	return s.repo.GetFilteredUserClients(ctx, user, filterOptions, groups)
}

func (s *ClientServiceProvider) StartClient(
	ctx context.Context, clientAuthID, clientID string, sshConn ssh.Conn, connectedHost string, authMultiuseCreds bool,
	req *chshare.ConnectionRequest, clog *logger.Logger,
) (_ *clientdata.Client, retErr error) {
	clog.Debugf("Starting client session: %s", clientID)
	entered := time.Now()
	repo := s.GetRepo()

	clientAddr := sshConn.RemoteAddr().String()
	clientHost, _, err := net.SplitHostPort(clientAddr)
	if err != nil {
		return nil, fmt.Errorf("failed to get host for address %q: %v", clientAddr, err)
	}

	// if client id is in use, deny connection
	client, err := repo.GetByID(ctx, clientID)
	if err != nil {
		return nil, fmt.Errorf("failed to get client by id %q: %w", clientID, err)
	}

	// the client's own remotes; tunnels kept from its previous session are appended after them
	ownRemotes := len(req.Remotes)
	var prev []*clienttunnel.Tunnel
	var restores []*restoreTunnel

	// if found existing client
	if client != nil {
		clog.Debugf("found existing client %s", clientID)
		var sessionReUsed = false
		if req.SessionID != "" && req.SessionID == client.GetSessionID() {
			// Stored previous session id and the session id of the connection attempt are equal
			sessionReUsed = true
			clog.Debugf("resuming existing session %s for client %s [%s]", req.SessionID, client.GetName(), clientID)
		}

		if client.IsConnected() && !sessionReUsed {
			clog.Debugf("client is already connected:  %s", clientID)
			return nil, fmt.Errorf("client is already connected: %s [%s]", client.GetName(), clientID)
		}

		clog.Infof("tunnels to create %d: %v", len(req.Remotes), req.Remotes)
	}

	// check if client auth ID is already used by another client
	if !authMultiuseCreds && s.isClientAuthIDInUse(ctx, clientAuthID, clientID) {
		clog.Debugf("client auth ID is already in use: %s: %q: ", clientID, clientAuthID)
		return nil, fmt.Errorf("client auth ID is already in use: %q", clientAuthID)
	}

	// the tunnels of its previous session: of the stored client, and only those the cache has too when this process
	// held it (#96); restoring never fails the connect
	var restored []*models.Remote
	prev, restored, restores = s.restoreAtConnect(ctx, clog, clientID, client, req.Remotes, req.Version, sshConn)
	if len(restored) > 0 {
		clog.Infof("old tunnels to re-establish %d: %v", len(restored), restored)
		req.Remotes = append(req.Remotes, restored...)
	}

	// From here to the save, the starts of one client run one at a time, and a start never replaces the connection
	// of a newer one (connections of the same client session that overlap: the device left the older one). No other
	// check refuses the connection from here on: the connection it replaces can be closed.
	unlock, err := s.lockStart(ctx, clientID, sshConn, connectAcceptedAt(ctx, entered))
	if err != nil {
		clog.Infof("client %s: %v", clientID, err)
		return nil, err
	}
	defer unlock()
	// as the newest start of the client left it (the cache's own client, when it has one)
	if cur, err := repo.GetByID(ctx, clientID); err == nil && cur != nil {
		client = cur
	}
	// a connection of the same client session this one replaces: the client left it (it may not have ended yet)
	var replaced ssh.Conn
	var replacedTunnels []*clienttunnel.Tunnel
	if client != nil && client.IsConnected() && client.GetConnection() != sshConn {
		replaced = client.GetConnection()
		replacedTunnels = client.GetTunnels()
	}

	var (
		stored *models.Attributes
		absent bool // the store has no record of the client: it is new to the server (or was deleted)
	)
	if client == nil || repo.readsAttributesAtConnect() {
		// a process that doesn't cache every stored client (a device process) may know this one only in the store,
		// and one that sees no changes may have cached it before an administrator changed its tags, or deleted it
		stored, absent = repo.storedAttributes(ctx, clientID, clog)
	}

	client = clientdata.NewClientFromConnRequest(ctx, client, clientAuthID, clientID, req, clientHost, connectedHost, sshConn, clog)
	// a start that fails from here on leaves nothing of this connection (still under the start lock: deferred after
	// the unlock)
	installed := client
	defer func() {
		if retErr != nil {
			s.abandonStart(installed, sshConn, clog)
		}
	}()
	switch {
	case stored != nil:
		// tags and labels are kept by the server: a device with a stored record keeps them
		client.SetAttributes(*stored)
	case absent && repo.readsAttributesAtConnect():
		// a device deleted meanwhile that this process still caches is new again: it takes what it reports, not the
		// tags of the deleted record
		client.SetAttributes(models.Attributes{Tags: req.Tags, Labels: req.Labels})
	}

	if replaced != nil {
		// the client has this connection now: the end of the replaced one doesn't disconnect it. Its streams end as
		// lost now (resumable ones pause), not when its silence is noticed; its tunnels stop before those of this
		// connection start, so that they get their ports again
		clog.Infof("client %s connected again: closing its previous connection", clientID)
		go func() { _ = replaced.Close() }() // a dead TCP connection must not hold the connect
		s.stopReplacedTunnels(clientID, replacedTunnels, clog)
	}

	client.SetConnected()
	// tunnels started again keep their ids
	client.KeepTunnelIDsAbove(prev)

	s.UpdateClientStatus(ctx)

	skip := &skipped{}
	if !client.IsPaused() {
		// a remote the organization's public ports or the device refuse is skipped: the connect never fails for it
		_, err = s.startClientTunnels(client, req.Remotes, clog, connectOpenedBy(ownRemotes), connectRestores(ownRemotes, restores), skip)

		if err != nil {
			return nil, err
		}
	}

	if s.beforeConnectSave != nil {
		s.beforeConnectSave()
	}

	err = repo.Save(ctx, client)
	if err != nil {
		return nil, err
	}
	unlock()
	s.recheckPortsAfterSave(ctx, client, clog)
	if s.connectNoter != nil {
		s.connectNoter(context.WithoutCancel(ctx), client) // returns at once
	}
	if len(skip.retry) > 0 {
		go s.retryGuarded(client, skip.retry, clog)
	}

	// TODO: (rs): should we keep this?
	totalClients := repo.GetAllActiveClients(ctx)
	s.log().Debugf("total clients = %d (last: %s)", len(totalClients), client.GetName())

	return client, nil
}

// abandonStart undoes a start of client on conn that failed after it put conn into the client: its tunnels stop,
// and the client is disconnected when conn is still its connection (no one answers for the refused connection: a
// device starting again, with any session, isn't refused as already connected).
func (s *ClientServiceProvider) abandonStart(client *clientdata.Client, conn ssh.Conn, clog *logger.Logger) {
	if client.GetConnection() != conn {
		return
	}
	for _, t := range client.GetTunnels() {
		if err := t.Terminate(true); err != nil {
			clog.Infof("client %s: stopping tunnel %s of a refused connection: %v", client.GetID(), t.ID, err)
		}
	}
	if client.ConnectionEnded(conn) {
		clog.Infof("client %s: its connection was refused: disconnected", client.GetID())
	}
}

// acceptedAtKey is the context key of the time a device's connection was accepted (WithConnectAcceptedAt).
type acceptedAtKey struct{}

// WithConnectAcceptedAt is ctx telling StartClient when the device's connection was accepted: of two overlapping
// connections of a client, the one accepted later is the device's.
func WithConnectAcceptedAt(ctx context.Context, at time.Time) context.Context {
	return context.WithValue(ctx, acceptedAtKey{}, at)
}

// connectAcceptedAt is the time WithConnectAcceptedAt put in ctx, else otherwise.
func connectAcceptedAt(ctx context.Context, otherwise time.Time) time.Time {
	if at, ok := ctx.Value(acceptedAtKey{}).(time.Time); ok {
		return at
	}
	return otherwise
}

// clientStart serializes the starts of a client (StartClient): newest is when the connection of the newest start that
// got in was accepted.
type clientStart struct {
	mu     sync.Mutex
	newest time.Time
}

// errNewerConnection refuses a start of a client whose connection is older than one already in place.
var errNewerConnection = errors.New("a newer connection of the client is in place")

// lockStart takes the start lock of client clientID for the
// connection conn accepted at acceptedAt, and returns its release (it may be called more than once). It refuses
// when a connection accepted later already got in. The lock is held only while a start installs its connection and
// tunnels (a replaced connection's tunnels are waited for at most replacedStopFor): a stalled start of the same client
// waits, other clients never do.
func (s *ClientServiceProvider) lockStart(ctx context.Context, clientID string, conn ssh.Conn, acceptedAt time.Time) (func(), error) {
	tid, _ := tenant.FromContext(ctx) // the device's: the connection's context carries it
	v, _ := s.clientStarts.LoadOrStore(string(tid)+"\x00"+clientID, &clientStart{})
	st := v.(*clientStart)
	st.mu.Lock()
	if st.newest.After(acceptedAt) {
		st.mu.Unlock()
		return nil, errNewerConnection
	}
	st.newest = acceptedAt
	if s.afterStartLocked != nil {
		s.afterStartLocked(conn)
	}
	return sync.OnceFunc(st.mu.Unlock), nil
}

// replacedStopFor limits how long a connect waits for the tunnels of the connection it replaces to stop.
const replacedStopFor = 3 * time.Second

// stopReplacedTunnels stops tunnels, those of a connection of the client that a newer one replaces, and waits until
// they no longer listen, up to replacedStopFor: a connect isn't held longer, its tunnels may then not get their ports
// (logged). They stop as when their connection ends: nothing is recorded as closed.
func (s *ClientServiceProvider) stopReplacedTunnels(clientID string, tunnels []*clienttunnel.Tunnel, clog *logger.Logger) {
	if len(tunnels) == 0 {
		return
	}
	var wg sync.WaitGroup
	for _, t := range tunnels {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					clog.Errorf("client %s: stopping tunnel %s of its previous connection: %v", clientID, t.ID, r)
				}
			}()
			t.CutProxy() // its requests can't finish on the replaced connection: they don't hold the connect
			if err := t.Terminate(true); err != nil {
				clog.Infof("client %s: stopping tunnel %s of its previous connection: %v", clientID, t.ID, err)
			}
		}()
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	limit := cmp.Or(s.replacedStopFor, replacedStopFor)
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		clog.Infof("client %s: the tunnels of its previous connection didn't stop within %s; connecting all the same", clientID, limit)
	}
}

// StartClientTunnels returns a new tunnel for each requested remote or nil if error occurred
func (s *ClientServiceProvider) StartClientTunnels(ctx context.Context, client *clientdata.Client, remotes []*models.Remote) ([]*clienttunnel.Tunnel, error) {
	s.logger.Debugf("starting client tunnels: %s", client.GetID())

	newTunnels, err := s.startClientTunnels(client, remotes, s.log(), func(int) string { return portuse.OpenedByAPI }, nil, nil)
	if err != nil {
		return nil, err
	}

	err = s.repo.Save(ctx, client)
	if err != nil {
		return nil, err
	}

	return newTunnels, err
}

// connectOpenedBy says who opened the i-th tunnel started at a client's connect (public-port use): the first own
// are the client's own remotes, the rest are kept from its previous session.
func connectOpenedBy(own int) func(i int) string {
	return func(i int) string {
		if i < own {
			return portuse.OpenedByDevice
		}
		return portuse.OpenedByStored
	}
}

// connectRestores says how the i-th tunnel started at a client's connect is started again: nil for the first own (the
// client's own remotes), restores[i-own] for the rest (kept from its previous session).
func connectRestores(own int, restores []*restoreTunnel) func(i int) *restoreTunnel {
	return func(i int) *restoreTunnel {
		if i < own || i-own >= len(restores) {
			return nil
		}
		return restores[i-own]
	}
}

// skipped collects, at a client's connect, the remotes that were skipped because whether their device needs approved
// access requests couldn't be known (ErrCodeAccessRequestUnknown): they are tried again later (retryGuarded).
type skipped struct {
	retry []retryRemote
}

type retryRemote struct {
	remote   *models.Remote
	openedBy string
	// restore: a tunnel of the client's previous session (nil: not)
	restore *restoreTunnel
}

// guardRetryEvery is how often retryGuarded tries again (tests shorten it).
var guardRetryEvery = 30 * time.Second

// retryGuarded tries the remotes of client again, every guardRetryEvery while the client stays connected, until
// each is started or refused for good.
func (s *ClientServiceProvider) retryGuarded(client *clientdata.Client, pending []retryRemote, clog *logger.Logger) {
	ticker := time.NewTicker(guardRetryEvery)
	defer ticker.Stop()
	var done <-chan struct{}
	if ctx := client.GetContext(); ctx != nil {
		done = ctx.Done()
	}
	for len(pending) > 0 {
		select {
		case <-done:
			return
		case <-ticker.C:
		}
		if !client.IsConnected() {
			return
		}
		pending = s.givenUp(client, pending, time.Now(), clog)
		if len(pending) == 0 {
			return
		}
		remotes := make([]*models.Remote, 0, len(pending))
		for _, p := range pending {
			r := *p.remote
			if r.LocalPortRandom && p.restore == nil { // a port is picked again
				r.LocalHost, r.LocalPort, r.LocalPortRandom = "", "", false
			}
			remotes = append(remotes, &r)
		}
		by := pending
		skip := &skipped{}
		started, err := s.startClientTunnels(client, remotes, clog, func(i int) string { return by[i].openedBy },
			func(i int) *restoreTunnel { return by[i].restore }, skip)
		if err != nil {
			clog.Errorf("client %s: tunnels not started again: %v", client.GetID(), err)
			return
		}
		pending = skip.retry
		if len(started) > 0 {
			if err := s.repo.Save(client.GetContext(), client); err != nil {
				clog.Errorf("client %s: saving the tunnels started again: %v", client.GetID(), err)
			}
		}
	}
}

// givenUp returns pending without the tunnels started again that are given up at now (logged): those that waited
// s.restoreRetryFor, and those that ended meanwhile. Such a tunnel isn't among the client's tunnels while it waits (it
// isn't listed, nor saved): it never opens after its end time, nor long after the device connected.
func (s *ClientServiceProvider) givenUp(client *clientdata.Client, pending []retryRemote, now time.Time, clog *logger.Logger) []retryRemote {
	res := pending[:0]
	for _, p := range pending {
		why := ""
		if p.restore != nil {
			why = p.restore.ended(now)
			if why == "" && !now.Before(p.restore.giveUpAt) {
				why = "its device's access check didn't answer in time"
			}
		}
		if why != "" {
			clog.Infof("client %s: tunnel %s (%s) is not started again: %s", client.GetID(), p.restore.id, p.remote.Remote(), why)
			continue
		}
		res = append(res, p)
	}
	return res
}

// startClientTunnels starts a tunnel to each of remotes; openedBy(i) says who opened the i-th (portuse.OpenedBy*),
// restore(i) (nil: none) whether it is a tunnel of the client's previous session started again, and how. A remote
// that the organization's public ports or the device refuse (refusal) is returned as its error, or, with skip (a
// client's connect), skipped and logged, and the others are started; skip collects those to try again. A tunnel
// started again that can't be started is skipped and logged: the connect never fails for it.
func (s *ClientServiceProvider) startClientTunnels(client *clientdata.Client, remotes []*models.Remote, clog *logger.Logger,
	openedBy func(i int) string, restore func(i int) *restoreTunnel, skip *skipped) ([]*clienttunnel.Tunnel, error) {
	skipRefused := skip != nil
	if restore == nil {
		restore = func(int) *restoreTunnel { return nil }
	}
	err := s.portDistributor.Refresh()
	if err != nil {
		return nil, err
	}

	tunnels := make([]*clienttunnel.Tunnel, 0, len(remotes))
	for i, remote := range remotes {
		// before a port is taken for it, so that a refused remote is answered as such; startTunnel checks again
		if err := s.checkPorts(client, remote); err != nil {
			if skipRefused { // a refusal by the public ports
				s.skipRefused(client, remote, clog, openedBy(i), err)
				continue
			}
			return nil, err
		}

		rt := restore(i)
		notRestored := func(err error) {
			clog.Infof("client %s: tunnel %s (%s) is not started again: %v", client.GetID(), rt.id, remote.Remote(), err)
		}
		if rt != nil {
			if err := s.restorePort(remote, rt, clog); err != nil {
				notRestored(err)
				continue
			}
		}

		if !remote.IsLocalSpecified() {
			clog.Debugf("no local specified")
			port, err := s.portDistributor.GetRandomPort(remote.Protocol)
			if err != nil {
				if rt != nil { // the connect never fails for a tunnel started again
					notRestored(err)
					continue
				}
				return nil, err
			}
			remote.LocalPort = strconv.Itoa(port)
			remote.LocalHost = models.ZeroHost
			remote.LocalPortRandom = true
			clog.Debugf("using random port %s", remote.LocalPort)
		} else {
			clog.Debugf("checking local port %s", remote.LocalPort)
			if err := s.checkLocalPort(remote.Protocol, remote.LocalPort); err != nil {
				if rt != nil {
					notRestored(err)
					continue
				}
				return nil, err
			}
		}

		clog.Debugf("initiating tunnel %+v", remote)

		var acl *clienttunnel.TunnelACL
		if remote.ACL != nil {
			var err error
			acl, err = clienttunnel.ParseTunnelACL(*remote.ACL)
			if err != nil {
				if rt != nil {
					notRestored(err)
					continue
				}
				return nil, err
			}
		}

		clog.Debugf("starting tunnel: %s", remote)
		t, err := s.startTunnel(client, remote, acl, openedBy(i), rt)
		if err != nil {
			clog.Debugf("failed starting tunnel: %s: %v", remote, err)
			if isRefusal(err) && skipRefused {
				s.skipRefused(client, remote, clog, openedBy(i), err)
				if hasErrCode(err, ErrCodeAccessRequestUnknown) {
					if rt != nil && rt.giveUpAt.IsZero() {
						rt.giveUpAt = time.Now().Add(cmp.Or(s.restoreRetryFor, 2*time.Minute))
					}
					skip.retry = append(skip.retry, retryRemote{remote: remote, openedBy: openedBy(i), restore: rt})
				}
				continue
			}
			if rt != nil {
				notRestored(err)
				continue
			}
			if isRefusal(err) || hasCode(err) {
				return nil, err
			}
			return nil, apiErrors.APIError{
				HTTPStatus: http.StatusConflict,
				Err:        fmt.Errorf("unable to start tunnel: %s", err),
			}
		}
		tunnels = append(tunnels, t)
	}

	return tunnels, nil
}

// isRefusal says whether err is the refusal of a tunnel by the organization's public ports, by the device
// (clienttunnel.ErrDeviceRefuses, or an API error ERR_CODE_DEVICE_REFUSES_SERVER) or by the PortGuard (a device that
// needs approved access requests).
func isRefusal(err error) bool {
	var ae apiErrors.APIError
	return portsRefusal(err) != "" || errors.Is(err, clienttunnel.ErrDeviceRefuses) ||
		(errors.As(err, &ae) && (ae.ErrCode == publicports.ErrCodeDeviceRefusesServer || ae.ErrCode == ErrCodeAccessRequestRequired ||
			ae.ErrCode == ErrCodeAccessRequestUnknown))
}

// hasErrCode says whether err is an API error with code.
func hasErrCode(err error, code string) bool {
	var ae apiErrors.APIError
	return errors.As(err, &ae) && ae.ErrCode == code
}

// hasCode says whether err is an API error with a code (answered as it is, not as "unable to start tunnel").
func hasCode(err error) bool {
	var ae apiErrors.APIError
	return errors.As(err, &ae) && ae.ErrCode != ""
}

// portsRefusal is the publicports code of err when it is a refusal by the organization's public ports; "" if not.
func portsRefusal(err error) string {
	var ae apiErrors.APIError
	if !errors.As(err, &ae) {
		return ""
	}
	switch ae.ErrCode {
	case publicports.ErrCodeOff, publicports.ErrCodeListRequired, publicports.ErrCodeListTooWide, publicports.ErrCodeUnknown:
		return ae.ErrCode
	}
	return ""
}

// skipRefused logs that remote of client, refused with err at the client's connect, isn't started, and records the
// refused opener (public ports).
func (s *ClientServiceProvider) skipRefused(client *clientdata.Client, remote *models.Remote, clog *logger.Logger, openedBy string, err error) {
	clog.Infof("client %s: tunnel to %s not started: %s", client.GetID(), remote, err)
	code := portsRefusal(err)
	if code == "" || s.portUse == nil {
		return
	}
	port, _ := strconv.Atoi(remote.LocalPort)
	tid, _ := tenant.FromContext(client.GetContext())
	now := time.Now()
	for _, p := range portProtocols(*remote) {
		s.portUse.Opened(client.GetContext(), portuse.Open{Tenant: tid, Port: port, Protocol: p, ClientID: client.GetID(),
			Scheme: schemeOf(*remote), OpenedBy: openedBy, At: now, Username: openerName(*remote, openedBy),
			ACLClass: publicports.Why(publicports.List, remote.ACL), Refused: code})
	}
}

func (s *ClientServiceProvider) checkLocalPort(protocol, port string) error {
	localPort, err := strconv.Atoi(port)
	if err != nil {
		return apiErrors.NewAPIError(http.StatusBadRequest, "", fmt.Sprintf("Invalid local port: %s.", port), err)
	}

	if !s.portDistributor.IsPortAllowed(localPort) {
		return apiErrors.NewAPIError(http.StatusBadRequest, "", fmt.Sprintf("Local port %d is not among allowed ports.", localPort), nil)
	}

	if s.portDistributor.IsPortBusy(protocol, localPort) {
		return apiErrors.NewAPIError(http.StatusConflict, "", fmt.Sprintf("Local port %d already in use.", localPort), nil)
	}

	return nil
}

// ConnectionEnded is Terminate for the end of one connection. The client stays connected when it has a newer one.
func (s *ClientServiceProvider) ConnectionEnded(ctx context.Context, client *clientdata.Client, conn ssh.Conn) (bool, error) {
	if !client.ConnectionEnded(conn) {
		s.log().Infof("an old connection of client %s ended: it has a newer one", client.GetID())
		return false, nil
	}
	return true, s.Terminate(ctx, client)
}

func (s *ClientServiceProvider) Terminate(ctx context.Context, client *clientdata.Client) error {
	s.log().Infof("terminating client: %s: %s", client.GetID(), client.GetName())
	keepDisconnectedClientsDuration := s.repo.GetKeepDisconnectedClients()
	if keepDisconnectedClientsDuration != nil && *keepDisconnectedClientsDuration == 0 {
		return s.repo.Delete(ctx, client)
	}

	client.SetDisconnectedNow()

	// Do not save if client doesn't exist in repo - it was force deleted
	existing, err := s.repo.GetByID(ctx, client.GetID())
	if err != nil {
		return err
	}
	if existing == nil {
		return nil
	}

	s.UpdateClientStatus(ctx)

	return s.repo.Save(ctx, client)
}

// ForceDelete deletes client from repo regardless off KeepDisconnectedClients setting,
// if client is active it will be closed
func (s *ClientServiceProvider) ForceDelete(ctx context.Context, client *clientdata.Client) error {
	s.logger.Debugf("force deleting client: %s", client.GetID())

	if client.IsConnected() {
		if err := client.Close(); err != nil {
			return err
		}
	}
	return s.repo.Delete(ctx, client)
}

func (s *ClientServiceProvider) DeleteOffline(ctx context.Context, clientID string) error {
	s.logger.Debugf("deleting offline client: %s", clientID)

	existing, err := s.getExistingClientByID(ctx, clientID)
	if err != nil {
		return err
	}

	if existing.IsConnected() {
		return apiErrors.APIError{
			Message:    "Client is active, should be disconnected",
			HTTPStatus: http.StatusBadRequest,
		}
	}

	return s.repo.Delete(ctx, existing)
}

// isClientAuthIDInUse returns true when the client with different id exists for the client auth
func (s *ClientServiceProvider) isClientAuthIDInUse(ctx context.Context, clientAuthID, clientID string) bool {
	for _, client := range s.repo.GetAllByClientAuthID(ctx, clientAuthID) {
		if client.GetID() != clientID {
			return true
		}
	}
	return false
}

func (s *ClientServiceProvider) SetACL(ctx context.Context, clientID string, allowedUserGroups []string) error {
	client, err := s.getExistingClientByID(ctx, clientID)
	if err != nil {
		return err
	}

	client.SetAllowedUserGroups(allowedUserGroups)

	return s.repo.SaveAdmin(ctx, client)
}

func (s *ClientServiceProvider) SetUpdatesStatus(ctx context.Context, clientID string, updatesStatus *models.UpdatesStatus) error {
	client, err := s.getExistingClientByID(ctx, clientID)
	if err != nil {
		return err
	}

	client.SetUpdatesStatus(updatesStatus)

	return s.repo.Save(ctx, client)
}

func (s *ClientServiceProvider) SetIPAddresses(ctx context.Context, clientID string, IPAddresses *models.IPAddresses) error {
	client, err := s.getExistingClientByID(ctx, clientID)
	if err != nil {
		return err
	}

	client.SetIPAddresses(IPAddresses)

	return s.repo.Save(ctx, client)
}

func (s *ClientServiceProvider) SetLastHeartbeat(ctx context.Context, clientID string, heartbeat time.Time) error {
	existing, err := s.getExistingClientByID(ctx, clientID)
	if err != nil {
		return err
	}
	existing.SetLastHeartbeatAt(&heartbeat)
	return nil
}

// CheckClientAccess returns nil if a given user may use a given client: through their groups, and through the
// AccessGate for anything on the device. Otherwise, APIError with 403 is returned.
func (s *ClientServiceProvider) CheckClientAccess(ctx context.Context, clientID string, user User, groups []*cgroups.ClientGroup) error {
	_, err := s.CheckClientAccessFor(ctx, clientID, user, groups, Use{Kind: UseDevice})
	return err
}

// CheckClientAccessFor implements ClientService.
func (s *ClientServiceProvider) CheckClientAccessFor(ctx context.Context, clientID string, user User, groups []*cgroups.ClientGroup, use Use) (time.Time, error) {
	existing, err := s.getExistingClientByID(ctx, clientID)
	if err != nil {
		return time.Time{}, err
	}
	return s.CheckClientsAccessFor(ctx, []*clientdata.Client{existing}, user, groups, use)
}

// CheckClientVisible implements ClientService.
func (s *ClientServiceProvider) CheckClientVisible(ctx context.Context, clientID string, user User, groups []*cgroups.ClientGroup) error {
	existing, err := s.getExistingClientByID(ctx, clientID)
	if err != nil {
		return err
	}
	return checkGroupsAccess([]*clientdata.Client{existing}, user, groups)
}

// CheckClientsAccess returns nil if a given user may use all of the given clients (as CheckClientAccess).
// Otherwise, APIError with 403 is returned.
func (s *ClientServiceProvider) CheckClientsAccess(ctx context.Context, clients []*clientdata.Client, user User, clientGroups []*cgroups.ClientGroup) error {
	_, err := s.CheckClientsAccessFor(ctx, clients, user, clientGroups, Use{Kind: UseDevice})
	return err
}

// CheckClientsAccessFor checks the user's groups, then the gate, and returns the earliest end of an approval relied on.
func (s *ClientServiceProvider) CheckClientsAccessFor(ctx context.Context, clients []*clientdata.Client, user User, clientGroups []*cgroups.ClientGroup, use Use) (time.Time, error) {
	if err := checkGroupsAccess(clients, user, clientGroups); err != nil {
		return time.Time{}, err
	}
	if s.gate == nil || user.IsAdmin() {
		return time.Time{}, nil
	}
	return s.gate.AllowAll(ctx, user, clients, clientGroups, use)
}

// checkGroupsAccess returns nil if a given user has access to all of the given clients through their groups.
func checkGroupsAccess(clients []*clientdata.Client, user User, clientGroups []*cgroups.ClientGroup) error {
	if user.IsAdmin() {
		return nil
	}

	var clientsWithNoAccess []string
	userGroups := user.GetGroups()
	for _, client := range clients {
		if client.HasAccessViaUserGroups(userGroups) || client.UserGroupHasAccessViaClientGroup(userGroups, clientGroups) {
			continue
		}

		clientsWithNoAccess = append(clientsWithNoAccess, client.GetID())
	}

	if len(clientsWithNoAccess) > 0 {
		return apiErrors.APIError{
			Message:    fmt.Sprintf("Access denied to client(s) with ID(s): %v", strings.Join(clientsWithNoAccess, ", ")),
			HTTPStatus: http.StatusForbidden,
		}
	}

	return nil
}

// getExistingClientByID returns non-nil client by id. If not found or failed to get a client - an error is returned.
func (s *ClientServiceProvider) getExistingClientByID(ctx context.Context, clientID string) (*clientdata.Client, error) {
	if clientID == "" {
		return nil, apiErrors.APIError{
			Message:    "Client id is empty",
			HTTPStatus: http.StatusBadRequest,
		}
	}

	existing, err := s.repo.GetByID(ctx, clientID)
	if err != nil {
		return nil, fmt.Errorf("failed to find a client with id=%q: %w", clientID, err)
	}

	if existing == nil {
		return nil, apiErrors.APIError{
			Message:    fmt.Sprintf("Client with id=%q not found.", clientID),
			HTTPStatus: http.StatusNotFound,
		}
	}

	return existing, nil
}

// TODO: (rs): can this move to the tunnel package?
func (s *ClientServiceProvider) FindTunnelByRemote(c *clientdata.Client, r *models.Remote) *clienttunnel.Tunnel {
	for _, tunnel := range c.GetTunnels() {
		if tunnel.Equals(r) {
			return tunnel
		}
	}
	return nil
}

// TODO: (rs): can this move to the tunnel package?
func (s *ClientServiceProvider) FindTunnel(c *clientdata.Client, id string) *clienttunnel.Tunnel {
	for _, tunnel := range c.GetTunnels() {
		if tunnel.ID == id {
			return tunnel
		}
	}
	return nil
}

// SetTunnelHostInTunnels makes each tunnel started from now on carry [server] tunnel_host, the name of this server,
// so that links to it name the server holding it when several servers share the clients. Set during
// initialization.
// SetMeter counts the bytes of the tunnels started from now on in m (usage metering). Set during initialization.
func (s *ClientServiceProvider) SetMeter(m *metering.Meter) {
	s.meter = m
}

// SetTunnelActivity records the connections of the tunnels started from now on in r (tunnel activity; nil: not
// recorded). Set during initialization.
func (s *ClientServiceProvider) SetTunnelActivity(r *tunnelactivity.Recorder) {
	s.activity = r
}

// tunnelActivity returns the handle that records the connections of client's tunnel id, which listens on localPort
// and reaches remote's target; nil when recording is off.
func (s *ClientServiceProvider) tunnelActivity(client *clientdata.Client, id string, remote *models.Remote, localPort string) *tunnelactivity.Tunnel {
	if s.activity == nil {
		return nil
	}
	tid, _ := tenant.FromContext(client.GetContext())
	port, _ := strconv.Atoi(localPort)
	scheme := ""
	if remote.Scheme != nil {
		scheme = *remote.Scheme
	}
	return s.activity.Tunnel(tunnelactivity.Target{
		TenantID:  tid,
		ClientID:  client.GetID(),
		TunnelID:  id,
		Protocol:  tunnelactivity.ProtocolTCP,
		Scheme:    scheme,
		LocalPort: port,
		Remote:    remote.Remote(),
	})
}

// TunnelRates gives the bandwidth of each tunnel connection of a tenant, in bytes per second in each direction
// (billing.Enforcer).
type TunnelRates interface {
	RateFunc(tid tenant.ID) func() int64
}

// SetTunnelRates limits the connections of the tunnels started from now on (billing limits). Set during
// initialization.
func (s *ClientServiceProvider) SetTunnelRates(r TunnelRates) {
	s.tunnelRates = r
}

// tunnelRate returns the rate of a new tunnel of client; nil: unlimited.
func (s *ClientServiceProvider) tunnelRate(client *clientdata.Client) clienttunnel.RateFunc {
	if s.tunnelRates == nil {
		return nil
	}
	tid, _ := tenant.FromContext(client.GetContext())
	if f := s.tunnelRates.RateFunc(tid); f != nil {
		return f
	}
	return nil
}

// tunnelBytes returns the byte counters of a new tunnel of client, in the client's tenant; nil without a meter.
func (s *ClientServiceProvider) tunnelBytes(client *clientdata.Client) *metering.TunnelBytes {
	if s.meter == nil {
		return nil
	}
	tid, _ := tenant.FromContext(client.GetContext())
	return s.meter.Tunnel(tid, client.GetID())
}

// streamBytes is tunnelBytes for a stream that ends at this server (OpenStream, OpenSession): what it carries toward the
// user goes on through the API, where it is counted again (metering.StreamBytesToUser).
func (s *ClientServiceProvider) streamBytes(client *clientdata.Client) *metering.TunnelBytes {
	if s.meter == nil {
		return nil
	}
	tid, _ := tenant.FromContext(client.GetContext())
	return s.meter.Stream(tid, client.GetID())
}

// OpenStream connects to req's target through client (clienttunnel.OpenStream), counted and limited as the client's
// tunnels, and recorded as a proxied connection without a tunnel.
func (s *ClientServiceProvider) OpenStream(ctx context.Context, client *clientdata.Client, req clienttunnel.StreamRequest) (io.ReadWriteCloser, error) {
	if err := refuseFor(client, refuseStream); err != nil {
		return nil, err
	}
	conn := client.GetConnection()
	if conn == nil {
		return nil, clienttunnel.ErrDeviceGone
	}
	return clienttunnel.OpenStream(ctx, conn, req, clienttunnel.StreamOptions{
		Bytes:    s.streamBytes(client),
		Rate:     s.tunnelRate(client),
		Activity: s.streamActivity(client, req),
	})
}

// streamActivity records a stream of OpenStream as a proxied connection without a tunnel; with its person (a
// browser terminal, a drive) when the request names one, readable on the server.
func (s *ClientServiceProvider) streamActivity(client *clientdata.Client, req clienttunnel.StreamRequest) *tunnelactivity.Tunnel {
	remote := &models.Remote{RemoteHost: req.Host, RemotePort: strconv.Itoa(req.Port), Scheme: &req.Scheme}
	a := s.tunnelActivity(client, "", remote, "").WithProtocol(tunnelactivity.ProtocolProxy)
	if req.Host == introduce.RelayHost { // a web page's connection: it encrypts to the device itself
		a = a.WithPerson("", tunnelactivity.EncryptionDevice)
	}
	if req.Person != "" {
		a = a.WithPerson(req.Person, tunnelactivity.EncryptionServer)
	}
	return a
}

// OpenSession connects a person to req's target through client (clienttunnel.OpenSession): encrypted to the device
// when the client said at connect that it can take procy-connect channels. Counted, limited and recorded as
// OpenStream, as a person's connection.
func (s *ClientServiceProvider) OpenSession(ctx context.Context, client *clientdata.Client, req clienttunnel.SessionRequest) (*clienttunnel.Session, error) {
	if err := refuseSessionFor(client, req); err != nil {
		return nil, err
	}
	conn, version, key, resume := client.GetConnectionWithResume() // together: what this very connection said
	if conn == nil {
		return nil, clienttunnel.ErrDeviceGone
	}
	remote := &models.Remote{RemoteHost: req.Host, RemotePort: strconv.Itoa(req.Port), Scheme: &req.Scheme}
	dev := clienttunnel.DeviceConnect{Version: version, DeviceKey: key, ResumeVersion: resume}
	return clienttunnel.OpenSession(ctx, conn, dev, req, clienttunnel.StreamOptions{
		Bytes:    s.streamBytes(client),
		Rate:     s.tunnelRate(client),
		Activity: s.tunnelActivity(client, "", remote, ""),
	})
}

func (s *ClientServiceProvider) SetTunnelHostInTunnels(on bool) {
	s.tunnelHostInTunnels = on
}

func (s *ClientServiceProvider) SetCaddyAPI(capi caddy.API) {
	// unguarded as set during initialization
	s.caddyAPI = capi
}

// StartTunnel starts a tunnel of client to remote, or returns the one that exists. Who opened it is unknown
// (public-port use); see startTunnel.
func (s *ClientServiceProvider) StartTunnel(
	client *clientdata.Client,
	remote *models.Remote,
	acl *clienttunnel.TunnelACL) (tunnel *clienttunnel.Tunnel, err error) {
	return s.startTunnel(client, remote, acl, portuse.OpenedByUnknown, nil)
}

// startTunnel is StartTunnel, recording a new tunnel's public port as opened by openedBy. With rt, it starts a tunnel
// of the client's previous session again: with its id (unless a tunnel of the client has it), its creation time, its
// auto-close time counted from then, and its idle timeout counted from rt.idleSince until a connection comes; not
// once it ended (restoreTunnel.ended).
func (s *ClientServiceProvider) startTunnel(
	client *clientdata.Client,
	remote *models.Remote,
	acl *clienttunnel.TunnelACL,
	openedBy string,
	rt *restoreTunnel) (tunnel *clienttunnel.Tunnel, err error) {
	unlock := s.lockTunnels(client)
	defer unlock()
	// both before an existing tunnel is returned and before anything listens; at connect, the caller skips these
	// refusals instead of failing the connect (public ports, task A2)
	if err := refuseFor(client, refuseTunnel); err != nil {
		return nil, err
	}
	if err := s.checkPorts(client, remote); err != nil {
		return nil, err
	}
	if s.portGuard != nil {
		if err := s.portGuard(client); err != nil {
			return nil, err
		}
	}
	if s.afterPortsCheck != nil {
		s.afterPortsCheck()
	}
	if rt != nil {
		if why := rt.ended(time.Now()); why != "" {
			return nil, errors.New(why)
		}
	}
	tunnel = s.FindTunnelByRemote(client, remote)
	// tunnel exists
	if tunnel != nil {
		return tunnel, nil
	}

	s.log().Debugf("starting tunnel: %s", remote)

	id := ""
	if rt != nil && rt.id != "" && s.FindTunnel(client, rt.id) == nil {
		id = rt.id
	} else {
		id = client.NewTunnelID()
	}

	ctx := client.GetContext()
	cancelAutoClose := context.CancelFunc(func() {})
	switch {
	case remote.AutoClose > 0 && rt != nil && !rt.createdAt.IsZero():
		// the tunnel keeps the end time it was opened with
		ctx, cancelAutoClose = context.WithDeadline(ctx, rt.createdAt.Add(remote.AutoClose))
	case remote.AutoClose > 0:
		// ends with the client ctx or after the auto close period; on success
		// cleanupOnAutoCloseDeadlineExceeded releases it once it is done
		ctx, cancelAutoClose = context.WithTimeout(ctx, remote.AutoClose)
	}
	defer func() {
		if err != nil {
			cancelAutoClose()
		}
	}()

	startTunnelProxy := s.tunnelProxyConfig.Enabled && remote.HTTPProxy
	if startTunnelProxy {
		// with its caddy route when it has a subdomain
		tunnel, err = s.startTunnelWithProxy(ctx, client, id, remote, acl)
		if err != nil {
			return nil, err
		}
	} else {
		tunnel, err = s.startRegularTunnel(ctx, client, id, remote, acl)
		if err != nil {
			return nil, err
		}
	}

	if s.tunnelHostInTunnels {
		tunnel.TunnelHost = s.tunnelProxyConfig.Host
	}
	tunnel.Tenant, _ = tenant.FromContext(client.GetContext())
	if rt != nil {
		if !rt.createdAt.IsZero() {
			tunnel.CreatedAt = rt.createdAt
		}
		tunnel.SetActiveSince(rt.idleSince)
	}

	// in case tunnel auto-closed due to auto close - run background task to remove the tunnel from the list
	// TODO: consider to create a separate background task to terminate all inactive tunnels based on some deadline/lastActivity time
	if tunnel.AutoClose > 0 {
		go s.cleanupOnAutoCloseDeadlineExceeded(ctx, cancelAutoClose, tunnel, client)
	}

	if tunnel.IdleTimeoutMinutes > 0 {
		go s.terminateTunnelOnIdleTimeout(ctx, tunnel, client)
	}

	existingTunnels := client.GetTunnels()
	existingTunnels = append(existingTunnels, tunnel)
	client.SetTunnels(existingTunnels)

	s.portOpened(client, tunnel, openedBy)
	return tunnel, nil
}

// SetPublicPorts checks the tunnels started from now on against each organization's public ports mode in p (nil:
// not checked, every mode open). Set during initialization.
func (s *ClientServiceProvider) SetPublicPorts(p *publicports.Policy) {
	s.portPolicy = p
	s.portsEnforcer = nil
	if p != nil {
		s.portsEnforcer = publicports.NewEnforcer(p, s, s.log())
	}
}

// PortsEnforcer is the enforcer of the public ports policy (SetPublicPorts) over this service's tunnels: the one
// EnforcePorts uses, whose failed reads are retried (ProcessEnforcer.SetLifetime). Nil without a policy.
func (s *ClientServiceProvider) PortsEnforcer() *publicports.ProcessEnforcer {
	return s.portsEnforcer
}

// checkPorts is the refusal (an errors.APIError with the publicports code) when the public ports mode of client's
// organization doesn't allow a tunnel to remote; nil when it does. A mode that can't be read refuses
// (ERR_CODE_PUBLIC_PORTS_UNKNOWN).
func (s *ClientServiceProvider) checkPorts(client *clientdata.Client, remote *models.Remote) error {
	if s.portPolicy == nil {
		return nil
	}
	tid, err := clientTenant(client)
	if err != nil {
		return refusalError(publicports.RefusedUnknown)
	}
	mode, err := s.portPolicy.Effective(client.GetContext(), tid)
	if err != nil {
		return refusalError(publicports.RefusedUnknown)
	}
	if r := publicports.Check(mode, *remote); r != nil {
		return refusalError(r)
	}
	return nil
}

// remotesPortsAllow is remotes without those the public ports mode of ctx's organization refuses. A refused remote
// never was a tunnel: its absence among a client's old tunnels doesn't mean that the client's configuration changed.
// All of them when the mode can't be read.
func (s *ClientServiceProvider) remotesPortsAllow(ctx context.Context, remotes []*models.Remote) []*models.Remote {
	if s.portPolicy == nil {
		return remotes
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return remotes
	}
	mode, err := s.portPolicy.Effective(ctx, tid)
	if err != nil {
		return remotes
	}
	var allowed []*models.Remote
	for _, r := range remotes {
		if publicports.Check(mode, *r) == nil {
			allowed = append(allowed, r)
		}
	}
	return allowed
}

// recheckPortsAfterSave closes the tunnels of client, just saved at its connect, that its organization's public
// ports mode refuses now. A client seen for the first time is in the repository only from its save on, after its
// tunnels already listen: a lowering enforced in between (Enforce, CloseRefusedPorts) didn't see it. The mode read
// here is at least as new as that enforcement's: its Forget dropped the cached mode before it looked at the clients,
// so before this save, and a mode cached since was read after it. A mode that can't be read closes nothing, as in an
// enforcement. Takes the client's tunnel lock (startTunnel's), which the caller doesn't hold.
func (s *ClientServiceProvider) recheckPortsAfterSave(ctx context.Context, client *clientdata.Client, clog *logger.Logger) {
	if s.portPolicy == nil || len(client.GetTunnels()) == 0 {
		return
	}
	tid, err := clientTenant(client)
	if err != nil {
		return
	}
	mode, err := s.portPolicy.Effective(client.GetContext(), tid)
	if err != nil {
		clog.Errorf("client %s: public ports not checked again after the connect: %v", client.GetID(), err)
		return
	}
	if _, err := s.closeRefusedPorts(tenant.WithID(ctx, tid), client, mode); err != nil {
		clog.Errorf("client %s: public ports: %v", client.GetID(), err)
	}
}

// lockTunnels takes client's tunnel lock and returns its release.
func (s *ClientServiceProvider) lockTunnels(client *clientdata.Client) func() {
	tid, _ := clientTenant(client)
	m, _ := s.tunnelLocks.LoadOrStore(string(tid)+"\x00"+client.GetID(), &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// SetPortsClosed tells f of each tunnel closed because the public ports no longer allow it (the audit log). Set
// during initialization.
func (s *ClientServiceProvider) SetPortsClosed(f func(ctx context.Context, c *clientdata.Client, closed publicports.Closed)) {
	s.portsClosed = f
}

// EnforcePorts closes the tunnels of tid held by this process that its public ports mode, read afresh, refuses
// (publicports.Enforcer). Without a policy it closes nothing.
func (s *ClientServiceProvider) EnforcePorts(ctx context.Context, tid tenant.ID) ([]publicports.Closed, error) {
	if s.portPolicy == nil {
		return nil, nil
	}
	return s.portsEnforcer.Enforce(ctx, tid)
}

// PortTenants are the tenants whose clients this process holds (publicports.Ports).
func (s *ClientServiceProvider) PortTenants() []tenant.ID {
	return s.GetRepo().Tenants()
}

// CloseRefusedPorts closes the tunnels of tid that this process holds and mode refuses, with their open
// connections (recorded with the reason public_ports), its HTTP proxy and its route, and saves their clients
// (publicports.Ports). Each tunnel closed is told to SetPortsClosed's function.
func (s *ClientServiceProvider) CloseRefusedPorts(ctx context.Context, tid tenant.ID, mode publicports.Mode) ([]publicports.Closed, error) {
	ctx = tenant.WithID(ctx, tid)
	var closed []publicports.Closed
	var errs []error
	for _, c := range s.GetRepo().GetAllClients(ctx) {
		cl, err := s.closeRefusedPorts(ctx, c, mode)
		closed = append(closed, cl...)
		if err != nil {
			errs = append(errs, err)
		}
	}
	return closed, errors.Join(errs...)
}

func (s *ClientServiceProvider) closeRefusedPorts(ctx context.Context, c *clientdata.Client, mode publicports.Mode) ([]publicports.Closed, error) {
	unlock := s.lockTunnels(c)
	defer unlock()
	var closed []publicports.Closed
	var errs []error
	for _, t := range c.GetTunnels() {
		if t.TunnelProtocol == nil {
			continue // a record of a tunnel another process holds
		}
		if publicports.Check(mode, t.Remote) == nil {
			continue
		}
		cl := publicports.Closed{ClientID: c.GetID(), ClientName: c.GetName(), TunnelID: t.ID, Protocol: t.Remote.Protocol,
			Why: publicports.Why(mode, t.Remote.ACL), Connections: t.OpenConnections()}
		cl.Port, _ = strconv.Atoi(t.Remote.LocalPort)
		if t.Remote.ACL != nil {
			cl.ACL = *t.Remote.ACL
		}
		t.EndBecause(clienttunnel.EndPublicPorts)
		if err := s.terminateTunnel(ctx, c, t, true); err != nil {
			errs = append(errs, fmt.Errorf("client %s: tunnel %s: %w", c.GetID(), t.ID, err))
			continue
		}
		c.Log().Infof("tunnel %s closed: the organization's public ports no longer allow it (%s)", t.ID, cl.Why)
		closed = append(closed, cl)
		if s.portsClosed != nil {
			s.portsClosed(ctx, c, cl)
		}
	}
	return closed, errors.Join(errs...)
}

// clientTenant is the tenant of client's context (tenant.ErrMissing without one).
func clientTenant(client *clientdata.Client) (tenant.ID, error) {
	ctx := client.GetContext()
	if ctx == nil {
		return "", tenant.ErrMissing
	}
	return tenant.FromContext(ctx)
}

// refusalError is r as the API error it is answered with (on another node too: peer kind api_error).
func refusalError(r *publicports.Refusal) error {
	return apiErrors.APIError{HTTPStatus: r.HTTPStatus, ErrCode: r.Code, Message: r.Message}
}

// schemeOf is r's scheme, "" if none.
func schemeOf(r models.Remote) string {
	if r.Scheme != nil {
		return *r.Scheme
	}
	return ""
}

// openerName is the person or script who opened a tunnel to r: its owner, "" for a device's own remotes and the
// tunnels kept from a previous session.
func openerName(r models.Remote, openedBy string) string {
	if openedBy == portuse.OpenedByDevice || openedBy == portuse.OpenedByStored {
		return ""
	}
	return r.Owner
}

// SetPortUse records the public ports of the tunnels started from now on in r (public-port use; nil: not
// recorded). Set during initialization.
func (s *ClientServiceProvider) SetPortUse(r portuse.Recorder) {
	s.portUse = r
}

// portProtocols are the protocols of a tunnel's public port: TCP for a tunnel with the HTTPS proxy.
func portProtocols(r models.Remote) []string {
	switch {
	case r.HTTPProxy:
		return []string{portuse.ProtocolTCP}
	case r.Protocol == models.ProtocolTCPUDP:
		return []string{portuse.ProtocolTCP, portuse.ProtocolUDP}
	case r.Protocol == models.ProtocolUDP:
		return []string{portuse.ProtocolUDP}
	}
	return []string{portuse.ProtocolTCP}
}

// portOpened records that tunnel, just started, opened its public port (Recorder calls never block).
func (s *ClientServiceProvider) portOpened(client *clientdata.Client, tunnel *clienttunnel.Tunnel, openedBy string) {
	if s.portUse == nil {
		return
	}
	port, err := strconv.Atoi(tunnel.Remote.LocalPort)
	if err != nil {
		return
	}
	tid, _ := tenant.FromContext(client.GetContext())
	now := time.Now()
	for _, p := range portProtocols(tunnel.Remote) {
		s.portUse.Opened(client.GetContext(), portuse.Open{Tenant: tid, Port: port, Protocol: p, ClientID: client.GetID(),
			Scheme: schemeOf(tunnel.Remote), OpenedBy: openedBy, At: now, Username: openerName(tunnel.Remote, openedBy),
			ACLClass: publicports.Why(publicports.List, tunnel.Remote.ACL)})
	}
}

// portUsed returns the function a tunnel of client on the public port localPort counts the connections it lets in
// with; nil when public-port use is off.
func (s *ClientServiceProvider) portUsed(client *clientdata.Client, localPort string) func(protocol string) {
	if s.portUse == nil {
		return nil
	}
	port, err := strconv.Atoi(localPort)
	if err != nil {
		return nil
	}
	tid, _ := tenant.FromContext(client.GetContext())
	r := s.portUse
	return func(protocol string) { r.Used(tid, port, protocol, time.Now()) }
}

func (s *ClientServiceProvider) startCaddyDownstreamProxy(
	ctx context.Context,
	client *clientdata.Client,
	remote *models.Remote,
	tunnel *clienttunnel.Tunnel,
	routeID string,
) (err error) {
	clientLogger := client.Log()

	clientLogger.Infof("starting downstream caddy proxy at %s", remote.TunnelURL)
	clientLogger.Debugf("tunnel = %s, remote = %s", tunnel.ID, remote)

	subdomain, basedomain, err := remote.GetTunnelDomains()
	if err != nil {
		return err
	}

	nrr := &caddy.NewRouteRequest{
		RouteID:                   routeID,
		TargetTunnelHost:          tunnel.LocalHost,
		TargetTunnelPort:          tunnel.LocalPort,
		DownstreamProxySubdomain:  subdomain,
		DownstreamProxyBaseDomain: basedomain,
	}

	clientLogger.Debugf("requesting new caddy route = %+v", nrr)

	res, err := s.caddyAPI.AddRoute(ctx, nrr)
	if err != nil {
		return err
	}

	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to create downstream caddy proxy: status_code: %d", res.StatusCode)
	}

	clientLogger.Infof("started downstream caddy proxy at %s to %s:%s", remote.TunnelURL, tunnel.LocalHost, tunnel.LocalPort)
	return nil
}

func (s *ClientServiceProvider) startRegularTunnel(ctx context.Context, client *clientdata.Client, tunnelID string, remote *models.Remote, acl *clienttunnel.TunnelACL) (*clienttunnel.Tunnel, error) {
	tunnel, err := clienttunnel.NewRecordedTunnel(client.Log(), client.GetConnection(), tunnelID, *remote, acl, s.tunnelBytes(client), s.tunnelRate(client),
		s.tunnelActivity(client, tunnelID, remote, remote.LocalPort))
	if err != nil {
		return nil, err
	}
	tunnel.SetPortUse(s.portUsed(client, remote.LocalPort))

	err = tunnel.Start(ctx)
	if err != nil {
		return nil, err
	}

	return tunnel, nil
}

func (s *ClientServiceProvider) startTunnelWithProxy(
	ctx context.Context,
	client *clientdata.Client,
	tunnelID string,
	remote *models.Remote,
	acl *clienttunnel.TunnelACL,
) (*clienttunnel.Tunnel, error) {
	var proxyACL *clienttunnel.TunnelACL
	proxyHost := ""
	proxyPort := ""

	clientID := client.GetID()
	clientLogger := client.Log()

	// assuming that we still want to log activity in the client log
	clientLogger.Debugf("client %s will use tunnel proxy", clientID)

	// get values for tunnel proxy local host addr from original remote
	proxyHost = remote.LocalHost
	proxyPort = remote.LocalPort
	proxyACL = acl

	// reconfigure tunnel local host/addr to use 127.0.0.1 with a random port and make new acl; not the proxy's own
	// port, which nothing listens on yet (a port taken from the pool isn't given again until its next Refresh)
	remote.LocalHost = "127.0.0.1"
	port, err := s.portDistributor.GetRandomPort(remote.Protocol)
	if err == nil && strconv.Itoa(port) == proxyPort {
		port, err = s.portDistributor.GetRandomPort(remote.Protocol)
	}
	if err != nil {
		return nil, err
	}

	remote.LocalPort = strconv.Itoa(port)
	acl, _ = clienttunnel.ParseTunnelACL("127.0.0.1") // access to tunnel is only allowed from localhost

	// original tunnel will use the reconfigured original remote; reached only by the proxy, it is not recorded (the
	// proxy records the connections to it)
	t, err := clienttunnel.NewLimitedTunnel(clientLogger, client.GetConnection(), tunnelID, *remote, acl, s.tunnelBytes(client), s.tunnelRate(client))
	if err != nil {
		return nil, err
	}
	// each connection the proxy passes on is a use of its public port
	t.SetPortUse(s.portUsed(client, proxyPort))

	// start the original tunnel before the proxy tunnel; it ends only after the proxy stopped (stop below), so that
	// its port never goes back to the pool while the proxy still forwards to it
	innerCtx, innerCancel := context.WithCancel(context.WithoutCancel(ctx))
	err = t.Start(innerCtx)
	if err != nil {
		innerCancel()
		return nil, err
	}

	// create new proxy tunnel listening at the original tunnel local host addr
	tProxy := clienttunnel.NewInternalTunnelProxy(t, clientLogger, s.tunnelProxyConfig, proxyHost, proxyPort, proxyACL, s.acme)
	tProxy.SetActivity(s.tunnelActivity(client, tunnelID, remote, proxyPort))
	clientLogger.Debugf("client %s starting tunnel proxy", clientID)
	if err := tProxy.Start(ctx); err != nil {
		clientLogger.Debugf("tunnel proxy could not be started, tunnel must be terminated: %v", err)
		innerCancel()
		if tErr := t.Terminate(true); tErr != nil {
			return nil, tErr
		}
		return nil, fmt.Errorf("tunnel started and terminated because of tunnel proxy start error: %w", err)
	}

	t.InternalTunnelProxy = tProxy

	// reconfigure original tunnel remote host addr to be the new proxy tunnel
	t.Remote.LocalHost = t.InternalTunnelProxy.Host
	t.Remote.LocalPort = t.InternalTunnelProxy.Port

	// a subdomain tunnel has a caddy route of its own (routeID), and its proxy's port stays held, so that the route
	// never leads to the port while another tunnel has it, until the route is gone (removeCaddyRoute)
	routeID, routePort := "", 0
	if remote.HasSubdomainTunnel() {
		subdomain, _, err := remote.GetTunnelDomains()
		if err != nil {
			_ = tProxy.Stop(context.Background())
			innerCancel()
			_ = t.Terminate(true)
			return nil, err
		}
		routeID = newRouteID(subdomain)
		if routePort, err = strconv.Atoi(tProxy.Port); err == nil {
			s.portDistributor.Hold(routePort)
		}
	}

	// the proxy stops, by whichever way the tunnel ends (its client's context: the device's disconnect, a newer
	// connection, a move, the server's stop, its auto-close; or Terminate), before the inner tunnel's port is released
	stopped := make(chan struct{})
	stop := sync.OnceFunc(func() {
		defer close(stopped)
		sctx := context.Background()
		if t.ProxyCut() {
			// its connections are cut at once (a replaced connection's tunnel)
			cut, cancel := context.WithCancel(sctx)
			cancel()
			sctx = cut
		}
		if err := tProxy.Stop(sctx); err != nil {
			clientLogger.Errorf("tunnel %s: stopping its proxy: %v", t.ID, err)
		}
		if routeID != "" {
			s.removeCaddyRoute(clientLogger, t.Remote.TunnelURL, routeID, routePort)
		}
		if s.beforeInnerRelease != nil {
			s.beforeInnerRelease(t)
		}
		innerCancel()
	})
	t.SetStopProxy(stop)
	go func() {
		select {
		case <-ctx.Done():
			stop()
		case <-stopped:
		}
	}()

	if routeID != "" {
		if err := s.startCaddyDownstreamProxy(ctx, client, remote, t, routeID); err != nil {
			// the proxy and the inner tunnel stop (and the route, should it have been made all the same): nothing is
			// left listening
			if tErr := t.Terminate(true); tErr != nil {
				clientLogger.Infof("unable to stop tunnel %s after failing to create caddy downstream proxy: %v", t.ID, tErr)
			}
			return nil, err
		}
		select {
		case <-stopped:
			// the tunnel ended while its route was made: the route goes too
			if routePort > 0 {
				s.portDistributor.Hold(routePort)
			}
			s.removeCaddyRoute(clientLogger, t.Remote.TunnelURL, routeID, routePort)
		default:
		}
	}

	// named fields only: the proxy already runs (printing it all would race with it), and the remote holds a password
	clientLogger.Debugf("client %s started tunnel %s with proxy on %s:%s", clientID, t.ID, tProxy.Host, tProxy.Port)

	return t, nil
}

func (s *ClientServiceProvider) cleanupOnAutoCloseDeadlineExceeded(
	ctx context.Context,
	cancel context.CancelFunc,
	t *clienttunnel.Tunnel,
	c *clientdata.Client,
) {
	defer cancel()
	<-ctx.Done()
	// DeadlineExceeded err is expected when tunnel AutoClose period is reached, otherwise skip cleanup
	if ctx.Err() == context.DeadlineExceeded {
		s.cleanupAfterAutoClose(c, t)
	}
}

// terminateTunnelOnIdleTimeout closes t once it was idle for its idle timeout, counted from its LastActivity (a
// tunnel of a previous session started again: from its activity then, until a connection comes).
func (s *ClientServiceProvider) terminateTunnelOnIdleTimeout(ctx context.Context, t *clienttunnel.Tunnel, c *clientdata.Client) {
	idleTimeout := time.Duration(t.IdleTimeoutMinutes) * time.Minute
	saveEvery := s.activitySaveEvery
	if saveEvery <= 0 {
		saveEvery = 5 * time.Minute
	}
	saved := t.LastActivity()
	for {
		last := t.LastActivity()
		idle := time.Since(last)
		if idle > idleTimeout {
			c.Log().Infof("Terminating... inactivity period is reached: %d minute(s)", t.IdleTimeoutMinutes)
			_ = t.Terminate(true)
			s.cleanupAfterAutoClose(c, t)
			return
		}
		// the tunnel's activity is written with the client's state now and then: after the end of this process (no
		// disconnect saved), a tunnel started again counts its idle timeout from it
		if last.Sub(saved) >= saveEvery {
			if err := s.repo.Save(c.GetContext(), c); err != nil {
				c.Log().Errorf("tunnel %s: saving its activity: %v", t.ID, err)
			}
			saved = last
		}
		timer := time.NewTimer(max(min(idleTimeout-idle, saveEvery), time.Millisecond))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (s *ClientServiceProvider) cleanupAfterAutoClose(c *clientdata.Client, t *clienttunnel.Tunnel) {
	clientLogger := c.Log()

	clientLogger.Infof("Auto closing tunnel %s ...", t.ID)

	// stop the tunnel proxy and its caddy route, then release the inner tunnel's port
	t.StopProxy()

	if !slices.Contains(c.GetTunnels(), t) {
		// a tunnel of a connection the client replaced: the tunnel of that id now is the newer connection's
		clientLogger.Debugf("auto closed tunnel %s was of an earlier connection", t.ID)
		return
	}
	c.RemoveTunnelByID(t.ID)

	// runs in a tunnel goroutine: the client's context carries its tenant; it may have just ended (the device left),
	// and the close is saved all the same
	err := s.repo.Save(context.WithoutCancel(c.GetContext()), c)
	if err != nil {
		clientLogger.Errorf("unable to save client after auto close cleanup: %v", err)
	}

	clientLogger.Debugf("auto closed tunnel with id=%s removed", t.ID)
}

func (s *ClientServiceProvider) TerminateTunnel(ctx context.Context, c *clientdata.Client, t *clienttunnel.Tunnel, force bool) error {
	err := func() error {
		unlock := s.lockTunnels(c)
		defer unlock()
		if !slices.Contains(c.GetTunnels(), t) {
			return clienttunnel.ErrNotFound // closed by another caller since t was looked up, which audits it
		}
		return s.terminateTunnel(ctx, c, t, force)
	}()
	if err == nil {
		s.flushState(ctx, c, "the close of tunnel "+t.ID)
	}
	return err
}

// StateFlusher writes the client states a ClientStore keeps for later (a device process's outbox) to the database
// now.
type StateFlusher interface {
	FlushClientStates(ctx context.Context) error
}

// SetStateFlusher makes a close of a tunnel, and a change of its IP list, wait until the database has it (at most
// stateFlushWait), so that it holds when this process ends right after: a tunnel started again at the device's next
// connect is read from the database.
func (s *ClientServiceProvider) SetStateFlusher(f StateFlusher) { s.stateFlusher = f }

// stateFlushWait is how long a close of a tunnel waits for the database.
var stateFlushWait = 5 * time.Second

// flushState writes the client states kept for later to the database, waiting at most stateFlushWait; what can't be
// written is logged (it is written later), and the caller answers as before.
func (s *ClientServiceProvider) flushState(ctx context.Context, c *clientdata.Client, what string) {
	if s.stateFlusher == nil {
		return
	}
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stateFlushWait)
	defer cancel()
	if err := s.stateFlusher.FlushClientStates(fctx); err != nil {
		c.Log().Errorf("client %s: %s isn't in the database yet; it is written once it can be: %v", c.GetID(), what, err)
	}
}

// terminateTunnel is TerminateTunnel with c's tunnel lock held.
func (s *ClientServiceProvider) terminateTunnel(ctx context.Context, c *clientdata.Client, t *clienttunnel.Tunnel, force bool) error {
	clientLogger := c.Log()

	clientLogger.Infof("Terminating tunnel %s (force: %v) ...", t.ID, force)

	// the tunnel proxy and its caddy route stop first (Terminate)
	err := t.Terminate(force)
	if err != nil {
		return err
	}

	c.RemoveTunnelByID(t.ID)

	err = s.repo.Save(ctx, c)
	if err != nil {
		clientLogger.Errorf("unable to save client after auto close cleanup: %v", err)
	}

	clientLogger.Debugf("terminated tunnel with id=%s removed", t.ID)
	return nil
}

// SetTunnelACL changes the IP list of t, a tunnel of c, to aclStr (nil: none). The list is parsed and checked
// against the organization's public ports first; when either fails, nothing changes. With the HTTP proxy only the
// proxy's list changes (the inner tunnel keeps 127.0.0.1). The open connections the new list doesn't allow end
// (#55), recorded with the reason acl_changed.
func (s *ClientServiceProvider) SetTunnelACL(ctx context.Context, c *clientdata.Client, t *clienttunnel.Tunnel, aclStr *string) error {
	var acl *clienttunnel.TunnelACL
	if aclStr != nil {
		var err error
		if acl, err = clienttunnel.ParseTunnelACL(*aclStr); err != nil {
			return err
		}
	}

	unlock := s.lockTunnels(c)
	unlocked := false
	defer func() {
		if !unlocked {
			unlock()
		}
	}()
	// the new list against the organization's public ports: in mode list a tunnel can't lose its list or widen it
	changed := t.Remote
	changed.ACL = aclStr
	if err := s.checkPorts(c, &changed); err != nil {
		return err
	}

	t.Remote.ACL = aclStr
	if t.InternalTunnelProxy != nil {
		t.InternalTunnelProxy.SetACL(acl)
	} else {
		t.TunnelProtocol.SetACL(acl)
	}

	if err := s.repo.Save(ctx, c); err != nil {
		c.Log().Errorf("unable to save client after tunnel ACL update: %v", err)
	}
	unlock()
	unlocked = true
	// a list that allows fewer addresses holds when this process ends right after
	s.flushState(ctx, c, "the IP list of tunnel "+t.ID)

	return nil
}

// caddyCallFor limits each call of the caddy API made when a tunnel ends.
const caddyCallFor = 5 * time.Second

// newRouteID is the id of a new caddy route for subdomain: one per tunnel, so that removing the route of a tunnel that
// ended never removes the route of a newer tunnel of the same subdomain (caddy uses the newest route for a host).
func newRouteID(subdomain string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return subdomain + "-" + hex.EncodeToString(b)
}

// removeCaddyRoute removes routeID, the caddy route of a tunnel that ended (to url), and then gives back port, the
// tunnel's proxy port (held, -1/0: none). The client's context isn't used: it may have ended. When caddy can't remove
// it, it is tried again in the background, and the port stays held until the route is gone: the subdomain never
// leads to the port while another tunnel has it.
func (s *ClientServiceProvider) removeCaddyRoute(clog *logger.Logger, url, routeID string, port int) {
	release := func() {
		if port > 0 {
			s.portDistributor.Release(port)
		}
	}
	err := s.deleteCaddyRoute(routeID)
	if err == nil {
		clog.Infof("removed downstream caddy proxy at %s", url)
		release()
		return
	}
	clog.Errorf("downstream caddy proxy at %s not removed, tried again in the background (its port %d stays taken): %v", url, port, err)
	go func() {
		wait := cmp.Or(s.caddyRetryEvery, time.Second)
		for {
			time.Sleep(wait)
			if err := s.deleteCaddyRoute(routeID); err != nil {
				clog.Debugf("downstream caddy proxy at %s still not removed: %v", url, err)
				wait = min(2*wait, time.Minute)
				continue
			}
			clog.Infof("removed downstream caddy proxy at %s", url)
			release()
			return
		}
	}()
}

// deleteCaddyRoute deletes the caddy route routeID; one caddy no longer has is gone too.
func (s *ClientServiceProvider) deleteCaddyRoute(routeID string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), caddyCallFor)
	defer cancel()
	res, err := s.caddyAPI.DeleteRoute(ctx, routeID)
	if err != nil {
		return err
	}
	if res.Body != nil {
		_ = res.Body.Close()
	}
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusNotFound {
		return fmt.Errorf("status_code: %d", res.StatusCode)
	}
	return nil
}

func (s *ClientServiceProvider) GetRepo() *ClientRepository {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.repo
}

func (s *ClientServiceProvider) log() (l *logger.Logger) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.logger
}
