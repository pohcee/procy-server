package importer

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"

	"github.com/pohcee/procy-server/server/vault"
	"github.com/pohcee/procy-server/share/tenant"
)

// vaultSource is the source vault, read before anything is written.
type vaultSource struct {
	status *vaultStatus
	values [][]any // per value: the columns of vaultValueCols, value encrypted as it will be written
}

type vaultStatus struct {
	ID       int64
	DBStatus string
	EncCheck sql.NullString
	DecCheck []byte // raw bytes (a timestamp and a SHA-256 sum), bytea in Postgres
}

var vaultValueCols = []col{
	c("id", kInt), c("client_id", kText), c("required_group", kNText), c("created_at", kTime), c("created_by", kText),
	c("updated_at", kTime), c("updated_by", kNText), c("key", kText), c("value", kText), c("type", kText),
}

const vaultValueIndex = 8 // of "value" in vaultValueCols

// secretCount says in an error what of the source is encrypted with its vault.
func secretCount(values, creds int) string {
	if creds == 0 {
		return fmt.Sprintf("%d values", values)
	}
	return fmt.Sprintf("%d values, credentials of clients, SSH keys of users and keys of storage locations", values+creds)
}

// prepareVault reads the source vault, and the credentials of clients and SSH keys of users (clients.db), whose secrets
// are encrypted with it. For a managed target it checks the passphrase against the vault's check value (as the
// server's unlock does) and re-encrypts every value and secret with the target key, so a wrong or missing passphrase
// fails before anything is written.
func (im *importer) prepareVault(ctx context.Context) error {
	if err := im.readCredentials(); err != nil {
		return err
	}
	if err := im.readSSHKeys(); err != nil {
		return err
	}
	if err := im.readStorageLocations(); err != nil {
		return err
	}
	if err := im.readVault(); err != nil {
		return err
	}
	var secrets [][]any
	for _, vals := range im.clientCreds {
		if vals[credentialSecretIndex] != "" {
			secrets = append(secrets, vals)
		}
	}
	var status *vaultStatus
	var values [][]any
	if im.vault != nil {
		status, values = im.vault.status, im.vault.values
	}
	setUp := status != nil && status.DBStatus == vault.DbStatusInit && status.EncCheck.String != ""
	if len(im.sshKeys) > 0 && !setUp {
		return fmt.Errorf("the source has %d SSH keys of users, but its vault is not set up with a passphrase: they can't be decrypted", len(im.sshKeys))
	}
	if len(secrets) > 0 && !setUp {
		return fmt.Errorf("the source has %d credentials of clients with a secret, but its vault is not set up with a passphrase: the secrets can't be decrypted", len(secrets))
	}
	locationSecrets := im.storageSecrets()
	if len(locationSecrets) > 0 && !setUp {
		return fmt.Errorf("the source has %d storage locations with a key, but its vault is not set up with a passphrase: the keys can't be decrypted", len(locationSecrets))
	}
	encrypted := len(secrets) + len(im.sshKeys) + len(locationSecrets)
	im.hasSecrets = len(values)+encrypted > 0
	if im.o.VaultKeys == nil || !im.hasSecrets {
		return nil
	}

	// managed target: decrypt with the source passphrase, encrypt with the target key
	what := secretCount(len(values), encrypted)
	if !setUp {
		return fmt.Errorf("the source vault has %s but is not set up with a passphrase: its values can't be decrypted", what)
	}
	if im.o.VaultPassphrase == "" {
		return fmt.Errorf("the source vault has %s: the source vault passphrase is needed to re-encrypt them for the target's vault key", what)
	}
	pass := vault.PassphraseKey(im.o.VaultPassphrase)
	if _, err := vault.DecryptValue(status.EncCheck.String, pass); err != nil {
		return errors.New("the vault passphrase does not match the source vault")
	}
	key, err := im.targetVaultKey(ctx)
	if err != nil {
		return err
	}
	if err := reencrypt("vault value", values, vaultValueIndex, pass, key); err != nil {
		return err
	}
	if err := reencrypt("SSH key", im.sshKeys, sshKeySecretIndex, pass, key); err != nil {
		return err
	}
	if err := reencrypt("storage location", locationSecrets, storageLocationSecretIndex, pass, key); err != nil {
		return err
	}
	return reencrypt("client credential", secrets, credentialSecretIndex, pass, key)
}

// reencrypt replaces column i of rows, encrypted with from, by the same encrypted with to. what names a row (with
// its id, the first column) in errors.
func reencrypt(what string, rows [][]any, i int, from, to []byte) error {
	for _, vals := range rows {
		plain, err := vault.DecryptValue(vals[i].(string), from)
		if err != nil {
			return fmt.Errorf("%s %v can't be decrypted with the passphrase: %w", what, vals[0], err)
		}
		enc, err := vault.EncryptValue(plain, to)
		if err != nil {
			return fmt.Errorf("%s %v: %w", what, vals[0], err)
		}
		vals[i] = enc
	}
	return nil
}

