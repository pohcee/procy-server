package clientconfig

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/pohcee/procy-server/share/models"
)

// Redacted returns a copy of c without the secrets a device's configuration holds: the device credential (auth,
// auth_pass), passwords in the server, fallback server and proxy URLs, the passwords of the configured tunnels and
// the values of the extra connection headers (an Authorization header). The rest stays, as the UI shows it. c is not
// changed. Every configuration a device reports goes through it before the server keeps or serves it, whichever
// client version sent it.
func (c *Config) Redacted() *Config {
	if c == nil {
		return nil
	}
	r := *c
	r.Client.Auth = ""
	r.Client.AuthPass = ""
	r.Client.Server = redactURL(c.Client.Server)
	if c.Client.FallbackServers != nil {
		r.Client.FallbackServers = make([]string, len(c.Client.FallbackServers))
		for i, s := range c.Client.FallbackServers {
			r.Client.FallbackServers[i] = redactURL(s)
		}
	}
	r.Client.Proxy = redactURL(c.Client.Proxy)
	if c.Client.ProxyURL != nil {
		u := *c.Client.ProxyURL
		if u.User != nil {
			u.User = url.User(u.User.Username())
		}
		r.Client.ProxyURL = &u
	}
	r.Client.Tunnels = RedactRemotes(c.Client.Tunnels)
	if c.Connection.HeadersRaw != nil {
		r.Connection.HeadersRaw = make([]string, len(c.Connection.HeadersRaw))
		for i, h := range c.Connection.HeadersRaw {
			name, _, _ := strings.Cut(h, ":")
			r.Connection.HeadersRaw[i] = strings.TrimSpace(name)
		}
	}
	if c.Connection.HTTPHeaders != nil {
		r.Connection.HTTPHeaders = make(http.Header, len(c.Connection.HTTPHeaders))
		for name := range c.Connection.HTTPHeaders {
			r.Connection.HTTPHeaders[name] = []string{}
		}
	}
	return &r
}

// RedactRemotes returns copies of remotes without their passwords (auth_password); remotes is not changed.
func RedactRemotes(remotes []*models.Remote) []*models.Remote {
	if remotes == nil {
		return nil
	}
	res := make([]*models.Remote, len(remotes))
	for i, r := range remotes {
		if r == nil {
			continue
		}
		cp := *r
		cp.AuthPassword = ""
		res[i] = &cp
	}
	return res
}

// RedactDocument returns the client configuration doc (a decoded JSON document, as stored) with only the members
// Config knows, redacted (Redacted). A document that isn't a configuration gives nil.
func RedactDocument(doc any) any {
	if doc == nil {
		return nil
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return nil
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil
	}
	b, err = json.Marshal(c.Redacted())
	if err != nil {
		return nil
	}
	var res any
	if err := json.Unmarshal(b, &res); err != nil {
		return nil
	}
	return res
}

// redactURL returns s without the password of its user information (user:password@host); a server address without
// a scheme loses all of it.
func redactURL(s string) string {
	at := strings.LastIndex(s, "@")
	if at < 0 {
		return s
	}
	if u, err := url.Parse(s); err == nil && u.User != nil && u.Host != "" {
		if _, ok := u.User.Password(); !ok {
			return s
		}
		u.User = url.User(u.User.Username())
		return u.String()
	}
	return s[at+1:]
}
