package chshare

import (
	"encoding/json"
	"fmt"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/models"
)

// ConnectionRequest represents configuration options when initiating client-server connection
type ConnectionRequest struct {
	ID                     string
	Name                   string
	SessionID              string
	OS                     string
	OSFullName             string
	OSVersion              string
	OSVirtualizationSystem string
	OSVirtualizationRole   string
	OSArch                 string
	OSFamily               string
	OSKernel               string
	Version                string
	Hostname               string
	CPUFamily              string
	CPUModel               string
	CPUModelName           string
	CPUVendor              string
	NumCPUs                int
	MemoryTotal            uint64
	Timezone               string
	IPv4                   []string
	IPv6                   []string
	Tags                   []string
	Labels                 map[string]string
	Remotes                []*models.Remote
	ClientConfiguration    *clientconfig.Config

	// ConnectVersion is session.Version when the client handles procy-connect channels and has a readable device
	// key, else 0 (every client before it). The server sends a procy-connect channel only to a client with 1 or more.
	ConnectVersion int
	// DeviceKey is the fingerprint of the client's device key (share/session); "" with ConnectVersion 0.
	DeviceKey string

	// Refuses is what the client's [connections] settings refuse: RefuseServer and/or RefusePeople; nil when it
	// accepts both, and for every client before it (share/session/PROTOCOL.md, section 9). Omitted when nil, so a
	// client that refuses nothing sends the request of before. Unknown values are kept and ignored.
	Refuses []string `json:",omitempty"`

	// DoorsVersion is doors.Version (share/doors) when the client's [doors] enabled = true, its config is valid,
	// ConnectVersion >= 1 and it has a DeviceKey; else 0 (every client before it). The server sends put_doors and
	// procy-door-exit channels only to a client with 1 or more. Omitted when 0, so a client without doors sends the
	// request of before (share/doors/PROTOCOL.md).
	DoorsVersion int `json:",omitempty"`

	// ResumeVersion is session.ResumeVersion when the client holds resumable streams ([connections] resume on,
	// ConnectVersion >= 1, a DeviceKey); else 0 (every client before it). The server sends procy-connect-drop and
	// attachment channels only to a client with 1 or more. Omitted when 0, so a client without it sends the request
	// of before (share/session/PROTOCOL.md, section 10).
	ResumeVersion int `json:",omitempty"`

	// StorageVersion is the client's cloud storage version (share/storage: Version in 0.44, VersionFull when it
	// understands Location.Full) when its [storage] enabled = true and it has a SecretsKey; else 0 (every client before
	// it). The server sends put_storage only to a client with 1 or more, and Location.Full only with 2 or more.
	// Omitted when 0, so a client without it sends the request of before (share/storage/PROTOCOL.md).
	StorageVersion int `json:",omitempty"`
	// SecretsKey is the client's X25519 public key for sealed secrets (nacl/box.SealAnonymous), standard base64 of
	// 32 bytes, from <data_dir>/storage.key; "" with StorageVersion 0.
	SecretsKey string `json:",omitempty"`

	// DirectVersion is introduce.DeviceVersion (share/direct/introduce) when the client's [direct] is on and can be used;
	// else 0 (every client before it). The server sends direct_offer only to a client with 1 or more. Omitted when 0, so a
	// client without it sends the request of before.
	DirectVersion int `json:",omitempty"`

	// SettingsVersion is devicesettings.Version when the client takes settings from the server, devicesettings.Refused
	// when it refuses them ([client] settings_from_server = false); 0 for every client before it. The server sends
	// put_settings only to a client with 1 or more (share/devicesettings/PROTOCOL.md).
	SettingsVersion int `json:",omitempty"`
}

// What a client can refuse (ConnectionRequest.Refuses).
const (
	RefuseServer = "server" // [connections] accept_from_server = false
	RefusePeople = "people" // [connections] accept_people = false
)

// RefusedPrefix starts the message with which a client rejects (ssh.Prohibited) a channel it refuses:
// "procy-refused: server" or "procy-refused: people".
const RefusedPrefix = "procy-refused:"

func DecodeConnectionRequest(b []byte) (*ConnectionRequest, error) {
	c := &ConnectionRequest{}
	err := json.Unmarshal(b, c)
	if err != nil {
		return nil, fmt.Errorf("Invalid JSON config")
	}
	return c, nil
}

func EncodeConnectionRequest(c *ConnectionRequest) ([]byte, error) {
	return json.Marshal(c)
}
