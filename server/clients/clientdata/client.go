package clientdata

import (
	"context"
	"encoding/base64"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/random"
)

func CopyAttrsToClient(attributes models.Attributes, client *Client) {
	client.Labels = attributes.Labels
	client.Tags = attributes.Tags
}

func CopyClientsToAttrs(client *Client, attributes *models.Attributes) {
	attributes.Labels = client.Labels
	attributes.Tags = client.Tags
}

// Now is used to stub time.Now in tests
var Now = time.Now

type ConnectionState string

const (
	Connected    ConnectionState = "connected"
	Disconnected ConnectionState = "disconnected"
)

// Client represents client connection
type Client struct {
	// Declare 64-bit integer before 32-bit for alignment when compiling Go on 32-bit ARM platforms
	tunnelIDAutoIncrement int64

	ID                     string                 `json:"id"`
	SessionID              string                 `json:"session_id"`
	Name                   string                 `json:"name"`
	OS                     string                 `json:"os"`
	OSArch                 string                 `json:"os_arch"`
	OSFamily               string                 `json:"os_family"`
	OSKernel               string                 `json:"os_kernel"`
	OSFullName             string                 `json:"os_full_name"`
	OSVersion              string                 `json:"os_version"`
	OSVirtualizationSystem string                 `json:"os_virtualization_system"`
	OSVirtualizationRole   string                 `json:"os_virtualization_role"`
	CPUFamily              string                 `json:"cpu_family"`
	CPUModel               string                 `json:"cpu_model"`
	CPUModelName           string                 `json:"cpu_model_name"`
	CPUVendor              string                 `json:"cpu_vendor"`
	NumCPUs                int                    `json:"num_cpus"`
	MemoryTotal            uint64                 `json:"mem_total"`
	Timezone               string                 `json:"timezone"`
	Hostname               string                 `json:"hostname"`
	IPv4                   []string               `json:"ipv4"`
	IPv6                   []string               `json:"ipv6"`
	Tags                   []string               `json:"tags"`
	Labels                 map[string]string      `json:"labels"`
	Version                string                 `json:"version"`
	Address                string                 `json:"address"`
	ConnectedHost          string                 `json:"connected_host"`
	Tunnels                []*clienttunnel.Tunnel `json:"tunnels"`

	// DisconnectedAt is a time when a client was disconnected. If nil - it's connected.
	DisconnectedAt      *time.Time            `json:"disconnected_at"`
	LastHeartbeatAt     *time.Time            `json:"last_heartbeat_at"`
	ClientAuthID        string                `json:"client_auth_id"`
	AllowedUserGroups   []string              `json:"allowed_user_groups"`
	UpdatesStatus       *models.UpdatesStatus `json:"updates_status"`
	IPAddresses         *models.IPAddresses   `json:"ext_ip_addresses"`
	ClientConfiguration *clientconfig.Config  `json:"client_configuration"`
	// ConnectVersion and DeviceKey are what the client said at connect (chshare.ConnectionRequest): it can take
	// procy-connect channels when ConnectVersion >= 1 (session.Version) and it has a DeviceKey. Both are zero for
	// clients before that, and in details stored before.
	ConnectVersion int    `json:"connect_version"`
	DeviceKey      string `json:"device_key"`
	// Refuses is what the client said at connect that it refuses (chshare.ConnectionRequest.Refuses); nil for clients
	// before that, which accept everything.
	Refuses []string `json:"refuses,omitempty"`
	// DoorsVersion is what the client said at connect about doors (chshare.ConnectionRequest.DoorsVersion); 0 for
	// clients before that and after a reconnect with one. Use DoorsConnection to decide whether to send doors.
	DoorsVersion int `json:"doors_version,omitempty"`
	// ResumeVersion is what the client said at connect about resumable connections
	// (chshare.ConnectionRequest.ResumeVersion); 0 for clients before that. Use GetConnectionWithResume to decide
	// whether to send anything of resuming.
	ResumeVersion int `json:"resume_version,omitempty"`
	// StorageVersion and SecretsKey are what the client said at connect about cloud storage
	// (chshare.ConnectionRequest.StorageVersion, .SecretsKey); 0 and "" for clients before that and for clients with
	// [storage] enabled = false. Use StorageConnection to decide whether to send anything of cloud storage.
	StorageVersion int    `json:"storage_version,omitempty"`
	SecretsKey     string `json:"secrets_key,omitempty"`
	// SettingsVersion is what the client said at connect about settings kept on the server
	// (chshare.ConnectionRequest.SettingsVersion): devicesettings.Refused when it refuses them, 0 for clients before
	// that. ConnectedAt is when it connected; nil in details stored before. Neither is in the API's client.
	SettingsVersion int `json:"-"`
	// DirectVersion is what the client said at connect about direct connections (chshare.ConnectionRequest.DirectVersion);
	// 0 without them.
	DirectVersion int        `json:"-"`
	ConnectedAt   *time.Time `json:"-"`

	Connection   ssh.Conn        `json:"-"`
	Context      context.Context `json:"-"`
	Paused       bool            `json:"-"`
	PausedReason string          `json:"-"`

	Logger *logger.Logger `json:"-"`

	// connecting is set from the client's connection request until the server has answered it, at answeredAt
	connecting bool
	answeredAt time.Time

	flock sync.RWMutex
}

