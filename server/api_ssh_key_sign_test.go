package chserver

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/sshkeys"
)

// userAuthData is what an SSH client signs to sign in as user with key (RFC 4252 §7).
func userAuthData(t *testing.T, key sshkeys.Key, alg, user string) []byte {
	t.Helper()
	public := publicOfKey(t, key)
	if alg == "" {
		alg = public.Type()
	}
	return ssh.Marshal(struct {
		Session []byte
		Msg     uint8
		User    string
		Service string
		Method  string
		Sign    bool
		Algo    string
		PubKey  []byte
	}{make([]byte, 32), 50, user, "ssh-connection", "publickey", true, alg, public.Marshal()})
}

func publicOfKey(t *testing.T, key sshkeys.Key) ssh.PublicKey {
	t.Helper()
	public, _, _, _, err := ssh.ParseAuthorizedKey([]byte(key.PublicKey))
	require.NoError(t, err)
	return public
}

func signPath(id int64) string { return fmt.Sprintf("/me/ssh-keys/%d/sign", id) }

// signErrorCode returns the code of an error answer.
func signErrorCode(t *testing.T, body string) string {
	t.Helper()
	var res struct {
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &res), body)
	require.NotEmpty(t, res.Errors, body)
	return res.Errors[0].Code
}

// refused sends a sign request that must fail with status and code.
func (a *sshKeysAPI) refused(status int, code, user string, id int64, body any) {
	a.t.Helper()
	got, res := a.do(user, http.MethodPost, signPath(id), body)
	require.Equal(a.t, status, got, res)
	if code != "" {
		assert.Equal(a.t, code, signErrorCode(a.t, res), res)
	}
}

// sign signs data with key and checks the signature with its public half.
func (a *sshKeysAPI) sign(user string, key sshkeys.Key, data []byte, body map[string]any) *ssh.Signature {
	a.t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	if _, ok := body["client_id"]; !ok {
		body["client_id"] = "c1"
	}
	body["data"] = data
	var sig ssh.Signature
	require.NoError(a.t, json.Unmarshal(a.ok(http.StatusOK, user, http.MethodPost, signPath(key.ID), body), &sig))
	require.NoError(a.t, publicOfKey(a.t, key).Verify(data, &sig))
	return &sig
}

