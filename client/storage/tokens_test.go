package storage

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/storage"
)

func sealedPut(t *testing.T, tm *testManager, put storage.Put, s storage.Secrets) storage.Put {
	t.Helper()
	b, err := Seal(tm.key.Public(), s)
	require.NoError(t, err)
	put.Sealed = b
	return put
}

func TestTokenSourceRefreshAndRequests(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	tm.Connected(tm.conn, storage.Version)
	key := storage.TokenKey("loc1", true)
	ts := tokenSource{s: tm.secrets, key: key}

	// none yet: it asks (start) and waits for a put with one
	got := make(chan string, 1)
	go func() {
		tok, err := ts.Token(context.Background())
		assert.NoError(t, err)
		got <- tok
	}()
	require.Eventually(t, func() bool { return len(tm.conn.reasons()) == 1 }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, []string{ReasonStart}, tm.conn.reasons())
	put := storage.Put{Locations: []storage.Location{testLocation()}, Copies: []storage.Copy{testCopy("c1", t.TempDir())}}
	tm.Put(sealedPut(t, tm, put, storage.Secrets{Tokens: map[string]storage.Token{
		key: {AccessToken: "tok-1", Expires: tm.clock.Now().Add(time.Hour)}}}))
	select {
	case tok := <-got:
		assert.Equal(t, "tok-1", tok)
	case <-time.After(5 * time.Second):
		t.Fatal("no token")
	}

	// 10 minutes before expiry it asks for a new one, still serving the old one
	tm.clock.Advance(51 * time.Minute)
	tok, err := ts.Token(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "tok-1", tok)
	assert.Equal(t, []string{ReasonStart, ReasonExpiring}, tm.conn.reasons())
	tok, _ = ts.Token(context.Background())
	assert.Equal(t, "tok-1", tok)
	assert.Len(t, tm.conn.reasons(), 2, "at most once a minute")

	// an older put's token doesn't replace a newer one; a put without secrets changes nothing
	tm.secrets.merge(storage.Secrets{Tokens: map[string]storage.Token{key: {AccessToken: "old", Expires: tm.clock.Now()}}}, false)
	tm.Put(put)
	tok, _ = ts.Token(context.Background())
	assert.Equal(t, "tok-1", tok)

	// past expiry (less than a minute left) it isn't served
	tm.clock.Advance(9 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = ts.Token(ctx)
	assert.ErrorIs(t, err, errNoToken)

	// Google refuses a token: it is dropped and a new one asked for
	tm.secrets.merge(storage.Secrets{Tokens: map[string]storage.Token{key: {AccessToken: "tok-2", Expires: tm.clock.Now().Add(time.Hour)}}}, true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer tok-2" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	hc := &http.Client{Transport: rejectWatch{base: http.DefaultTransport, s: tm.secrets, key: key}}
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("Authorization", "Bearer tok-2")
	resp, err := hc.Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	_, ok := tm.secrets.token(key)
	assert.False(t, ok)
	assert.Contains(t, tm.conn.reasons(), ReasonRejected)
}

// The minute check asks for tokens that items need before they are used.
func TestTokensCheckedEveryMinute(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	tm.Connected(tm.conn, storage.Version)
	put := storage.Put{Locations: []storage.Location{testLocation()}, Copies: []storage.Copy{testCopy("c1", t.TempDir())}}
	put.Copies[0].Direction = storage.Download
	tm.Put(sealedPut(t, tm, put, storage.Secrets{Tokens: map[string]storage.Token{
		storage.TokenKey("loc1", false): {AccessToken: "ro", Expires: tm.clock.Now().Add(15 * time.Minute)},
		storage.TokenKey("loc9", true):  {AccessToken: "unused", Expires: tm.clock.Now().Add(time.Hour)},
	}}))
	_, ok := tm.secrets.token(storage.TokenKey("loc9", true))
	assert.False(t, ok, "tokens no item uses are dropped")
	e := waitEngine(t, tm)
	assert.NotNil(t, e.spec.Tokens)
	assert.Empty(t, tm.conn.reasons())
	require.Eventually(t, func() bool { return tm.clock.waiting(tokenCheckEvery) >= 1 }, 5*time.Second, time.Millisecond)
	tm.clock.Advance(6 * time.Minute)
	require.Eventually(t, func() bool { return len(tm.conn.reasons()) == 1 }, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, []string{ReasonExpiring}, tm.conn.reasons())
}

func waitEngine(t *testing.T, tm *testManager) *fakeEngine {
	t.Helper()
	require.Eventually(t, func() bool { return tm.engines.last() != nil }, 5*time.Second, 5*time.Millisecond)
	return tm.engines.last()
}

// Full → no longer full: the server mints a fresh token on every put. The token of the newest put is used at once,
// even when it expires no later than the one held (a read-only token minted while the location was full); a put that
// is older than the newest one applied never replaces a token.
func TestNewestPutTokenReplaces(t *testing.T) {
	tm := newTestManager(t, clientconfig.StorageConfig{Enabled: true}, nil)
	tm.Connected(tm.conn, storage.Version)
	key := storage.TokenKey("loc1", true)
	ts := tokenSource{s: tm.secrets, key: key}
	put := storage.Put{Locations: []storage.Location{testLocation()}, Copies: []storage.Copy{testCopy("c1", t.TempDir())}}
	now := tm.clock.Now()
	full := put
	full.Locations = []storage.Location{testLocation()}
	full.Locations[0].Full = true
	tm.Put(sealedPut(t, tm, full, storage.Secrets{Tokens: map[string]storage.Token{
		key: {AccessToken: "read-only", Expires: now.Add(time.Hour)}}}))
	tok, err := ts.Token(context.Background())
	require.NoError(t, err)
	require.Equal(t, "read-only", tok)

	for i, exp := range []time.Duration{time.Hour, 50 * time.Minute} {
		w := "write-" + string(rune('1'+i))
		tm.Put(sealedPut(t, tm, put, storage.Secrets{Tokens: map[string]storage.Token{key: {AccessToken: w, Expires: now.Add(exp)}}}))
		tok, err = ts.Token(context.Background())
		require.NoError(t, err)
		assert.Equal(t, w, tok, "the newest put's token is used at once (expiry %s)", exp)
	}

	// a put that started before the newest one applied but ends after it doesn't replace the newer token
	late := tm.NextPutSeq()
	tm.Put(sealedPut(t, tm, put, storage.Secrets{Tokens: map[string]storage.Token{key: {AccessToken: "write-3", Expires: now.Add(40 * time.Minute)}}}))
	tm.PutSeq(late, tm.conn, sealedPut(t, tm, full, storage.Secrets{Tokens: map[string]storage.Token{
		key: {AccessToken: "stale", Expires: now.Add(2 * time.Hour)}}}))
	tok, err = ts.Token(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "write-3", tok, "an older put's token never wins")
}
