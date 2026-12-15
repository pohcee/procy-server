package importer

// Credentials and known hosts of clients, and preferences of users (clients.db).

var (
	credentialCols = []col{
		c("id", kInt), c("client_id", kText), c("type", kText), c("username", kText), c("domain", kText), c("label", kText),
		c("secret_kind", kText), c("has_passphrase", kBool), c("fingerprint", kText), c("is_default", kBool),
		c("required_group", kText), c("settings", kText), c("secret", kText),
		c("created_at", kTime), c("created_by", kText), c("updated_at", kTime), c("updated_by", kText),
	}
	knownHostCols = []col{
		c("client_id", kText), c("host", kText), c("port", kInt), c("algorithm", kText), c("fingerprint", kText),
		c("public_key", kBytes), c("added_by", kText), c("added_at", kTime),
	}
	preferenceCols = []col{c("username", kText), c("document", kText)}
)

const credentialSecretIndex = 12 // of "secret" in credentialCols

// readCredentials reads the credentials of clients into im.clientCreds.
func (im *importer) readCredentials() error {
	d := im.dbs[fileClients]
	if d == nil {
		return nil
	}
	return readRows(d, "client_credentials", credentialCols, "id", func(vals []any) error {
		im.clientCreds = append(im.clientCreds, vals)
		return nil
	})
}

// writeCredentials copies the credentials of clients with their ids. One whose id another credential of the target
// has, or that is the default of a client that has one in the target, is skipped.
func (im *importer) writeCredentials(w *writer) error {
	count := im.count(entCredentials)
	orphans, taken := 0, 0
	for _, vals := range im.clientCreds {
		count.Read++
		ok, err := w.exists("SELECT 1 FROM clients WHERE tenant_id = $1 AND id = $2", vals[1])
		if err != nil {
			return err
		}
		if !ok {
			count.Skipped++
			orphans++
			continue
		}
		added, err := w.insertOne("client_credentials", names(credentialCols), vals)
		if err != nil {
			return err
		}
		if added {
			count.Added++
			continue
		}
		here, err := w.exists("SELECT 1 FROM client_credentials WHERE tenant_id = $1 AND id = $2 AND client_id = $3 AND type = $4 AND created_at = $5",
			vals[0], vals[1], vals[2], vals[13])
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
	if orphans > 0 {
		im.rep.warnf("client credentials: %d of clients that don't exist, not imported", orphans)
	}
	if taken > 0 {
		im.rep.warnf("client credentials: %d whose id another credential of the target has or whose client has a default in the target, not imported", taken)
	}
	return nil
}

func (im *importer) writeKnownHosts(w *writer) error {
	return im.copyOwned(w, entKnownHosts, "client_known_hosts", knownHostCols, "client_id, host, port", "of clients that don't exist", func(id any) (bool, error) {
		return w.exists("SELECT 1 FROM clients WHERE tenant_id = $1 AND id = $2", id)
	})
}

// writePreferences copies the preferences of the users the target has (imported or already there).
func (im *importer) writePreferences(w *writer) error {
	return im.copyOwned(w, entPreferences, "user_preferences", preferenceCols, "username", "of users the tenant doesn't have", func(name any) (bool, error) {
		return im.targetHasUser(w, name)
	})
}

// copyOwned copies a table of clients.db whose rows belong to what their first column names: those for which owned is
// false are skipped, described by orphans.
func (im *importer) copyOwned(w *writer, ent, table string, cols []col, orderBy, orphans string, owned func(id any) (bool, error)) error {
	count := im.count(ent)
	d := im.dbs[fileClients]
	if d == nil {
		return nil
	}
	b := w.batch(table, names(cols), onConflictNothing, count)
	skipped := 0
	err := readRows(d, table, cols, orderBy, func(vals []any) error {
		count.Read++
		ok, err := owned(vals[0])
		if err != nil {
			return err
		}
		if !ok {
			count.Skipped++
			skipped++
			return nil
		}
		return b.add(vals)
	})
	if err != nil {
		return err
	}
	if skipped > 0 {
		im.rep.warnf("%s: %d %s, not imported", ent, skipped, orphans)
	}
	return b.flush()
}
