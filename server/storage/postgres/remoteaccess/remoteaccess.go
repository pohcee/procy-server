// Package remoteaccess stores in Postgres what signing in to devices needs: their credentials (credentials.Store),
// the SSH host keys known for them (knownhosts.Store), and the preferences of users (preferences.Store).
package remoteaccess

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/knownhosts"
	"github.com/pohcee/procy-server/server/preferences"
	"github.com/pohcee/procy-server/share/tenant"

	"github.com/pohcee/procy-server/server/storage/postgres"
)

// lockClient locks the clients row of a device until tx ends, which serializes the writes of its credentials, and
// reports whether the device exists. A device that only a device process reported (client_state) gets its clients row
// here, as when an administrator sets its groups: credentials and known hosts belong to that row.
func lockClient(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, clientID string) (bool, error) {
	const lock = "SELECT 1 FROM clients WHERE tenant_id = $1 AND id = $2 FOR NO KEY UPDATE"
	var one int
	err := tx.GetContext(ctx, &one, lock, string(tid), clientID)
	if !errors.Is(err, sql.ErrNoRows) {
		return err == nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO clients (tenant_id, id, client_auth_id, disconnected_at, details)
		SELECT tenant_id, id, client_auth_id, disconnected_at, details FROM client_records WHERE tenant_id = $1 AND id = $2
		ON CONFLICT (tenant_id, id) DO NOTHING`, string(tid), clientID); err != nil {
		return false, err
	}
	err = tx.GetContext(ctx, &one, lock, string(tid), clientID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// ---------------------------------------------------------------------------------------------------------------

// Credentials is a credentials.Store on the client_credentials table.
type Credentials struct{ db *sqlx.DB }

var _ credentials.Store = (*Credentials)(nil)

// NewCredentials returns a credential store on db (migrated).
func NewCredentials(db *sqlx.DB) *Credentials { return &Credentials{db: db} }

//nolint:gosec // G101: column names
const credentialColumns = `id, client_id, type, username, domain, label, secret_kind, has_passphrase, fingerprint, is_default,
	required_group, settings, secret, created_at, created_by, updated_at, updated_by`

// tenantRecord adds the tenant to the named parameters of a credentials.Record.
type tenantRecord struct {
	TenantID tenant.ID `db:"tenant_id"`
	credentials.Record
}

func (s *Credentials) List(ctx context.Context, clientID string) ([]credentials.Record, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	res := []credentials.Record{}
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		return tx.SelectContext(ctx, &res, "SELECT "+credentialColumns+` FROM client_credentials
			WHERE tenant_id = $1 AND client_id = $2 ORDER BY is_default DESC, id`, string(tid), clientID)
	})
	return res, err
}

func (s *Credentials) Get(ctx context.Context, clientID string, id int64) (*credentials.Record, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	r := &credentials.Record{}
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, r, "SELECT "+credentialColumns+` FROM client_credentials
			WHERE tenant_id = $1 AND client_id = $2 AND id = $3`, string(tid), clientID, id)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (s *Credentials) Insert(ctx context.Context, r *credentials.Record) error {
	_, err := s.insert(ctx, r, false)
	return err
}

func (s *Credentials) InsertFirst(ctx context.Context, r *credentials.Record) (bool, error) {
	return s.insert(ctx, r, true)
}

func (s *Credentials) insert(ctx context.Context, r *credentials.Record, onlyFirst bool) (bool, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return false, err
	}
	stored, out := false, *r
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		ok, err := lockClient(ctx, tx, tid, r.ClientID)
		if err != nil {
			return err
		}
		if !ok {
			return credentials.ErrClientNotFound
		}
		// the lock is held: what is read now stays until the commit
		var first bool
		if err := tx.GetContext(ctx, &first, `SELECT NOT EXISTS (SELECT 1 FROM client_credentials
			WHERE tenant_id = $1 AND client_id = $2 AND type = $3)`, string(tid), r.ClientID, string(r.Type)); err != nil {
			return err
		}
		if onlyFirst && !first {
			return nil
		}
		out.Default = first || r.Default
		if out.Default && !first {
			if err := clearDefault(ctx, tx, tid, r.ClientID, string(r.Type)); err != nil {
				return err
			}
		}
		rows, err := sqlx.NamedQueryContext(ctx, tx, `INSERT INTO client_credentials (tenant_id, client_id, type, username, domain,
				label, secret_kind, has_passphrase, fingerprint, is_default, required_group, settings, secret, created_at,
				created_by, updated_at, updated_by)
			VALUES (:tenant_id, :client_id, :type, :username, :domain, :label, :secret_kind, :has_passphrase, :fingerprint,
				:is_default, :required_group, :settings, :secret, :created_at, :created_by, :updated_at, :updated_by)
			RETURNING id`, tenantRecord{TenantID: tid, Record: out})
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := rows.Scan(&out.ID); err != nil {
				return err
			}
			stored = true
		}
		return rows.Err()
	})
	if err != nil {
		return false, err
	}
	if stored {
		*r = out
	}
	return stored, nil
}

func clearDefault(ctx context.Context, tx *sqlx.Tx, tid tenant.ID, clientID, typ string) error {
	_, err := tx.ExecContext(ctx, `UPDATE client_credentials SET is_default = false
		WHERE tenant_id = $1 AND client_id = $2 AND type = $3 AND is_default`, string(tid), clientID, typ)
	return err
}

func (s *Credentials) Update(ctx context.Context, r *credentials.Record, withSecret bool) (bool, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return false, err
	}
	q := `UPDATE client_credentials SET username = :username, domain = :domain, label = :label,
			required_group = :required_group, settings = :settings, updated_at = :updated_at, updated_by = :updated_by`
	if withSecret {
		q += ", secret = :secret, secret_kind = :secret_kind, has_passphrase = :has_passphrase, fingerprint = :fingerprint"
	}
	if r.Default {
		q += ", is_default = true"
	}
	q += " WHERE tenant_id = :tenant_id AND client_id = :client_id AND id = :id"
	found := false
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		ok, err := lockClient(ctx, tx, tid, r.ClientID)
		if err != nil || !ok {
			return err
		}
		var typ string
		err = tx.GetContext(ctx, &typ, "SELECT type FROM client_credentials WHERE tenant_id = $1 AND client_id = $2 AND id = $3",
			string(tid), r.ClientID, r.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if r.Default {
			if err := clearDefault(ctx, tx, tid, r.ClientID, typ); err != nil {
				return err
			}
		}
		found = true
		_, err = tx.NamedExecContext(ctx, q, tenantRecord{TenantID: tid, Record: *r})
		return err
	})
	return found && err == nil, err
}

func (s *Credentials) Delete(ctx context.Context, clientID string, id int64) (bool, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return false, err
	}
	found := false
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		ok, err := lockClient(ctx, tx, tid, clientID)
		if err != nil || !ok {
			return err
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM client_credentials WHERE tenant_id = $1 AND client_id = $2 AND id = $3",
			string(tid), clientID, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		found = n > 0
		// the oldest of a type left without a default becomes it
		_, err = tx.ExecContext(ctx, `UPDATE client_credentials SET is_default = true WHERE tenant_id = $1 AND id IN (
				SELECT min(id) FROM client_credentials WHERE tenant_id = $1 AND client_id = $2 GROUP BY type HAVING NOT bool_or(is_default))`,
			string(tid), clientID)
		return err
	})
	return found && err == nil, err
}

// ---------------------------------------------------------------------------------------------------------------

// KnownHosts is a knownhosts.Store on the client_known_hosts table.
type KnownHosts struct{ db *sqlx.DB }

var _ knownhosts.Store = (*KnownHosts)(nil)

// NewKnownHosts returns a known host store on db (migrated).
func NewKnownHosts(db *sqlx.DB) *KnownHosts { return &KnownHosts{db: db} }

func (s *KnownHosts) Get(ctx context.Context, clientID, host string, port int) (*knownhosts.Key, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	k := &knownhosts.Key{}
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, k, `SELECT algorithm, fingerprint, public_key, added_by, added_at FROM client_known_hosts
			WHERE tenant_id = $1 AND client_id = $2 AND host = $3 AND port = $4`, string(tid), clientID, host, port)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return k, nil
}

func (s *KnownHosts) Put(ctx context.Context, clientID, host string, port int, k knownhosts.Key, old string) error {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return err
	}
	return postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		ok, err := lockClient(ctx, tx, tid, clientID)
		if err != nil {
			return err
		}
		if !ok {
			return knownhosts.ErrClientNotFound
		}
		// the lock on the client is shared by all who change its keys
		var known string
		err = tx.GetContext(ctx, &known, `SELECT fingerprint FROM client_known_hosts
			WHERE tenant_id = $1 AND client_id = $2 AND host = $3 AND port = $4 FOR UPDATE`, string(tid), clientID, host, port)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if known != old {
			return knownhosts.ErrChanged
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO client_known_hosts
				(tenant_id, client_id, host, port, algorithm, fingerprint, public_key, added_by, added_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (tenant_id, client_id, host, port) DO UPDATE SET algorithm = excluded.algorithm,
				fingerprint = excluded.fingerprint, public_key = excluded.public_key, added_by = excluded.added_by,
				added_at = excluded.added_at WHERE client_known_hosts.fingerprint = $10`,
			string(tid), clientID, host, port, k.Algorithm, k.Fingerprint, k.PublicKey, k.AddedBy, k.AddedAt, old)
		if err != nil {
			return err
		}
		// 0 when another node was faster
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, knownhosts.ErrChanged)
		}
		return nil
	})
}

