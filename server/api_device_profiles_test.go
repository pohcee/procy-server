package chserver

import (
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/share/query"
)

type profilesTestAPI struct{ *credentialsAPI }

func (a *profilesTestAPI) get(user, path string, into any) {
	a.t.Helper()
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusOK, user, http.MethodGet, path, nil), into))
}

func (a *profilesTestAPI) create(in map[string]any) deviceProfileView {
	a.t.Helper()
	var p deviceProfileView
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusCreated, "root", http.MethodPost, "/device-profiles", in), &p))
	return p
}

func newProfilesAPI(t *testing.T) *profilesTestAPI {
	t.Helper()
	a := newCredentialsAPI(t)
	require.NotNil(t, a.al.deviceProfiles)
	code, body := a.do("root", http.MethodPost, "/client-groups", map[string]any{"id": "ones", "params": map[string]any{"name": []string{"name of c1", "name of c2"}}})
	require.Equal(t, http.StatusCreated, code, body)
	return &profilesTestAPI{a}
}

func TestDeviceProfilesAPI(t *testing.T) {
	a := newProfilesAPI(t)
	interval := map[string]any{"monitoring": map[string]any{"interval_s": 300}}
	p := a.create(map[string]any{"name": "Servers", "client_group_ids": []string{"ones"}, "client_ids": []string{"c3"}, "settings": interval})
	assert.Equal(t, "root", p.CreatedBy)
	assert.Equal(t, 3, p.NumDevices)
	require.NotNil(t, p.Devices)
	assert.Contains(t, *p.Devices, deviceprofiles.ProfileDevice{ClientID: "c3", Name: "name of c3", State: deviceprofiles.StateNeedsUpdate})
	q := a.create(map[string]any{"name": "Others", "settings": map[string]any{}})

	var list []deviceProfileView
	a.ok(http.StatusOK, "root", http.MethodPut, "/device-profiles-order", map[string]any{"ids": []string{q.ID, p.ID}})
	a.get("root", "/device-profiles", &list)
	require.Len(t, list, 2)
	assert.Equal(t, "Others", list[0].Name)
	assert.Nil(t, list[0].Devices)

	for name, c := range map[string]struct {
		code int
		in   any
		want string
	}{
		"no name":         {400, map[string]any{"name": " "}, "invalid_name"},
		"taken":           {409, map[string]any{"name": "servers"}, "name_taken"},
		"unknown setting": {400, map[string]any{"name": "x", "settings": map[string]any{"monitoring": map[string]any{"intervall": 3}}}, "Invalid JSON"},
		"bad setting":     {400, map[string]any{"name": "x", "settings": map[string]any{"monitoring": map[string]any{"interval_s": 3}}}, "invalid_setting"},
		"group":           {400, map[string]any{"name": "x", "client_group_ids": []string{"gone"}}, "unknown_group"},
		"device":          {400, map[string]any{"name": "x", "client_ids": []string{"gone"}}, "unknown_client"},
	} {
		code, body := a.do("root", http.MethodPost, "/device-profiles", c.in)
		assert.Equal(t, c.code, code, name)
		assert.Contains(t, body, c.want, name)
	}

	// more than api.max_request_bytes (10 KB)
	paths := make([]string, 90)
	for i := range paths {
		paths[i] = "/" + strings.Repeat("x", 200)
	}
	a.ok(http.StatusOK, "root", http.MethodPut, "/device-profiles/"+p.ID, map[string]any{"name": "Servers 2", "client_group_ids": []string{"ones"},
		"settings": map[string]any{"monitoring": map[string]any{"fs_path_exclude": paths}}})
	var got deviceProfileView
	a.get("root", "/device-profiles/"+p.ID, &got)
	assert.Equal(t, "Servers 2", got.Name)
	assert.Len(t, *got.Devices, 2)
	assert.Equal(t, 2, got.Position, "kept")

	// a group that is deleted leaves the profile, also when one of its name comes again
	code, body := a.do("root", http.MethodDelete, "/client-groups/ones", nil)
	require.Equal(t, http.StatusNoContent, code, body)
	got = deviceProfileView{}
	a.get("root", "/device-profiles/"+p.ID, &got)
	assert.Empty(t, got.ClientGroupIDs)
	assert.Equal(t, []deviceprofiles.ProfileDevice{}, *got.Devices)

	code, _ = a.do("root", http.MethodDelete, "/device-profiles/"+p.ID, nil)
	assert.Equal(t, http.StatusNoContent, code)
	for _, m := range []string{http.MethodGet, http.MethodDelete} {
		code, _ = a.do("root", m, "/device-profiles/"+p.ID, nil)
		assert.Equal(t, http.StatusNotFound, code)
	}
	for _, r := range [][2]string{{http.MethodGet, "/device-profiles"}, {http.MethodPost, "/device-profiles"}, {http.MethodGet, "/device-profiles/" + q.ID},
		{http.MethodPut, "/device-profiles/" + q.ID}, {http.MethodDelete, "/device-profiles/" + q.ID}, {http.MethodPut, "/device-profiles-order"},
		{http.MethodPut, "/clients/c1/settings"}} {
		code, _ = a.do("ops", r[0], r[1], map[string]any{})
		assert.Equal(t, http.StatusForbidden, code, r)
	}
}

