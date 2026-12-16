package chserver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/auditlog"
)

func (a *sshKeysAPI) uses() (n int) {
	for _, e := range a.keyAudit() {
		if e.Action == auditlog.ActionUse {
			n++
		}
	}
	return n
}

// Files go over the connection that the key signed in to: they end with it, and with the access of whoever opened it.
func TestFilesOfATerminalWithASSHKey(t *testing.T) {
	a := newSSHKeysAPI(t)
	target := newSSHTarget(t, map[string]string{})
	a.device.addr = target.addr
	key := a.addKey("tunnels", "laptop", "")
	a.setLogin("tunnels", key, "jane")
	target.accept("jane", key.Fingerprint)
	dir := map[string]any{"path": t.TempDir()}
	require.NoError(t, os.WriteFile(dir["path"].(string)+"/f", []byte("content"), 0o600))
	open := func(token string) (*page, string, string) {
		p, _ := a.dial("", token)
		p.send(openC1())
		ready := p.next("", "ready")
		require.Equal(t, "laptop", ready["key_name"])
		return p, "/remote-sessions/" + ready["session_id"].(string) + "/files", ready["files_token"].(string)
	}
	send := func(user, method, path, files string, body any) int {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(b))
		req.Header.Set(filesTokenHeader, files)
		if session, ok := strings.CutPrefix(user, "session "); ok {
			req.Header.Set("Authorization", "Bearer "+session)
		} else {
			name, pw, ok := strings.Cut(user, ":")
			if !ok {
				pw = userPassword
			}
			req.SetBasicAuth(name, pw)
		}
		w := httptest.NewRecorder()
		a.al.router.ServeHTTP(w, req)
		return w.Code
	}

	token, id := a.login("tunnels")
	mine := "session " + token
	p, path, files := open(token)
	require.Equal(t, http.StatusOK, send(mine, http.MethodPost, path+"/list", files, dir))
	require.Equal(t, http.StatusOK, send(mine, http.MethodPost, path+"/list", files, dir))
	assert.Equal(t, 1, a.uses(), "files don't sign in again")

	// a script of the owner can't use them, as it can't continue the terminal
	var created struct {
		Token string `json:"token"`
	}
	require.NoError(t, json.Unmarshal(a.ok(http.StatusOK, "tunnels", http.MethodPost, "/me/tokens",
		map[string]any{"scope": authorization.APITokenReadWrite, "name": "t"}), &created))
	for _, script := range []string{"tunnels", "tunnels:" + created.Token} {
		for _, what := range []string{"/list", "/folders", "/rename", "/delete", "/uploads", "/downloads"} {
			assert.Equal(t, http.StatusNotFound, send(script, http.MethodPost, path+what, files, dir), what)
		}
		assert.Equal(t, http.StatusNotFound, send(script, http.MethodPut, path+"/uploads/x", files, dir))
		assert.Equal(t, http.StatusNotFound, send(script, http.MethodGet, path+"/uploads/x", files, nil))
	}
	require.Equal(t, http.StatusOK, send(mine, http.MethodPost, path+"/list", files, dir))

	// a new connection asks for the key again, and the files of the one before are gone
	p.typed("exit\r")
	p.next("", "exit")
	assert.Equal(t, http.StatusNotFound, send(mine, http.MethodPost, path+"/list", files, dir))
	_, path, files = open(token)
	assert.Equal(t, 2, a.uses())
	require.Equal(t, http.StatusOK, send(mine, http.MethodPost, path+"/list", files, dir))

	// the files end with the login session, also for another one of the same user
	other := a.as("tunnels")
	require.NoError(t, a.al.apiSessions.Delete(storageTestCtx(), id))
	assert.Equal(t, http.StatusForbidden, send(other, http.MethodPost, path+"/list", files, dir))

	// After another password, what is open goes on, but the key is gone for the next connection, so there are no files.
	token, _ = a.login("tunnels")
	_, path, files = open(token)
	assert.Equal(t, 3, a.uses())
	a.reset("tunnels", "reset-password")
	assert.Equal(t, http.StatusOK, send("session "+token, http.MethodPost, path+"/list", files, dir))
	theirs := strings.TrimPrefix(a.signIn("tunnels", "reset-password", ""), "session ")
	assert.Equal(t, http.StatusNotFound, send("session "+theirs, http.MethodPost, path+"/list", "", dir))
	for _, session := range []string{token, theirs} {
		p, _ := a.dial("", session)
		p.send(openC1())
		assert.Equal(t, "auth_required", p.next("", "auth_required", "ready", "error")["type"])
	}
	assert.Equal(t, 3, a.uses())
}
