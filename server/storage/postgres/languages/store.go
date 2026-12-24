// Package languages is the Postgres storage of the organizations' default languages (table organization_languages,
// migration 2500).
package languages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	sl "github.com/pohcee/procy-server/server/languages"
	"github.com/pohcee/procy-server/server/storage/postgres"
	"github.com/pohcee/procy-server/share/i18n"
)

// Store keeps the defaults through the application role, in transactions of the tenant (row-level security).
type Store struct {
	DB *sqlx.DB
}

var _ sl.Store = Store{}

// Get implements languages.Store. A stored language this release doesn't know reads as none.
func (s Store) Get(ctx context.Context) (i18n.Lang, error) {
	var lang string
	err := postgres.InTenant(ctx, s.DB, func(tx *sqlx.Tx) error {
		return tx.GetContext(ctx, &lang, "SELECT language FROM organization_languages")
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("organization language: %w", err)
	}
	return i18n.Parse(lang), nil
}

// Set implements languages.Store.
func (s Store) Set(ctx context.Context, lang i18n.Lang, by string) error {
	err := postgres.InTenant(ctx, s.DB, func(tx *sqlx.Tx) error {
		if lang == "" || lang == i18n.English {
			_, err := tx.ExecContext(ctx, "DELETE FROM organization_languages")
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO organization_languages (tenant_id, language, updated_at, updated_by)
			VALUES (current_setting('rport.tenant_id'), $1, now(), $2)
			ON CONFLICT (tenant_id) DO UPDATE SET language = EXCLUDED.language, updated_at = EXCLUDED.updated_at,
				updated_by = EXCLUDED.updated_by`, string(lang), by)
		return err
	})
	if err != nil {
		return fmt.Errorf("organization language: %w", err)
	}
	return nil
}
