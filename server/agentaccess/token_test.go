package agentaccess_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	aa "github.com/pohcee/procy-server/server/agentaccess"
	"github.com/pohcee/procy-server/share/tenant"
)

func TestTokens(t *testing.T) {
	// tenant ids whose base64url has "_" and "-" too
	for _, tid := range []tenant.ID{"default", "a", "org-with?>~ chars", tenant.ID(strings.Repeat("x", 63))} {
		raw, id, hash, err := aa.NewToken(tid)
		require.NoError(t, err)
		p, err := aa.ParseToken(raw)
		require.NoError(t, err, raw)
		assert.Equal(t, tid, p.Tenant)
		assert.Equal(t, id, p.ID)
		assert.True(t, aa.SecretMatches(p.Secret, hash))
		assert.False(t, aa.SecretMatches(p.Secret+"x", hash))
		got, ok := aa.TokenTenant(raw)
		assert.True(t, ok)
		assert.Equal(t, tid, got)
	}
	a, _, _, _ := aa.NewToken("a")
	b, _, _, _ := aa.NewToken("a")
	assert.NotEqual(t, a, b)
	for _, bad := range []string{"", "pmcp_", "pmcp_YQ_short_secret", "Bearer x", "pmcp_!!_abcdefghijkl_" + strings.Repeat("s", 43),
		"pmcp_YQ_abcdefghijkl_" + strings.Repeat("s", 600)} {
		_, err := aa.ParseToken(bad)
		assert.Error(t, err, bad)
	}
}
