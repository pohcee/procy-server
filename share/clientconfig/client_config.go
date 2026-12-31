package clientconfig

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"time"

	"github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/session"
)

type Config struct {
	Client                   ClientConfig        `json:"client" mapstructure:"client"`
	Connection               ConnectionConfig    `json:"connection" mapstructure:"connection"`
	Logging                  LogConfig           `json:"logging" mapstructure:"logging"`
	RemoteCommands           CommandsConfig      `json:"remote_commands" mapstructure:"remote-commands"`
	RemoteScripts            ScriptsConfig       `json:"remote_scripts" mapstructure:"remote-scripts"`
	Monitoring               MonitoringConfig    `json:"monitoring" mapstructure:"monitoring"`
	Tunnels                  TunnelsConfig       `json:"-"`
	InterpreterAliasesConfig map[string]any      `json:"-" mapstructure:"interpreter-aliases"`
	FileReceptionConfig      FileReceptionConfig `json:"file_reception" mapstructure:"file-reception"`
	// Doors is [doors] (share/doors/PROTOCOL.md). Omitted when zero, so a client without doors sends the
	// configuration of before; only key fingerprints are in it.
	Doors DoorsConfig `json:"doors,omitzero" mapstructure:"doors"`
	// Storage is [storage]: copies to cloud storage and cloud drives (share/storage). Omitted when zero, so a Config
	// made in code, and a client from before, sends the configuration of before; it holds paths and names, no secret.
	Storage StorageConfig `json:"storage,omitzero" mapstructure:"storage"`
	// Direct is [direct]: direct connections from web pages to one local port (share/direct). Never sent: it has the site's
	// addresses, and the connection request says as DirectVersion that it is on.
	Direct DirectConfig `json:"-" mapstructure:"direct"`
	// Connections is [connections]: what this client refuses (share/session/PROTOCOL.md section 9). Never sent as
	// configuration: the connection request carries it as Refuses, and only when something is refused.
	Connections ConnectionsConfig `json:"-" mapstructure:"connections"`

	InterpreterAliases          map[string]string                   `json:"interpreter_aliases"`
	InterpreterAliasesEncodings map[string]InterpreterAliasEncoding `json:"interpreter_aliases_encodings"`
}

type ClientConfig struct {
	AttributesFilePath       string            `json:"-" mapstructure:"attributes_file_path"`
	Server                   string            `json:"server" mapstructure:"server"`
	FallbackServers          []string          `json:"fallback_servers" mapstructure:"fallback_servers"`
	ServerSwitchbackInterval time.Duration     `json:"server_switchback_interval" mapstructure:"server_switchback_interval"`
	Fingerprint              string            `json:"fingerprint" mapstructure:"fingerprint"`
	Auth                     string            `json:"auth" mapstructure:"auth"`
	Proxy                    string            `json:"proxy" mapstructure:"proxy"`
	ID                       string            `json:"id" mapstructure:"id"`
	UseSystemID              bool              `json:"use_system_id" mapstructure:"use_system_id"`
	Name                     string            `json:"name" mapstructure:"name"`
	UseHostname              bool              `json:"use_hostname" mapstructure:"use_hostname"`
	Tags                     []string          `json:"tags" mapstructure:"tags"`
	Labels                   map[string]string `json:"labels" mapstructure:"labels"`
	Remotes                  []string          `json:"remotes" mapstructure:"remotes"`
	TunnelAllowed            []string          `json:"tunnel_allowed" mapstructure:"tunnel_allowed"`
	AllowRoot                bool              `json:"allow_root" mapstructure:"allow_root"`
	UpdatesInterval          time.Duration     `json:"updates_interval" mapstructure:"updates_interval"`
	DataDir                  string            `json:"data_dir" mapstructure:"data_dir"`
	BindInterface            string            `json:"bind_interface" mapstructure:"bind_interface"`
	IPAPIURL                 string            `json:"ip_api_url" mapstructure:"ip_api_url"`
	IPRefreshMin             time.Duration     `json:"ip_refresh_min" mapstructure:"ip_refresh_min"`
	// SettingsFromServer: this client takes settings that are kept on the server (share/devicesettings) over its file.
	// The file's default is true. Not sent as configuration: the connection request says it as SettingsVersion.
	SettingsFromServer bool `json:"-" mapstructure:"settings_from_server"`

	ProxyURL *url.URL         `json:"proxy_url"`
	Tunnels  []*models.Remote `json:"tunnels"`
	AuthUser string           `json:"auth_user"`
	AuthPass string           `json:"auth_pass"`
}

