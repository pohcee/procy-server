package clientconfig

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/models"
)

const secretMarker = "SECRETMARK"

func configWithSecrets() *Config {
	c := &Config{}
	c.Client.Server = "https://dev:" + secretMarker + "1@connect.example.com"
	c.Client.FallbackServers = []string{"https://fb.example.com", "dev:" + secretMarker + "2@fb2.example.com:443"}
	c.Client.Fingerprint = "aa:bb"
	c.Client.Auth = "dev-1:" + secretMarker + "3"
	c.Client.AuthUser = "dev-1"
	c.Client.AuthPass = secretMarker + "4"
	c.Client.Proxy = "http://puser:" + secretMarker + "5@proxy.example.com:3128"
	c.Client.ProxyURL = &url.URL{Scheme: "http", Host: "proxy.example.com:3128", User: url.UserPassword("puser", secretMarker+"6")}
	c.Client.Tags = []string{"t1"}
	c.Client.Labels = map[string]string{"site": "lab"}
	c.Client.Tunnels = []*models.Remote{{LocalPort: "8080", RemotePort: "80", AuthUser: "web", AuthPassword: secretMarker + "7"}}
	c.Connection.HeadersRaw = []string{"Authorization: Bearer " + secretMarker + "8", "X-Site: lab"}
	c.Connection.HTTPHeaders = http.Header{"Authorization": {"Bearer " + secretMarker + "9"}, "X-Site": {"lab"}}
	c.Connection.Hostname = "connect.example.com"
	c.RemoteCommands.Enabled = true
	c.RemoteCommands.Allow = []string{".*"}
	c.InterpreterAliases = map[string]string{"pwsh": "/usr/bin/pwsh"}
	return c
}

func TestRedactedHasNoSecrets(t *testing.T) {
	c := configWithSecrets()
	b, err := json.Marshal(c.Redacted())
	require.NoError(t, err)
	s := string(b)
	assert.NotContains(t, s, secretMarker)

	r := c.Redacted()
	assert.Empty(t, r.Client.Auth)
	assert.Empty(t, r.Client.AuthPass)
	// the rest stays, as the UI shows it
	assert.Equal(t, "dev-1", r.Client.AuthUser)
	assert.Equal(t, "https://dev@connect.example.com", r.Client.Server)
	assert.Equal(t, []string{"https://fb.example.com", "fb2.example.com:443"}, r.Client.FallbackServers)
	assert.Equal(t, "http://puser@proxy.example.com:3128", r.Client.Proxy)
	assert.Equal(t, "http://puser@proxy.example.com:3128", r.Client.ProxyURL.String())
	assert.Equal(t, "aa:bb", r.Client.Fingerprint)
	assert.Equal(t, []string{"t1"}, r.Client.Tags)
	assert.Equal(t, "web", r.Client.Tunnels[0].AuthUser)
	assert.Equal(t, "8080", r.Client.Tunnels[0].LocalPort)
	assert.Equal(t, []string{"Authorization", "X-Site"}, r.Connection.HeadersRaw)
	assert.Contains(t, r.Connection.HTTPHeaders, "X-Site")
	assert.Equal(t, "connect.example.com", r.Connection.Hostname)
	assert.True(t, r.RemoteCommands.Enabled)
	assert.Equal(t, map[string]string{"pwsh": "/usr/bin/pwsh"}, r.InterpreterAliases)
}

func TestRedactedLeavesTheOriginal(t *testing.T) {
	c := configWithSecrets()
	_ = c.Redacted()
	assert.Equal(t, configWithSecrets(), c)
	assert.Nil(t, (*Config)(nil).Redacted())
}

func TestRedactDocument(t *testing.T) {
	b, err := json.Marshal(configWithSecrets())
	require.NoError(t, err)
	var doc any
	require.NoError(t, json.Unmarshal(b, &doc))
	doc.(map[string]any)["client"].(map[string]any)["future_secret_field"] = secretMarker

	out, err := json.Marshal(RedactDocument(doc))
	require.NoError(t, err)
	assert.NotContains(t, string(out), secretMarker)
	assert.Contains(t, string(out), `"auth_user":"dev-1"`)
	assert.Nil(t, RedactDocument(nil))
}

// TestSecretLookingFieldsAreReviewed fails when a field whose JSON name looks like a secret is added to Config:
// decide whether Redacted must clear it, then add it here.
func TestSecretLookingFieldsAreReviewed(t *testing.T) {
	reviewed := []string{
		"client.auth",                  // cleared
		"client.auth_pass",             // cleared
		"client.auth_user",             // the credential id, not a secret
		"client.tunnels.auth_password", // cleared
		"client.tunnels.auth_user",     // not a secret
		"client.tunnels.host_header",   // not a secret
		"connection.headers",           // values cleared
		"connection.http_headers",      // values cleared
		"doors.entry.exit_key",         // a device key's fingerprint, public
		"doors.entry.exit_keys",        // device keys' fingerprints, public
		"doors.exit.entry_keys",        // device keys' fingerprints, public
		"storage.google_credentials",   // the path of a key file, never its contents
	}
	secretish := regexp.MustCompile(`(?i)auth|pass|secret|token|key|cred|header|cookie`)
	var found []string
	var walk func(prefix string, t reflect.Type)
	walk = func(prefix string, t reflect.Type) {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || t.PkgPath() == "net/url" || t.PkgPath() == "regexp" {
			return
		}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if name == "-" || !f.IsExported() {
				continue
			}
			if name == "" {
				name = f.Name
			}
			path := name
			if prefix != "" {
				path = prefix + "." + name
			}
			if secretish.MatchString(name) {
				found = append(found, path)
			}
			walk(path, f.Type)
		}
	}
	walk("", reflect.TypeOf(Config{}))
	sort.Strings(found)
	sort.Strings(reviewed)
	assert.Equal(t, reviewed, found)
}
