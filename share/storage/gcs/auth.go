// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package gcs

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Token endpoints. Tests point them at a fake (gcstest.Fake.UseForAuth); nothing else should change them.
var (
	// OAuthTokenURL is Google's OAuth2 token endpoint. A key's token_uri must be it or another Google endpoint.
	OAuthTokenURL = "https://oauth2.googleapis.com/token" //nolint:gosec // an address, not a credential
	// STSURL is Google's Security Token Service, for Downscope.
	STSURL = "https://sts.googleapis.com/v1/token"
)

// googleTokenURLs are the token endpoints Google has written in keys.
var googleTokenURLs = []string{
	"https://oauth2.googleapis.com/token",
	"https://accounts.google.com/o/oauth2/token",
	"https://www.googleapis.com/oauth2/v4/token",
}

// ScopeCloudPlatform is the OAuth scope a source token of Downscope must have.
const ScopeCloudPlatform = "https://www.googleapis.com/auth/cloud-platform"

// renewBefore: cached tokens are renewed this long before they expire.
const renewBefore = 5 * time.Minute

var authHTTP = &http.Client{Timeout: 30 * time.Second}

// cached keeps a token until renewBefore its expiry.
type cached struct {
	fetch func(ctx context.Context) (string, time.Time, error)
	now   func() time.Time

	mu      sync.Mutex
	token   string
	expires time.Time
}

