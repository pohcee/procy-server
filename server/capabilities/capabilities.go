// Package capabilities describes which features a server build offers, so API
// clients such as the web UI can hide what is not available.
package capabilities

import (
	rportplus "github.com/pohcee/procy-server/plus"
	"github.com/pohcee/procy-server/server/chconfig"
)

// Capabilities is reported as "capabilities" by GET /api/v1/status. A field is
// true when the feature is available on this server. Clients must treat a
// missing field (an older server) as available.
type Capabilities struct {
	// VaultPassphrase: the vault can be initialized and unlocked with a passphrase via the API. FromConfig
	// reports true; the status endpoint reports false when a vault key provider is injected (ServerOpts.VaultKeys).
	VaultPassphrase bool `json:"vault_passphrase"`
	// PortTunnels: raw TCP/UDP tunnels exposed on a server port.
	PortTunnels bool `json:"port_tunnels"`
	// HTTPProxyTunnels: HTTP(S) tunnels served through the built-in reverse proxy.
	HTTPProxyTunnels bool `json:"http_proxy_tunnels"`
	// SubdomainTunnels: tunnels published on their own subdomain via the Caddy integration.
	SubdomainTunnels bool `json:"subdomain_tunnels"`
	// BrowserVNC: VNC sessions in the browser (noVNC).
	BrowserVNC bool `json:"browser_vnc"`
	// BrowserRDP: RDP sessions in the browser (guacd).
	BrowserRDP bool `json:"browser_rdp"`
	// Monitoring: clients report metrics and mountpoints.
	Monitoring bool `json:"monitoring"`
	// Alerting: alerting rules, templates and problems.
	Alerting bool `json:"alerting"`
	// Pairing: clients can be installed with a pairing code.
	Pairing bool `json:"pairing"`
	// FileUpload: files can be uploaded to clients.
	FileUpload bool `json:"file_upload"`
	// ScheduledJobs: commands and scripts can be scheduled.
	ScheduledJobs bool `json:"scheduled_jobs"`
	// Library: the script and command library.
	Library bool `json:"library"`
	// Features: GET /api/v1/features lists the organization's operator-enabled features (Procy storage, desktop
	// recordings), and administrators may ask for one that is off (POST /api/v1/features/{key}/requests); with
	// Operator, the operator routes of features too. Reported only when true.
	Features bool `json:"features,omitempty"`
	// Operator: the operator API (/api/v1/operator) is available to the requesting user, a platform operator.
	// Reported only when true, so servers without operators report nothing new.
	Operator bool `json:"operator,omitempty"`
	// OperatorMembers: the operator API manages the platform operators too (organization id _system): GET
	// /operator/organizations/_system/members, GET /operator/invitations?organization=_system with resend and
	// revoke, and DELETE /operator/organizations/_system/admins/{username}. Reported only with Operator.
	OperatorMembers bool `json:"operator_members,omitempty"`
	// OperatorChangeEmails: the other platform operators (and one removed) are emailed when an operator is added,
	// invited or removed, whichever way (this server has [smtp]). Reported only with Operator, and only when true.
	OperatorChangeEmails bool `json:"operator_change_emails,omitempty"`
	// Organizations: a login may belong to several organizations (Postgres): /api/v1/me/organizations,
	// /api/v1/me/organization (switch) and /api/v1/me/invitations exist, and administrators invite members with
	// POST /api/v1/organization/members.
	Organizations bool `json:"organizations,omitempty"`
	// Usage: usage metering is on (Postgres with [metering] enabled): GET /api/v1/usage for administrators and the
	// operator usage routes. Reported only when true.
	Usage bool `json:"usage,omitempty"`
	// Signup: self-service signup is on (Postgres with [signup] enabled): the public /api/v1/signup routes,
	// organization export and deletion for administrators, and the operator signup routes. Reported only when true.
	Signup bool `json:"signup,omitempty"`
	// Billing: billing plans and limits are on (Postgres with [billing] enabled): GET /api/v1/billing for
	// administrators and the operator billing routes. Reported only when true.
	Billing bool `json:"billing,omitempty"`
	// TunnelActivity: GET /api/v1/tunnel-activity and /api/v1/tunnel-activity/summary serve the organization's tunnel
	// connections to users with the audit log permission. Reported only when true.
	TunnelActivity bool `json:"tunnel_activity,omitempty"`
	// Credentials: sign-in details of clients (/api/v1/clients/{client_id}/credentials, /ssh-username and
	// /api/v1/credentials/convert-legacy). Reported only when true, unlike the older ones: missing means no.
	Credentials bool `json:"credentials,omitempty"`
	// BrowserTerminal: terminals on clients over the websocket /api/v1/ws/remote-sessions. Reported only when true.
	BrowserTerminal bool `json:"browser_terminal,omitempty"`
	// RemoteDesktop: remote desktops over the same websocket (kind rdp). Reported only when true, which takes a guacd
	// that answers ([remote_desktop] guacd_address).
	RemoteDesktop bool `json:"remote_desktop,omitempty"`
	// SSHKeys: personal SSH keys of users (/api/v1/me/ssh-keys, and /api/v1/users/{user_id}/ssh-keys for
	// administrators), which browser terminals sign in with. Reported only when true.
	SSHKeys bool `json:"ssh_keys,omitempty"`
	// SSHKeySigning: the keys that their owner allowed for the command line sign an SSH client's sign-in for procy ssh
	// (POST /api/v1/me/ssh-keys/{ssh_key_id}/sign), and a key has the field cli. Reported only when true.
	SSHKeySigning bool `json:"ssh_key_signing,omitempty"`
	// SessionFiles: the files of a client in a browser terminal (/api/v1/remote-sessions/{session_id}/files). Reported
	// only when true.
	SessionFiles bool `json:"session_files,omitempty"`
	// Drives: folders of clients as drives on the computers of users (kinds sftp and smb of the same websocket, and
	// /api/v1/drives). Reported only when true.
	Drives bool `json:"drives,omitempty"`
	// Storage: cloud storage — storage locations (Google Cloud Storage buckets), copies of device folders to them and
	// cloud drives (/storage, /clients/{id}/storage); off with [cloud_storage] enabled = false.
	Storage bool `json:"storage,omitempty"`
	// Backups: backups of devices to add-only storage locations (/backups, schedules of type backup). Reported only
	// when true.
	Backups bool `json:"backups,omitempty"`
	// StorageProcyAccount is the server's account for storage locations without a key (access "procy",
	// [cloud_storage] customer_account); "" (left out) when it has none.
	StorageProcyAccount string `json:"storage_procy_account,omitempty"`
	// SharedStorage: the organization's shared storage that people mount with procy (/shared-storage), with cloud
	// storage and a store. Reported only when true.
	SharedStorage bool `json:"shared_storage,omitempty"`
	// SessionRecording: the recordings API is here (/api/v1/recordings). Whether this server records, or can now, is in
	// GET /recordings/settings (server_records, problem). Reported only when true.
	SessionRecording bool `json:"session_recording,omitempty"`
	// AccessRequests: devices can need an approval first (/api/v1/access-requests). Reported only when true.
	AccessRequests bool `json:"access_requests,omitempty"`
	// OIDCIdentities: the sign-in identities linked to a login can be listed and connected (GET /me/oidc-identities).
	// Reported only when true.
	OIDCIdentities bool `json:"oidc_identities,omitempty"`
	// RecordedTerminalAccess: access requests have kinds, and an approval may be for a recorded terminal in the browser
	// only (kind recorded_terminal, policies' recorded_terminal_only). Reported only when true.
	RecordedTerminalAccess bool `json:"recorded_terminal_access,omitempty"`
	// RecordedDesktopAccess: access requests and client groups' policies may be of a recorded remote desktop on the
	// website (kind recorded_desktop) or of both (recorded_session), policies have recorded_kind, GET
	// /access-requests/kinds says which kinds can be chosen now, and GET /recordings/unrecorded and POST
	// /recordings/unrecorded/end take desktops (kind=all, desktops=true). Reported only when true.
	RecordedDesktopAccess bool `json:"recorded_desktop_access,omitempty"`
	// AgentAccess: AI agents can be given tools (/api/v1/agent-access, the MCP endpoint /api/v1/mcp). Reported only
	// when true.
	AgentAccess bool `json:"agent_access,omitempty"`
	// DoorMembers: a tunnel between devices takes several entry and exit devices (entry_client_ids, exit_client_ids
	// in /doors). Reported only when true: an older server refuses those fields.
	DoorMembers bool `json:"door_members,omitempty"`
	// DoorsFromServer: devices take their tunnels between devices from this server, without lines in their rport.conf
	// (from_server of each device in /doors). Reported only when true.
	DoorsFromServer bool `json:"doors_from_server,omitempty"`
	// DeviceAccess: who can reach a device and why (GET /api/v1/clients/{client_id}/access), the preview of client
	// group rules (POST /client-groups/preview) and their label rule, adding and removing one device of a group
	// (/client-groups/{id}/clients), and user groups' access, members and client groups (/user-groups/{name}/access,
	// /members, /client-groups). Reported only when true.
	DeviceAccess bool `json:"device_access,omitempty"`
	// ServerAttributes: the server keeps the tags and labels of devices (a device takes what it reports only when it
	// is new), and GET/PUT /api/v1/clients/{client_id}/attributes work whether the device is online or not. Reported
	// only when true: an older server edits them on an online device only.
	ServerAttributes bool `json:"server_attributes,omitempty"`
	// DeviceProfiles: settings of devices are kept on this server (/device-profiles, /clients/{client_id}/settings).
	// Reported only when true.
	DeviceProfiles bool `json:"device_profiles,omitempty"`
	// ProfileTunnels: device profiles have tunnels between devices (tunnels in /device-profiles).
	ProfileTunnels bool `json:"profile_tunnels,omitempty"`
	// ProfileStorage: device profiles have copies and cloud drives (storage in /device-profiles).
	ProfileStorage bool `json:"profile_storage,omitempty"`
	// DirectConnections: tunnels can go directly between their two ends (path in /doors, /direct-tunnels,
	// /clients/{client_id}/direct, procy_path in /organization/direct). Reported only when true.
	DirectConnections bool `json:"direct_connections,omitempty"`
	// FilterValues: what lists can be filtered by (GET /auditlog/values, /tunnel-activity/values, /recordings/values).
	// Reported only when true.
	FilterValues bool `json:"filter_values,omitempty"`
}

// FromConfig returns the capabilities offered by a server running with cfg.
// Features without a config switch are always available.
func FromConfig(cfg *chconfig.Config) Capabilities {
	proxy := cfg.Server.InternalTunnelProxyConfig
	return Capabilities{
		VaultPassphrase:  true,
		PortTunnels:      true,
		HTTPProxyTunnels: proxy.Enabled,
		SubdomainTunnels: cfg.Caddy.Enabled,
		BrowserVNC:       proxy.Enabled && proxy.NovncRoot != "",
		BrowserRDP:       proxy.Enabled && proxy.GuacdAddress != "",
		Monitoring:       cfg.Monitoring.Enabled,
		Alerting:         rportplus.IsPlusEnabled(cfg.PlusConfig),
		Pairing:          cfg.Pairing.Enabled || cfg.Server.PairingURL != "",
		FileUpload:       true,
		ScheduledJobs:    true,
		Library:          true,
		DeviceAccess:     true,
		ServerAttributes: true,
	}
}
