// Package directconn keeps each organization's setting for direct connections (share/direct): the public keys that its
// applications sign tokens with, and the web pages that may ask. Without keys nobody is introduced to its devices.
package directconn

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/pohcee/procy-server/share/direct/introduce"
)

const (
	// MaxKeys leaves room for two applications that change their keys.
	MaxKeys    = 4
	MaxOrigins = 50
	maxKeyID   = 100
	maxOrigin  = 300
)

// Key is a public key by its ID ("kid" in a token): the 32 bytes of an Ed25519 key in base64url.
type Key struct {
	ID  string `json:"id"`
	Key string `json:"key"`
}

// Setting is an organization's.
type Setting struct {
	Keys []Key `json:"keys"`
	// Origins are the web pages that may ask, as "https://app.example.com".
	Origins []string `json:"origins"`
	// ProcyPath is how people's connections with procy go unless a command says otherwise: session.PathRelay ("" too),
	// session.PathDirectFirst or session.PathDirect.
	ProcyPath string `json:"procy_path"`
	// Applications set up their tunnels themselves. Only their own requests change them (WithApplication).
	Applications []Application `json:"applications,omitempty"`
	UpdatedAt    time.Time     `json:"-"`
	UpdatedBy    string        `json:"-"`
}

// Store keeps the settings, each in the organization of ctx.
type Store interface {
	// Get returns the setting; an empty one when nothing was set.
	Get(ctx context.Context) (Setting, error)
	// Set replaces it all, as Normalize or WithApplication returned it.
	Set(ctx context.Context, s Setting, by string) (Setting, error)
	DeviceStore
}

// Normalize checks keys and origins and writes them as they are kept. Applications stay as they are.
func Normalize(s Setting) (Setting, error) {
	out, err := normalKeysAndOrigins(s.Keys, s.Origins)
	if err != nil {
		return out, err
	}
	out.Applications = s.Applications
	for _, a := range s.Applications {
		for _, k := range a.Keys {
			if slices.ContainsFunc(out.Keys, func(o Key) bool { return o.ID == k.ID }) {
				return out, fmt.Errorf("the application %s has a key with the ID %q", a.Name, k.ID)
			}
		}
	}
	out.ProcyPath, err = NormalPath(s.ProcyPath)
	return out, err
}

func normalKeysAndOrigins(keys []Key, origins []string) (Setting, error) {
	s := Setting{Keys: keys, Origins: origins}
	out := Setting{Keys: []Key{}, Origins: []string{}}
	if len(s.Keys) > MaxKeys {
		return out, fmt.Errorf("at most %d keys", MaxKeys)
	}
	if len(s.Origins) > MaxOrigins {
		return out, fmt.Errorf("at most %d origins", MaxOrigins)
	}
	ids := map[string]bool{}
	for _, k := range s.Keys {
		k.ID, k.Key = strings.TrimSpace(k.ID), strings.TrimSpace(k.Key)
		if k.ID == "" || len(k.ID) > maxKeyID || ids[k.ID] {
			return out, fmt.Errorf("every key needs an id of its own, with at most %d characters", maxKeyID)
		}
		if _, err := introduce.ParseKeys(map[string]string{k.ID: k.Key}); err != nil {
			return out, err
		}
		ids[k.ID] = true
		out.Keys = append(out.Keys, k)
	}
	seen := map[string]bool{}
	for _, o := range s.Origins {
		n, err := origin(o)
		if err != nil {
			return out, err
		}
		if !seen[n] {
			seen[n] = true
			out.Origins = append(out.Origins, n)
		}
	}
	return out, nil
}

func origin(s string) (string, error) {
	s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "/"))
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || strings.Contains(u.Host, "*") ||
		s != u.Scheme+"://"+u.Host || len(s) > maxOrigin {
		return "", fmt.Errorf("%q isn't an origin such as https://app.example.com", s)
	}
	// browsers leave the scheme's own port out
	if p := u.Port(); (u.Scheme == "https" && p == "443") || (u.Scheme == "http" && p == "80") {
		s = strings.TrimSuffix(s, ":"+p)
	}
	return s, nil
}

// Allows says whether pages of the origin may ask.
func (s Setting) Allows(origin string) bool {
	origin = strings.ToLower(origin)
	return slices.Contains(s.Origins, origin) || slices.ContainsFunc(s.Applications, func(a Application) bool {
		return a.Enabled && slices.Contains(a.Origins, origin)
	})
}
