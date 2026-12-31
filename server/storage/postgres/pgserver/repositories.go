package pgserver

import (
	"time"

	"github.com/jmoiron/sqlx"

	chserver "github.com/pohcee/procy-server/server"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/languages"
	pgaccessrequests "github.com/pohcee/procy-server/server/storage/postgres/accessrequests"
	pgagentaccess "github.com/pohcee/procy-server/server/storage/postgres/agentaccess"
	"github.com/pohcee/procy-server/server/storage/postgres/apitokens"
	pgauditlog "github.com/pohcee/procy-server/server/storage/postgres/auditlog"
	"github.com/pohcee/procy-server/server/storage/postgres/clientauth"
	"github.com/pohcee/procy-server/server/storage/postgres/clientgroups"
	pgclients "github.com/pohcee/procy-server/server/storage/postgres/clients"
	pgcloudstorage "github.com/pohcee/procy-server/server/storage/postgres/cloudstorage"
	pgdeviceprofiles "github.com/pohcee/procy-server/server/storage/postgres/deviceprofiles"
	pgdirectconn "github.com/pohcee/procy-server/server/storage/postgres/directconn"
	pgdoors "github.com/pohcee/procy-server/server/storage/postgres/doors"
	pgfeatures "github.com/pohcee/procy-server/server/storage/postgres/features"
	pgjobs "github.com/pohcee/procy-server/server/storage/postgres/jobs"
	pglanguages "github.com/pohcee/procy-server/server/storage/postgres/languages"
	pglibrary "github.com/pohcee/procy-server/server/storage/postgres/library"
	pgmonitoring "github.com/pohcee/procy-server/server/storage/postgres/monitoring"
	pgnotifications "github.com/pohcee/procy-server/server/storage/postgres/notifications"
	pgoidc "github.com/pohcee/procy-server/server/storage/postgres/oidc"
	pgportuse "github.com/pohcee/procy-server/server/storage/postgres/portuse"
	pgprocystorage "github.com/pohcee/procy-server/server/storage/postgres/procystorage"
	pgpublicports "github.com/pohcee/procy-server/server/storage/postgres/publicports"
	pgrecordings "github.com/pohcee/procy-server/server/storage/postgres/recordings"
	"github.com/pohcee/procy-server/server/storage/postgres/remoteaccess"
	"github.com/pohcee/procy-server/server/storage/postgres/sessions"
	pgsharedstorage "github.com/pohcee/procy-server/server/storage/postgres/sharedstorage"
	pgstoredtunnels "github.com/pohcee/procy-server/server/storage/postgres/storedtunnels"
	pgtunnelactivity "github.com/pohcee/procy-server/server/storage/postgres/tunnelactivity"
	pgusers "github.com/pohcee/procy-server/server/storage/postgres/users"
	pgvault "github.com/pohcee/procy-server/server/storage/postgres/vault"
	"github.com/pohcee/procy-server/share/logger"
)

// Languages finds the language of an email to a member on db: their preferences, their organization's default.
func Languages(db *sqlx.DB, log *logger.Logger) *languages.Resolver {
	return &languages.Resolver{Preferences: remoteaccess.NewPreferences(db), Organizations: pglanguages.Store{DB: db}, Log: log}
}

// Repositories returns every repository of the server on the Postgres database db, so the server opens no SQLite
// file. The vault storage serves both the passphrase vault and a managed key provider (ServerOpts.VaultKeys).
func Repositories(db *sqlx.DB, cfg *chconfig.Config) *chserver.Repositories {
	r := &chserver.Repositories{
		Clients:       pgclients.New(db, keepDisconnectedClients(cfg)),
		StoredTunnels: pgstoredtunnels.New(db),
		ClientGroups:  clientgroups.New(db),
		Jobs:          pgjobs.New(db),
		Schedules:     pgjobs.NewScheduleStore(db),
		Monitoring:    pgmonitoring.New(db),
		Notifications: pgnotifications.New(db),
		Library:       pglibrary.New(db),
		APITokens:     apitokens.New(db),
		APISessions:   sessions.New(db),
		Vault:         pgvault.NewFactory(pgvault.New(db)),
		AuditLog:      pgauditlog.New(db),
		Users:         pgusers.New(db),
		ClientAuth:    clientauth.New(db),
		OIDC:          pgoidc.New(db),
		// the organizations' tunnel connections, on the application role under row-level security
		TunnelActivity:    pgtunnelactivity.New(db),
		PortUse:           pgportuse.New(db),
		PortOpeners:       pgportuse.New(db),
		PublicPorts:       pgpublicports.NewPostgresStore(db),
		DirectConnections: pgdirectconn.NewPostgresStore(db),
		Credentials:       remoteaccess.NewCredentials(db),
		KnownHosts:        remoteaccess.NewKnownHosts(db),
		Preferences:       remoteaccess.NewPreferences(db),
		SSHKeys:           remoteaccess.NewSSHKeys(db),
		Drives:            remoteaccess.NewDrives(db),
		AccessRequests:    pgaccessrequests.New(db),
		AgentAccess:       pgagentaccess.New(db),
		Features:          pgfeatures.Store{DB: db},
		DeviceProfiles:    pgdeviceprofiles.NewStore(db),
	}
	r.Recordings = pgrecordings.New(db) // also when recording is disabled here: see Service's Disabled
	if cfg.Doors.Enabled {
		r.Doors = pgdoors.NewStore(db, cfg.Doors.MaxPerClient)
	}
	if cfg.CloudStorage.Enabled {
		r.CloudStorage = pgcloudstorage.NewStore(db)
		r.SharedStorage = pgsharedstorage.NewStore(db)
		if cfg.CloudStorage.ProcyBucket != "" {
			r.ProcyStorage = pgprocystorage.NewStore(db)
		}
	}
	return r
}

// keepDisconnectedClients mirrors the server's rule: disconnected clients are kept for the configured duration when
// purging is enabled, and forever otherwise.
func keepDisconnectedClients(cfg *chconfig.Config) *time.Duration {
	if cfg.Server.PurgeDisconnectedClients {
		d := cfg.Server.KeepDisconnectedClients
		return &d
	}
	return nil
}
