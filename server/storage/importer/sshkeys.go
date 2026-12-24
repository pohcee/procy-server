package importer

import "fmt"

// Personal SSH keys of users, and what else is known of how they sign in to devices (clients.db).

var (
	sshKeyCols = []col{
		c("id", kInt), c("username", kText), c("name", kText), c("login", kText), c("public_key", kText), c("fingerprint", kText),
		c("has_passphrase", kBool), c("is_default", kBool), c("secret", kText), c("created_at", kTime), c("updated_at", kTime),
		c("last_used_at", kNTime), c("choice", kText), c("cli", kBool),
	}
	sshLoginCols = []col{c("username", kText), c("client_id", kText), c("host", kText), c("port", kInt), c("login", kText)}
)

const sshKeySecretIndex = 8 // of "secret" in sshKeyCols

func (im *importer) readSSHKeys() error {
	d := im.dbs[fileClients]
	if d == nil {
		return nil
	}
	return readRows(d, "user_ssh_keys", sshKeyCols, "id", func(vals []any) error {
		im.sshKeys = append(im.sshKeys, vals)
		return nil
	})
}

// sameUser reports whether username is the same person in the target tenant as in the source: the user was imported,
// by this or an earlier run. Somebody else of that name must not get the keys of this one, and a password that was
// changed in between says nothing about who changed it.
func (im *importer) sameUser(w *writer, username any) (bool, error) {
	for _, u := range im.users {
		if u.Username == username && u.Password != "" {
			return w.exists("SELECT 1 FROM users JOIN accounts USING (username) WHERE tenant_id = $1 AND username = $2 AND accounts.password = $3", u.Username, u.Password)
		}
	}
	return false, nil
}

// writeSSHKeys copies the SSH keys of the users that are the same person in the target, with their ids, and what is
// known of who set their passwords.
func (im *importer) writeSSHKeys(w *writer) error {
	count := im.count(entSSHKeys)
	strangers, taken := 0, 0
	for _, vals := range im.sshKeys {
		count.Read++
		same, err := im.sameUser(w, vals[1])
		if err != nil {
			return err
		}
		if !same {
			count.Skipped++
			strangers++
			continue
		}
		added, err := w.insertOne("user_ssh_keys", names(sshKeyCols), vals)
		if err != nil {
			return err
		}
		if added {
			count.Added++
			continue
		}
		here, err := w.exists("SELECT 1 FROM user_ssh_keys WHERE tenant_id = $1 AND username = $2 AND fingerprint = $3", vals[1], vals[5])
		if err != nil {
			return err
		}
		if here {
			count.Present++
		} else {
			count.Skipped++
			taken++
		}
	}
	if strangers > 0 {
		im.rep.warnf("user ssh keys: %d of users that were not imported or have another password in the target, not imported", strangers)
	}
	if taken > 0 {
		im.rep.warnf("user ssh keys: %d whose id another key of the target has or whose user has a default key in the target, not imported", taken)
	}
	return im.writeForeignPasswords(w)
}

// writeForeignPasswords copies the marks of passwords (sshkeys.Store.ForeignPassword), which are digests of the
// password hashes that the users are imported with. Without its mark a password would count as changed, and the keys
// without a passphrase be deleted.
func (im *importer) writeForeignPasswords(w *writer) error {
	d := im.dbs[fileClients]
	if d == nil {
		return nil
	}
	return readRows(d, "user_foreign_passwords", []col{c("username", kText), c("mark", kText)}, "username", func(vals []any) error {
		same, err := im.sameUser(w, vals[0])
		if err != nil || !same {
			return err
		}
		var known string
		if err := w.tx.GetContext(w.ctx, &known, "SELECT foreign_password FROM accounts WHERE username = $1", vals[0]); err != nil {
			return fmt.Errorf("password mark of %v: %w", vals[0], err)
		}
		if known != "" {
			return nil
		}
		_, err = w.tx.ExecContext(w.ctx, "SELECT rport_set_foreign_password($1, $2)", vals[0], vals[1])
		return err
	})
}

func (im *importer) writeSSHLogins(w *writer) error {
	count := im.count(entSSHLogins)
	d := im.dbs[fileClients]
	if d == nil {
		return nil
	}
	b := w.batch("user_ssh_logins", names(sshLoginCols), onConflictNothing, count)
	err := readRows(d, "user_ssh_logins", sshLoginCols, "username, client_id, host, port", func(vals []any) error {
		count.Read++
		same, err := im.sameUser(w, vals[0])
		if err != nil {
			return err
		}
		known, err := w.exists("SELECT 1 FROM clients WHERE tenant_id = $1 AND id = $2", vals[1])
		if err != nil {
			return err
		}
		if !same || !known {
			count.Skipped++
			return nil
		}
		return b.add(vals)
	})
	if err != nil {
		return err
	}
	return b.flush()
}
