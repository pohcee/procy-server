package chserver

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/drives/smb"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/server/sessionfiles"
)

func TestDriveErrors(t *testing.T) {
	for kind, code := range map[error]string{
		smb.ErrShareNotFound: remotesession.CodeShareNotFound,
		smb.ErrPathNotFound:  remotesession.CodePathNotFound,
		smb.ErrInsecure:      remotesession.CodeInsecureServer,
	} {
		requireCode(t, code, explainSMBDrive(&smb.Error{Kind: kind, Message: "why"}))
	}
	for kind, said := range map[error]string{smb.ErrWrongPassword: "", smb.ErrSignIn: "why", smb.ErrDenied: "why"} {
		var refused *remotesession.Refused
		require.ErrorAs(t, explainSMBDrive(&smb.Error{Kind: kind, Message: "why"}), &refused)
		assert.Equal(t, said, refused.Said, kind)
	}
	assert.Equal(t, assert.AnError, explainSMBDrive(assert.AnError))

	for status, code := range map[int]string{
		http.StatusNotFound:       remotesession.CodePathNotFound,
		http.StatusForbidden:      remotesession.CodePathNotFound,
		http.StatusBadRequest:     remotesession.CodePathNotFound,
		http.StatusGatewayTimeout: remotesession.CodeTargetUnreachable,
	} {
		requireCode(t, code, explainSFTPDrive(&sessionfiles.Error{Status: status, Message: "why"}))
	}
	var none *remotesession.Error
	assert.NotErrorAs(t, explainSFTPDrive(&sessionfiles.Error{Status: http.StatusNotImplemented, Code: sessionfiles.CodeNoSFTP}), &none)
}
