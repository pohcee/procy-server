package storage

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/pohcee/procy-server/share/storage"
)

// Secret requests (storage.NeedSecrets.Reason).
const (
	ReasonStart    = "start"    // a secret that an item needs is missing
	ReasonExpiring = "expiring" // a token expires within TokenRefreshBefore
	ReasonRejected = "rejected" // Google refused a token (401)
)

// TokenRefreshBefore is how long before a token's expiry the client asks for a new one. The server sends new
// tokens every 30 minutes anyway; this covers a missed one.
const TokenRefreshBefore = 10 * time.Minute

// tokenMargin: a token with less left than this isn't handed out.
const tokenMargin = time.Minute

// TokenSource is gcs.TokenSource: a bearer token for Google.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
}

// secrets are the latest secrets the server sent, in memory only.
type secrets struct {
	mu      sync.Mutex
	tokens  map[string]storage.Token
	shares  map[string]string
	changed chan struct{} // closed and replaced on every change
	now     func() time.Time
	need    func(reason string) // asks the server for secrets; rate-limited by the caller
}

func newSecrets(now func() time.Time, need func(string)) *secrets {
	return &secrets{tokens: map[string]storage.Token{}, shares: map[string]string{}, changed: make(chan struct{}), now: now, need: need}
}

// merge takes what s has. newest: in comes from the newest put so far; its tokens and passwords replace the ones
// held, whatever they expire: the server mints a fresh token for every put, and what a token may do can change between
// puts (a read-only token while the location is full, a write token once it isn't), so the newest put's token is the
// one to use, at once. A put older than the newest one applied (its check ended late) only fills a token that is
// missing: it never replaces a newer one. A put without secrets (from a server process that can't make them) changes
// nothing.
func (s *secrets) merge(in storage.Secrets, newest bool) (changedTokens []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, t := range in.Tokens {
		if old, ok := s.tokens[k]; !ok || newest {
			if old.AccessToken != t.AccessToken {
				changedTokens = append(changedTokens, k)
			}
			s.tokens[k] = t
		}
	}
	for k, p := range in.Shares {
		if newest {
			s.shares[k] = p
		}
	}
	close(s.changed)
	s.changed = make(chan struct{})
	return changedTokens
}

// forget drops what no item uses any more.
func (s *secrets) forget(tokens map[string]bool, shares map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.tokens {
		if !tokens[k] {
			delete(s.tokens, k)
		}
	}
	for k := range s.shares {
		if !shares[k] {
			delete(s.shares, k)
		}
	}
}

func (s *secrets) token(key string) (storage.Token, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tokens[key]
	return t, ok
}

func (s *secrets) share(id string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.shares[id]
	return p, ok
}

// wait returns a channel closed at the next change.
func (s *secrets) wait() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

// reject drops a token that Google refused, if it is still the one of key, and asks for a new one.
func (s *secrets) reject(key, token string) {
	s.mu.Lock()
	t, ok := s.tokens[key]
	if ok && (token == "" || t.AccessToken == token) {
		delete(s.tokens, key)
	}
	s.mu.Unlock()
	s.need(ReasonRejected)
}

// check asks for keys that are missing or expire soon; it returns whether every key has a usable token.
func (s *secrets) check(keys []string) bool {
	s.mu.Lock()
	reason := ""
	for _, k := range keys {
		t, ok := s.tokens[k]
		switch {
		case !ok:
			reason = ReasonStart
		case t.Expires.Sub(s.now()) < TokenRefreshBefore && reason == "":
			reason = ReasonExpiring
		}
	}
	s.mu.Unlock()
	if reason != "" {
		s.need(reason)
	}
	return reason != ReasonStart
}

// errNoToken is what a token source returns when it has none and ctx ends first.
var errNoToken = errors.New("waiting for a token from Procy")

// tokenSource serves the latest token of one key (TokenKey).
type tokenSource struct {
	s   *secrets
	key string
}

func (t tokenSource) Token(ctx context.Context) (string, error) {
	for {
		wait := t.s.wait()
		if tok, ok := t.s.token(t.key); ok {
			left := tok.Expires.Sub(t.s.now())
			if left < TokenRefreshBefore {
				t.s.need(ReasonExpiring)
			}
			if left > tokenMargin {
				return tok.AccessToken, nil
			}
		} else {
			t.s.need(ReasonStart)
		}
		select {
		case <-wait:
		case <-ctx.Done():
			return "", errors.Join(errNoToken, ctx.Err())
		case <-time.After(30 * time.Second): // the clock may have moved past an expiry
		}
	}
}

// rejectWatch tells the secrets when Google answers 401 to a token of key.
type rejectWatch struct {
	base http.RoundTripper
	s    *secrets
	key  string
}

func (r rejectWatch) RoundTrip(req *http.Request) (*http.Response, error) {
	auth := req.Header.Get("Authorization")
	resp, err := r.base.RoundTrip(req)
	if err == nil && resp.StatusCode == http.StatusUnauthorized && len(auth) > 7 {
		r.s.reject(r.key, auth[7:])
	}
	return resp, err
}
