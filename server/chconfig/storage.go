package chconfig

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	rportplus "github.com/pohcee/procy-server/plus"
	"github.com/pohcee/procy-server/share/logger"
)

// Storage backends ([storage] backend).
const (
	StorageBackendSQLite   = "sqlite"
	StorageBackendPostgres = "postgres"
)

// Storage roles ([storage] role) of a node on Postgres.
const (
	// StorageRoleAll serves the API and the client listener.
	StorageRoleAll = "all"
	// StorageRoleAPI serves the API only: no client listener, work on clients is refused as "not connected".
	StorageRoleAPI = "api"
	// StorageRoleDevice serves only the client listener ([api] address must be empty), connected as the device
	// database role: device-path lookups and ingest functions only, what devices report written through a local
	// outbox.
	StorageRoleDevice = "device"
)

// Vault key providers ([vault] key_provider).
const (
	// KeyProviderPassphrase is the vault unlocked with a passphrase after each start, as standalone.
	KeyProviderPassphrase = "passphrase"
	// KeyProviderKMS wraps each tenant's vault key with a Cloud KMS key.
	KeyProviderKMS = "kms"
	// KeyProviderLocal wraps each tenant's vault key with a key read from a local file.
	KeyProviderLocal = "local"
)

// StorageConfig is the [storage] section: where the server keeps its data. Without it the server uses the SQLite
// databases in the data directory.
type StorageConfig struct {
	// Backend is "sqlite" (default) or "postgres".
	Backend string `mapstructure:"backend"`
	// DSN is the Postgres connection URL of the application role. After validation it holds the URL read from
	// DSNFile when that is set.
	DSN string `mapstructure:"dsn"`
	// DSNFile is a file holding the DSN (surrounding whitespace is ignored).
	DSNFile string `mapstructure:"dsn_file"`
	// Role is what a Postgres node serves: "all" (default), "api" or "device".
	Role string `mapstructure:"role"`
	// MaxOpenConns is how many connections to Postgres this process opens at most, one of them for the change feed.
	MaxOpenConns int `mapstructure:"max_open_conns"`
}

// Limits of [storage] max_open_conns.
const (
	DefaultStorageMaxOpenConns = 20
	// minStorageMaxOpenConns leaves two for the work beside the one that listens for changes.
	minStorageMaxOpenConns = 3
)

// IsPostgres reports whether the server keeps its data in Postgres.
func (s StorageConfig) IsPostgres() bool {
	return s.Backend == StorageBackendPostgres
}

// VaultConfig is the [vault] section: how the vault's encryption keys are protected.
type VaultConfig struct {
	// KeyProvider is "passphrase" (default), "kms" or "local".
	KeyProvider string `mapstructure:"key_provider"`
	// KMSKey is the Cloud KMS CryptoKey resource name (projects/<p>/locations/<l>/keyRings/<r>/cryptoKeys/<k>).
	KMSKey string `mapstructure:"kms_key"`
	// LocalKeyFile is a file holding a 32-byte key, hex or base64 encoded.
	LocalKeyFile string `mapstructure:"local_key_file"`
}

// ClusterConfig is the [cluster] section: how a node sharing a Postgres database with other nodes identifies itself
// and how its processes reach each other (cluster.go). Postgres only.
//
// Peer calls (an api process passing work on a client to the device process holding the client) are on when the
// certificate files (ca_file, cert_file, key_file) or, for development only, peer_secret_file are set.
type ClusterConfig struct {
	// NodeID names the node among those sharing the database; defaults to the hostname. Postgres only.
	NodeID string `mapstructure:"node_id"`
	// Region is reported with the node in the registry (informational).
	Region string `mapstructure:"region"`
	// PeerAddress is the host:port other processes reach this process's peer listener at. Set on processes with a
	// client listener (storage role "all" or "device").
	PeerAddress string `mapstructure:"peer_address"`
	// PeerListen is the address the peer listener binds; defaults to PeerAddress.
	PeerListen string `mapstructure:"peer_listen"`
	// TrustDomain is the trust domain in the role URIs of the peer certificates
	// (spiffe://<trust_domain>/role/<role>/node/<node_id>); default "rport".
	TrustDomain string `mapstructure:"trust_domain"`
	// CAFile is the PEM file of the CA that issues the peer certificates.
	CAFile string `mapstructure:"ca_file"`
	// CertFile and KeyFile are this process's peer certificate and key (PEM).
	CertFile string `mapstructure:"cert_file"`
	KeyFile  string `mapstructure:"key_file"`
	// PeerSecretFile holds a shared secret that replaces the certificates in development: plain HTTP, and any
	// process holding the secret can pose as any role. Refused unless InsecureDev is true.
	PeerSecretFile string `mapstructure:"peer_secret_file"`
	InsecureDev    bool   `mapstructure:"insecure_dev"`

	// PeerSecret is the secret read from PeerSecretFile.
	PeerSecret string `mapstructure:"-"`
}

var nodeIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)

// osHostname is os.Hostname, replaced in tests.
var osHostname = os.Hostname

const postgresStoresCredentials = `is not used with [storage] backend = "postgres": users and client credentials are stored in Postgres`

func (c *Config) parseAndValidateStorage() error {
	s := &c.Storage
	switch s.Backend {
	case "", StorageBackendSQLite:
		for _, kv := range [][2]string{{"dsn", s.DSN}, {"dsn_file", s.DSNFile}, {"role", s.Role}} {
			if kv[1] != "" {
				return fmt.Errorf(`[storage] %s is set but [storage] backend is not "postgres"`, kv[0])
			}
		}
		if s.MaxOpenConns != 0 {
			return errors.New(`[storage] max_open_conns is set but [storage] backend is not "postgres"`)
		}
		if c.Cluster.NodeID != "" {
			return errors.New(`[cluster] node_id is set but [storage] backend is not "postgres"`)
		}
	case StorageBackendPostgres:
		if err := s.parseAndValidatePostgres(); err != nil {
			return err
		}
		if s.Role == StorageRoleDevice && c.API.Address != "" {
			return fmt.Errorf(`[storage] role = "device" serves no API: [api] address must be empty (it is %q); run the API in a process with role "api"`, c.API.Address)
		}
		if err := c.refuseLocalAuthSources(); err != nil {
			return err
		}
		if err := c.Cluster.parseAndValidate(); err != nil {
			return err
		}
		// every node must accept the tokens any other node issued: a secret generated into one node's data_dir
		// would not be shared
		if c.API.Address != "" && c.API.JWTSecret == "" {
			return errors.New(`[api] jwt_secret is required with [storage] backend = "postgres": every node must sign and check API tokens with the same secret`)
		}
	default:
		return fmt.Errorf(`invalid [storage] backend %q: expected "sqlite" or "postgres"`, s.Backend)
	}
	return c.parseAndValidateVault()
}

func (s *StorageConfig) parseAndValidatePostgres() error {
	switch {
	case s.DSN != "" && s.DSNFile != "":
		return fmt.Errorf("[storage] dsn and dsn_file are both set: expected only one of them")
	case s.DSN == "" && s.DSNFile == "":
		return fmt.Errorf(`[storage] backend = "postgres" needs dsn or dsn_file`)
	case s.DSNFile != "":
		b, err := os.ReadFile(s.DSNFile)
		if err != nil {
			return fmt.Errorf("[storage] dsn_file: %w", err)
		}
		s.DSN = strings.TrimSpace(string(b))
		if s.DSN == "" {
			return fmt.Errorf("[storage] dsn_file %s is empty", s.DSNFile)
		}
	}

	switch s.Role {
	case "":
		s.Role = StorageRoleAll
	case StorageRoleAll, StorageRoleAPI, StorageRoleDevice:
	default:
		return fmt.Errorf(`invalid [storage] role %q: expected "all", "api" or "device"`, s.Role)
	}

	if s.MaxOpenConns == 0 {
		s.MaxOpenConns = DefaultStorageMaxOpenConns
	}
	if s.MaxOpenConns < minStorageMaxOpenConns {
		return fmt.Errorf("invalid [storage] max_open_conns %d: expected at least %d", s.MaxOpenConns, minStorageMaxOpenConns)
	}
	return nil
}

