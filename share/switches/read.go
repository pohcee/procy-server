// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package switches

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// The placeholders of rport.example.conf: a config that still has them isn't paired.
const (
	exampleServer = "0.0.0.0:8080"
	exampleAuth   = "clientAuth1:1234"
)

// present records only whether a string key has a value, never the value: auth and auth_file go through it.
// It is a struct so that the decoder always goes through UnmarshalText.
type present struct{ set bool }

func (p *present) UnmarshalText(b []byte) error {
	p.set = len(b) > 0 && string(b) != exampleAuth
	return nil
}

// address is a server address with any user and password removed while decoding.
type address struct{ s string }

func (a *address) UnmarshalText(b []byte) error {
	a.s = withoutCredentials(string(b))
	return nil
}

func withoutCredentials(s string) string {
	if i := strings.Index(s, "://"); i >= 0 {
		if u, err := url.Parse(s); err == nil && u.User != nil {
			u.User = nil
			return u.String()
		}
		// Unparsable, such as with a / in the password: drop everything up to the last @.
		rest := s[i+3:]
		if at := strings.LastIndex(rest, "@"); at >= 0 {
			return s[:i+3] + rest[at+1:]
		}
		return s
	}
	if at := strings.LastIndex(s, "@"); at >= 0 {
		return s[at+1:]
	}
	return s
}

type enabled struct {
	Enabled *bool `toml:"enabled"`
}

// conf has only the keys of Device; everything else of rport.conf (proxy included) is skipped by the decoder.
type conf struct {
	Client struct {
		Server          address   `toml:"server"`
		FallbackServers []address `toml:"fallback_servers"`
		Auth            present   `toml:"auth"`
		AuthFile        present   `toml:"auth_file"`
		ID              string    `toml:"id"`
		Name            string    `toml:"name"`
		TunnelAllowed   []string  `toml:"tunnel_allowed"`
		DataDir         *string   `toml:"data_dir"`
	} `toml:"client"`
	Logging struct {
		LogFile string `toml:"log_file"`
	} `toml:"logging"`
	RemoteCommands enabled `toml:"remote-commands"`
	RemoteScripts  enabled `toml:"remote-scripts"`
	FileReception  enabled `toml:"file-reception"`
	Storage        enabled `toml:"storage"`
	Connections    struct {
		AcceptFromServer *bool `toml:"accept_from_server"`
		AcceptPeople     *bool `toml:"accept_people"`
	} `toml:"connections"`
}

// defaultDataDir is chclient.DefaultDataDir of the client.
func defaultDataDir() string {
	if runtime.GOOS == "windows" {
		return `C:\Program Files\rport`
	}
	return "/var/lib/rport"
}

// Paired tells whether a client with these settings is a paired device: both are set, and aren't the placeholders of
// rport.example.conf. The client asks with the settings it runs with.
func Paired(server, auth string) bool {
	return server != "" && server != exampleServer && auth != "" && auth != exampleAuth
}

// Read parses rport.conf as the client does (TOML, the client's defaults for missing keys). It never returns the
// value of auth, auth_file or proxy credentials; a config it can't parse is an error that names the line.
// A missing or unreadable file is an error that wraps fs.ErrNotExist or fs.ErrPermission.
func Read(path string) (Device, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Device{}, err
	}
	var c conf
	if err := toml.Unmarshal(b, &c); err != nil {
		return Device{}, parseError(path, err)
	}
	d := Device{
		Paired:           c.Client.Server.s != "" && c.Client.Server.s != exampleServer && (c.Client.Auth.set || c.Client.AuthFile.set),
		ID:               c.Client.ID,
		Name:             c.Client.Name,
		Server:           c.Client.Server.s,
		TunnelAllowed:    c.Client.TunnelAllowed,
		DataDir:          defaultDataDir(),
		LogFile:          c.Logging.LogFile,
		Commands:         orDefault(c.RemoteCommands.Enabled, true),
		Scripts:          orDefault(c.RemoteScripts.Enabled, false),
		FileReception:    orDefault(c.FileReception.Enabled, true),
		Storage:          orDefault(c.Storage.Enabled, true),
		AcceptFromServer: c.Connections.AcceptFromServer,
		AcceptPeople:     c.Connections.AcceptPeople,
	}
	if c.Client.DataDir != nil && *c.Client.DataDir != "" {
		d.DataDir = *c.Client.DataDir
	}
	for _, s := range c.Client.FallbackServers {
		d.FallbackServers = append(d.FallbackServers, s.s)
	}
	return d, nil
}

func orDefault(b *bool, def bool) bool {
	if b == nil {
		return def
	}
	return *b
}

// quoted matches anything a parser message could quote from the file.
var quoted = regexp.MustCompile("[\"'`][^\"'`]*[\"'`]?")

// parseError names the file and the line and keeps only the parser's own words: the text of the file, which can
// hold a credential, is never part of it.
func parseError(path string, err error) error {
	var de *toml.DecodeError
	if errors.As(err, &de) {
		row, col := de.Position()
		return fmt.Errorf("%s: line %d, column %d: %s", path, row, col, clean(de.Error()))
	}
	var se *toml.StrictMissingError
	if errors.As(err, &se) {
		return fmt.Errorf("%s: unknown key", path)
	}
	return fmt.Errorf("%s: %s", path, clean(err.Error()))
}

func clean(msg string) string {
	msg = strings.TrimPrefix(msg, "toml: ")
	return quoted.ReplaceAllString(msg, "…")
}
