package importer

// Tunnels between devices (clients.db).

var doorCols = []col{
	c("id", kText), c("name", kText), c("entry_client_id", kText), c("listen", kText), c("sources", kText), c("exit_client_id", kText),
	c("target", kText), c("enabled", kBool), c("created_at", kTime), c("created_by", kText), c("updated_at", kTime), c("updated_by", kText),
}

// writeDoors copies the doors whose two devices the target has, with their ids. A door whose address on its entry
// device another door of the target has is skipped.
func (im *importer) writeDoors(w *writer) error {
	count := im.count(entDoors)
	d := im.dbs[fileClients]
	if d == nil {
		return nil
	}
	orphans, taken := 0, 0
	err := readRows(d, "doors", doorCols, "id", func(vals []any) error {
		count.Read++
		ok, err := w.exists(`SELECT 1 FROM clients a JOIN clients b USING (tenant_id) WHERE a.tenant_id = $1 AND a.id = $2 AND b.id = $3`, vals[2], vals[5])
		if err != nil {
			return err
		}
		if !ok {
			count.Skipped++
			orphans++
			return nil
		}
		added, err := w.insertOne("doors", names(doorCols), vals)
		if err != nil {
			return err
		}
		if added {
			count.Added++
			return nil
		}
		here, err := w.exists("SELECT 1 FROM doors WHERE tenant_id = $1 AND id = $2", vals[0])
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
		im.rep.warnf("tunnels between devices: %d of devices that don't exist, not imported", orphans)
	}
	if taken > 0 {
		im.rep.warnf("tunnels between devices: %d whose address on the entry device another one of the target has, not imported", taken)
	}
	return nil
}
