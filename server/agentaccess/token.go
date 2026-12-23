package agentaccess

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/pohcee/procy-server/share/tenant"
)

// TokenPrefix starts every agent token: pmcp_<organization, base64url>_<token id>_<secret>.
const TokenPrefix = "pmcp_"

const tokenIDLength = 12

var b64 = base64.RawURLEncoding

// ErrBadToken: not an agent token.
var ErrBadToken = errors.New("not an agent token")

// IsToken reports whether s looks like an agent token (the tenant resolver asks before authentication).
func IsToken(s string) bool { return strings.HasPrefix(s, TokenPrefix) }

// ParsedToken is an agent token's parts.
type ParsedToken struct {
	Tenant tenant.ID
	ID     string
	Secret string
}

// ParseToken splits an agent token. It checks only the shape.
func ParseToken(s string) (ParsedToken, error) {
	if !IsToken(s) || len(s) > 512 {
		return ParsedToken{}, ErrBadToken
	}
	parts := strings.Split(strings.TrimPrefix(s, TokenPrefix), "_")
	// base64url may contain "_": the tenant is everything before the last two parts
	if len(parts) < 3 {
		return ParsedToken{}, ErrBadToken
	}
	secret, id := parts[len(parts)-1], parts[len(parts)-2]
	tid, err := b64.DecodeString(strings.Join(parts[:len(parts)-2], "_"))
	if err != nil || len(tid) == 0 || len(id) != tokenIDLength || len(secret) < 40 {
		return ParsedToken{}, ErrBadToken
	}
	return ParsedToken{Tenant: tenant.ID(tid), ID: id, Secret: secret}, nil
}

// TokenTenant returns the organization an agent token names, for the tenant resolver.
func TokenTenant(s string) (tenant.ID, bool) {
	p, err := ParseToken(s)
	if err != nil {
		return "", false
	}
	return p.Tenant, true
}

// NewToken makes a token for the organization tid; it returns the token, its id and the hash to store.
func NewToken(tid tenant.ID) (token, id, hash string, err error) {
	idBytes := make([]byte, 9)
	secret := make([]byte, 32)
	if _, err := rand.Read(idBytes); err != nil {
		return "", "", "", err
	}
	if _, err := rand.Read(secret); err != nil {
		return "", "", "", err
	}
	// the id is in "_"-separated parts: base64url without "_" and "-"
	id = strings.NewReplacer("_", "a", "-", "b").Replace(b64.EncodeToString(idBytes))
	s := b64.EncodeToString(secret)
	s = strings.NewReplacer("_", "c", "-", "d").Replace(s)
	return TokenPrefix + b64.EncodeToString([]byte(tid)) + "_" + id + "_" + s, id, HashSecret(s), nil
}

// HashSecret is what is stored of a token's secret (a random 256-bit value: a plain hash is enough).
func HashSecret(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

// SecretMatches compares a secret to a stored hash in constant time.
func SecretMatches(secret, hash string) bool {
	got := HashSecret(secret)
	return subtle.ConstantTimeCompare([]byte(got), []byte(hash)) == 1
}
