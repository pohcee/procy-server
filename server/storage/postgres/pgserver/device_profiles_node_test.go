package pgserver

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	chclient "github.com/pohcee/procy-server/client"
	"github.com/pohcee/procy-server/server/deviceprofiles"
	"github.com/pohcee/procy-server/server/peer"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/files"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
)

// settingsClient connects the client id, whose file sets an interval of an hour and a LAN card it doesn't have.
func (s *doorSite) settingsClient(id, addr string, fromServer bool) (stop func()) {
	t := s.t
	t.Helper()
	out := logger.NewLogOutput(s.log(id))
	require.NoError(t, out.Start())
	cfg := &chclient.ClientConfigHolder{Config: &clientconfig.Config{
		Client: clientconfig.ClientConfig{Server: "http://" + addr, Auth: id + "-auth:" + peerAuthPass, ID: id, Name: "name of " + id,
			DataDir: s.data[id], SettingsFromServer: fromServer},
		RemoteCommands: clientconfig.CommandsConfig{SendBackLimit: 4096, Allow: []string{".*"}, Order: [2]string{"allow", "deny"}},
		Logging:        clientconfig.LogConfig{LogLevel: logger.LogLevelDebug, LogOutput: out},
		Connection:     clientconfig.ConnectionConfig{MaxRetryCount: -1},
		Monitoring: clientconfig.MonitoringConfig{Enabled: true, Interval: time.Hour, FSTypeInclude: []string{"ext4"},
			LanCard: &models.NetworkCard{Name: "virtual0", MaxSpeed: 1000}},
	}}
	require.NoError(t, cfg.ParseAndValidate(true))
	c, err := chclient.NewClient(cfg, files.NewFileSystem())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, c.Start(ctx))
	stop = func() {
		cancel()
		_ = c.Close()
	}
	t.Cleanup(stop)
	return stop
}

func (s *doorSite) settings(id string) deviceprofiles.DeviceView {
	s.t.Helper()
	code, out := s.api.do(s.t, http.MethodGet, "/clients/"+id+"/settings", s.token, nil)
	if code != http.StatusOK {
		return deviceprofiles.DeviceView{}
	}
	var v struct {
		Data deviceprofiles.DeviceView `json:"data"`
	}
	b, err := json.Marshal(out)
	require.NoError(s.t, err)
	require.NoError(s.t, json.Unmarshal(b, &v))
	return v.Data
}

// Two api processes and a device process: a real client gets its settings at its connect, when a profile, its groups,
// its tags or its own settings change, once each, and runs with them.
func TestDeviceProfilesInCluster(t *testing.T) {
	s := newDoorSite(t)
	s.node(nodeSettings{nodeID: "api-2", cluster: s.certs.cluster(t, "api-2", "", peer.RoleAPI)})
	s.apiNode("")
	addr := s.deviceNode("device-1", "device", "")
	do := func(method, path string, in any, want int) map[string]any {
		t.Helper()
		code, out := s.api.do(t, method, path, s.token, in)
		require.Equal(t, want, code, out["_raw"])
		data, _ := out["data"].(map[string]any)
		return data
	}
	interval := func(want int) {
		t.Helper()
		s.eventually("the client runs with its settings", 20*time.Second, func() bool {
			v := s.settings(doorEntry)
			return v.State == deviceprofiles.StateApplied && v.Running != nil && v.Running.Monitoring.IntervalS == want
		})
	}
	sends := func() int {
		b, err := os.ReadFile(s.log(doorEntry))
		require.NoError(t, err)
		return strings.Count(string(b), "put_settings: ")
	}

	stop := s.settingsClient(doorEntry, addr, true)
	interval(3600) // nothing set: its file
	v := s.settings(doorEntry)
	require.NotNil(t, v.Running.Monitoring.LAN)
	assert.Equal(t, "virtual0", v.Running.Monitoring.LAN.Name)

	do(http.MethodPost, "/client-groups", map[string]any{"id": "sites", "params": map[string]any{"tag": []string{"site"}}}, http.StatusCreated)
	p := do(http.MethodPost, "/device-profiles", map[string]any{"name": "Sites", "client_group_ids": []string{"sites"},
		"settings": map[string]any{"monitoring": map[string]any{"interval_s": 300, "network": map[string]any{"mode": "off"}}}}, http.StatusCreated)
	do(http.MethodPut, "/clients/"+doorEntry+"/attributes", map[string]any{"tags": []string{"site"}, "labels": map[string]string{}}, http.StatusOK)
	interval(300)
	assert.Nil(t, s.settings(doorEntry).Running.Monitoring.LAN)
	do(http.MethodPut, "/clients/"+doorEntry+"/settings", map[string]any{"monitoring": map[string]any{"interval_s": 60}}, http.StatusOK)
	interval(60)
	time.Sleep(3 * time.Second) // both api processes have seen every change by now
	assert.Equal(t, 3, sends(), "each set once, not by each api process")

	// connected again: what is kept on the server, at once
	stop()
	s.eventually("it is offline", 20*time.Second, func() bool { return s.settings(doorEntry).State == deviceprofiles.StateOffline })
	do(http.MethodPut, "/clients/"+doorEntry+"/settings", map[string]any{}, http.StatusOK)
	stop = s.settingsClient(doorEntry, addr, true)
	interval(300)
	code, _ := s.api.do(t, http.MethodDelete, "/device-profiles/"+p["id"].(string), s.token, nil)
	require.Equal(t, http.StatusNoContent, code)
	interval(3600)

	// a client that refuses them
	stop()
	s.settingsClient(doorEntry, addr, false)
	s.eventually("it refuses them", 20*time.Second, func() bool { return s.settings(doorEntry).State == deviceprofiles.StateRefused })
}

