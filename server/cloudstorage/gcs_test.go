package cloudstorage_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/cloudstorage"
	"github.com/pohcee/procy-server/server/cloudstorage/storetest"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

// No t.Parallel here: gcstest.UseForAuth changes package variables of gcs.

func TestGCSTokenIsDownscoped(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	key := f.ServiceAccountKeyJSON()
	g := cloudstorage.GCS{Endpoint: f.URL}
	ctx := context.Background()

	for _, write := range []bool{false, true} {
		tok, err := g.Token(ctx, key, f.Bucket, "procy/c1/", write)
		require.NoError(t, err)
		assert.NotEmpty(t, tok.AccessToken)
		assert.WithinDuration(t, time.Now().Add(time.Hour), tok.Expires, 2*time.Minute)
		prefix, w, ok := f.Boundary(tok.AccessToken)
		require.True(t, ok, "a token of the fake's STS")
		assert.Equal(t, "procy/c1/", prefix)
		assert.Equal(t, write, w)
	}
	reqs := f.STSRequests()
	require.Len(t, reqs, 2)
	// a fresh source token for each exchange
	assert.NotEqual(t, reqs[0].Get("subject_token"), reqs[1].Get("subject_token"))

	// what fails says so without the key
	_, err := g.Token(ctx, []byte(`{"type":"service_account"}`), f.Bucket, "", false)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "PRIVATE KEY")
}

func TestGCSCheck(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	f.SetSoftDeleteDays(7)
	f.PutObject("procy/a.txt", []byte("a"), time.Time{})
	g := cloudstorage.GCS{Endpoint: f.URL}

	res := g.Check(context.Background(), f.ServiceAccountKeyJSON(), f.Bucket, "procy/")
	assert.Equal(t, "", res.Error)
	assert.True(t, res.Read && res.Write && res.Delete)
	require.NotNil(t, res.SoftDeleteDays)
	assert.Equal(t, 7, *res.SoftDeleteDays)
	// the check object is gone
	assert.Equal(t, []string{"procy/a.txt"}, f.Names())

	f.Fail(gcstest.OpPut, 1, 403)
	res = g.Check(context.Background(), f.ServiceAccountKeyJSON(), f.Bucket, "procy/")
	assert.True(t, res.Read)
	assert.False(t, res.Write)
	assert.False(t, res.Delete)
	assert.Contains(t, res.Error, "writing")

	res = g.Check(context.Background(), []byte(`{}`), f.Bucket, "")
	assert.NotEmpty(t, res.Error)
	assert.False(t, res.Read)
}

func TestParseKey(t *testing.T) {
	f := gcstest.New(t)
	good := f.ServiceAccountKeyJSON()

	// the fake's token_uri is not Google's until UseForAuth
	_, err := cloudstorage.ParseKey(good)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "token_uri")

	f.UseForAuth(t)
	email, err := cloudstorage.ParseKey(good)
	require.NoError(t, err)
	assert.Equal(t, "copier@example-project.iam.gserviceaccount.com", email)

	var m map[string]string
	require.NoError(t, json.Unmarshal(good, &m))
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(ec)
	require.NoError(t, err)
	for name, change := range map[string]func(map[string]string){
		"type":    func(m map[string]string) { m["type"] = "authorized_user" },
		"email":   func(m map[string]string) { delete(m, "client_email") },
		"not pem": func(m map[string]string) { m["private_key"] = "secret-not-pem" },
		"not rsa": func(m map[string]string) {
			m["private_key"] = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
		},
		"token_uri": func(m map[string]string) { m["token_uri"] = "https://tokens.example.com/token" },
	} {
		c := map[string]string{}
		for k, v := range m {
			c[k] = v
		}
		change(c)
		b, _ := json.Marshal(c)
		_, err := cloudstorage.ParseKey(b)
		require.Error(t, err, name)
		assert.NotContains(t, err.Error(), "PRIVATE KEY", name)
		assert.NotContains(t, err.Error(), "secret-not-pem", name)
	}
	_, err = cloudstorage.ParseKey([]byte(strings.Repeat(" ", cloudstorage.MaxKeyBytes+1)))
	require.Error(t, err)
	_, err = cloudstorage.ParseKey([]byte("not json " + string(good)))
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "PRIVATE KEY")
	_ = gcs.OAuthTokenURL
}

// The service mints tokens through GCS: each device gets tokens limited to its location's folder, sealed to it.
func TestPushMintsDownscopedTokens(t *testing.T) {
	f := gcstest.New(t)
	f.UseForAuth(t)
	h := newHarness(t)
	svc, err := cloudstorage.NewService(context.Background(), cloudstorage.Options{Store: h.store, Vault: h.vault, Devices: h.devs, Pusher: h.pusher,
		Google: cloudstorage.GCS{Endpoint: f.URL}})
	require.NoError(t, err)
	loc := h.loc
	loc.Bucket, loc.Secret = f.Bucket, "enc:"+string(f.ServiceAccountKeyJSON())
	found, err := h.store.UpdateLocation(ctxA, loc)
	require.NoError(t, err)
	require.True(t, found)
	require.NoError(t, h.store.InsertCopy(ctxA, storetest.NewCopy("c1", loc.ID)))

	require.NoError(t, svc.Push(ctxA, "c1"))
	secrets := h.open(t, h.pusher.last().Put.Sealed)
	tok := secrets.Tokens[storage.TokenKey(loc.ID, true)]
	require.NotEmpty(t, tok.AccessToken)
	prefix, write, ok := f.Boundary(tok.AccessToken)
	require.True(t, ok)
	assert.Equal(t, "procy/", prefix)
	assert.True(t, write)
	assert.WithinDuration(t, time.Now().Add(time.Hour), tok.Expires, 2*time.Minute)
}