// settleTime is how long after the answer to its connection request a client isn't sent commands yet. Clients before
// 0.29.0 crash on a command that comes while they are still taking the connection into use.
const settleTime = time.Second

// CalculatedClient contains additional fields and is calculated on each request
type CalculatedClient struct {
	*Client
	Groups          []string        `json:"groups"`
	ConnectionState ConnectionState `json:"connection_state"`
}

func NewCalculatedClient(c *Client, groups []string, connectionState ConnectionState) (cc *CalculatedClient) {
	cc = &CalculatedClient{}
	cc.Client = c
	cc.Groups = groups
	cc.ConnectionState = connectionState
	return cc
}

func (cc *CalculatedClient) GetConnectionState() (cs ConnectionState) {
	return cc.ConnectionState
}

func (c *Client) GetLock() (mu *sync.RWMutex) {
	return &c.flock
}

func (c *Client) GetID() (id string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.ID
}

func (c *Client) GetName() (name string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Name
}

func (c *Client) GetSessionID() (sessionID string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.SessionID
}

func (c *Client) GetOS() (os string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.OS
}

func (c *Client) GetHostname() (hostname string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Hostname
}

func (c *Client) GetTags() (tags []string) {
	c.flock.RLock()
	defer c.flock.RUnlock()

	if c.Tags == nil {
		return nil
	}

	// make sure not to return reference to underlying array
	tags = make([]string, len(c.Tags))
	copy(tags, c.Tags)
	return tags
}

func (c *Client) GetAllowedUserGroups() (groups []string) {
	c.flock.RLock()
	defer c.flock.RUnlock()

	if c.AllowedUserGroups == nil {
		return nil
	}

	// make sure not to return reference to underlying array
	groups = make([]string, len(c.AllowedUserGroups))
	copy(groups, c.AllowedUserGroups)
	return groups
}

func (c *Client) GetVersion() (version string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Version
}

// TODO: (rs): these extra getters probably aren't required. talk to KK about options.

func (c *Client) GetAddress() (address string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Address
}

func (c *Client) GetMemoryTotal() (mem uint64) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.MemoryTotal
}

func (c *Client) GetNumCPUs() (num int) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.NumCPUs
}

func (c *Client) GetOSArch() (arch string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.OSArch
}

func (c *Client) GetOSFamily() (fam string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.OSFamily
}

func (c *Client) GetOSFullName() (name string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.OSFullName
}

func (c *Client) GetOSKernel() (kernel string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.OSKernel
}

func (c *Client) GetOSVersion() (ver string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.OSVersion
}

func (c *Client) GetOSVirtualizationRole() (role string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.OSVirtualizationRole
}

func (c *Client) GetOSVirtualizationSystem() (sys string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.OSVirtualizationSystem
}

func (c *Client) GetTimezone() (tz string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Timezone
}

func (c *Client) GetLabels() (labels map[string]string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	labels = make(map[string]string, len(c.Labels))
	for k, v := range c.Labels {
		labels[k] = v
	}
	return labels
}

func (c *Client) GetIPv4() (ipv4 []string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	ipv4 = make([]string, 0, len(c.IPv4))
	copy(ipv4, c.IPv4)
	return ipv4
}

func (c *Client) GetIPv6() (ipv6 []string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	ipv6 = make([]string, 0, len(c.IPv6))
	copy(ipv6, c.IPv6)
	return ipv6
}

func (c *Client) GetUpdatesStatus() (status models.UpdatesStatus) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	status = *c.UpdatesStatus
	return status
}