// readVault reads the source vault into im.vault; it stays nil without a vault file.
func (im *importer) readVault() error {
	d := im.dbs[fileVault]
	if d == nil {
		return nil
	}
	v := &vaultSource{}
	im.vault = v
	if ok, err := hasTable(d.db, "status"); err != nil {
		return err
	} else if ok {
		st := &vaultStatus{}
		err := d.db.QueryRow("SELECT id, db_status, enc_check, CAST(dec_check AS BLOB) FROM status ORDER BY id LIMIT 1").
			Scan(&st.ID, &st.DBStatus, &st.EncCheck, &st.DecCheck)
		if err == nil {
			v.status = st
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%s status: %w", d.name, err)
		}
	}
	if ok, err := hasTable(d.db, "values"); err != nil || !ok {
		return err
	}
	return readRows(d, "values", vaultValueCols, "id", func(vals []any) error {
		v.values = append(v.values, vals)
		return nil
	})
}

// targetVaultKey returns the tenant's managed vault key. A dry run re-encrypts with a throwaway key instead: asking
// the provider would create and store the tenant's key, and a dry run writes nothing.
func (im *importer) targetVaultKey(ctx context.Context) ([]byte, error) {
	if im.o.DryRun {
		key := make([]byte, vault.KeySize)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		return key, nil
	}
	key, err := im.o.VaultKeys.Key(tenant.WithID(ctx, im.tid))
	if err != nil {
		return nil, fmt.Errorf("target vault key: %w", err)
	}
	return key, nil
}

// writeVault writes the vault. Passphrase target: the status and the values as they are, so the source passphrase
// unlocks the target vault; a target vault already set up with another passphrase is refused. Managed target: the
// re-encrypted values and no status (a passphrase status would make the server refuse the tenant's vault); a target
// vault set up with a passphrase is refused.
func (im *importer) writeVault(w *writer) error {
	vc, sc := im.count(entVaultValues), im.count(entVaultStatus)
	v := im.vault
	if v == nil {
		return nil
	}
	var target struct {
		DBStatus string         `db:"db_status"`
		EncCheck sql.NullString `db:"enc_check"`
	}
	err := w.tx.GetContext(w.ctx, &target, "SELECT db_status, enc_check FROM vault_status WHERE tenant_id = $1", string(w.tid))
	hasTarget := err == nil
	if err != nil && !isNoRows(err) {
		return err
	}
	targetPassphrase := hasTarget && (target.DBStatus == vault.DbStatusInit || target.EncCheck.String != "")

	if v.status != nil {
		sc.Read++
	}
	switch {
	case im.o.VaultKeys != nil:
		if targetPassphrase && im.hasSecrets {
			return fmt.Errorf("the vault of tenant %s is set up with a passphrase: values for its managed vault key can't be added", w.tid)
		}
		if v.status != nil {
			sc.Skipped++
			im.rep.warnf("vault status: not copied, the target's vault key is managed (no passphrase)")
		}
	case v.status != nil:
		if hasTarget {
			if target.EncCheck.String != v.status.EncCheck.String {
				return fmt.Errorf("the vault of tenant %s is set up with another passphrase: values encrypted with two passphrases can't be mixed", w.tid)
			}
			sc.Present++
			break
		}
		if _, err := w.insertOne("vault_status", []string{"id", "db_status", "enc_check", "dec_check"},
			[]any{v.status.ID, v.status.DBStatus, nullString(v.status.EncCheck), v.status.DecCheck}); err != nil {
			return err
		}
		sc.Added++
	case len(v.values) > 0:
		return fmt.Errorf("the source vault has %d values but no status: it can't be copied", len(v.values))
	}

	taken := 0
	for _, vals := range v.values {
		vc.Read++
		added, err := w.insertOne("vault_values", names(vaultValueCols), vals)
		if err != nil {
			return err
		}
		if added {
			vc.Added++
			continue
		}
		here, err := w.exists("SELECT 1 FROM vault_values WHERE tenant_id = $1 AND id = $2 AND client_id = $3 AND key = $4", vals[0], vals[1], vals[7])
		if err != nil {
			return err
		}
		if here {
			vc.Present++
		} else {
			vc.Skipped++
			taken++
		}
	}
	if taken > 0 {
		im.rep.warnf("vault values: %d values whose id or client and key another value of the target has, not imported", taken)
	}
	return nil
}

func nullString(s sql.NullString) any {
	if !s.Valid {
		return nil
	}
	return s.String
}
