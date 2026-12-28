package importer

var (
	deviceProfileCols = []col{c("id", kText), c("name", kText), c("description", kText), c("position", kInt), c("settings", kText), c("tunnels", kText), c("storage", kText),
		c("created_at", kTime), c("created_by", kText), c("updated_at", kTime), c("updated_by", kText)}
	deviceProfileTargetCols = []col{c("profile_id", kText), c("id", kText), c("kind", kText)}
	deviceSettingsCols      = []col{c("client_id", kText), c("settings", kText), c("updated_at", kTime), c("updated_by", kText)}
)

// writeDeviceProfiles copies the device profiles with the client groups and devices they are for, and the devices' own
// settings. What each device was sent last isn't: they are sent them when they connect to the target.
func (im *importer) writeDeviceProfiles(w *writer) error {
	count, own := im.count(entDeviceProfiles), im.count(entDeviceSettings)
	d := im.dbs[fileClients]
	if d == nil {
		return nil
	}
	taken := 0
	added := map[string]bool{}
	err := readRows(d, "device_profiles", deviceProfileCols, "position, id", func(vals []any) error {
		count.Read++
		ok, err := w.insertOne("device_profiles", names(deviceProfileCols), vals)
		if err != nil {
			return err
		}
		if ok {
			count.Added++
			added[vals[0].(string)] = true
			return nil
		}
		here, err := w.exists("SELECT 1 FROM device_profiles WHERE tenant_id = $1 AND id = $2", vals[0])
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
	if taken > 0 {
		im.rep.warnf("device profiles: %d whose name another one of the target has, not imported", taken)
	}
	left := 0
	err = readRows(d, "device_profile_targets", deviceProfileTargetCols, "profile_id, kind, id", func(vals []any) error {
		if !added[vals[0].(string)] {
			return nil // one that was there is as the target has it
		}
		of, table, column := "client_groups", "device_profile_groups", "group_id"
		if vals[2] == "client" {
			of, table, column = "clients", "device_profile_clients", "client_id"
		}
		ok, err := w.exists("SELECT 1 FROM "+of+" WHERE tenant_id = $1 AND id = $2", vals[1])
		if err != nil {
			return err
		}
		if !ok {
			left++
			return nil
		}
		_, err = w.insertOne(table, []string{"profile_id", column}, vals[:2])
		return err
	})
	if err != nil {
		return err
	}
	if left > 0 {
		im.rep.warnf("device profiles: %d client groups or devices that don't exist, left out", left)
	}
	orphans := 0
	b := w.batch("device_settings", names(deviceSettingsCols), onConflictNothing, own)
	err = readRows(d, "device_settings", deviceSettingsCols, "client_id", func(vals []any) error {
		own.Read++
		ok, err := w.exists("SELECT 1 FROM clients WHERE tenant_id = $1 AND id = $2", vals[0])
		if err != nil {
			return err
		}
		if !ok {
			own.Skipped++
			orphans++
			return nil
		}
		return b.add(vals)
	})
	if err != nil {
		return err
	}
	if orphans > 0 {
		im.rep.warnf("device settings: %d of clients that don't exist, not imported", orphans)
	}
	return b.flush()
}
