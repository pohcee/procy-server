// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package switches

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "rport.conf")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func mustRead(t *testing.T, path string) Device {
	t.Helper()
	d, err := Read(path)
	if err != nil {
		t.Fatalf("Read(%s): %v", path, err)
	}
	return d
}

func wantDataDir() string {
	if runtime.GOOS == "windows" {
		return `C:\Program Files\rport`
	}
	return "/var/lib/rport"
}

// testdata/rport.example.conf is a copy (go generate) of the repository's example; it must not drift.
func TestExampleConfMatchesRepository(t *testing.T) {
	repo, err := os.ReadFile("../../rport.example.conf")
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("not inside the procy-server repository")
	}
	if err != nil {
		t.Fatal(err)
	}
	copied, err := os.ReadFile("testdata/rport.example.conf")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(repo, copied) {
		t.Fatal("testdata/rport.example.conf differs from rport.example.conf: run go generate ./...")
	}
}

func TestExampleConf(t *testing.T) {
	d := mustRead(t, "testdata/rport.example.conf")
	if d.Paired {
		t.Error("the example config counts as paired; its server and auth are placeholders")
	}
	if !d.Commands || d.Scripts || !d.FileReception {
		t.Errorf("commands/scripts/file reception = %v/%v/%v, want true/false/true", d.Commands, d.Scripts, d.FileReception)
	}
	if d.TunnelAllowed != nil {
		t.Errorf("TunnelAllowed = %v, want nil (everything)", d.TunnelAllowed)
	}
	if d.DataDir != wantDataDir() {
		t.Errorf("DataDir = %q, want %q", d.DataDir, wantDataDir())
	}
	if d.LogFile != "/var/log/rport/rport.log" {
		t.Errorf("LogFile = %q", d.LogFile)
	}
	if Managed(d) || Accepts(d) {
		t.Error("the example config switches something on")
	}
}

// The fixtures are rport.example.conf with the edits of install.sh (prepare_config, enable_file_reception) and
// install.ps1 as of server 0.30.3, without and with -x and -r.
// (The Linux installer itself still ignores -r and leaves file reception on; the update script applies it.)
// When the example changes, they change with it:
// server/pairing's TestInstallerWritesTheSwitchesFixtures compares the Linux ones with what the installer writes.
func TestInstallerConfs(t *testing.T) {
	for _, c := range []struct {
		file                             string
		id                               string
		commands, scripts, fileReception bool
		dataDir, logFile                 string
	}{
		{"installer-linux.conf", "", false, false, false, wantDataDir(), "/var/log/rport/rport.log"},
		{"installer-linux-xr.conf", "", true, true, true, wantDataDir(), "/var/log/rport/rport.log"},
		{"installer-windows.conf", "0B6F8D9E-1C2D-4E5F-8A9B-0C1D2E3F4A5B", false, false, false,
			`C:\Program Files\rport\data`, `C:\Program Files\rport\rport.log`},
		{"installer-windows-xr.conf", "0B6F8D9E-1C2D-4E5F-8A9B-0C1D2E3F4A5B", true, true, true,
			`C:\Program Files\rport\data`, `C:\Program Files\rport\rport.log`},
	} {
		t.Run(c.file, func(t *testing.T) {
			d := mustRead(t, filepath.Join("testdata", c.file))
			if !d.Paired {
				t.Error("not paired")
			}
			if d.Server != "https://connect.example.com" {
				t.Errorf("Server = %q", d.Server)
			}
			if d.ID != c.id || d.Name != "" {
				t.Errorf("ID, Name = %q, %q", d.ID, d.Name)
			}
			if d.Commands != c.commands || d.Scripts != c.scripts || d.FileReception != c.fileReception {
				t.Errorf("commands/scripts/file reception = %v/%v/%v, want %v/%v/%v",
					d.Commands, d.Scripts, d.FileReception, c.commands, c.scripts, c.fileReception)
			}
			if d.DataDir != c.dataDir || d.LogFile != c.logFile {
				t.Errorf("DataDir, LogFile = %q, %q", d.DataDir, d.LogFile)
			}
			if !Accepts(d) || Managed(d) != (c.commands || c.scripts || c.fileReception) {
				t.Errorf("Accepts, Managed = %v, %v", Accepts(d), Managed(d))
			}
		})
	}
}

func TestReadFields(t *testing.T) {
	d := mustRead(t, write(t, `
[client]
  server = "https://connect.example.com"
  fallback_servers = ["https://a.example.com", "https://b.example.com"]
  auth = "ci:pw"
  id = "abc"
  name = "erp-gateway"
  tunnel_allowed = ['127.0.0.1:22', '127.0.0.1:11112']
  data_dir = "/srv/rport"
[logging]
  log_file = ""
`))
	if d.ID != "abc" || d.Name != "erp-gateway" || d.DataDir != "/srv/rport" || d.LogFile != "" {
		t.Errorf("got %+v", d)
	}
	if strings.Join(d.FallbackServers, ",") != "https://a.example.com,https://b.example.com" {
		t.Errorf("FallbackServers = %v", d.FallbackServers)
	}
	if strings.Join(d.TunnelAllowed, ",") != "127.0.0.1:22,127.0.0.1:11112" {
		t.Errorf("TunnelAllowed = %v", d.TunnelAllowed)
	}
}

