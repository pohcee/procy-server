package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/share/logger"
)

// A 500 is always logged (its body alone does not say why); a client error is not.
func TestResponderLogsServerErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log")
	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()
	r := &Responder{Log: logger.NewLogger("api", logger.LogOutput{File: f}, logger.LogLevelInfo)}

	w := httptest.NewRecorder()
	r.Error(w, errors2.APIError{HTTPStatus: http.StatusForbidden, Message: "not allowed"})
	assert.Equal(t, http.StatusForbidden, w.Code)
	w = httptest.NewRecorder()
	r.Error(w, errors.New("the database is gone"))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	w = httptest.NewRecorder()
	r.ErrorWithTitle(w, http.StatusBadGateway, "peer unreachable")

	b, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(b), "the database is gone")
	assert.Contains(t, string(b), "peer unreachable")
	assert.NotContains(t, string(b), "not allowed")
}

// An APIError's code reaches the response, with or without a wrapped error (the transfer limit's 403 is refused
// through either, depending on which node refuses it first).
func TestResponderKeepsErrCode(t *testing.T) {
	r := &Responder{Log: logger.NewLogger("api", logger.LogOutput{File: os.Stderr}, logger.LogLevelError)}
	for name, err := range map[string]error{
		"wrapped": errors2.APIError{HTTPStatus: http.StatusForbidden, ErrCode: "ERR_CODE_X", Message: "refused", Err: errors.New("why")},
		"plain":   errors2.APIError{HTTPStatus: http.StatusForbidden, ErrCode: "ERR_CODE_X", Message: "refused"},
		"several": errors2.APIErrors{{HTTPStatus: http.StatusForbidden, ErrCode: "ERR_CODE_X", Message: "refused"}},
	} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r.Error(w, err)
			assert.Equal(t, http.StatusForbidden, w.Code)
			assert.Contains(t, w.Body.String(), `"code":"ERR_CODE_X"`)
		})
	}
}