// refuseLocalAuthSources refuses the user, client credential and database settings a Postgres node would ignore.
func (c *Config) refuseLocalAuthSources() error {
	for _, kv := range [][2]string{
		{"[server] auth", c.Server.Auth},
		{"[server] auth_file", c.Server.AuthFile},
		{"[server] auth_table", c.Server.AuthTable},
		{"[api] auth", c.API.Auth},
		{"[api] auth_file", c.API.AuthFile},
		{"[api] auth_user_table", c.API.AuthUserTable},
		{"[api] auth_group_table", c.API.AuthGroupTable},
		{"[api] auth_group_details_table", c.API.AuthGroupDetailsTable},
		{"[database] db_type", c.Database.Type},
		{"[database] db_host", c.Database.Host},
		{"[database] db_user", c.Database.User},
		{"[database] db_password", c.Database.Password},
		{"[database] db_name", c.Database.Name},
	} {
		if kv[1] != "" {
			return fmt.Errorf("%s %s", kv[0], postgresStoresCredentials)
		}
	}
	// these logins name no tenant the server can look up yet: the user would land in the reserved tenant of
	// unresolved requests
	if c.API.AuthHeader != "" {
		return errors.New(`[api] auth_header is not yet supported with [storage] backend = "postgres"`)
	}
	if rportplus.IsPlusOAuthEnabled(c.PlusConfig) {
		return errors.New(`[plus-oauth] is not yet supported with [storage] backend = "postgres"`)
	}
	return nil
}

func (cl *ClusterConfig) parseAndValidate() error {
	if cl.NodeID == "" {
		host, err := osHostname()
		if err != nil {
			return fmt.Errorf("[cluster] node_id is empty and the hostname can't be read: %w", err)
		}
		if host == "" {
			return errors.New("[cluster] node_id is empty and the hostname is empty: set node_id")
		}
		if !nodeIDPattern.MatchString(host) {
			return fmt.Errorf("invalid [cluster] node_id %q (the hostname): expected up to 63 letters, digits, '.', '_' or '-', starting with a letter or digit; set node_id", host)
		}
		cl.NodeID = host
		return nil
	}
	if !nodeIDPattern.MatchString(cl.NodeID) {
		return fmt.Errorf("invalid [cluster] node_id %q: expected up to 63 letters, digits, '.', '_' or '-', starting with a letter or digit", cl.NodeID)
	}
	return nil
}

// warnPostgresSettings logs settings that work on Postgres but not as several nodes sharing the database expect.
func (c *Config) warnPostgresSettings(mLog *logger.MemLogger) {
	if !c.Storage.IsPostgres() {
		return
	}
	if c.Storage.Role != StorageRoleAPI && c.Server.KeySeed == "" {
		mLog.Infof("warning: [server] key_seed is empty: the node's fingerprint changes on each start; nodes sharing a database should use the same key_seed")
	}
}

func (c *Config) parseAndValidateVault() error {
	v := &c.Vault
	// vault data never reaches a device process
	if c.Storage.IsPostgres() && c.Storage.Role == StorageRoleDevice {
		if v.KeyProvider != "" || v.KMSKey != "" || v.LocalKeyFile != "" {
			return errors.New(`[vault] is not used with [storage] role = "device": a device process has no access to the vault; remove the [vault] settings`)
		}
		v.KeyProvider = KeyProviderPassphrase
		return nil
	}
	// the passphrase unlocks the vault in one process: the other nodes sharing the database could not open it
	if c.Storage.IsPostgres() && (v.KeyProvider == "" || v.KeyProvider == KeyProviderPassphrase) {
		return errors.New(`[vault] key_provider = "passphrase" is not supported with [storage] backend = "postgres": several nodes can share the database and the passphrase unlocks only one; set key_provider = "kms" or "local"`)
	}
	switch v.KeyProvider {
	case "":
		v.KeyProvider = KeyProviderPassphrase
	case KeyProviderPassphrase:
	case KeyProviderKMS:
		if v.KMSKey == "" {
			return fmt.Errorf(`[vault] key_provider = "kms" needs kms_key`)
		}
	case KeyProviderLocal:
		if v.LocalKeyFile == "" {
			return fmt.Errorf(`[vault] key_provider = "local" needs local_key_file`)
		}
	default:
		return fmt.Errorf(`invalid [vault] key_provider %q: expected "passphrase", "kms" or "local"`, v.KeyProvider)
	}
	if v.KMSKey != "" && v.KeyProvider != KeyProviderKMS {
		return fmt.Errorf(`[vault] kms_key is set but key_provider is not "kms"`)
	}
	if v.LocalKeyFile != "" && v.KeyProvider != KeyProviderLocal {
		return fmt.Errorf(`[vault] local_key_file is set but key_provider is not "local"`)
	}
	if v.KeyProvider != KeyProviderPassphrase && !c.Storage.IsPostgres() {
		return fmt.Errorf(`[vault] key_provider = %q needs [storage] backend = "postgres": the wrapped vault keys are stored in Postgres`, v.KeyProvider)
	}
	return nil
}
