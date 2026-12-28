package importer

// Cloud storage settings (clients.db 018_storage): storage locations, copies and cloud drives; backups (026_backups)
// with the sets the server recorded and their objects, so that it goes on keeping and deleting them. The statuses
// the devices reported, backup runs and alerts are not imported: the devices report again.

var (
	storageLocationCols = []col{
		c("id", kText), c("name", kText), c("kind", kText), c("bucket", kText), c("prefix", kText), c("access", kText),
		c("secret", kText), c("key_email", kText), c("created_at", kTime), c("created_by", kText), c("updated_at", kTime),
		c("updated_by", kText), c("add_only", kBool), c("keyless", kBool),
	}
	storageCopyCols = []col{
		c("id", kText), c("client_id", kText), c("location_id", kText), c("source_kind", kText), c("source_path", kText),
		c("credential_id", kInt), c("prefix", kText), c("direction", kText), c("deletions", kText), c("conflicts", kText),
		c("interval_s", kInt), c("window_from", kText), c("window_to", kText), c("rate_kbps", kInt), c("skip", kText),
		c("max_delete_pct", kInt), c("paused", kBool), c("run_requested_at", kNTime), c("continue_requested_at", kNTime),
		c("created_at", kTime), c("created_by", kText), c("updated_at", kTime), c("updated_by", kText),
		c("profile_id", kText), c("profile_item_id", kText), c("profile_folder", kText),
	}
	storageDriveCols = []col{
		c("id", kText), c("client_id", kText), c("location_id", kText), c("prefix", kText), c("mount", kText),
		c("read_only", kBool), c("cache_max_mb", kInt), c("cache_min_free_mb", kInt), c("cache_age_h", kInt),
		c("save_after_s", kInt), c("fresh_s", kInt), c("all_users", kBool), c("created_at", kTime), c("created_by", kText),
		c("updated_at", kTime), c("updated_by", kText), c("profile_id", kText), c("profile_item_id", kText), c("profile_folder", kText),
	}
	storageBackupCols = []col{
		c("id", kText), c("client_id", kText), c("location_id", kText), c("name", kText), c("prefix", kText),
		c("source_path", kText), c("pattern", kText), c("settle_s", kInt), c("rate_kbps", kInt), c("skip", kText),
		c("keep_weekly", kInt), c("keep_latest", kInt), c("alert_after_h", kInt), c("paused", kBool),
		c("created_at", kTime), c("created_by", kText), c("updated_at", kTime), c("updated_by", kText),
		c("profile_id", kText), c("profile_item_id", kText), c("profile_folder", kText),
	}
	// a set's run isn't imported; its claim is the source's
	storageBackupSetCols = []col{
		c("id", kText), c("backup_id", kText), c("name", kText), c("location_id", kText), c("bucket", kText),
		c("prefix", kText), c("made_at", kTime), c("completed_at", kTime), c("files", kInt), c("bytes", kInt),
		c("state", kText), c("kept_as", kText), c("accepted", kBool), c("smaller", kBool), c("deleted_at", kNTime),
		c("message", kText), c("retry_at", kNTime), c("attempts", kInt),
	}
	storageBackupObjectCols = []col{c("set_id", kText), c("name", kText), c("generation", kInt), c("size", kInt)}
)

var storageFolderCols = []col{c("location_id", kText), c("parent", kText), c("name", kText), c("client_id", kText), c("created_at", kTime)}

// storageLocationSecretIndex is the index of "secret" in storageLocationCols: the service-account key, encrypted with
// the vault as the secrets of client credentials (prepareVault re-encrypts it for a managed target).
const storageLocationSecretIndex = 6

// readStorageLocations reads the storage locations into im.storageLocations. A clients.db from before them has none.
func (im *importer) readStorageLocations() error {
	d := im.dbs[fileClients]
	if d == nil {
		return nil
	}
	if ok, err := hasTable(d.db, "storage_locations"); err != nil || !ok {
		return err
	}
	return readRows(d, "storage_locations", storageLocationCols, "id", func(vals []any) error {
		im.storageLocations = append(im.storageLocations, vals)
		return nil
	})
}

// writeStorage copies the storage locations with their ids and secrets, then the copies and cloud drives of the
// devices the target has, on locations it has.
func (im *importer) writeStorage(w *writer) error {
	count := im.count(entStorageLocations)
	for _, vals := range im.storageLocations {
		count.Read++
		added, err := w.insertOne("storage_locations", names(storageLocationCols), vals)
		if err != nil {
			return err
		}
		if added {
			count.Added++
		} else {
			count.Present++
		}
	}
	if err := im.writeStorageItems(w, entStorageCopies, "storage_copies", storageCopyCols); err != nil {
		return err
	}
	if err := im.writeStorageItems(w, entStorageDrives, "storage_drives", storageDriveCols); err != nil {
		return err
	}
	if err := im.writeStorageItems(w, entStorageBackups, "storage_backups", storageBackupCols); err != nil {
		return err
	}
	if err := im.writeBackupSets(w); err != nil {
		return err
	}
	return im.writeStorageFolders(w)
}