// Two api processes: each device of a profile gets its tunnel once, it carries connections, follows the profile, and
// ends with it.
func TestProfileTunnelsInCluster(t *testing.T) {
	s := newDoorSite(t)
	s.node(nodeSettings{nodeID: "api-2", cluster: s.certs.cluster(t, "api-2", "", peer.RoleAPI)})
	s.apiNode(doorsOn)
	fromServer := clientconfig.DoorsConfig{Enabled: true, FromServer: true}
	s.client(doorEntry, s.deviceNode("dev-a", "device", doorsOn), fromServer)
	s.client(doorExit, s.deviceNode("dev-b", "device", doorsOn), fromServer)
	_, port, err := net.SplitHostPort(s.listen)
	require.NoError(t, err)
	listen, err := strconv.Atoi(port)
	require.NoError(t, err)
	tunnel := map[string]any{"name": "ERP", "direction": "from_device", "client_ids": []string{doorExit}, "listen_host": "127.0.0.1", "port": listen,
		"sources": []string{"127.0.0.0/8"}, "target": s.target.Addr().String()}
	in := map[string]any{"name": "Sites", "client_ids": []string{doorEntry, doorExit}, "tunnels": []any{tunnel}}
	code, out := s.api.do(t, http.MethodPost, "/device-profiles", s.token, in)
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	p := out["data"].(map[string]any)
	path := "/device-profiles/" + p["id"].(string)
	tunnel["id"] = p["tunnels"].([]any)[0].(map[string]any)["id"]

	doors := func() []any {
		status, answer := s.api.do(t, http.MethodGet, "/doors", s.token, nil)
		require.Equal(t, http.StatusOK, status, answer["_raw"])
		list, _ := answer["data"].([]any)
		return list
	}
	s.eventually("the tunnel is there", 20*time.Second, func() bool { return len(doors()) == 1 })
	id := doors()[0].(map[string]any)["id"].(string)
	s.waitStatus(id, "listening", 20*time.Second)
	assert.Equal(t, "Sites", s.door(id)["profile_name"])
	lan, target := s.open()
	send(t, lan, target, markedPayload(1<<20))

	tunnel["enabled"] = false
	code, out = s.api.do(t, http.MethodPut, path, s.token, in)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	s.waitStatus(id, "disabled", 20*time.Second)
	s.eventually("the entry stops listening", 20*time.Second, func() bool { return !s.listens() })
	delete(tunnel, "enabled")
	code, out = s.api.do(t, http.MethodPut, path, s.token, in)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	s.waitStatus(id, "listening", 20*time.Second)

	code, _ = s.api.do(t, http.MethodDelete, path, s.token, nil)
	require.Equal(t, http.StatusNoContent, code)
	s.eventually("the tunnel is gone", 20*time.Second, func() bool { return len(doors()) == 0 && !s.listens() })
	var n int
	require.NoError(t, s.db.Owner.Get(&n, "SELECT count(*) FROM auditlog WHERE application = 'client.door' AND action = 'create'"))
	assert.Equal(t, 1, n, "made once, not by each api process")
}