type TunnelsConfig struct {
	Scheme       string `json:"scheme"`
	ReverseProxy bool   `json:"reverse_proxy"`
	HostHeader   string `json:"host_header"`
}

type ConnectionConfig struct {
	KeepAlive           time.Duration `json:"keep_alive" mapstructure:"keep_alive"`
	KeepAliveTimeout    time.Duration `json:"keep_alive_timeout" mapstructure:"keep_alive_timeout"`
	MaxRetryCount       int           `json:"max_retry_count" mapstructure:"max_retry_count"`
	MaxRetryInterval    time.Duration `json:"max_retry_interval" mapstructure:"max_retry_interval"`
	HeadersRaw          []string      `json:"headers" mapstructure:"headers"`
	Hostname            string        `json:"hostname" mapstructure:"hostname"`
	WatchdogIntegration bool          `json:"watchdog_integration" mapstructure:"watchdog_integration"`

	HTTPHeaders http.Header `json:"http_headers"`
}

type LogConfig struct {
	LogOutput logger.LogOutput `json:"log_file" mapstructure:"log_file"`
	LogLevel  logger.LogLevel  `json:"log_level" mapstructure:"log_level"`
}

type CommandsConfig struct {
	Enabled       bool      `json:"enabled" mapstructure:"enabled"`
	SendBackLimit int       `json:"send_back_limit" mapstructure:"send_back_limit"`
	Allow         []string  `json:"allow" mapstructure:"allow"`
	Deny          []string  `json:"deny" mapstructure:"deny"`
	Order         [2]string `json:"order" mapstructure:"order"`

	// Compiled from Allow/Deny on the client and only used there. Not sent to the server:
	// Go 1.21+ encodes regexp.Regexp as a string, which servers built with older Go
	// (e.g. rportd 0.9.14) cannot decode, so they would drop the whole connection request.
	AllowRegexp []*regexp.Regexp `json:"-"`
	DenyRegexp  []*regexp.Regexp `json:"-"`
}

type ScriptsConfig struct {
	Enabled bool `json:"enabled" mapstructure:"enabled"`
}

type MonitoringConfig struct {
	Enabled                       bool          `json:"enabled" mapstructure:"enabled"`
	Interval                      time.Duration `json:"interval" mapstructure:"interval"`
	FSTypeInclude                 []string      `json:"fs_type_include" mapstructure:"fs_type_include"`
	FSPathExclude                 []string      `json:"fs_path_exclude" mapstructure:"fs_path_exclude"`
	FSPathExcludeRecurse          bool          `json:"fs_path_exclude_recurse" mapstructure:"fs_path_exclude_recurse"`
	FSIdentifyMountpointsByDevice bool          `json:"fs_identify_mountpoints_by_device" mapstructure:"fs_identify_mountpoints_by_device"`
	NetLan                        []string      `json:"net_lan" mapstructure:"net_lan"`
	NetWan                        []string      `json:"net_wan" mapstructure:"net_wan"`

	LanCard *models.NetworkCard `json:"lan_card"`
	WanCard *models.NetworkCard `json:"wan_card"`
}

type FileReceptionConfig struct {
	Protected []string `json:"protected" mapstructure:"protected"`
	Enabled   bool     `json:"enabled" mapstructure:"enabled"`
}

type InterpreterAliasEncoding struct {
	InputEncoding  string `json:"input_encoding"`
	OutputEncoding string `json:"output_encoding"`
}

