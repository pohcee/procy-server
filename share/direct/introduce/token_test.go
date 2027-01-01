package introduce

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func sign(t *testing.T, key ed25519.PrivateKey, head, claims map[string]any) string {
	t.Helper()
	enc := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	s := enc(head) + "." + enc(claims)
	return s + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(s)))
}

func TestVerify(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	pub2, key2, _ := ed25519.GenerateKey(nil)
	_, other, _ := ed25519.GenerateKey(nil)
	enc := base64.RawURLEncoding.EncodeToString
	keys, err := ParseKeys(map[string]string{"a": enc(pub), "b": enc(pub2)})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	const fp = "AB:CD"
	head := func(kid string) map[string]any { return map[string]any{"alg": "EdDSA", "kid": kid} }
	claims := func(change ...any) map[string]any {
		c := map[string]any{"aud": Audience, "device": "dev1", "fp": fp, "exp": now.Unix() + 60, "sub": "x"}
		for i := 0; i < len(change); i += 2 {
			c[change[i].(string)] = change[i+1]
		}
		return c
	}
	for name, tc := range map[string]struct {
		token string
		ok    bool
	}{
		"good":           {sign(t, key, head("a"), claims()), true},
		"the second key": {sign(t, key2, head("b"), claims()), true},
		"clock behind":   {sign(t, key, head("a"), claims("exp", now.Unix()-59)), true},
		"expired":        {sign(t, key, head("a"), claims("exp", now.Unix()-61)), false},
		"no exp":         {sign(t, key, head("a"), claims("exp", nil)), false},
		"too long":       {sign(t, key, head("a"), claims("exp", now.Unix()+361)), false},
		"wrong kid":      {sign(t, key, head("b"), claims()), false},
		"unknown kid":    {sign(t, key, head("c"), claims()), false},
		"other key":      {sign(t, other, head("a"), claims()), false},
		"other audience": {sign(t, key, head("a"), claims("aud", "api")), false},
		"other browser":  {sign(t, key, head("a"), claims("fp", "AB:CE")), false},
		"no browser":     {sign(t, key, head("a"), claims("fp", "")), false},
		"as in SDP":      {sign(t, key, head("a"), claims("fp", "sha-256 ab:cd")), true},
		"direct only":    {sign(t, key, head("a"), claims("path", "direct")), true},
		"direct first":   {sign(t, key, head("a"), claims("path", "direct_first")), true},
		"through Procy":  {sign(t, key, head("a"), claims("path", "relay")), true},
		"another path":   {sign(t, key, head("a"), claims("path", "sideways")), false},
		"no device":      {sign(t, key, head("a"), claims("device", "")), false},
		"two devices":    {sign(t, key, head("a"), claims("device", []string{"dev1", "dev2"})), false},
		"alg none":       {sign(t, key, map[string]any{"alg": "none", "kid": "a"}, claims()), false},
		"crit":           {sign(t, key, map[string]any{"alg": "EdDSA", "kid": "a", "crit": []string{"x"}}, claims()), false},
		"empty":          {"", false},
		"no signature":   {strings.TrimRight(sign(t, key, head("a"), claims()), "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_"), false},
	} {
		c, err := keys.Verify(tc.token, fp, now)
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
		if err == nil && c.Device != "dev1" {
			t.Errorf("%s: device %q", name, c.Device)
		}
		if relay := name == "direct first" || name == "through Procy"; err == nil && c.Relayable() != relay {
			t.Errorf("%s: through the server: %v", name, c.Relayable())
		}
	}
	if _, err := ParseKeys(map[string]string{"a": "AAAA"}); err == nil {
		t.Error("a short key was taken")
	}
}
