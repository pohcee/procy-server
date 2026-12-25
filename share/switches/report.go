// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package switches

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The device client says its own switches: "rport --print-switches" prints a Report, and the running client writes
// it to ReportFile in its data_dir, which every user of the device may read (rport.conf they may not). So a Report
// never holds a credential, and nothing else that a user of the device has no use for.

// ReportVersion is the format that this package writes and reads, "v" in the JSON. A change that a reader of this
// version would misunderstand needs a new one; a new field doesn't.
const ReportVersion = 1

// ReportFile is the name of the file in the client's data_dir.
const ReportFile = "switches.json"

// maxReport is the size up to which ReadReport reads a file.
const maxReport = 256 << 10

// ErrUnknown is in every error of ReadReport but a missing file's and a refused permission's: the file is there, and
// says nothing that can be used.
var ErrUnknown = errors.New("the switches are unknown")

// Report is the JSON of a device's switches.
type Report struct {
	V      int               `json:"v"`
	Accept AcceptConnections `json:"accept_connections"`
	Manage BeManaged         `json:"be_managed"`
	Client ReportClient      `json:"client"`
}

// AcceptConnections is the switch "accept connections".
type AcceptConnections struct {
	On               bool         `json:"on"` // the device is paired
	Device           ReportDevice `json:"device"`
	TunnelAllowed    []string     `json:"tunnel_allowed"`     // null = everything
	AcceptFromServer *bool        `json:"accept_from_server"` // null = not set, which accepts
	AcceptPeople     *bool        `json:"accept_people"`      // null = not set, which accepts
}

// ReportDevice is who the device is. ID and Name are "" when the config leaves them to the system's ID and hostname.
type ReportDevice struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Server string `json:"server"` // only scheme, host and port
}

// BeManaged is the switch "be managed".
type BeManaged struct {
	On            bool `json:"on"`
	Commands      bool `json:"commands"`
	Scripts       bool `json:"scripts"`
	FileReception bool `json:"file_reception"`
	// Storage: the server may set up copies to cloud storage and cloud drives ([storage]). Omitted when false, so the
	// report of a client without it is as before.
	Storage bool `json:"storage,omitempty"`
}

// ReportClient is the client that made the report.
type ReportClient struct {
	Version string `json:"version"`
}

// NewReport is what d shows to every user of the device. version is the client's own.
func NewReport(d Device, version string) Report {
	r := Report{
		V: ReportVersion,
		Accept: AcceptConnections{
			On:               Accepts(d),
			Device:           ReportDevice{ID: d.ID, Name: d.Name, Server: serverAddress(d.Server)},
			AcceptFromServer: d.AcceptFromServer,
			AcceptPeople:     d.AcceptPeople,
		},
		Manage: BeManaged{On: Managed(d), Commands: d.Commands, Scripts: d.Scripts, FileReception: d.FileReception,
			Storage: d.Storage},
		Client: ReportClient{Version: version},
	}
	if len(d.TunnelAllowed) > 0 { // an empty list allows everything, as none
		r.Accept.TunnelAllowed = d.TunnelAllowed
	}
	return r
}

// JSON is the report as the client prints and writes it.
func (r Report) JSON() ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// Device is the report as Read would return it, without what a report leaves out (FallbackServers, DataDir, LogFile).
func (r Report) Device() Device {
	return Device{
		Paired:           r.Accept.On,
		ID:               r.Accept.Device.ID,
		Name:             r.Accept.Device.Name,
		Server:           r.Accept.Device.Server,
		TunnelAllowed:    r.Accept.TunnelAllowed,
		Commands:         r.Manage.Commands,
		Scripts:          r.Manage.Scripts,
		FileReception:    r.Manage.FileReception,
		Storage:          r.Manage.Storage,
		AcceptFromServer: r.Accept.AcceptFromServer,
		AcceptPeople:     r.Accept.AcceptPeople,
	}
}

// ReportPath is the report's file in dataDir; "" is the client's default data_dir.
func ReportPath(dataDir string) string {
	if dataDir == "" {
		dataDir = defaultDataDir()
	}
	return filepath.Join(dataDir, ReportFile)
}

// ReadReport reads the file that the client wrote. On any error the switches are unknown, and the caller goes on
// without them. clientVersion is the version of the installed client (rport --version), "" to accept any: a file of
// another version is old. An older client that took the place of this one, such as after an update that was undone,
// leaves the file as it is.
//
// On Unix the file must belong to root or to the owner of its folder, and nobody else may be able to write it. On
// Windows the owner isn't checked; there the folder's permissions are the protection.
func ReadReport(path, clientVersion string) (Report, error) {
	b, err := readOwn(path)
	if err != nil {
		return Report{}, err
	}
	unknown := func(format string, args ...any) (Report, error) {
		return Report{}, fmt.Errorf("%s: %w: %s", path, ErrUnknown, fmt.Sprintf(format, args...))
	}
	// The version first: the rest may have another form in another version.
	var head struct {
		V int `json:"v"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return unknown("it isn't the JSON of a client")
	}
	if head.V != ReportVersion {
		return unknown("its format is version %d, and this program knows version %d", head.V, ReportVersion)
	}
	var body struct {
		Accept *AcceptConnections `json:"accept_connections"`
		Manage *BeManaged         `json:"be_managed"`
		Client *ReportClient      `json:"client"`
	}
	if err := json.Unmarshal(b, &body); err != nil || body.Accept == nil || body.Manage == nil || body.Client == nil {
		return unknown("it isn't the JSON of a client")
	}
	if clientVersion != "" && body.Client.Version != clientVersion {
		return unknown("another version of the client wrote it")
	}
	return Report{V: head.V, Accept: *body.Accept, Manage: *body.Manage, Client: *body.Client}, nil
}

// readOwn reads a file that only the client or an administrator can have written.
func readOwn(path string) ([]byte, error) {
	// First by name, so that nothing but a file is opened: opening a device can have effects.
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w: it isn't a regular file", path, ErrUnknown)
	}
	f, err := openNoFollow(path)
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck // read only
	if fi, err = f.Stat(); err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w: it isn't a regular file", path, ErrUnknown)
	}
	dir, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	if !ownedAs(fi, dir) {
		return nil, fmt.Errorf("%s: %w: somebody other than the client can have written it", path, ErrUnknown)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxReport+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxReport {
		return nil, fmt.Errorf("%s: %w: it is too large", path, ErrUnknown)
	}
	return b, nil
}

// serverAddress is only the scheme, host and port of a client's server setting. A user, a password, a path and a
// query can hold a credential. When it isn't clear where a password ends, it is "".
func serverAddress(s string) string {
	var scheme string
	if before, rest, ok := strings.Cut(s, "://"); ok {
		switch strings.ToLower(before) {
		case "http", "https", "ws", "wss":
			scheme, s = before+"://", rest
		default:
			return ""
		}
	}
	end := strings.IndexAny(s, `/?#\`)
	if end < 0 {
		end = len(s)
	}
	if strings.Contains(s[end:], "@") {
		return ""
	}
	s = s[:end]
	return scheme + s[strings.LastIndex(s, "@")+1:]
}