func (c *Client) GetDisconnectedAt() (at *time.Time) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.DisconnectedAt
}

func (c *Client) GetDisconnectedAtValue() (at time.Time) {
	c.flock.RLock()
	if c.DisconnectedAt != nil {
		at = *c.DisconnectedAt
	}
	c.flock.RUnlock()
	return at
}

func (c *Client) HasLastHeartbeatAt() (has bool) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.LastHeartbeatAt != nil
}

func (c *Client) GetLastHeartbeatAt() (at *time.Time) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.LastHeartbeatAt
}

func (c *Client) GetLastHeartbeatAtValue() (at time.Time) {
	c.flock.RLock()
	if c.LastHeartbeatAt != nil {
		at = *c.LastHeartbeatAt
	}
	c.flock.RUnlock()
	return at
}

// GetConnectCapability is what the client said at connect about procy-connect channels (ConnectVersion, DeviceKey),
// for showing it (the preflight); opening a session uses GetConnectionWithCapability.
func (c *Client) GetConnectCapability() (version int, deviceKey string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.ConnectVersion, c.DeviceKey
}

// GetConnectionWithCapability is the client's connection and what the client said on that very connection about
// procy-connect channels, read together: a resume (NewClientFromConnRequest) changes them together. A session
// decision uses this, never GetConnection and GetConnectCapability apart.
func (c *Client) GetConnectionWithCapability() (conn ssh.Conn, version int, deviceKey string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Connection, c.ConnectVersion, c.DeviceKey
}

// GetConnectionWithResume is GetConnectionWithCapability with what the client said on that very connection about
// resumable connections (ResumeVersion).
func (c *Client) GetConnectionWithResume() (conn ssh.Conn, version int, deviceKey string, resumeVersion int) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Connection, c.ConnectVersion, c.DeviceKey, c.ResumeVersion
}

// ResumeConnection is the client's connection and whether the client said on that very connection that it holds
// resumable streams: ResumeVersion >= 1, ConnectVersion >= 1 and a DeviceKey. Only then may procy-connect-drop be
// sent on it.
func (c *Client) ResumeConnection() (conn ssh.Conn, ok bool) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Connection, c.ResumeVersion >= 1 && c.ConnectVersion >= 1 && c.DeviceKey != ""
}

// DoorsConnection is the client's connection and whether the client said on that very connection that it takes
// doors: DoorsVersion >= 1, ConnectVersion >= 1 and a DeviceKey (share/doors PROTOCOL.md). Only then may anything of
// doors (put_doors, a procy-door-exit channel) be sent on it: a client before step 1 reads any channel's data as an
// address.
func (c *Client) DoorsConnection() (conn ssh.Conn, ok bool) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Connection, c.DoorsVersion >= 1 && c.ConnectVersion >= 1 && c.DeviceKey != ""
}

// GetDoorsVersion is what the client said at connect about doors (share/doors).
func (c *Client) GetDoorsVersion() int {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.DoorsVersion
}

// GetDeviceKey is the fingerprint of the client's device key as it reported it; "" when it has none.
func (c *Client) GetDeviceKey() string {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.DeviceKey
}

// StorageConnection is the client's connection and whether the client said on that very connection that it takes
// cloud storage: StorageVersion >= 1 and a SecretsKey that is standard base64 of 32 bytes (an X25519 public key).
// Only then may put_storage be sent on it; a client before cloud storage logs an unknown request.
func (c *Client) StorageConnection() (conn ssh.Conn, ok bool) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Connection, c.StorageVersion >= 1 && ValidSecretsKey(c.SecretsKey)
}

// GetStorageCapability is what the client said at connect about cloud storage (StorageVersion, SecretsKey), also for
// a client that isn't connected here (as stored).
func (c *Client) GetStorageCapability() (version int, secretsKey string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.StorageVersion, c.SecretsKey
}

// SettingsConnection is the client's connection and whether the client said on that very connection that it takes
// settings from the server. Only then may put_settings be sent on it.
func (c *Client) SettingsConnection() (conn ssh.Conn, ok bool) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Connection, c.SettingsVersion >= 1
}

// DirectConnection is the client's connection and whether the client said on that very connection that it takes direct
// connections. Only then may direct_offer be sent on it.
func (c *Client) DirectConnection() (conn ssh.Conn, ok bool) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Connection, c.DirectVersion >= 1
}

