package introduce

import (
	"crypto/ed25519"
	"encoding/base64"
	"testing"
	"time"
)

func TestVerifyManage(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	keys, err := ParseKeys(map[string]string{"a": base64.RawURLEncoding.EncodeToString(pub)})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	for name, tc := range map[string]struct {
		claim string
		value any
		act   string
		ok    bool
	}{
		"good":                     {"", nil, ActWrite, true},
		"a write token may read":   {"", nil, ActRead, true},
		"a read token can't write": {"act", ActRead, ActWrite, false},
		"nor change keys":          {"act", ActWrite, ActKeys, false},
		"another device":           {"device", "dev2", ActWrite, false},
		"another application":      {"iss", "other", ActWrite, false},
		"a token for browsers":     {"aud", Audience, ActWrite, false},
		"expired":                  {"exp", now.Unix() - 61, ActWrite, false},
		"good for too long":        {"exp", now.Unix() + 361, ActWrite, false},
	} {
		c := map[string]any{"aud": ManageAudience, "iss": "app", "device": "dev1", "act": ActWrite, "exp": now.Unix() + 60}
		if tc.claim != "" {
			c[tc.claim] = tc.value
		}
		_, err := keys.VerifyManage(sign(t, key, map[string]any{"alg": "EdDSA", "kid": "a"}, c), "app", "dev1", tc.act, now)
		if (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	// and the other way round: it lets no browser in
	c := map[string]any{"aud": ManageAudience, "iss": "app", "device": "dev1", "act": ActWrite, "exp": now.Unix() + 60, "fp": "AB:CD"}
	if _, err := keys.Verify(sign(t, key, map[string]any{"alg": "EdDSA", "kid": "a"}, c), "AB:CD", now); err == nil {
		t.Error("taken as a browser's token")
	}
}