// ---------------------------------------------------------------------------------------------------------------

// Preferences is a preferences.Store on the user_preferences table. The preferences of a user are deleted and renamed
// with the user.
type Preferences struct{ db *sqlx.DB }

var _ preferences.Store = (*Preferences)(nil)

// NewPreferences returns a preference store on db (migrated).
func NewPreferences(db *sqlx.DB) *Preferences { return &Preferences{db: db} }

func (s *Preferences) Get(ctx context.Context, username string) (json.RawMessage, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var doc string
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &doc, "SELECT document FROM user_preferences WHERE tenant_id = $1 AND username = $2", string(tid), username)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return json.RawMessage(preferences.Empty), nil
	}
	if err != nil {
		return nil, err
	}
	return json.RawMessage(doc), nil
}

func (s *Preferences) Merge(ctx context.Context, username string, patch json.RawMessage) (json.RawMessage, error) {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var merged json.RawMessage
	err = postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		// the row exists and is locked before it is read
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_preferences (tenant_id, username, document) VALUES ($1, $2, $3)
			ON CONFLICT (tenant_id, username) DO NOTHING`, string(tid), username, preferences.Empty); err != nil {
			return err
		}
		var doc string
		err := tx.GetContext(ctx, &doc, "SELECT document FROM user_preferences WHERE tenant_id = $1 AND username = $2 FOR UPDATE",
			string(tid), username)
		if err != nil {
			return err
		}
		if merged, err = preferences.Apply(json.RawMessage(doc), patch); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE user_preferences SET document = $1 WHERE tenant_id = $2 AND username = $3",
			string(merged), string(tid), username)
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // foreign_key_violation
		return nil, preferences.ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return merged, nil
}

func (s *Preferences) Delete(ctx context.Context, username string) error {
	tid, err := postgres.TenantOf(ctx)
	if err != nil {
		return err
	}
	return postgres.InTenantID(ctx, s.db, tid, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM user_preferences WHERE tenant_id = $1 AND username = $2", string(tid), username)
		return err
	})
}