func TestSignWithSSHKey(t *testing.T) {
	a := newSSHKeysAPI(t)
	k := a.addKey("tunnels", "laptop", "")
	assert.True(t, k.CLI, "a generated key is for the command line")
	jane := a.as("tunnels")

	var status struct {
		Capabilities map[string]bool `json:"capabilities"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, jane, http.MethodGet, "/status", nil), &status))
	assert.True(t, status.Capabilities["ssh_key_signing"])

	data := userAuthData(t, k, "", "root")
	sig := a.sign(jane, k, data, nil)
	assert.Equal(t, ssh.KeyAlgoED25519, sig.Format)

	entries := a.keyAudit()
	last := entries[len(entries)-1]
	assert.Equal(t, auditlog.ActionUse, last.Action)
	assert.Equal(t, "tunnels", last.Username)
	assert.Equal(t, "c1", last.ClientID)
	assert.JSONEq(t, fmt.Sprintf(`{"user":"tunnels","name":"laptop","fingerprint":%q,"host":"127.0.0.1","port":22,"username":"root","via":"cli"}`,
		k.Fingerprint), last.Request)
	assert.NotContains(t, last.Request+last.Response, base64.StdEncoding.EncodeToString(sig.Blob))
	assert.NotContains(t, last.Request+last.Response, base64.StdEncoding.EncodeToString(data))

	// another address of the device
	a.sign(jane, k, data, map[string]any{"host": "10.0.0.5", "port": 2222})

	// only what an SSH client signs to sign in with this key
	a.refused(http.StatusBadRequest, sshkeys.CodeNotUserAuth, jane, k.ID, map[string]any{"client_id": "c1", "data": []byte("a commit")})
	other := a.addKey("tunnels", "other", "long enough")
	a.refused(http.StatusBadRequest, sshkeys.CodeNotUserAuth, jane, k.ID, map[string]any{"client_id": "c1", "data": userAuthData(t, other, "", "root")})
	a.refused(http.StatusBadRequest, sshkeys.CodeNotUserAuth, jane, k.ID, map[string]any{"client_id": "c1", "data": data, "flags": sshkeys.AgentRSASHA256})
	a.refused(http.StatusBadRequest, "", jane, k.ID, map[string]any{"data": data})
	a.refused(http.StatusBadRequest, "", jane, k.ID, map[string]any{"client_id": "c1"})
	a.refused(http.StatusBadRequest, "", jane, k.ID, map[string]any{"client_id": "c1", "data": data, "port": 70000})

	// only for a device that the session may connect to, as procy connect
	a.refused(http.StatusForbidden, "no_access", jane, k.ID, map[string]any{"client_id": "private", "data": data})
	a.refused(http.StatusForbidden, "no_access", jane, k.ID, map[string]any{"client_id": "nope", "data": data})

	// nobody else's key
	vault := a.as("vault")
	a.refused(http.StatusNotFound, "", vault, k.ID, map[string]any{"client_id": "c1", "data": data})
	a.refused(http.StatusNotFound, "", jane, k.ID+100, map[string]any{"client_id": "c1", "data": data})
	// a user without the tunnels permission can't connect, so their key doesn't sign either
	theirs := a.addKey("vault", "theirs", "long enough")
	a.refused(http.StatusForbidden, "forbidden", a.as("vault"), theirs.ID,
		map[string]any{"client_id": "c1", "data": userAuthData(t, theirs, "", "root"), "passphrase": "long enough"})

	// not with an API token or a password
	hash, err := users.GenerateTokenHash("token-of-tunnels-0123456789")
	require.NoError(t, err)
	require.NoError(t, a.al.tokenManager.Create(storageTestCtx(), &authorization.APIToken{
		Username: "tunnels", Prefix: "tunnel12", Name: "script", Scope: authorization.APITokenReadWrite, Token: hash}))
	for _, user := range []string{"tunnels", "tunnels:tunnel12_token-of-tunnels-0123456789"} {
		a.refused(http.StatusForbidden, "", user, k.ID, map[string]any{"client_id": "c1", "data": data})
	}

	// its owner turns the command line off and on
	path := fmt.Sprintf("/me/ssh-keys/%d", k.ID)
	var changed sshkeys.Key
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, jane, http.MethodPut, path, map[string]any{"name": "laptop", "cli": false}), &changed))
	assert.False(t, changed.CLI)
	a.refused(http.StatusForbidden, "ssh_key_not_for_cli", jane, k.ID, map[string]any{"client_id": "c1", "data": data})
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, jane, http.MethodPut, path, map[string]any{"name": "renamed"}), &changed))
	assert.False(t, changed.CLI, "left as it is")
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, jane, http.MethodPut, path, map[string]any{"name": "renamed", "cli": true}), &changed))
	assert.True(t, changed.CLI)
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, jane, http.MethodPut, path, map[string]any{"name": "laptop"}), &changed))
	assert.True(t, changed.CLI, "left as it is")
	a.sign(jane, k, data, nil)
}

func TestSignWithSSHKeyPassphrase(t *testing.T) {
	a := newSSHKeysAPI(t)
	k := a.addKey("tunnels", "locked", "long enough")
	jane := a.as("tunnels")
	data := userAuthData(t, k, "", "root")
	a.refused(http.StatusBadRequest, sshkeys.CodePassphraseNeeded, jane, k.ID, map[string]any{"client_id": "c1", "data": data})
	a.refused(http.StatusBadRequest, sshkeys.CodeWrongPassphrase, jane, k.ID, map[string]any{"client_id": "c1", "data": data, "passphrase": "wrong one"})
	a.sign(jane, k, data, map[string]any{"passphrase": "long enough"})

	log, err := os.ReadFile(a.log)
	require.NoError(t, err)
	assert.NotContains(t, string(log), "wrong one")
	for _, e := range a.keyAudit() {
		assert.NotContains(t, e.Request, "long enough")
		assert.NotContains(t, e.Request, "wrong one")
	}
}

func TestSignWithImportedSSHKey(t *testing.T) {
	a := newSSHKeysAPI(t)
	a.addKey("tunnels", "first", "long enough") // marks the password as the user's own
	jane := a.as("tunnels")
	_, ed, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	rs, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	imported := func(name string, private any, cli *bool) sshkeys.Key {
		block, err := ssh.MarshalPrivateKeyWithPassphrase(private, "", []byte("long enough"))
		require.NoError(t, err)
		body := map[string]any{"name": name, "private_key": string(pem.EncodeToMemory(block)), "passphrase": "long enough"}
		if cli != nil {
			body["cli"] = *cli
		}
		var k sshkeys.Key
		require.NoError(t, json.Unmarshal(a.ok(http.StatusCreated, jane, http.MethodPost, "/me/ssh-keys", body), &k))
		return k
	}
	yes := true
	off := imported("off", ed, nil)
	assert.False(t, off.CLI, "an imported key isn't for the command line unless asked")
	a.refused(http.StatusForbidden, "ssh_key_not_for_cli", jane, off.ID,
		map[string]any{"client_id": "c1", "data": userAuthData(t, off, "", "root"), "passphrase": "long enough"})

	k := imported("rsa", rs, &yes)
	assert.True(t, k.CLI)
	for alg, flags := range map[string]uint32{ssh.KeyAlgoRSASHA256: sshkeys.AgentRSASHA256, ssh.KeyAlgoRSASHA512: sshkeys.AgentRSASHA512, ssh.KeyAlgoRSA: 0} {
		sig := a.sign(jane, k, userAuthData(t, k, alg, "admin"), map[string]any{"flags": flags, "passphrase": "long enough"})
		assert.Equal(t, alg, sig.Format)
	}
	a.refused(http.StatusBadRequest, sshkeys.CodeNotUserAuth, jane, k.ID,
		map[string]any{"client_id": "c1", "data": userAuthData(t, k, ssh.KeyAlgoRSASHA512, "root"), "flags": sshkeys.AgentRSASHA256, "passphrase": "long enough"})

	no := false
	generated := map[string]any{"name": "generated", "generate": true, "passphrase": "long enough", "cli": no}
	var g sshkeys.Key
	require.NoError(t, json.Unmarshal(a.ok(http.StatusCreated, jane, http.MethodPost, "/me/ssh-keys", generated), &g))
	assert.False(t, g.CLI, "a generated key that is asked not to be")
}

func TestSignWithSSHKeyRateLimit(t *testing.T) {
	a := newSSHKeysAPI(t)
	k := a.addKey("tunnels", "laptop", "")
	other := a.addKey("tunnels", "other", "long enough")
	jane := a.as("tunnels")
	data := userAuthData(t, k, "", "root")
	for range signsPerWindow {
		a.sign(jane, k, data, nil)
	}
	code, res := a.do(jane, http.MethodPost, signPath(k.ID), map[string]any{"client_id": "c1", "data": data})
	require.Equal(t, http.StatusTooManyRequests, code, res)
	assert.Equal(t, "too_many_signatures", signErrorCode(t, res))
	// per key
	a.sign(jane, other, userAuthData(t, other, "", "root"), map[string]any{"passphrase": "long enough"})
	// wrong passphrases count too
	for range signsPerWindow - 1 {
		a.refused(http.StatusBadRequest, sshkeys.CodeWrongPassphrase, jane, other.ID,
			map[string]any{"client_id": "c1", "data": userAuthData(t, other, "", "root"), "passphrase": "wrong one"})
	}
	a.refused(http.StatusTooManyRequests, "too_many_signatures", jane, other.ID,
		map[string]any{"client_id": "c1", "data": userAuthData(t, other, "", "root"), "passphrase": "long enough"})
}
