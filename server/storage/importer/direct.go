package importer

// Direct connections (clients.db): the organization's setting and those of devices. What a device said last isn't copied:
// it says it again when it connects to the target.

var (
	directSettingCols = []col{c("setting", kText), c("updated_at", kTime), c("updated_by", kText)}
	directDeviceCols  = []col{c("client_id", kText), c("setting", kText), c("updated_at", kTime), c("updated_by", kText)}
)

func (im *importer) writeDirect(w *writer) error {
	count := im.count(entDirect)
	d := im.dbs[fileClients]
	if d == nil {
		return nil
	}
	if ok, err := hasTable(d.db, "direct_connections"); err != nil || !ok {
		return err
	}
	err := readRows(d, "direct_connections", directSettingCols, "tenant_id", func(vals []any) error {
		count.Read++
		added, err := w.insertOne("direct_connections", names(directSettingCols), vals)
		if added {
			count.Added++
		} else if err == nil {
			count.Present++
		}
		return err
	})
	if err != nil {
		return err
	}
	orphans := 0
	b := w.batch("direct_devices", names(directDeviceCols), onConflictNothing, count)
	err = readRows(d, "direct_devices", directDeviceCols, "client_id", func(vals []any) error {
		count.Read++
		ok, err := w.exists("SELECT 1 FROM clients WHERE tenant_id = $1 AND id = $2", vals[0])
		if err != nil {
			return err
		}
		if !ok {
			count.Skipped++
			orphans++
			return nil
		}
		return b.add(vals)
	})
	if err != nil {
		return err
	}
	if orphans > 0 {
		im.rep.warnf("direct connections: settings of %d clients that don't exist, not imported", orphans)
	}
	return b.flush()
}