func (c *cached) Token(ctx context.Context) (string, error) {
	now := time.Now
	if c.now != nil {
		now = c.now
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && now().Before(c.expires.Add(-renewBefore)) {
		return c.token, nil
	}
	tok, exp, err := c.fetch(ctx)
	if err != nil {
		return "", err
	}
	c.token, c.expires = tok, exp
	return tok, nil
}

// tokenAnswer is an OAuth2 token endpoint's answer.
type tokenAnswer struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int64  `json:"expires_in"`
	TokenType   string `json:"token_type"`
	// errors
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

// postToken sends a form to a token endpoint. Its errors are *Error (Op "token") for answers other than 200.
func postToken(ctx context.Context, hc *http.Client, op, endpoint string, form url.Values,
	now func() time.Time,
) (string, time.Time, error) {
	if hc == nil {
		hc = authHTTP
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", time.Time{}, final(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := hc.Do(req)
	if err != nil {
		return "", time.Time{}, err
	}
	defer resp.Body.Close()
	var a tokenAnswer
	derr := decodeJSON(resp.Body, 64<<10, &a)
	if resp.StatusCode != http.StatusOK {
		msg := http.StatusText(resp.StatusCode)
		if derr == nil && a.Error != "" {
			msg = clip(a.Error+": "+a.ErrorDescription, 300)
		}
		return "", time.Time{}, &Error{Op: op, Status: resp.StatusCode, Message: msg}
	}
	if derr != nil {
		return "", time.Time{}, derr
	}
	if a.AccessToken == "" {
		return "", time.Time{}, fmt.Errorf("gcs: %s: %w: no access_token", op, errDecode)
	}
	exp := time.Time{}
	if a.ExpiresIn > 0 {
		exp = now().Add(time.Duration(a.ExpiresIn) * time.Second)
	}
	return a.AccessToken, exp, nil
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// --- the metadata server of a Google Cloud machine

// MetadataToken returns the access token of the machine's default service account from the metadata server
// ($GCE_METADATA_HOST, else 169.254.169.254), kept until 5 minutes before it expires. Off a Google machine its
// Token fails quickly with an explanation and is not retried.
func MetadataToken() TokenSource {
	m := &metadataSource{}
	return &cached{fetch: m.fetch}
}

type metadataSource struct {
	mu       sync.Mutex
	answered bool // the server answered once: later failures are passing
}

var metadataHTTP = &http.Client{
	Transport: &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
		ResponseHeaderTimeout: 10 * time.Second,
		Proxy:                 nil, // never through a proxy
	},
	Timeout: 15 * time.Second,
}

func (m *metadataSource) fetch(ctx context.Context) (string, time.Time, error) {
	host := os.Getenv("GCE_METADATA_HOST")
	if host == "" {
		host = "169.254.169.254"
	}
	u := "http://" + host + "/computeMetadata/v1/instance/service-accounts/default/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil) //nolint:gosec // the metadata server, by the standard variable
	if err != nil {
		return "", time.Time{}, final(err)
	}
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := metadataHTTP.Do(req) //nolint:gosec // as above
	m.mu.Lock()
	answered := m.answered
	if err == nil {
		m.answered = true
	}
	m.mu.Unlock()
	if err != nil {
		err = fmt.Errorf("no Google credentials: set a key file, or run on a Google Cloud machine with a service"+
			" account (metadata server: %w)", err)
		if !answered && ctx.Err() == nil {
			return "", time.Time{}, final(err)
		}
		return "", time.Time{}, err
	}
	defer resp.Body.Close()
	var a tokenAnswer
	derr := decodeJSON(resp.Body, 64<<10, &a)
	if resp.StatusCode != http.StatusOK {
		return "", time.Time{}, &Error{Op: "metadata token", Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode)}
	}
	if derr != nil || a.AccessToken == "" {
		return "", time.Time{}, fmt.Errorf("gcs: metadata token: %w", errDecode)
	}
	return a.AccessToken, time.Now().Add(time.Duration(a.ExpiresIn) * time.Second), nil
}

// --- service-account keys

type keyFile struct {
	Type         string `json:"type"`
	ClientEmail  string `json:"client_email"`
	PrivateKey   string `json:"private_key"`
	PrivateKeyID string `json:"private_key_id"`
	TokenURI     string `json:"token_uri"`
	// authorized_user
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RefreshToken string `json:"refresh_token"`
}

// tokenURI checks a key's token endpoint: Google's (or OAuthTokenURL); a key can't send a signed request elsewhere.
func tokenURI(s string) (string, error) {
	if s == "" {
		return OAuthTokenURL, nil
	}
	if s == OAuthTokenURL {
		return s, nil
	}
	for _, g := range googleTokenURLs {
		if s == g {
			return s, nil
		}
	}
	return "", fmt.Errorf("gcs: the key's token_uri %q is not a Google token endpoint", s)
}

// ServiceAccountKey returns tokens of a service account from its JSON key (as the Google Cloud console downloads
// it), by the JWT-bearer grant (RS256) with scope; each is kept until 5 minutes before it expires (after 1 hour).
func ServiceAccountKey(key []byte, scope string) (TokenSource, error) {
	var k keyFile
	if err := json.Unmarshal(key, &k); err != nil {
		return nil, errors.New("gcs: the service account key is not JSON")
	}
	return serviceAccount(k, scope)
}

func serviceAccount(k keyFile, scope string) (TokenSource, error) {
	if k.Type != "service_account" {
		return nil, fmt.Errorf("gcs: the key is of type %q, service_account expected", k.Type)
	}
	if k.ClientEmail == "" || k.PrivateKey == "" {
		return nil, errors.New("gcs: the service account key has no client_email or private_key")
	}
	if scope == "" {
		scope = ScopeReadWrite
	}
	aud, err := tokenURI(k.TokenURI)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode([]byte(k.PrivateKey))
	if block == nil {
		return nil, errors.New("gcs: the service account key's private_key is not PEM")
	}
	var priv *rsa.PrivateKey
	if pk, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		var ok bool
		if priv, ok = pk.(*rsa.PrivateKey); !ok {
			return nil, errors.New("gcs: the service account key is not an RSA key")
		}
	} else if priv, err = x509.ParsePKCS1PrivateKey(block.Bytes); err != nil {
		return nil, errors.New("gcs: the service account key's private_key can't be read")
	}
	s := &cached{}
	s.fetch = func(ctx context.Context) (string, time.Time, error) {
		now := time.Now
		if s.now != nil {
			now = s.now
		}
		jwt, err := signJWT(priv, k.PrivateKeyID, map[string]any{
			"iss": k.ClientEmail, "scope": scope, "aud": aud,
			"iat": now().Unix(), "exp": now().Add(time.Hour).Unix(),
		})
		if err != nil {
			return "", time.Time{}, final(err)
		}
		tok, exp, err := postToken(ctx, nil, "token", aud, url.Values{
			"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {jwt}}, now)
		if err == nil && exp.IsZero() {
			exp = now().Add(time.Hour)
		}
		return tok, exp, err
	}
	return s, nil
}

func signJWT(key *rsa.PrivateKey, kid string, claims map[string]any) (string, error) {
	h := map[string]string{"alg": "RS256", "typ": "JWT"}
	if kid != "" {
		h["kid"] = kid
	}
	hb, err := json.Marshal(h)
	if err != nil {
		return "", err
	}
	cb, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	signing := enc.EncodeToString(hb) + "." + enc.EncodeToString(cb)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(nil, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signing + "." + enc.EncodeToString(sig), nil
}

// authorizedUser returns tokens of a person's refresh token (gcloud auth application-default login).
func authorizedUser(k keyFile) (TokenSource, error) {
	if k.ClientID == "" || k.ClientSecret == "" || k.RefreshToken == "" {
		return nil, errors.New("gcs: the authorized_user credentials lack client_id, client_secret or refresh_token")
	}
	endpoint, err := tokenURI(k.TokenURI)
	if err != nil {
		return nil, err
	}
	s := &cached{}
	s.fetch = func(ctx context.Context) (string, time.Time, error) {
		now := time.Now
		if s.now != nil {
			now = s.now
		}
		tok, exp, err := postToken(ctx, nil, "token", endpoint, url.Values{"grant_type": {"refresh_token"},
			"client_id": {k.ClientID}, "client_secret": {k.ClientSecret}, "refresh_token": {k.RefreshToken}}, now)
		if err == nil && exp.IsZero() {
			exp = now().Add(time.Hour)
		}
		return tok, exp, err
	}
	return s, nil
}

// credentialsFile reads a Google credentials file: service_account or authorized_user.
func credentialsFile(path string) (TokenSource, error) {
	b, err := os.ReadFile(path) //nolint:gosec // the device's own configuration
	if err != nil {
		return nil, fmt.Errorf("gcs: Google credentials: %w", err)
	}
	var k keyFile
	if err := json.Unmarshal(b, &k); err != nil {
		return nil, fmt.Errorf("gcs: Google credentials %s are not JSON", path)
	}
	switch k.Type {
	case "service_account":
		return serviceAccount(k, ScopeReadWrite)
	case "authorized_user":
		return authorizedUser(k)
	default:
		return nil, fmt.Errorf("gcs: Google credentials %s are of type %q; service_account or authorized_user"+
			" are supported", path, k.Type)
	}
}

// adcPath is where gcloud keeps application default credentials.
func adcPath() string {
	if d := os.Getenv("CLOUDSDK_CONFIG"); d != "" {
		return filepath.Join(d, "application_default_credentials.json")
	}
	if runtime.GOOS == "windows" {
		if d := os.Getenv("APPDATA"); d != "" {
			return filepath.Join(d, "gcloud", "application_default_credentials.json")
		}
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "gcloud", "application_default_credentials.json")
}

// DeviceCredentials finds the device's own Google credentials: the file at path; else the file in
// $GOOGLE_APPLICATION_CREDENTIALS; else gcloud's application_default_credentials.json ($CLOUDSDK_CONFIG, else
// ~/.config/gcloud, %APPDATA%\gcloud on Windows); else the metadata server. Files hold a service_account key or
// authorized_user credentials. A named file that can't be read is an error, not a reason to look further.
func DeviceCredentials(path string) (TokenSource, error) {
	if path != "" {
		return credentialsFile(path)
	}
	if p := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"); p != "" {
		return credentialsFile(p)
	}
	if p := adcPath(); p != "" {
		if _, err := os.Stat(p); err == nil {
			return credentialsFile(p)
		}
	}
	return MetadataToken(), nil
}

// --- downscoping

// MaxRules is the most rules a Credential Access Boundary (so DownscopeRules) may have.
const MaxRules = 10

// Rule is one rule of a downscoped token: objects whose names start with Prefix ("" = the whole bucket; else ending
// with "/"), and listings of such prefixes. Write gives roles/storage.objectUser, else roles/storage.objectViewer.
// AddOnly with Write gives roles/storage.objectCreator and objectViewer: new objects can be added and all be read, but
// none replaced or deleted. Without Write it changes nothing.
type Rule struct {
	Prefix  string
	Write   bool
	AddOnly bool
}

// Downscope exchanges the access token source (of an account with access to the bucket, made with scope
// ScopeCloudPlatform, e.g. ServiceAccountKey(key, ScopeCloudPlatform); mint it fresh, as the result lives no longer
// than it) at Google's STS for a token
// limited by a Credential Access Boundary to bucket and, when prefix is not "", to objects whose names start with
// prefix (which must end with "/") and listings of such prefixes. write=false gives roles/storage.objectViewer,
// write=true roles/storage.objectUser. expires is the token's expiry as STS says; when it doesn't (a person's
// token, whose downscoped token expires with it), 30 minutes from now, which may be too long. hc nil: a client with a 30 s timeout. Failures on 429, 5xx and broken connections are
// retried 3 times.
func Downscope(ctx context.Context, hc *http.Client, source string, bucket, prefix string, write bool) (string,
	time.Time, error,
) {
	return DownscopeRules(ctx, hc, source, bucket, []Rule{{Prefix: prefix, Write: write}})
}

// DownscopeRules is Downscope with one boundary of several rules (1 to MaxRules); the token may do what any rule
// allows. With one rule it sends exactly what Downscope sends.
func DownscopeRules(ctx context.Context, hc *http.Client, source, bucket string, rules []Rule) (string,
	time.Time, error,
) {
	if source == "" {
		return "", time.Time{}, errors.New("gcs: downscope: no source token")
	}
	opts, err := AccessBoundaryRules(bucket, rules)
	if err != nil {
		return "", time.Time{}, err
	}
	form := url.Values{
		"grant_type":           {"urn:ietf:params:oauth:grant-type:token-exchange"},
		"subject_token_type":   {"urn:ietf:params:oauth:token-type:access_token"},
		"requested_token_type": {"urn:ietf:params:oauth:token-type:access_token"},
		"subject_token":        {source},
		"options":              {opts},
	}
	var tok string
	var exp time.Time
	err = retryLoop(ctx, 3, time.Second, sleepCtx, idempotent, func(ctx context.Context, _ int) error {
		var err error
		tok, exp, err = postToken(ctx, hc, "downscope", STSURL, form, time.Now)
		return err
	})
	if err != nil {
		return "", time.Time{}, err
	}
	if exp.IsZero() {
		exp = time.Now().Add(30 * time.Minute)
	}
	return tok, exp, nil
}

// AccessBoundary returns the JSON of the Credential Access Boundary Downscope asks for.
func AccessBoundary(bucket, prefix string, write bool) (string, error) {
	return AccessBoundaryRules(bucket, []Rule{{Prefix: prefix, Write: write}})
}

// AccessBoundaryRules returns the JSON of the Credential Access Boundary DownscopeRules asks for: one access
// boundary rule per rule, in order.
func AccessBoundaryRules(bucket string, rules []Rule) (string, error) {
	if err := ValidBucket(bucket); err != nil {
		return "", err
	}
	switch {
	case len(rules) == 0:
		return "", errors.New("gcs: downscope: no rules")
	case len(rules) > MaxRules:
		return "", fmt.Errorf("gcs: downscope: %d rules; a token may have at most %d", len(rules), MaxRules)
	}
	out := make([]any, 0, len(rules))
	for _, r := range rules {
		prefix := r.Prefix
		if prefix != "" {
			if !strings.HasSuffix(prefix, "/") || ValidName(prefix) != nil ||
				strings.ContainsFunc(prefix, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
				return "", fmt.Errorf("gcs: downscope: invalid prefix %q (must end with /)", prefix)
			}
		}
		roles := []string{"inRole:roles/storage.objectViewer"}
		switch {
		case r.Write && r.AddOnly:
			roles = append(roles, "inRole:roles/storage.objectCreator")
		case r.Write:
			roles = []string{"inRole:roles/storage.objectUser"}
		}
		rule := map[string]any{
			"availablePermissions": roles,
			"availableResource":    "//storage.googleapis.com/projects/_/buckets/" + bucket,
		}
		if prefix != "" {
			p := celString(prefix)
			rule["availabilityCondition"] = map[string]string{
				"title": "procy prefix",
				"expression": "resource.name.startsWith('projects/_/buckets/" + bucket + "/objects/" + p + "') || " +
					"api.getAttribute('storage.googleapis.com/objectListPrefix', '').startsWith('" + p + "')",
			}
		}
		out = append(out, rule)
	}
	b, err := json.Marshal(map[string]any{"accessBoundary": map[string]any{"accessBoundaryRules": out}})
	return string(b), err
}

// celString escapes s for a single-quoted CEL string.
func celString(s string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s)
}