// GetSettingsCapability is what the client said at its last connect about settings from the server, and when that was
// (zero: stored before it was kept); also for a client that isn't connected here.
func (c *Client) GetSettingsCapability() (version int, connectedAt time.Time) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	if c.ConnectedAt != nil {
		connectedAt = *c.ConnectedAt
	}
	return c.SettingsVersion, connectedAt
}

// GetDirectCapability is GetSettingsCapability for direct connections.
func (c *Client) GetDirectCapability() (version int, connectedAt time.Time) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	if c.ConnectedAt != nil {
		connectedAt = *c.ConnectedAt
	}
	return c.DirectVersion, connectedAt
}

// GroupSubject is what the client offers to the rules of client groups.
func (c *Client) GroupSubject() cgroups.Subject {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.subjectUnlocked()
}

// ValidSecretsKey reports whether k is standard base64 of 32 bytes.
func ValidSecretsKey(k string) bool {
	b, err := base64.StdEncoding.DecodeString(k)
	return err == nil && len(b) == 32
}

// RefusesServer is whether the client refuses connections that the server makes itself ([connections]
// accept_from_server = false). False for a client that said nothing.
func (c *Client) RefusesServer() bool {
	return c.refuses(chshare.RefuseServer)
}

// RefusesPeople is whether the client refuses people's connections ([connections] accept_people = false). False for
// a client that said nothing.
func (c *Client) RefusesPeople() bool {
	return c.refuses(chshare.RefusePeople)
}

func (c *Client) refuses(what string) bool {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return slices.Contains(c.Refuses, what)
}

func (c *Client) GetConnection() (conn ssh.Conn) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Connection
}

func (c *Client) GetPausedReason() (reason string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.PausedReason
}

func (c *Client) GetContext() (ctx context.Context) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Context
}

func (c *Client) GetClientAuthID() (authID string) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.ClientAuthID
}

func (c *Client) GetTunnels() (tunnels []*clienttunnel.Tunnel) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Tunnels
}

func (c *Client) Log() (l *logger.Logger) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Logger
}

func (c *Client) IsPaused() (paused bool) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return c.Paused
}

func (c *Client) GetMonitoringConfig() (monitoringConfig *clientconfig.MonitoringConfig) {
	c.flock.RLock()
	defer c.flock.RUnlock()

	if c.ClientConfiguration == nil {
		return nil
	}

	return &c.ClientConfiguration.Monitoring
}

func (c *Client) GetFileReceptionConfig() (fileReceptionConfig *clientconfig.FileReceptionConfig) {
	c.flock.RLock()
	defer c.flock.RUnlock()

	if c.ClientConfiguration == nil {
		return nil
	}

	return &c.ClientConfiguration.FileReceptionConfig
}

// test only
func (c *Client) SetID(id string) {
	c.flock.Lock()
	c.ID = id
	c.flock.Unlock()
}

// test only
func (c *Client) SetAddress(address string) {
	c.flock.Lock()
	c.Address = address
	c.flock.Unlock()
}

// test only
func (c *Client) SetHostname(hostname string) {
	c.flock.Lock()
	c.Hostname = hostname
	c.flock.Unlock()
}

// test only
func (c *Client) SetClientAuthID(authID string) {
	c.flock.Lock()
	c.ClientAuthID = authID
	c.flock.Unlock()
}

// test only
func (c *Client) SetTags(tags []string) {
	c.flock.Lock()
	defer c.flock.Unlock()

	if c.Tags == nil {
		return
	}

	// make sure not to just copy the tag reference
	c.Tags = make([]string, len(c.Tags))
	copy(c.Tags, tags)
}

// test only
func (c *Client) SetConnection(conn ssh.Conn) {
	c.flock.Lock()
	c.Connection = conn
	c.flock.Unlock()
}

func (c *Client) SetTunnels(tunnels []*clienttunnel.Tunnel) {
	c.flock.Lock()
	c.Tunnels = tunnels
	c.flock.Unlock()
}

func (c *Client) SetAllowedUserGroups(groups []string) {
	c.flock.Lock()
	defer c.flock.Unlock()

	// make sure not to just copy the tag reference
	c.AllowedUserGroups = make([]string, len(groups))
	copy(c.AllowedUserGroups, groups)
}

func (c *Client) SetUpdatesStatus(status *models.UpdatesStatus) {
	c.flock.Lock()
	c.UpdatesStatus = status
	c.flock.Unlock()
}

