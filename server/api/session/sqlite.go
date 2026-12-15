package session

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"math/big"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/pohcee/procy-server/share/tenant"
)

// SqliteProvider stores API sessions. Every method is scoped to the tenant carried by its context
// and fails with tenant.ErrMissing when there is none.
type SqliteProvider struct {
	db *sqlx.DB
}

var _ StorageProvider = (*SqliteProvider)(nil)

// NewSqliteProvider stores the sessions in db, an opened and migrated API sessions database.
func NewSqliteProvider(db *sqlx.DB) *SqliteProvider {
	return &SqliteProvider{db: db}
}

func tenantOf(ctx context.Context) (tenant.ID, error) {
	id, err := tenant.FromContext(ctx)
	if err != nil {
		return "", fmt.Errorf("api sessions: %w", err)
	}
	return id, nil
}

func (p *SqliteProvider) GetAll(ctx context.Context) ([]APISession, error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return nil, err
	}
	var result []APISession
	err = p.db.SelectContext(
		ctx, &result,
		"SELECT * FROM api_sessions WHERE tenant_id = ? AND DATETIME(expires_at) >= DATETIME(?)",
		tid,
		time.Now(),
	)
	if err != nil {
		return result, fmt.Errorf("unable to get api sessions from DB: %w", err)
	}

	return result, nil
}

func (p *SqliteProvider) Get(ctx context.Context, sessionID int64) (found bool, sessionInfo APISession, err error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return false, APISession{}, err
	}
	err = p.db.GetContext(ctx,
		&sessionInfo,
		"SELECT * FROM api_sessions WHERE tenant_id = ? AND session_id = ?",
		tid,
		sessionID,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return false, APISession{}, nil
		}

		return false, APISession{}, fmt.Errorf("unable to get api session from DB by token: %w", err)
	}

	return true, sessionInfo, nil
}

func (p *SqliteProvider) Save(ctx context.Context, session APISession) (sessionID int64, err error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return -1, err
	}
	session.TenantID = tid
	if session.SessionID == 0 {
		sessionID, err = p.add(ctx, session)
	} else {
		sessionID, err = p.update(ctx, session)
	}

	if err != nil {
		return -1, err
	}

	return sessionID, nil
}

// Session ids are random numbers from FirstRandomID to twice that: more than a sequence ever reaches, so an import into
// Postgres needs no care for them, and less than 2^53, up to which JavaScript reads integers exactly.
const FirstRandomID = 1 << 48

func (p *SqliteProvider) add(ctx context.Context, session APISession) (sessionID int64, err error) {
	// SQLite would give the id of the newest session again once that is deleted, and with it make the token of the
	// deleted one valid for the same user
	id, err := rand.Int(rand.Reader, big.NewInt(FirstRandomID))
	if err != nil {
		return 0, err
	}
	session.SessionID = FirstRandomID + id.Int64()
	result, err := p.db.NamedExecContext(
		ctx,
		"INSERT INTO"+
			" api_sessions (session_id, tenant_id, expires_at, username, last_access_at, user_agent, ip_address)"+
			" VALUES (:session_id, :tenant_id, :expires_at, :username, :last_access_at, :user_agent, :ip_address)",
		session,
	)
	if err != nil {
		return 0, fmt.Errorf("unable to create api session: %w", err)
	}

	sessionID, err = result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("unable to get api session ID for save: %w", err)
	}

	return sessionID, nil
}

func (p *SqliteProvider) update(ctx context.Context, session APISession) (sessionID int64, err error) {
	result, err := p.db.NamedExecContext(
		ctx,
		"UPDATE api_sessions"+
			"  SET expires_at=:expires_at,username=:username,"+
			"   last_access_at=:last_access_at, user_agent=:user_agent, ip_address=:ip_address"+
			"  WHERE tenant_id=:tenant_id AND session_id=:session_id",
		session,
	)
	if err != nil {
		return 0, fmt.Errorf("unable to update api session: %w", err)
	}
	if n, err := result.RowsAffected(); err == nil && n == 0 {
		return 0, fmt.Errorf("unable to update api session %d: %w", session.SessionID, ErrNotFound)
	}

	sessionID = session.SessionID
	return sessionID, nil
}

func (p *SqliteProvider) Delete(ctx context.Context, sessionID int64) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(
		ctx,
		"DELETE FROM api_sessions WHERE tenant_id = ? AND session_id = ?",
		tid,
		sessionID,
	)
	if err != nil {
		return fmt.Errorf("unable to delete api session by token: %w", err)
	}

	return nil
}

func (p *SqliteProvider) DeleteExpired(ctx context.Context) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(
		ctx,
		"DELETE FROM api_sessions WHERE tenant_id = ? AND DATETIME(expires_at) <= DATETIME(?)",
		tid,
		time.Now(),
	)
	if err != nil {
		return fmt.Errorf("unable to delete expired api sessions: %w", err)
	}

	return nil
}

func (p *SqliteProvider) Close() error {
	return p.db.Close()
}

func (p *SqliteProvider) DeleteAllByUser(ctx context.Context, username string) (err error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(
		ctx,
		"DELETE FROM api_sessions WHERE tenant_id = ? AND username = ?",
		tid,
		username,
	)
	if err != nil {
		return err
	}

	return nil
}

func (p *SqliteProvider) DeleteByID(ctx context.Context, username string, sessionID int64) (err error) {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	_, err = p.db.ExecContext(
		ctx,
		"DELETE FROM api_sessions WHERE tenant_id = ? AND username = ? AND session_id = ?",
		tid,
		username,
		sessionID,
	)
	if err != nil {
		return err
	}

	return nil
}