func TestNotPairedWithoutServerOrCredentials(t *testing.T) {
	for name, conf := range map[string]string{
		"no auth":   "[client]\n  server = \"https://h\"\n",
		"no server": "[client]\n  auth = \"a:b\"\n",
		"empty":     "",
		"auth file": "[client]\n  server = \"https://h\"\n  auth_file = \"/etc/rport/auth\"\n",
	} {
		d := mustRead(t, write(t, conf))
		if d.Paired != (name == "auth file") {
			t.Errorf("%s: Paired = %v", name, d.Paired)
		}
	}
}

func TestNoSecretInAnything(t *testing.T) {
	good := `
[client]
  server = "https://u:SECRET@connect.example.com"
  fallback_servers = ["https://u:SECRET@b.example.com"]
  auth = "id:SECRET"
  auth_file = "/etc/rport/SECRET"
  proxy = "http://u:SECRET@p.example.com:8080"
`
	broken := []string{
		"[client]\n  auth = \"id:SECRET\n",
		"[client]\n  auth = id:SECRET\n",
		"[client]\n  auth = \"id:SECRET\"\n  auth = \"id:SECRET\"\n",
		"[client]\n  proxy = \"http://u:SECRET@p\"\n  server = [\"SECRET\n",
		"[client]\n  server = SECRET\n",
		"[client]\n  server = 'x'SECRET\n",
	}
	d, err := Read(write(t, good))
	if err != nil {
		t.Fatal(err)
	}
	if !d.Paired {
		t.Error("not paired")
	}
	if d.Server != "https://connect.example.com" {
		t.Errorf("Server = %q, want it without credentials", d.Server)
	}
	j, _ := json.Marshal(d)
	for _, s := range []string{fmt.Sprintf("%+v", d), fmt.Sprintf("%#v", d), string(j)} {
		if strings.Contains(s, "SECRET") {
			t.Errorf("the secret is in %s", s)
		}
	}
	for _, conf := range broken {
		_, err := Read(write(t, conf))
		if err == nil {
			t.Errorf("no error for %q", conf)
			continue
		}
		if strings.Contains(err.Error(), "SECRET") || strings.Contains(fmt.Sprintf("%+v", err), "SECRET") {
			t.Errorf("the secret is in the error %q", err)
		}
	}
}

func TestPasswordWithSlash(t *testing.T) {
	d := mustRead(t, write(t, "[client]\n  server = \"https://u:SEC/RET@h.example.com\"\n"))
	if d.Server != "https://h.example.com" {
		t.Errorf("Server = %q", d.Server)
	}
}

func TestBrokenConf(t *testing.T) {
	p := write(t, "[client]\n  server = \"https://h\"\n\n  use_hostname = = true\n")
	_, err := Read(p)
	if err == nil {
		t.Fatal("no error")
	}
	if !strings.Contains(err.Error(), "line 4") || !strings.Contains(err.Error(), p) {
		t.Errorf("error %q doesn't name the file and line 4", err)
	}
	_, err = Read(write(t, "[remote-commands]\n  enabled = [1]\n"))
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("a wrong type: error %v, want one naming line 2", err)
	}
}

func TestMissingFile(t *testing.T) {
	_, err := Read(filepath.Join(t.TempDir(), "rport.conf"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error %v, want fs.ErrNotExist", err)
	}
}

func TestDefaultsWhenMissing(t *testing.T) {
	d := mustRead(t, write(t, "[client]\n  server = \"https://h\"\n  auth = \"a:b\"\n[remote-commands]\n[remote-scripts]\n"))
	if !d.Commands || d.Scripts || !d.FileReception {
		t.Errorf("commands/scripts/file reception = %v/%v/%v, want true/false/true", d.Commands, d.Scripts, d.FileReception)
	}
	if d.DataDir != wantDataDir() {
		t.Errorf("DataDir = %q", d.DataDir)
	}
	d = mustRead(t, write(t, "[remote-commands]\n  enabled = false\n[remote-scripts]\n  enabled = true\n[file-reception]\n  enabled = false\n"))
	if d.Commands || !d.Scripts || d.FileReception {
		t.Errorf("commands/scripts/file reception = %v/%v/%v, want false/true/false", d.Commands, d.Scripts, d.FileReception)
	}
}

func TestStep2KeysOptional(t *testing.T) {
	d := mustRead(t, write(t, "[client]\n"))
	if d.AcceptFromServer != nil || d.AcceptPeople != nil {
		t.Error("step 2 keys aren't nil without [connections]")
	}
	d = mustRead(t, write(t, "[connections]\n  accept_people = false\n  accept_from_server = true\n"))
	if d.AcceptPeople == nil || *d.AcceptPeople || d.AcceptFromServer == nil || !*d.AcceptFromServer {
		t.Errorf("AcceptPeople, AcceptFromServer = %v, %v", d.AcceptPeople, d.AcceptFromServer)
	}
}

func TestReadStorage(t *testing.T) {
	dir := t.TempDir()
	for content, want := range map[string]bool{
		"":                               true,
		"[storage]\n":                    true,
		"[storage]\n  enabled = false\n": false,
		"[storage]\n  enabled = true\n":  true,
	} {
		p := filepath.Join(dir, "rport.conf")
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if d := mustRead(t, p); d.Storage != want {
			t.Errorf("%q: storage %v, want %v", content, d.Storage, want)
		}
	}
}