// DoorsConfig is [doors]: the tunnels between this client and others ("doors" in the configuration, the API and the
// code). With FromServer, Procy sets them and the file needs nothing. Without it the config is the authority: the
// client is only the entry of a [[doors.entry]] or the exit of a [[doors.exit]], and the server can't create, redirect
// or widen a door.
type DoorsConfig struct {
	// Enabled, when the file doesn't set it, is whether the file has an entry or an exit (EnableByLines).
	Enabled bool `json:"enabled" mapstructure:"enabled"`
	// FromServer is from_server: doors are taken from the server, without lines in the file. When the file doesn't set
	// it, it follows the settings that already let the server do as much (SetFromServer).
	FromServer bool        `json:"from_server,omitempty" mapstructure:"from_server"`
	Entry      []DoorEntry `json:"entry" mapstructure:"entry"`
	Exit       []DoorExit  `json:"exit" mapstructure:"exit"`
	// ReconnectGrace is reconnect_grace: how long an entry keeps its addresses after its connection to the server
	// ended, holding new connections until it is connected again. nil: DefaultReconnectGrace; 0: it stops listening
	// at once, as before 0.36. Not reported.
	ReconnectGrace *time.Duration `json:"-" mapstructure:"reconnect_grace"`
	// Error is why the client can't use its [doors]: it runs without doors and reports this. Never read from a file.
	Error string `json:"error,omitempty" mapstructure:"-"`
}

// EnableByLines turns doors on when there is an entry or an exit: for a file that doesn't set enabled itself. Without
// such lines the config stays zero, so the client reports what one from before doors does.
func (c *DoorsConfig) EnableByLines() {
	c.Enabled = len(c.Entry) > 0 || len(c.Exit) > 0
}

// SetFromServer sets FromServer for a file that doesn't: on when the server may run commands on this device, not only
// chosen ones, and make connections through it, since it could do all that a door does then anyway. A device that is locked down in either way
// takes no doors from the server.
func (c *DoorsConfig) SetFromServer(runsAnything, acceptFromServer bool) {
	c.FromServer = runsAnything && acceptFromServer
}

// Any reports whether the client has doors at all: its own lines, or the server's.
func (c DoorsConfig) Any() bool { return c.Enabled || c.FromServer }

// DefaultReconnectGrace is DoorsConfig.ReconnectGrace when the file doesn't set it.
const DefaultReconnectGrace = 30 * time.Second

// MaxDoorKeys is the most exit keys of one [[doors.entry]] (exit_key and exit_keys together).
const MaxDoorKeys = 8

// DoorEntry is a door on which this client listens and whose connections it sends to one of the exits whose keys it
// names: ExitKey, then ExitKeys (Keys).
type DoorEntry struct {
	Listen  string `json:"listen" mapstructure:"listen"`     // host:port on this client
	Target  string `json:"target" mapstructure:"target"`     // host:port behind the exit
	ExitKey string `json:"exit_key" mapstructure:"exit_key"` // SHA256:… of the exit's device key
	// ExitKeys are the keys of further exits (from 0.36). A file may have exit_keys without exit_key:
	// NormalizeKeys then makes the first one ExitKey, which is what a server before 0.36 compares.
	ExitKeys []string `json:"exit_keys,omitempty" mapstructure:"exit_keys"`
	// SharedAddress is shared_address: Listen moves between entry devices (keepalived). The client listens on it also
	// while this machine doesn't hold it (IP_FREEBIND on Linux; elsewhere it tries again every 2 s).
	SharedAddress bool     `json:"shared_address,omitempty" mapstructure:"shared_address"`
	Sources       []string `json:"sources,omitempty" mapstructure:"sources"` // addresses or CIDRs; optional
}