func TestDeviceSettingsAPI(t *testing.T) {
	a := newProfilesAPI(t)
	p := a.create(map[string]any{"name": "Servers", "client_ids": []string{"c1"},
		"settings": map[string]any{"monitoring": map[string]any{"interval_s": 300, "network": map[string]any{"mode": "auto"}}}})
	raw := a.ok(http.StatusOK, "root", http.MethodPut, "/clients/c1/settings", map[string]any{"monitoring": map[string]any{"enabled": false, "interval_s": 60}})
	assert.JSONEq(t, `{"state":"needs_update","message":"","own":{"monitoring":{"enabled":false,"interval_s":60}},
		"profiles":[{"id":"`+p.ID+`","name":"Servers"}],"effective":[
		{"setting":"monitoring.enabled","value":false,"source":"device"},{"setting":"monitoring.interval_s","value":60,"source":"device"},
		{"setting":"monitoring.network","value":{"mode":"auto"},"source":"profile","profile_id":"`+p.ID+`","profile_name":"Servers"}],
		"running":null,"network_cards":[],"problems":[],"applied_at":null}`, string(raw))
	// whoever sees the device sees them
	var v deviceprofiles.DeviceView
	a.get("ops", "/clients/c1/settings", &v)
	assert.Len(t, v.Effective, 3)
	code, _ := a.do("tunnels", http.MethodGet, "/clients/private/settings", nil)
	assert.Equal(t, http.StatusForbidden, code)
	code, body := a.do("root", http.MethodPut, "/clients/c1/settings", map[string]any{"monitoring": map[string]any{"interval_s": 1}})
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "invalid_setting")

	a.ok(http.StatusOK, "root", http.MethodPut, "/clients/c1/settings", map[string]any{})
	v = deviceprofiles.DeviceView{}
	a.get("root", "/clients/c1/settings", &v)
	assert.Nil(t, v.Own.Monitoring)
	assert.Len(t, v.Effective, 2)

	entries, err := a.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{Pagination: &query.Pagination{Limit: "100", Offset: "0"}})
	require.NoError(t, err)
	n := map[string]int{}
	for _, e := range entries {
		n[e.Application+" "+e.Action]++
	}
	assert.Equal(t, 1, n["client.profile create"])
	assert.Equal(t, 2, n["client.settings update"])
	assert.True(t, a.al.statusCapabilities().DeviceProfiles)
}