func (c *Client) SetIPAddresses(IPAddresses *models.IPAddresses) {
	c.flock.Lock()
	c.IPAddresses = IPAddresses
	c.flock.Unlock()
	c.Log().Debugf("IP addresses updated for '%s'", c.Name)
}

func (c *Client) SetDisconnectedAt(at *time.Time) {
	// TODO: (rs): do we want this log? very noisy when starting a server with many clients.
	// if at != nil {
	// 	c.Log().Debugf("%s: set to disconnected at %s", c.GetID(), at)
	// }
	c.flock.Lock()
	c.DisconnectedAt = at
	c.flock.Unlock()
}

// SetLastHeartbeatAt records when the client was last heard of. It doesn't make a disconnected client connected: only a
// new connection does. A ping can be handled after its connection ended.
func (c *Client) SetLastHeartbeatAt(at *time.Time) {
	c.flock.Lock()
	c.LastHeartbeatAt = at
	c.flock.Unlock()
}

const PausedDueToMaxClientsExceeded = "unlicensed"

func (c *Client) SetPaused(paused bool, reason string) {
	c.flock.Lock()
	c.Paused = paused
	c.PausedReason = reason
	c.flock.Unlock()
	if paused {
		c.Log().Infof("client %s is paused (reason = %s)", c.GetID(), reason)
	}
}

func (c *Client) IsConnected() bool {
	return c.GetDisconnectedAt() == nil
}

func (c *Client) SetConnected() {
	c.Log().Debugf("%s: set to connected at %s", c.GetID(), time.Now())
	c.SetDisconnectedAt(nil)
}

// SetAnswered records that the server has answered the client's connection request.
func (c *Client) SetAnswered() {
	c.flock.Lock()
	defer c.flock.Unlock()
	c.connecting = false
	c.answeredAt = time.Now()
}

