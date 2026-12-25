// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package switches

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func yes(b bool) *bool { return &b }

var full = Device{
	Paired: true, ID: "abc", Name: "erp-gateway", Server: "https://connect.example.com",
	TunnelAllowed: []string{"127.0.0.1:22", "127.0.0.1:11112"}, Commands: true, FileReception: true,
	AcceptFromServer: yes(false), AcceptPeople: yes(true),
}

const fullJSON = `{
  "v": 1,
  "accept_connections": {
    "on": true,
    "device": {
      "id": "abc",
      "name": "erp-gateway",
      "server": "https://connect.example.com"
    },
    "tunnel_allowed": [
      "127.0.0.1:22",
      "127.0.0.1:11112"
    ],
    "accept_from_server": false,
    "accept_people": true
  },
  "be_managed": {
    "on": true,
    "commands": true,
    "scripts": false,
    "file_reception": true
  },
  "client": {
    "version": "0.32.0"
  }
}
`

func writeReport(t *testing.T, content string) string {
	t.Helper()
	p := ReportPath(t.TempDir())
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReportJSON(t *testing.T) {
	b, err := NewReport(full, "0.32.0").JSON()
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != fullJSON {
		t.Errorf("got %s", b)
	}
	r, err := ReadReport(writeReport(t, string(b)), "0.32.0")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Device(), full) {
		t.Errorf("read back %+v, want %+v", r.Device(), full)
	}
}

func TestReportOfNothing(t *testing.T) {
	b, err := NewReport(Device{TunnelAllowed: []string{}}, "1").JSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"tunnel_allowed": null`, `"accept_from_server": null`, `"accept_people": null`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in %s", want, b)
		}
	}
}

// What a report leaves out: every field of Device that rport.conf kept from users and that they have no use for.
func TestReportLeavesOut(t *testing.T) {
	d := full
	d.FallbackServers, d.DataDir, d.LogFile = []string{"https://LEFTOUT"}, "/LEFTOUT", "/LEFTOUT/log"
	d.Server = "https://u:LEFTOUT@connect.example.com/LEFTOUT?token=LEFTOUT"
	b, err := NewReport(d, "1").JSON()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "LEFTOUT") {
		t.Errorf("got %s", b)
	}
	// A new field must be thought about: it is for every user of the device.
	if n := reflect.TypeFor[Device]().NumField(); n != 14 {
		t.Errorf("Device has %d fields: decide whether a report shows the new one, then change this test", n)
	}
}

func TestServerAddress(t *testing.T) {
	for in, want := range map[string]string{
		"":                                     "",
		"connect.example.com:8080":             "connect.example.com:8080",
		"https://connect.example.com":          "https://connect.example.com",
		"wss://connect.example.com:443/p?q=1":  "wss://connect.example.com:443",
		"https://[2001:db8::1]:8080":           "https://[2001:db8::1]:8080",
		"https://u:SECRET@h:1":                 "https://h:1",
		"https://u:SEC@RET@h":                  "https://h",
		"https://u:%zzSECRET@h":                "https://h",
		"https://SECRET@h/x":                   "https://h",
		"u:SECRET@h:1":                         "h:1",
		"https://u:12/SECRET@h":                "",
		"https://u:SECRET#1@h":                 "",
		`https://u:SECRET\x@h`:                 "",
		"u:SECRET://x@h":                       "",
		"https://h/?mail=somebody@example.com": "",
	} {
		if got := serverAddress(in); got != want {
			t.Errorf("serverAddress(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReadReportUnknown(t *testing.T) {
	for name, content := range map[string]string{
		"empty":            "",
		"cut":              fullJSON[:100],
		"not JSON":         "on",
		"a list":           "[]",
		"null":             "null",
		"two":              fullJSON + fullJSON,
		"no version":       strings.Replace(fullJSON, `"v": 1,`, "", 1),
		"a future version": strings.Replace(fullJSON, `"v": 1,`, `"v": 2,`, 1),
		"a future form":    `{"v":2,"accept_connections":[1]}`,
		"a wrong type":     strings.Replace(fullJSON, `"scripts": false`, `"scripts": "no"`, 1),
		"no switches":      `{"v":1,"client":{"version":"0.32.0"}}`,
		"null switches":    `{"v":1,"accept_connections":null,"be_managed":null,"client":{"version":"0.32.0"}}`,
		"another client":   strings.Replace(fullJSON, "0.32.0", "0.33.0", 1),
		"too large":        fullJSON + strings.Repeat(" ", maxReport),
	} {
		r, err := ReadReport(writeReport(t, content), "0.32.0")
		if !errors.Is(err, ErrUnknown) {
			t.Errorf("%s: error %v, want ErrUnknown", name, err)
		}
		if !reflect.DeepEqual(r, Report{}) {
			t.Errorf("%s: got %+v with the error", name, r)
		}
	}
	if _, err := ReadReport(ReportPath(t.TempDir()), ""); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("no file: error %v, want fs.ErrNotExist", err)
	}
	dir := ReportPath(t.TempDir())
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadReport(dir, ""); !errors.Is(err, ErrUnknown) {
		t.Errorf("a folder: error %v, want ErrUnknown", err)
	}
}

func TestReadReportNewFieldsAndAnyClient(t *testing.T) {
	r, err := ReadReport(writeReport(t, strings.Replace(fullJSON, `"v": 1,`, `"v": 1, "doors": {"on": true},`, 1)), "")
	if err != nil || !r.Accept.On || r.Client.Version != "0.32.0" {
		t.Errorf("got %+v, %v", r, err)
	}
}

func TestReportPath(t *testing.T) {
	if got, want := ReportPath(""), filepath.Join(wantDataDir(), "switches.json"); got != want {
		t.Errorf("ReportPath of the default = %q, want %q", got, want)
	}
}

func FuzzReportNoPassword(f *testing.F) {
	f.Add("https://", "h:80/x")
	f.Add("", "h")
	f.Fuzz(func(t *testing.T, scheme, host string) {
		const secret = "SECRET"
		if strings.Contains(scheme+host, secret) || strings.ContainsAny(scheme, "@") {
			t.Skip()
		}
		b, err := json.Marshal(NewReport(Device{Server: scheme + "u:" + secret + "@" + host}, ""))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), secret) {
			t.Errorf("%s", b)
		}
	})
}

// A client with cloud storage says so; one without it writes the report of before.
func TestReportStorage(t *testing.T) {
	d := full
	d.Storage = true
	b, err := NewReport(d, "0.43.0").JSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"storage": true`) {
		t.Errorf("got %s", b)
	}
	r, err := ReadReport(writeReport(t, string(b)), "0.43.0")
	if err != nil {
		t.Fatal(err)
	}
	if !r.Device().Storage {
		t.Error("storage not read back")
	}
	b, _ = NewReport(full, "0.32.0").JSON()
	if strings.Contains(string(b), "storage") {
		t.Errorf("got %s", b)
	}
}