// Keys are the exits' keys in the order of the file, ExitKey first, each once.
func (e DoorEntry) Keys() []string {
	var out []string
	for _, k := range append([]string{e.ExitKey}, e.ExitKeys...) {
		if k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// NormalizeKeys sets ExitKey to the first of exit_keys when the file has only those, so that the configuration
// reported to a server before 0.36 names a key it can compare.
func (c *DoorsConfig) NormalizeKeys() {
	for i, e := range c.Entry {
		if e.ExitKey == "" && len(e.ExitKeys) > 0 {
			c.Entry[i].ExitKey = e.ExitKeys[0]
		}
	}
}

// Grace is ReconnectGrace, DefaultReconnectGrace when unset.
func (c DoorsConfig) Grace() time.Duration {
	if c.ReconnectGrace == nil {
		return DefaultReconnectGrace
	}
	return *c.ReconnectGrace
}

// DoorExit is a target this client connects to for the entries with one of EntryKeys.
type DoorExit struct {
	Target    string   `json:"target" mapstructure:"target"`
	EntryKeys []string `json:"entry_keys" mapstructure:"entry_keys"` // SHA256:… of the entries' device keys
}

// ConnectionsConfig is [connections]. Unset means true, so a client without the section, and every Config made in
// code, accepts both, as before.
type ConnectionsConfig struct {
	// AcceptFromServer is accept_from_server: connections that the Procy server makes itself (the website's
	// terminal, desktop and files, drives, public ports, older procy).
	AcceptFromServer *bool `mapstructure:"accept_from_server"`
	// AcceptPeople is accept_people: people who use procy on their own computer, encrypted to this device.
	AcceptPeople *bool `mapstructure:"accept_people"`
	// Resume, ResumeHold and ResumeMemory are resume, resume_hold and resume_memory as written (nil: unset); read
	// them with ResumeSettings. They are kept as written so that a mistake in them doesn't stop the client.
	Resume       any `mapstructure:"resume"`
	ResumeHold   any `mapstructure:"resume_hold"`
	ResumeMemory any `mapstructure:"resume_memory"`
}

// AcceptsServer is accept_from_server, true when unset.
func (c ConnectionsConfig) AcceptsServer() bool {
	return c.AcceptFromServer == nil || *c.AcceptFromServer
}

// AcceptsPeople is accept_people, true when unset.
func (c ConnectionsConfig) AcceptsPeople() bool {
	return c.AcceptPeople == nil || *c.AcceptPeople
}

// Validate checks every entry, also when doors are off, and names the first wrong setting
// (doors.entry[1].listen: …). A listen address must be an IP; a target may be a name. Two entries can't listen on
// one address, compared after normalization. Two exit entries may have one target: the keys of both may use it.
func (c DoorsConfig) Validate() error {
	listens := map[string]int{}
	for i, e := range c.Entry {
		at := func(field string, err error) error { return fmt.Errorf("doors.entry[%d].%s: %w", i, field, err) }
		listen, err := doors.ParseAddress(e.Listen)
		if err != nil {
			return at("listen", err)
		}
		if _, isIP := listen.IP(); !isIP {
			return at("listen", fmt.Errorf("%q: the address to listen on must be an IP address", e.Listen))
		}
		if j, ok := listens[listen.String()]; ok {
			return at("listen", fmt.Errorf("%s is already the address of doors.entry[%d]", listen, j))
		}
		listens[listen.String()] = i
		if _, err := doors.ParseAddress(e.Target); err != nil {
			return at("target", err)
		}
		keys := e.Keys()
		if len(keys) == 0 {
			return at("exit_key", errors.New("an exit key is needed (exit_key, or exit_keys for several exits); print it "+
				"on the exit with rport --print-device-key"))
		}
		if len(keys) > MaxDoorKeys {
			return at("exit_keys", fmt.Errorf("at most %d keys", MaxDoorKeys))
		}
		field := "exit_key"
		for _, k := range keys {
			if k != e.ExitKey {
				field = "exit_keys"
			}
			if _, err := session.ParseFingerprint(k); err != nil {
				return at(field, fmt.Errorf("%w; print it on the exit with rport --print-device-key", err))
			}
		}
		if e.Sources != nil {
			if _, err := doors.ParseSources(e.Sources); err != nil {
				return at("sources", err)
			}
		}
	}
	if c.ReconnectGrace != nil && (*c.ReconnectGrace < 0 || *c.ReconnectGrace > 5*time.Minute) {
		return errors.New("doors.reconnect_grace: from 0 to 5m")
	}
	for i, e := range c.Exit {
		at := func(field string, err error) error { return fmt.Errorf("doors.exit[%d].%s: %w", i, field, err) }
		if _, err := doors.ParseAddress(e.Target); err != nil {
			return at("target", err)
		}
		if len(e.EntryKeys) == 0 {
			return at("entry_keys", errors.New("at least one entry key is needed"))
		}
		for _, k := range e.EntryKeys {
			if _, err := session.ParseFingerprint(k); err != nil {
				return at("entry_keys", err)
			}
		}
	}
	return nil
}
