package bearer

import (
	"context"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/session"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

const testSecret = "test-secret-0123456789abcdef"

// memSessions is a minimal in-memory session store with sequential IDs, like the SQLite one.
type memSessions struct {
	next     int64
	sessions map[int64]session.APISession
}

func (m *memSessions) Save(_ context.Context, s session.APISession) (int64, error) {
	if m.sessions == nil {
		m.sessions = map[int64]session.APISession{}
	}
	if s.SessionID == 0 {
		m.next++
		s.SessionID = m.next
	}
	m.sessions[s.SessionID] = s
	return s.SessionID, nil
}

func (m *memSessions) Get(_ context.Context, id int64) (bool, session.APISession, error) {
	s, ok := m.sessions[id]
	return ok, s, nil
}

func defaultCtx() context.Context { return tenant.WithID(context.Background(), tenant.Default) }

var testLog = logger.NewLogger("bearer-test", logger.LogOutput{}, logger.LogLevelError)

func validate(t *testing.T, store *memSessions, token string) bool {
	t.Helper()
	tokCtx, err := ParseToken(token, testSecret)
	if err != nil {
		return false
	}
	valid, _, err := ValidateBearerToken(defaultCtx(), tokCtx, "/api/v1/me", "GET", store, testLog)
	require.NoError(t, err)
	return valid
}

func TestValidTokenIsAccepted(t *testing.T) {
	store := &memSessions{}
	token, err := CreateAuthToken(defaultCtx(), store, testSecret, time.Hour, "alice", nil, "test", "127.0.0.1")
	require.NoError(t, err)
	assert.True(t, validate(t, store, token))
}

func TestTokenIsRejectedWhenSessionBelongsToAnotherUser(t *testing.T) {
	store := &memSessions{}
	_, err := CreateAuthToken(defaultCtx(), store, testSecret, time.Hour, "alice", nil, "test", "127.0.0.1")
	require.NoError(t, err)

	// A token naming "admin" but pointing at alice's session (ID 1) must not be accepted.
	forged := jwt.NewWithClaims(jwt.SigningMethodHS256, AppTokenClaims{Username: "admin", SessionID: 1})
	token, err := forged.SignedString([]byte(testSecret))
	require.NoError(t, err)

	assert.False(t, validate(t, store, token))
}

func TestTokenSignedWithAnotherAlgorithmIsRejected(t *testing.T) {
	store := &memSessions{}
	_, err := CreateAuthToken(defaultCtx(), store, testSecret, time.Hour, "alice", nil, "test", "127.0.0.1")
	require.NoError(t, err)

	other := jwt.NewWithClaims(jwt.SigningMethodHS512, AppTokenClaims{Username: "alice", SessionID: 1})
	token, err := other.SignedString([]byte(testSecret))
	require.NoError(t, err)

	_, err = ParseToken(token, testSecret)
	assert.Error(t, err, "only HS256 and HS384 tokens are issued, so only those may be accepted")
}

// A session of a provider other than the first is signed with HS384, which servers of the previous release refuse
// (they accept HS256 only); this server accepts both.
func TestLaterFormIsRefusedByEarlierServers(t *testing.T) {
	store := &memSessions{}
	token, err := CreateAuthToken(WithLaterForm(defaultCtx()), store, testSecret, time.Hour, "alice", nil, "test", "127.0.0.1")
	require.NoError(t, err)
	assert.True(t, validate(t, store, token))
	parsed, err := ParseToken(token, testSecret)
	require.NoError(t, err)
	assert.Equal(t, "HS384", parsed.JwtToken.Method.Alg())
	_, err = jwt.ParseWithClaims(token, &AppTokenClaims{}, func(*jwt.Token) (any, error) { return []byte(testSecret), nil },
		jwt.WithValidMethods([]string{"HS256"}))
	assert.Error(t, err, "the check of the previous release")

	plain, err := CreateAuthToken(defaultCtx(), store, testSecret, time.Hour, "alice", nil, "test", "127.0.0.1")
	require.NoError(t, err)
	parsed, err = ParseToken(plain, testSecret)
	require.NoError(t, err)
	assert.Equal(t, "HS256", parsed.JwtToken.Method.Alg(), "everything else as before")
}

// The later form keeps the Web claim.
func TestLaterFormKeepsWeb(t *testing.T) {
	store := &memSessions{}
	token, err := CreateAuthToken(WithWeb(WithLaterForm(defaultCtx())), store, testSecret, time.Hour, "alice", nil, "test", "127.0.0.1")
	require.NoError(t, err)
	parsed, err := ParseToken(token, testSecret)
	require.NoError(t, err)
	assert.Equal(t, "HS384", parsed.JwtToken.Method.Alg())
	assert.True(t, parsed.AppClaims.Web)
}
