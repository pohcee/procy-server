package importer

// Tunnels between devices (clients.db).

var doorCols = []col{
	c("id", kText), c("name", kText), c("entry_client_id", kText), c("listen", kText), c("sources", kText), c("exit_client_id", kText),
	c("target", kText), c("enabled", kBool), c("created_at", kTime), c("created_by", kText), c("updated_at", kTime), c("updated_by", kText),
	c("profile_id", kText), c("profile_tunnel_id", kText), c("profile_client_id", kText),
}

// writeDoors copies the doors whose two devices the target has, with their ids. A door whose address on its entry
// device another door of the target has is skipped. One that a device profile made stays the profile's if the target has the profile.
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
		if n := len(vals) - 3; vals[n] != "" {
			ok, err := w.exists("SELECT 1 FROM device_profiles WHERE tenant_id = $1 AND id = $2", vals[n])
			if err != nil {
				return err
			}
			if !ok {
				vals[n], vals[n+1], vals[n+2] = "", "", ""
			}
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
	return im.writeDoorMembers(w)
}

var doorMemberCols = []col{c("door_id", kText), c("client_id", kText), c("role", kText), c("position", kInt)}

// writeDoorMembers copies the further entry and exit devices of the doors (failover), of those doors and devices the
// target has. A clients.db from before them has none.
func (im *importer) writeDoorMembers(w *writer) error {
	d := im.dbs[fileClients]
	if ok, err := hasTable(d.db, "door_members"); err != nil || !ok {
		return err
	}
	left := 0
	err := readRows(d, "door_members", doorMemberCols, "door_id, role, position", func(vals []any) error {
		ok, err := w.exists(`SELECT 1 FROM doors x JOIN clients c USING (tenant_id) WHERE x.tenant_id = $1 AND x.id = $2 AND c.id = $3`,
			vals[0], vals[1])
		if err != nil {
			return err
		}
		if !ok {
			left++
			return nil
		}
		_, err = w.insertOne("door_members", names(doorMemberCols), vals)
		return err
	})
	if err != nil {
		return err
	}
	if left > 0 {
		im.rep.warnf("tunnels between devices: %d further entry or exit devices of tunnels or devices that weren't imported, left out", left)
	}
	return nil
}
