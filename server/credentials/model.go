// Package credentials keeps the sign-in details of devices: who to sign in as, and optionally a password or private key
// encrypted with the vault's key. Everything but the secret is readable while the vault is locked.
package credentials

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Type is the protocol a credential is for.
type Type string

const (
	TypeSSH Type = "ssh"
	TypeRDP Type = "rdp"
	TypeSMB Type = "smb" // Windows shares, for drives
)

// SecretKind is what a credential signs in with.
type SecretKind string

const (
	SecretNone       SecretKind = "none"
	SecretPassword   SecretKind = "password"
	SecretPrivateKey SecretKind = "private_key"
)

// What Settings.Security may be. Either way the machine's certificate is checked first.
const (
	SecurityNLA = "nla"
	SecurityTLS = "tls" // also without network level authentication
)

// Settings are the connection settings of a credential.
type Settings struct {
	// Host is the machine to sign in to, reached through the device; "" is the device itself.
	Host string `json:"host,omitempty"`
	// Port is the port to connect to; 0 is the default of the type (22, 3389 or 445).
	Port int `json:"port,omitempty"`
	// FirstCommand is typed into the shell after signing in (SSH).
	FirstCommand string `json:"first_command,omitempty"`
	// Security is what the remote desktop must offer before the password is sent (RDP): SecurityNLA, SecurityTLS, or ""
	// to insist on NLA unless the target is the device itself and doesn't run Windows.
	Security string `json:"security,omitempty"`
	// Keyboard is the layout the remote desktop is told (RDP), one of remotedesktop.Keyboards; "" is the user's own.
	Keyboard string `json:"keyboard,omitempty"`
	// Console connects to the machine's own screen instead of a new session, on Windows Server (RDP).
	Console bool `json:"console,omitempty"`
	// Share is the only share that the credential may be used for (SMB); "" is any.
	Share string `json:"share,omitempty"`
	// ReadOnly makes every drive that uses the credential read only (SMB).
	ReadOnly bool `json:"read_only,omitempty"`
}

// Value stores the settings as a JSON document.
func (s Settings) Value() (driver.Value, error) {
	b, err := json.Marshal(s)
	return string(b), err
}

// Scan reads what Value stored.
func (s *Settings) Scan(v any) error {
	*s = Settings{}
	switch t := v.(type) {
	case string:
		return json.Unmarshal([]byte(t), s)
	case []byte:
		return json.Unmarshal(t, s)
	}
	return fmt.Errorf("credential settings: unexpected %T", v)
}

// Credential is a credential without its secret.
type Credential struct {
	ID            int64      `json:"id" db:"id"`
	ClientID      string     `json:"client_id" db:"client_id"`
	Type          Type       `json:"type" db:"type"`
	Username      string     `json:"username" db:"username"`
	Domain        string     `json:"domain" db:"domain"`
	Label         string     `json:"label" db:"label"`
	SecretKind    SecretKind `json:"secret_kind" db:"secret_kind"`
	HasPassphrase bool       `json:"has_passphrase" db:"has_passphrase"`
	// Fingerprint is the SHA256:… fingerprint of a private key's public half.
	Fingerprint string `json:"fingerprint" db:"fingerprint"`
	Default     bool   `json:"default" db:"is_default"`
	// RequiredGroup, when set, is the user group whose members alone see and use the credential.
	RequiredGroup string    `json:"required_group" db:"required_group"`
	Settings      Settings  `json:"settings" db:"settings"`
	CreatedAt     time.Time `json:"created_at" db:"created_at"`
	CreatedBy     string    `json:"created_by" db:"created_by"`
	UpdatedAt     time.Time `json:"updated_at" db:"updated_at"`
	UpdatedBy     string    `json:"updated_by" db:"updated_by"`
}

// DeviceHost is the address of the device itself, as Address returns it.
const DeviceHost = "127.0.0.1"

// Address returns where the credential may be used: its host (DeviceHost for the device itself, however it is written)
// and port.
func (c Credential) Address() (host string, port int) {
	host = strings.ToLower(strings.TrimSpace(c.Settings.Host))
	if host == "" || host == "localhost" {
		host = DeviceHost
	}
	port = c.Settings.Port
	if port == 0 {
		switch c.Type {
		case TypeRDP:
			port = 3389
		case TypeSMB:
			port = 445
		default:
			port = 22
		}
	}
	return host, port
}

// Input is what a user gives to create or change a credential.
type Input struct {
	Type          Type     `json:"type"`
	Username      string   `json:"username"`
	Domain        string   `json:"domain"`
	Label         string   `json:"label"`
	Default       bool     `json:"default"`
	RequiredGroup string   `json:"required_group"`
	Settings      Settings `json:"settings"`
	// SecretKind says what the credential signs in with from now on. "" keeps the stored secret of an existing
	// credential, and is the same as "none" for a new one.
	SecretKind SecretKind `json:"secret_kind"`
	Password   string     `json:"password"`
	PrivateKey string     `json:"private_key"`
	Passphrase string     `json:"passphrase"`
}

const redacted = "[redacted]"

// String hides the secrets from logs and error messages.
func (in Input) String() string {
	return fmt.Sprintf("credential input (%s %q, secrets %s)", in.Type, in.Username, redacted)
}

// GoString is String.
func (in Input) GoString() string { return in.String() }

// Secret is the decrypted secret of a credential: a password, or a private key (PEM) with the passphrase that unlocks
// it, "" for a key that isn't encrypted.
type Secret struct {
	Password   string
	PrivateKey []byte
	Passphrase string
}

// String hides the secret from logs and error messages.
func (Secret) String() string { return redacted }

// GoString is String.
func (Secret) GoString() string { return redacted }

// MarshalJSON hides the secret: it never belongs in an API response or audit log entry.
func (Secret) MarshalJSON() ([]byte, error) { return json.Marshal(redacted) }
