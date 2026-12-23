package recordings_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/recordings"
)

// A recording made under an approval of a recorded terminal keeps the approval, in its seal too; the checks say why
// the session must be recorded, whatever the organization's mode.
func TestRecordingOfAnApproval(t *testing.T) {
	e := newEnv(t, recordings.Options{})
	mode, err := e.svc.Check(e.ctx)
	require.NoError(t, err)
	assert.Equal(t, recordings.Off, mode, "the organization records nothing")
	require.NoError(t, e.svc.CheckApproval(e.ctx), "the approval requires it anyway")

	r, err := e.svc.Start(e.ctx, recordings.Start{SessionID: "s1", ClientID: "c1", Username: "sam", Kind: "ssh",
		Required: true, AccessRequestID: "ar-1"})
	require.NoError(t, err)
	require.NoError(t, r.Output([]byte("$ uptime\r\n")))
	r.Close("exited")
	rec, err := e.svc.Verify(e.ctx, r.ID())
	require.NoError(t, err)
	assert.Equal(t, "ar-1", rec.AccessRequestID)
	assert.Equal(t, recordings.IntegrityVerified, rec.Integrity)
	list, _, err := e.svc.List(e.ctx, recordings.Filter{AccessRequestID: "ar-1"})
	require.NoError(t, err)
	require.Len(t, list, 1)

	_, err = e.db.Exec(`UPDATE session_recordings SET access_request_id = 'ar-2' WHERE id = ?`, r.ID())
	require.NoError(t, err)
	rec, err = e.svc.Verify(e.ctx, r.ID())
	require.NoError(t, err)
	assert.Equal(t, recordings.IntegrityChanged, rec.Integrity, "the approval is sealed")

	e.vault.lock(true)
	var unavailable *recordings.Unavailable
	require.ErrorAs(t, e.svc.CheckApproval(e.ctx), &unavailable)
	assert.Contains(t, unavailable.Message, "Your approval is for a recorded terminal only")
	assert.Contains(t, unavailable.Message, "vault is locked")
	_, err = e.svc.Start(e.ctx, recordings.Start{SessionID: "s2", Required: true, AccessRequestID: "ar-1"})
	require.ErrorAs(t, err, &unavailable)
	assert.Contains(t, unavailable.Message, "Your approval")

	disabled := newEnv(t, recordings.Options{Disabled: true})
	require.ErrorAs(t, disabled.svc.CheckApproval(disabled.ctx), &unavailable, "a server that doesn't record")
}