func TestDeviceProfileTunnelsAPI(t *testing.T) {
	a := newDoorsAPI(t)
	p := &profilesTestAPI{a.credentialsAPI}
	tunnel := map[string]any{"id": "mine", "name": "ERP", "direction": "from_device", "client_ids": []string{"c3"}, "listen_host": "127.0.0.1", "port": 8080,
		"sources": []string{"127.0.0.1"}, "target": "127.0.0.1:80", "path": "direct"}
	in := map[string]any{"name": "Sites", "client_ids": []string{"c1", "c2"}, "tunnels": []any{tunnel}}
	v := p.create(in)
	require.Len(t, v.Tunnels, 1)
	assert.NotEqual(t, "mine", v.Tunnels[0].ID)
	require.Len(t, *v.TunnelDevices, 2)
	require.NoError(t, a.al.deviceProfiles.SyncTunnels(storageTestCtx()))
	assert.Len(t, a.service.calls(), 2)

	var list []doorView
	p.get("root", "/doors", &list)
	require.Len(t, list, 2)
	assert.Equal(t, "ERP (name of c1)", list[0].Name)
	assert.Equal(t, v.ID, list[0].ProfileID)
	assert.Equal(t, "Sites", list[0].ProfileName)
	for _, m := range []string{http.MethodPut, http.MethodDelete} {
		code, body := a.do("root", m, "/doors/"+list[0].ID, newDoorInput("x", "c1", "c2"))
		assert.Equal(t, http.StatusConflict, code)
		assert.Contains(t, body, "managed_by_profile")
	}

	// a client of the API before tunnels keeps them; the same id keeps the tunnel
	a.ok(http.StatusOK, "root", http.MethodPut, "/device-profiles/"+v.ID, map[string]any{"name": "Sites 2", "client_ids": []string{"c1"}})
	tunnel["id"], tunnel["port"] = v.Tunnels[0].ID, 8081
	delete(tunnel, "path") // left out by a client from before it: it stays
	in["client_ids"] = []string{"c1"}
	a.ok(http.StatusOK, "root", http.MethodPut, "/device-profiles/"+v.ID, in)
	require.NoError(t, a.al.deviceProfiles.SyncTunnels(storageTestCtx()))
	first := list[0].ID
	list = nil
	p.get("root", "/doors", &list)
	require.Len(t, list, 1)
	assert.Equal(t, []string{first, "127.0.0.1:8081", "direct"}, []string{list[0].ID, list[0].Listen, list[0].Path})
	var got deviceProfileView
	p.get("root", "/device-profiles/"+v.ID, &got)
	assert.Equal(t, []deviceprofiles.TunnelDevice{{TunnelID: v.Tunnels[0].ID, ClientID: "c1", DoorID: first, Listen: "127.0.0.1:8081"}}, *got.TunnelDevices)

	tunnel["client_ids"] = []string{"gone"}
	code, body := a.do("root", http.MethodPut, "/device-profiles/"+v.ID, in)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "unknown_client")
	tunnel["client_ids"], tunnel["target"] = []string{"c3"}, "x"
	code, body = a.do("root", http.MethodPut, "/device-profiles/"+v.ID, in)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "invalid_tunnel")

	// the device at the other end is deleted: the profile can still be changed
	c3, err := a.al.clientService.GetByID(storageTestCtx(), "c3")
	require.NoError(t, err)
	c3.SetDisconnectedNow()
	a.ok(http.StatusNoContent, "root", http.MethodDelete, "/clients/c3", nil)
	tunnel["target"] = "127.0.0.1:81"
	a.ok(http.StatusOK, "root", http.MethodPut, "/device-profiles/"+v.ID, in)

	entries, err := a.repos.AuditLog.List(storageTestCtx(), &query.ListOptions{Pagination: &query.Pagination{Limit: "100", Offset: "0"}})
	require.NoError(t, err)
	n := map[string]int{}
	for _, e := range entries {
		n[e.Application+" "+e.Action]++
	}
	assert.Equal(t, 2, n["client.door create"])
	assert.Equal(t, 1, n["client.door update"])
	assert.True(t, a.al.statusCapabilities().ProfileTunnels)

	off := newProfilesAPI(t)
	assert.False(t, off.al.statusCapabilities().ProfileTunnels)
	code, body = off.do("root", http.MethodPost, "/device-profiles", in)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "tunnels_off")
}