// writeBackupSets copies the recorded sets of the backups the target has, each with its objects when it is added.
func (im *importer) writeBackupSets(w *writer) error {
	count := im.count(entStorageBackupSets)
	d := im.dbs[fileClients]
	if d == nil {
		return nil
	}
	if ok, err := hasTable(d.db, "storage_backup_sets"); err != nil || !ok {
		return err
	}
	var added []string
	err := readRows(d, "storage_backup_sets", storageBackupSetCols, "backup_id, id", func(vals []any) error {
		count.Read++
		ok, err := w.exists("SELECT 1 FROM storage_backups WHERE tenant_id = $1 AND id = $2", vals[1])
		if err != nil {
			return err
		}
		if !ok {
			count.Skipped++
			return nil
		}
		in, err := w.insertOne("storage_backup_sets", names(storageBackupSetCols), vals)
		if err != nil {
			return err
		}
		if in {
			count.Added++
			added = append(added, vals[0].(string))
		} else {
			count.Present++
		}
		return nil
	})
	if err != nil || len(added) == 0 {
		return err
	}
	take := map[string]bool{}
	for _, id := range added {
		take[id] = true
	}
	b := w.batch("storage_backup_objects", names(storageBackupObjectCols), onConflictNothing, &EntityCount{})
	err = readRows(d, "storage_backup_objects", storageBackupObjectCols, "set_id, name, generation", func(vals []any) error {
		if !take[vals[0].(string)] {
			return nil
		}
		return b.add(vals)
	})
	if err != nil {
		return err
	}
	return b.flush()
}

// writeStorageFolders copies which device was given which folder (cloudstorage.Folder), also of devices that are gone.
func (im *importer) writeStorageFolders(w *writer) error {
	d := im.dbs[fileClients]
	if d == nil {
		return nil
	}
	if ok, err := hasTable(d.db, "storage_folders"); err != nil || !ok {
		return err
	}
	return readRows(d, "storage_folders", storageFolderCols, "location_id, parent, name", func(vals []any) error {
		_, err := w.insertOne("storage_folders", names(storageFolderCols), vals)
		return err
	})
}

// writeStorageItems copies the copies or drives (table; cols start with id, client_id, location_id) whose device and
// location the target has. One whose id another of the target has, or a drive whose mount another drive of its
// device has in the target, is skipped.
func (im *importer) writeStorageItems(w *writer, ent, table string, cols []col) error {
	count := im.count(ent)
	d := im.dbs[fileClients]
	if d == nil {
		return nil
	}
	if ok, err := hasTable(d.db, table); err != nil || !ok {
		return err
	}
	orphans, taken := 0, 0
	err := readRows(d, table, cols, "client_id, id", func(vals []any) error {
		count.Read++
		ok, err := w.exists(`SELECT 1 FROM clients c JOIN storage_locations l USING (tenant_id)
			WHERE c.tenant_id = $1 AND c.id = $2 AND l.id = $3`, vals[1], vals[2])
		if err != nil {
			return err
		}
		if !ok {
			count.Skipped++
			orphans++
			return nil
		}
		if err := im.dropProfile(w, vals[len(vals)-3:]); err != nil {
			return err
		}
		added, err := w.insertOne(table, names(cols), vals)
		if err != nil {
			return err
		}
		if added {
			count.Added++
			return nil
		}
		here, err := w.exists("SELECT 1 FROM "+table+" WHERE tenant_id = $1 AND id = $2 AND client_id = $3", vals[0], vals[1])
		if err != nil {
			return err
		}
		if here {
			count.Present++
		} else {
			count.Skipped++
			taken++
		}
		return nil
	})
	if err != nil {
		return err
	}
	if orphans > 0 {
		im.rep.warnf("%s: %d of devices or storage locations that don't exist, not imported", ent, orphans)
	}
	if taken > 0 {
		im.rep.warnf("%s: %d whose id another one of the target has (or, of cloud drives, whose drive letter or folder another one of the device has), not imported",
			ent, taken)
	}
	return nil
}

// dropProfile empties marks (the id of a device profile and what of it made a row) when the target doesn't have the
// profile: the row is one that people keep then.
func (im *importer) dropProfile(w *writer, marks []any) error {
	if marks[0] == "" {
		return nil
	}
	ok, err := w.exists("SELECT 1 FROM device_profiles WHERE tenant_id = $1 AND id = $2", marks[0])
	if err != nil || ok {
		return err
	}
	for i := range marks {
		marks[i] = ""
	}
	return nil
}

// storageSecrets returns the storage locations with a secret.
func (im *importer) storageSecrets() [][]any {
	var out [][]any
	for _, vals := range im.storageLocations {
		if vals[storageLocationSecretIndex] != "" {
			out = append(out, vals)
		}
	}
	return out
}
