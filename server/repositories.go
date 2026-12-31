package chserver

import (
	"github.com/pohcee/procy-server/server/accessrequests"
	"github.com/pohcee/procy-server/server/agentaccess"
	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/api/jobs"
	"github.com/pohcee/procy-server/server/api/jobs/schedule"
	"github.com/pohcee/procy-server/server/api/session"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/storedtunnels"
	"github.com/pohcee/procy-server/server/clientsauth"
	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/directconn"
	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/server/drivelist"
	"github.com/pohcee/procy-server/server/features"
	"github.com/pohcee/procy-server/server/knownhosts"
	"github.com/pohcee/procy-server/server/library"
	"github.com/pohcee/procy-server/server/monitoring"
	"github.com/pohcee/procy-server/server/notifications"
	"github.com/pohcee/procy-server/server/oidc"
	"github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/preferences"
	"github.com/pohcee/procy-server/server/procystorage"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/recordings"
	"github.com/pohcee/procy-server/server/sharedstorage"
	"github.com/pohcee/procy-server/server/sshkeys"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/server/vault"
)

// Repositories is the storage the server runs on, one repository per data domain. Pass it in
// ServerOpts.Repositories to replace any of them: a nil field gets the SQLite implementation in the data directory,
// and the SQLite file of a field that is set is not opened. The exceptions are Credentials, KnownHosts, Preferences and
// SSHKeys, see there. Every repository method keeps the tenant rules of its
// interface (a ctx without a tenant is refused).
//
// On shutdown the server calls Close on Jobs, ClientGroups, Notifications, Library, APISessions, the Vault's current
// provider and, only when the audit log is enabled, AuditLog, whether given or opened. It does not call Close on
// Clients, Monitoring or APITokens: it closes clients.db (and notifications.db) directly, and leaves monitoring.db and
// api_token.db to process exit.
type Repositories struct {
	// Clients stores the connected and disconnected clients (clients.db). It shares the file with StoredTunnels;
	// the file is opened when either of the two is nil.
	Clients clients.ClientStore
	// StoredTunnels stores the tunnels saved for each client (clients.db).
	StoredTunnels storedtunnels.Provider
	// ClientGroups stores the client groups (client_groups.db).
	ClientGroups cgroups.ClientGroupProvider
	// Jobs stores jobs and multi-client jobs (jobs.db). It shares the file with Schedules; the file is opened when
	// either of the two is nil.
	Jobs jobs.Provider
	// Schedules stores the scheduled jobs (jobs.db). The SQLite implementation reads the jobs table to count the
	// jobs of a schedule that are in progress and deletes a schedule's jobs with it; an injected Schedules must do
	// both itself against whatever Jobs stores.
	Schedules schedule.Provider
	// Monitoring stores client measurements (monitoring.db).
	Monitoring monitoring.DBProvider
	// Notifications stores the notification log (notifications.db). Old entries are deleted periodically only when
	// the repository also implements the cleaner's sqlite.Cleanable interface.
	Notifications notifications.Repository
	// Library stores library entries and their versions (library.db). The import of scripts and commands from old
	// versions runs only when the repository also implements library.LegacyImporter.
	Library library.Repository
	// APITokens stores the users' API tokens (api_token.db).
	APITokens authorization.DbProvider
	// APISessions stores the API sessions (api_sessions.db).
	APISessions session.StorageProvider
	// Vault gives the vault storage (vault.sqlite.db). The SQLite factory creates its file when the vault is
	// initialized and opens it at startup if it exists; an injected factory does both itself.
	Vault vault.DbProviderFactory
	// AuditLog stores the audit log (auditlog.db, rotated). It is used only when the audit log is enabled.
	AuditLog auditlog.Provider
	// Users is the API user source. nil: chosen from the config as without injection (auth file, static user or
	// the [database] user table).
	Users users.Provider
	// ClientAuth is the client credential source. nil: chosen from the config as without injection (auth, auth
	// file or the [database] auth table).
	ClientAuth clientsauth.Provider
	// OIDC stores pending OIDC sign-ins and the identities pinned to accounts (api_sessions.db). It shares the
	// file with APISessions; nil with APISessions injected: OIDC sign-in can't be enabled.
	OIDC oidc.Store
	// TunnelActivity reads the tunnel activity for the API (tunnel_activity.db with [server] tunnel_activity on).
	TunnelActivity tunnelactivity.Reader
	// TunnelActivityWriter stores what the tunnels of this server record (tunnel_activity.db). The file is opened
	// when both TunnelActivity and TunnelActivityWriter are nil.
	TunnelActivityWriter tunnelactivity.Writer
	// PortUse reads the public ports every organization uses, for the operator API (Postgres); nil: no route.
	PortUse portuse.Reader
	// PortUseWriter stores which public ports this server's tunnels open and use (public-port use, recorded with
	// the tunnel activity: tunnel_activity.db standalone, ingest_port_use in a cluster); nil: not recorded.
	PortUseWriter portuse.Writer
	// PortOpeners reads who opened the organization's public ports (the impact list of the public ports setting;
	// recorded with port use when PortUseWriter is also a portuse.OpenerWriter); nil: none listed.
	PortOpeners portuse.OpenerReader
	// PublicPorts keeps each organization's public ports setting (clients.db, or public_ports in Postgres). With
	// Clients injected and PublicPorts nil, every organization reads as open and the setting can't be changed.
	PublicPorts publicports.Store
	// DirectConnections keeps each organization's keys and origins for direct connections (clients.db, or
	// direct_connections in Postgres); nil: nobody is introduced to a device.
	DirectConnections directconn.Store
	// Credentials stores the credentials saved for each client, KnownHosts the SSH host keys of the hosts reached
	// through it and Preferences each user's preferences (all three in clients.db). The rows of a client must go
	// away with it, so they belong to the same storage as Clients: with Clients injected, one that is nil stays nil
	// and the server doesn't offer what needs it (no credentials API, no preferences API).
	Credentials credentials.Store
	KnownHosts  knownhosts.Store
	Preferences preferences.Store
	// SSHKeys stores the personal SSH keys of users (clients.db), under the same rule as Credentials.
	SSHKeys sshkeys.Store
	// Doors stores the tunnels between devices (clients.db or Postgres, [doors] enabled only), under the same rule as Credentials: a door
	// goes away with either of its devices.
	Doors doors.Store
	// CloudStorage stores the cloud storage locations, copies, cloud drives and what devices report of them
	// (clients.db or Postgres, [cloud_storage] enabled only), under the same rule as Credentials: copies, drives and
	// reports go away with their device.
	CloudStorage cloudstorage.Store
	// SharedStorage stores the organizations' shared storage settings, rules and people's sessions (clients.db or
	// Postgres, [cloud_storage] enabled only).
	SharedStorage sharedstorage.Store
	// ProcyStorage keeps what the server measured of each organization's Procy storage and when its folder is
	// deleted (clients.db or Postgres; [cloud_storage] procy_bucket set only).
	ProcyStorage procystorage.Store
	// Recordings keeps the recordings of terminal sessions and each organization's setting (recordings.db, or Postgres).
	// A recordings.db that can't be opened is a recordings.UnavailableStore: the server runs without recordings.
	Recordings recordings.Store
	// RecordingModes is a copy of each organization's mode next to recordings.db, for when that can't be read. nil
	// with Postgres.
	RecordingModes recordings.ModeMirror
	// AccessRequests keeps the client groups that need an approved access request, and the requests (clients.db,
	// under the same rule as Credentials, or Postgres). nil: no access requests; every device is used as before.
	AccessRequests accessrequests.Store
	// AgentAccess keeps AI agents, their tokens, the tools published to them and their calls (clients.db or
	// Postgres). nil: no agent access.
	AgentAccess agentaccess.Store
	// DeviceProfiles keeps the device profiles, devices' own settings and what each device was sent (clients.db, under
	// the same rule as Credentials, or Postgres). nil: no device profiles.
	DeviceProfiles deviceprofiles.Store
	// AccessPolicies is read where AccessRequests is nil (a device process: device_access_gating, which also records
	// the groups a device matches) to refuse public ports to devices that need approved access requests. nil with
	// AccessRequests nil: none refused.
	AccessPolicies accessrequests.GatingSource
	// Drives shares the list of open drives between processes. nil: each knows only its own, as with a single one.
	Drives drivelist.Store
	// Features keeps the operator-enabled features of the organizations and their requests for them (clients.db, or
	// Postgres). nil: no features API, and every feature is on.
	Features features.Store
}
