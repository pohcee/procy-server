package sharedstorage_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/sharedstorage"
	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

// TestGCSAdapter runs the Google of a server against the fake of share/storage: a key's token, a multi-rule
// downscoped token, soft-deleted objects and their restore.
func TestGCSAdapter(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	f.SetSoftDeleteDays(7)
	ctx := context.Background()
	g := sharedstorage.GCS{Endpoint: f.URL}

	src, account, exp, err := g.KeyToken(ctx, f.ServiceAccountKeyJSON())
	require.NoError(t, err)
	assert.NotEmpty(t, src)
	assert.Contains(t, account, "@", "the key's client_email")
	assert.True(t, exp.After(time.Now()))

	tok, _, err := g.Downscope(ctx, src, f.Bucket, []sharedstorage.Grant{{Prefix: "shared/", Write: false},
		{Prefix: "shared/reports/", Write: true}})
	require.NoError(t, err)
	rules, ok := f.Rules(tok)
	require.True(t, ok)
	assert.Equal(t, []gcs.Rule{{Prefix: "shared/", Write: false}, {Prefix: "shared/reports/", Write: true}}, rules)

	f.PutObject("shared/reports/q4.xlsx", []byte("data"), time.Now())
	_, obj, _ := f.Object("shared/reports/q4.xlsx")
	require.NoError(t, f.Client(t).Delete(ctx, "shared/reports/q4.xlsx", nil))
	list, err := g.ListDeleted(ctx, src, f.Bucket, "shared/")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, "shared/reports/q4.xlsx", list[0].Name)
	assert.Equal(t, obj.Generation, list[0].Generation)
	assert.False(t, list[0].DeletedAt.IsZero())

	require.NoError(t, g.Restore(ctx, src, f.Bucket, list[0].Name, list[0].Generation))
	_, _, back := f.Object("shared/reports/q4.xlsx")
	assert.True(t, back)
	require.NoError(t, g.Restore(ctx, src, f.Bucket, list[0].Name, list[0].Generation), "again: restored already")

	// a live object of the name is never replaced (ifGenerationMatch=0): ErrFileExists
	f.PutObject("shared/b.txt", []byte("v1"), time.Now())
	_, v1, _ := f.Object("shared/b.txt")
	f.PutObject("shared/b.txt", []byte("v2"), time.Now())
	assert.ErrorIs(t, g.Restore(ctx, src, f.Bucket, "shared/b.txt", v1.Generation), sharedstorage.ErrFileExists)
	data, _, _ := f.Object("shared/b.txt")
	assert.Equal(t, "v2", string(data))
}

// ShortToken asks iamcredentials for a token of the account that lives the lifetime asked; a 403 is ErrTokenCreator.
func TestGCSShortToken(t *testing.T) {
	var got struct {
		path, auth string
		body       map[string]any
	}
	deny := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path, got.auth = r.URL.EscapedPath(), r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got.body)
		if deny {
			http.Error(w, `{"error":{"code":403,"status":"PERMISSION_DENIED"}}`, http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"accessToken":"short-lived","expireTime":"2030-01-01T00:15:00Z"}`))
	}))
	defer srv.Close()
	g := sharedstorage.GCS{IAMEndpoint: srv.URL}
	tok, exp, err := g.ShortToken(context.Background(), "src", "storage@example.iam.gserviceaccount.com", 15*time.Minute)
	require.NoError(t, err)
	assert.Equal(t, "short-lived", tok)
	assert.Equal(t, time.Date(2030, 1, 1, 0, 15, 0, 0, time.UTC), exp)
	assert.Equal(t, "/v1/projects/-/serviceAccounts/storage@example.iam.gserviceaccount.com:generateAccessToken", got.path)
	assert.Equal(t, "Bearer src", got.auth)
	assert.Equal(t, "900s", got.body["lifetime"])
	assert.Equal(t, []any{"https://www.googleapis.com/auth/cloud-platform"}, got.body["scope"])

	deny = true
	_, _, err = g.ShortToken(context.Background(), "src", "storage@example.iam.gserviceaccount.com", 15*time.Minute)
	assert.ErrorIs(t, err, sharedstorage.ErrTokenCreator)
}

// ShortToken tells a turned-off API and an unknown account apart from a missing role, and tries again after a
// passing failure.
func TestGCSShortTokenErrors(t *testing.T) {
	var answers []func(w http.ResponseWriter)
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		a := answers[min(calls, len(answers)-1)]
		calls++
		a(w)
	}))
	defer srv.Close()
	g := sharedstorage.GCS{IAMEndpoint: srv.URL}
	short := func() error {
		calls = 0
		_, _, err := g.ShortToken(context.Background(), "src", "storage@example.iam.gserviceaccount.com", 15*time.Minute)
		return err
	}
	answer := func(code int, body string) func(w http.ResponseWriter) {
		return func(w http.ResponseWriter) { w.WriteHeader(code); _, _ = w.Write([]byte(body)) }
	}

	answers = []func(http.ResponseWriter){answer(http.StatusForbidden,
		`{"error":{"code":403,"status":"PERMISSION_DENIED","details":[{"reason":"SERVICE_DISABLED"}]}}`)}
	assert.ErrorIs(t, short(), sharedstorage.ErrIAMAPIOff)
	answers = []func(http.ResponseWriter){answer(http.StatusNotFound, `{"error":{"code":404,"status":"NOT_FOUND"}}`)}
	assert.ErrorIs(t, short(), sharedstorage.ErrNoAccount)
	assert.Equal(t, 1, calls, "settled: not tried again")

	answers = []func(http.ResponseWriter){answer(http.StatusServiceUnavailable, `{}`),
		answer(http.StatusOK, `{"accessToken":"t","expireTime":"2030-01-01T00:15:00Z"}`)}
	require.NoError(t, short())
	assert.Equal(t, 2, calls)
}