// WaitSettled waits until the client, when it has just connected, is ready for commands. It returns ctx's error when
// ctx ends first.
func (c *Client) WaitSettled(ctx context.Context) error {
	for {
		c.flock.RLock()
		// disconnected meanwhile: nothing to wait for
		connecting, wait := c.connecting && c.DisconnectedAt == nil, settleTime-time.Since(c.answeredAt)
		c.flock.RUnlock()
		if connecting {
			wait = settleTime / 20
		}
		if wait <= 0 {
			return nil
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (c *Client) SetDisconnectedNow() {
	now := time.Now()
	c.SetDisconnectedAt(&now)
}

// ConnectionEnded sets the client disconnected, unless conn isn't its connection any more: a client that comes back
// before the server noticed that its old connection is dead goes on with the same Client. It tells whether it did.
func (c *Client) ConnectionEnded(conn ssh.Conn) bool {
	c.flock.Lock()
	defer c.flock.Unlock()
	if c.Connection != conn {
		return false
	}
	now := time.Now()
	c.DisconnectedAt = &now
	return true
}

func (c *Client) SetHeartbeatNow() {
	now := time.Now()
	c.SetLastHeartbeatAt(&now)
}

func (c *Client) ToCalculated(allGroups []*cgroups.ClientGroup) *CalculatedClient {
	clientGroups := []string{}
	for _, group := range allGroups {
		if c.BelongsTo(group) {
			clientGroups = append(clientGroups, group.ID)
		}
	}

	return NewCalculatedClient(c, clientGroups, c.CalculateConnectionState())
}

// Obsolete returns true if a given client was disconnected longer than a given duration.
// If a given duration is nil - returns false (never obsolete).
func (c *Client) Obsolete(duration *time.Duration) bool {
	disconnectedAt := c.GetDisconnectedAt()
	if disconnectedAt == nil {
		return false
	}
	return duration != nil && !c.IsConnected() && disconnectedAt.Add(*duration).Before(Now())
}

// DisconnectedWithin returns true if a given client is disconnected, and has been for less than a given duration. The
// time may have been taken by another server with a slightly different clock: it can be in the future.
func (c *Client) DisconnectedWithin(d time.Duration) bool {
	at := c.GetDisconnectedAt()
	return at != nil && Now().Sub(*at).Abs() < d
}

func (c *Client) NewTunnelID() (tunnelID string) {
	tunnelID = strconv.FormatInt(c.generateNewTunnelID(), 10)
	return tunnelID
}

func (c *Client) generateNewTunnelID() int64 {
	return atomic.AddInt64(&c.tunnelIDAutoIncrement, 1)
}

// KeepTunnelIDsAbove makes the tunnel ids NewTunnelID gives from now on greater than the id of each of tunnels that
// is a number: tunnels of an earlier session started again keep their ids, and new ones don't take them.
func (c *Client) KeepTunnelIDsAbove(tunnels []*clienttunnel.Tunnel) {
	for _, t := range tunnels {
		n, err := strconv.ParseInt(t.ID, 10, 64)
		if err != nil {
			continue
		}
		for {
			cur := atomic.LoadInt64(&c.tunnelIDAutoIncrement)
			if cur >= n || atomic.CompareAndSwapInt64(&c.tunnelIDAutoIncrement, cur, n) {
				break
			}
		}
	}
}

func (c *Client) RemoveTunnelByID(tunnelID string) {
	updatedTunnelList := make([]*clienttunnel.Tunnel, 0)
	// TODO: (rs): not thread-safe
	for _, tunnel := range c.GetTunnels() {
		if tunnel.ID != tunnelID {
			updatedTunnelList = append(updatedTunnelList, tunnel)
		}
	}
	c.SetTunnels(updatedTunnelList)
}

func (c *Client) Banner() string {
	clientID := c.GetID()
	clientName := c.GetName()
	tags := c.GetTags()

	banner := clientID
	if clientName != "" {
		banner += " (" + clientName + ")"
	}
	if len(tags) != 0 {
		for _, t := range tags {
			banner += " #" + t
		}
	}

	return banner
}

func (c *Client) Close() error {
	conn := c.GetConnection()
	if conn == nil {
		// a client recorded as connected to another server
		return nil
	}
	// The tunnels are closed automatically when ssh connection is closed.
	return conn.Close()
}

func (c *Client) BelongsToOneOf(groups []*cgroups.ClientGroup) bool {
	for _, cur := range groups {
		if c.BelongsTo(cur) {
			return true
		}
	}
	return false
}

// BelongsTo reports whether the client is in group: every rule of its params matches (cgroups.ClientParams.Matches).
// It decides as ExplainMembership does.
func (c *Client) BelongsTo(group *cgroups.ClientGroup) bool {
	c.flock.RLock()
	defer c.flock.RUnlock()
	s := c.subjectUnlocked()
	return group.Params.Matches(&s)
}

// ExplainMembership is BelongsTo with the result of each of the group's rules, for administrators to see why.
func (c *Client) ExplainMembership(group *cgroups.ClientGroup) (bool, []cgroups.RuleResult) {
	return c.ExplainParams(group.Params)
}

// ExplainParams is ExplainMembership for rules not saved in a group (the preview of a group being edited).
func (c *Client) ExplainParams(p *cgroups.ClientParams) (bool, []cgroups.RuleResult) {
	c.flock.RLock()
	defer c.flock.RUnlock()
	s := c.subjectUnlocked()
	return p.Explain(&s)
}

// subjectUnlocked is what the client offers to group rules; the caller holds c.flock.
func (c *Client) subjectUnlocked() cgroups.Subject {
	return cgroups.Subject{
		ClientID: c.ID, Name: c.Name, OS: c.OS, OSArch: c.OSArch, OSFamily: c.OSFamily, OSKernel: c.OSKernel,
		Hostname: c.Hostname, IPv4: c.IPv4, IPv6: c.IPv6, Tags: c.Tags, Version: c.Version, Address: c.Address,
		ClientAuthID: c.ClientAuthID, ConnectionState: string(c.calculateConnectionStateUnlocked()), Labels: c.Labels,
	}
}

func (c *Client) CalculateConnectionState() ConnectionState {
	if c.IsConnected() {
		return Connected
	}
	return Disconnected
}

func (c *Client) calculateConnectionStateUnlocked() ConnectionState {
	if c.DisconnectedAt != nil {
		return Disconnected
	}
	return Connected
}

// HasAccessViaUserGroups returns true if at least one of given user groups has access to a current client.
func (c *Client) HasAccessViaUserGroups(userGroups []string) bool {
	for _, curUserGroup := range userGroups {
		if curUserGroup == users.Administrators {
			return true
		}
		for _, allowedGroup := range c.GetAllowedUserGroups() {
			if allowedGroup == curUserGroup {
				return true
			}
		}
	}

	return false
}

// UserGroupHasAccessViaClientGroup returns true if the user is member of a user group that has access to a client
// group the current client is member of
func (c *Client) UserGroupHasAccessViaClientGroup(userGroups []string, allClientGroups []*cgroups.ClientGroup) bool {
	for _, clientGroup := range allClientGroups {
		if c.BelongsTo(clientGroup) && clientGroup.OneOfUserGroupsIsAllowed(userGroups) {
			return true
		}
	}
	return false
}

func (c *Client) GetAttributes() models.Attributes {
	attr := models.Attributes{}
	c.flock.RLock()
	CopyClientsToAttrs(c, &attr)
	c.flock.RUnlock()
	return attr
}

func (c *Client) SetAttributes(attributes models.Attributes) {
	c.flock.Lock()
	CopyAttrsToClient(attributes, c)
	c.flock.Unlock()
}

// WithAttributes returns a copy of the client, with what client groups match on, that has the given tags and labels:
// to see which groups the client would be in with them.
func (c *Client) WithAttributes(attributes models.Attributes) *Client {
	c.flock.RLock()
	defer c.flock.RUnlock()
	return &Client{
		ID: c.ID, Name: c.Name, OS: c.OS, OSArch: c.OSArch, OSFamily: c.OSFamily, OSKernel: c.OSKernel,
		Hostname: c.Hostname, IPv4: c.IPv4, IPv6: c.IPv6, Version: c.Version, Address: c.Address,
		ClientAuthID: c.ClientAuthID, DisconnectedAt: c.DisconnectedAt, LastHeartbeatAt: c.LastHeartbeatAt,
		AllowedUserGroups: c.AllowedUserGroups, Tags: attributes.Tags, Labels: attributes.Labels,
	}
}

// NewClientID generates a new client ID.
func NewClientID() (string, error) {
	return random.UUID4()
}

func NewClientFromConnRequest(ctx context.Context, existingClient *Client, clientAuthID string, clientID string, req *chshare.ConnectionRequest, clientHost, connectedHost string, sshConn ssh.Conn, clog *logger.Logger) (client *Client) {
	if existingClient == nil {
		client = &Client{
			ID: clientID,
		}
	} else {
		client = existingClient
	}

	client.flock.Lock()
	client.Name = req.Name
	client.SessionID = req.SessionID
	client.OS = req.OS
	client.OSArch = req.OSArch
	client.OSFamily = req.OSFamily
	client.OSKernel = req.OSKernel
	client.OSFullName = req.OSFullName
	client.OSVersion = req.OSVersion
	client.OSVirtualizationSystem = req.OSVirtualizationSystem
	client.OSVirtualizationRole = req.OSVirtualizationRole
	client.Hostname = req.Hostname
	client.CPUFamily = req.CPUFamily
	client.CPUModel = req.CPUModel
	client.CPUModelName = req.CPUModelName
	client.CPUVendor = req.CPUVendor
	client.NumCPUs = req.NumCPUs
	client.MemoryTotal = req.MemoryTotal
	client.Timezone = req.Timezone
	client.IPv4 = req.IPv4
	client.IPv6 = req.IPv6
	if existingClient == nil {
		// tags and labels are kept by the server: a device takes what it reports only when the server sees it
		// first; from then on they are changed on the server (PUT /clients/{id}/attributes), whatever it reports
		client.Tags = req.Tags
		client.Labels = req.Labels
	}
	client.Version = req.Version
	client.ClientConfiguration = req.ClientConfiguration.Redacted() // never keep the credential a device reports
	client.ConnectVersion = req.ConnectVersion
	client.DeviceKey = req.DeviceKey
	client.DoorsVersion = req.DoorsVersion
	client.ResumeVersion = req.ResumeVersion
	client.StorageVersion = req.StorageVersion
	client.SecretsKey = req.SecretsKey
	client.SettingsVersion = req.SettingsVersion
	client.DirectVersion = req.DirectVersion
	now := time.Now().UTC()
	client.ConnectedAt = &now
	client.Refuses = req.Refuses
	client.Address = clientHost
	client.ConnectedHost = connectedHost
	client.Tunnels = make([]*clienttunnel.Tunnel, 0)
	client.DisconnectedAt = nil
	client.ClientAuthID = clientAuthID
	client.Connection = sshConn
	client.connecting = true
	client.Context = ctx
	client.Logger = clog
	client.flock.Unlock()

	return client
}