func TestDeviceProfileStorageAPI(t *testing.T) {
	a := newStorageAPI(t)
	p := &profilesTestAPI{a.credentialsAPI}
	l := a.location(map[string]any{"name": "Archive", "bucket": "example-archive", "access": "device"})
	cp := map[string]any{"id": "mine", "location_id": l.ID, "source_path": "/srv/exports", "prefix": "{device}/exports"}
	in := map[string]any{"name": "Offices", "client_ids": []string{"c1", "c2"}, "storage": map[string]any{"copies": []any{cp},
		"drives": []any{map[string]any{"location_id": l.ID, "prefix": "forms", "mount": "/mnt/forms", "read_only": true}}}}
	v := p.create(in)
	require.Len(t, v.Storage.Copies, 1)
	assert.NotEqual(t, "mine", v.Storage.Copies[0].ID)
	require.Len(t, *v.StorageDevices, 4)
	require.NoError(t, a.al.deviceProfiles.SyncStorage(storageTestCtx()))

	var device clientStorageView
	p.get("root", "/clients/c1/storage", &device)
	require.Len(t, device.Copies, 1)
	require.Len(t, device.Drives, 1)
	c := device.Copies[0]
	assert.Equal(t, []string{"name of c1/exports/", v.ID, "Offices"}, []string{c.Prefix, c.ProfileID, c.ProfileName})
	assert.Equal(t, "Offices", device.Drives[0].ProfileName)
	copyPath, drivePath := "/clients/c1/storage/copies/"+c.ID, "/clients/c1/storage/drives/"+device.Drives[0].ID
	for _, path := range []string{copyPath, drivePath} {
		for _, m := range []string{http.MethodPut, http.MethodDelete} {
			assert.Contains(t, a.code(http.StatusConflict, "root", m, path, map[string]any{}), "managed_by_profile", m+" "+path)
		}
	}
	a.ok(http.StatusOK, "root", http.MethodPost, copyPath+"/pause", nil)
	require.NoError(t, a.al.deviceProfiles.SyncStorage(storageTestCtx()))

	// a client of the API before them keeps them; the same id keeps the copy
	a.ok(http.StatusOK, "root", http.MethodPut, "/device-profiles/"+v.ID, map[string]any{"name": "Offices 2", "client_ids": []string{"c1"}})
	cp["id"], cp["interval_s"] = v.Storage.Copies[0].ID, 600
	in["client_ids"], in["storage"] = []string{"c1"}, map[string]any{"copies": []any{cp}, "drives": []any{}}
	a.ok(http.StatusOK, "root", http.MethodPut, "/device-profiles/"+v.ID, in)
	require.NoError(t, a.al.deviceProfiles.SyncStorage(storageTestCtx()))
	var got deviceProfileView
	p.get("root", "/device-profiles/"+v.ID, &got)
	require.Len(t, *got.StorageDevices, 1)
	d := (*got.StorageDevices)[0]
	assert.Equal(t, []string{"copy", c.ID, "name of c1/exports/", "unsupported"}, []string{d.Kind, d.ID, d.Prefix, d.Problem})
	require.NotNil(t, d.Status)
	assert.Equal(t, cloudstorage.StatePending, d.Status.State)
	stored, err := a.repos.CloudStorage.GetCopy(storageTestCtx(), "c1", c.ID)
	require.NoError(t, err)
	assert.Equal(t, []any{true, 600}, []any{stored.Paused, stored.IntervalS})

	for want, change := range map[string]map[string]any{
		"unknown_location":      {"location_id": "gone"},
		"shared storage is off": {"location_id": cloudstorage.SharedID},
		"device_folder":         {"prefix": "all"},
		"invalid_storage":       {"source_path": "exports"},
	} {
		bad := map[string]any{"location_id": l.ID, "source_path": "/srv/exports", "prefix": "{device}/exports"}
		maps.Copy(bad, change)
		in["storage"] = map[string]any{"copies": []any{bad}, "drives": []any{}}
		assert.Contains(t, a.code(http.StatusBadRequest, "root", http.MethodPut, "/device-profiles/"+v.ID, in), want)
	}
	without := maps.Clone(in)
	without["storage"] = map[string]any{"copies": []any{cp}}
	assert.Contains(t, a.code(http.StatusBadRequest, "root", http.MethodPut, "/device-profiles/"+v.ID, without), "both needed")

	n := map[string]int{}
	for _, e := range a.storageAudit() {
		n[e.Application+" "+e.Action]++
	}
	assert.Equal(t, []int{2, 2, 1, 1, 2}, []int{n["client.storage.copy create"], n["client.storage.drive create"], n["client.storage.copy update"],
		n["client.storage.copy delete"], n["client.storage.drive delete"]}, "%v", n)
	assert.True(t, a.al.statusCapabilities().ProfileStorage)

	off := newProfilesAPI(t)
	assert.False(t, off.al.statusCapabilities().ProfileStorage)
	code, body := off.do("root", http.MethodPost, "/device-profiles", in)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, body, "storage_off")
}
