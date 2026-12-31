package direct

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// Audience is the "aud" of tokens for direct connections. They are good for nothing else.
	Audience = "procy-direct"
	// PathDirect is the "path" of tokens that allow only connections without a relay.
	PathDirect = "direct"
	// MaxTokenLife is the furthest that a token's "exp" may be away.
	MaxTokenLife = 5 * time.Minute
	// clockSkew is how far two clocks may be apart.
	clockSkew = time.Minute
)

// Keys are the public keys of whoever signs tokens, by key ID ("kid"). With two, a key can be changed without a break.
type Keys map[string]ed25519.PublicKey

// ParseKeys takes the 32 bytes of each key in unpadded base64url, as "x" in a JWK.
func ParseKeys(in map[string]string) (Keys, error) {
	out := Keys{}
	for kid, x := range in {
		b, err := base64.RawURLEncoding.DecodeString(x)
		if err != nil || len(b) != ed25519.PublicKeySize || kid == "" {
			return nil, fmt.Errorf("key %q isn't the 32 bytes of an Ed25519 public key in base64url", kid)
		}
		out[kid] = b
	}
	return out, nil
}

// Claims are what this package reads of a token. It may have others, for the program on the device.
type Claims struct {
	Audience string `json:"aud"`
	// Device is the ID of the one device that the token is for.
	Device string `json:"device"`
	// Fingerprint is that of the browser's key, "AB:CD:…".
	Fingerprint string `json:"fp"`
	Expires     int64  `json:"exp"`
	// Path is how the two may be connected. PathDirect, the only one yet, is also meant without it.
	Path string `json:"path"`
}

var b64 = base64.RawURLEncoding.Strict()

// Verify checks a token (a JWT signed with Ed25519, "alg": "EdDSA") for the browser with the fingerprint. The device it
// is for is in the Claims, for the caller to use or to compare: nothing else names one.
func (k Keys) Verify(token, fingerprint string, now time.Time) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("this isn't a signed token")
	}
	var head struct {
		Alg  string `json:"alg"`
		Kid  string `json:"kid"`
		Crit any    `json:"crit"`
	}
	var c Claims
	sig, err := b64.DecodeString(parts[2])
	if err != nil || decodePart(parts[0], &head) != nil || decodePart(parts[1], &c) != nil {
		return nil, errors.New("the token can't be read")
	}
	key, ok := k[head.Kid]
	if head.Alg != "EdDSA" || head.Crit != nil || !ok || !ed25519.Verify(key, []byte(parts[0]+"."+parts[1]), sig) {
		return nil, errors.New("the token isn't signed with a known key")
	}
	switch exp := time.Unix(c.Expires, 0); {
	case c.Audience != Audience:
		return nil, errors.New("the token is for something else")
	case c.Device == "":
		return nil, errors.New("the token names no device")
	case c.Fingerprint == "" || NormalFingerprint(c.Fingerprint) != NormalFingerprint(fingerprint):
		return nil, errors.New("the token is for another browser")
	case c.Path != "" && c.Path != PathDirect:
		return nil, errors.New("the token allows a kind of connection that this version doesn't have")
	case now.After(exp.Add(clockSkew)):
		return nil, errors.New("the token has expired")
	case exp.After(now.Add(MaxTokenLife + clockSkew)):
		return nil, errors.New("the token is good for too long")
	}
	return &c, nil
}

func decodePart(s string, v any) error {
	b, err := b64.DecodeString(s)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
