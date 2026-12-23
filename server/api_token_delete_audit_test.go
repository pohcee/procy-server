package chserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/api"
	"github.com/pohcee/procy-server/server/api/authorization"
	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	auditconfig "github.com/pohcee/procy-server/server/auditlog/config"
	"github.com/pohcee/procy-server/server/routes"
	"github.com/pohcee/procy-server/share/tenant"
)

type deletedTokens struct {
	authorization.DbProvider
	prefixes []string
}

func (d *deletedTokens) Delete(_ context.Context, _, prefix string) error {
	d.prefixes = append(d.prefixes, prefix)
	return nil
}

// The audit entry of a deleted API token says which token it was.
func TestTokenDeleteIsAuditedWithItsPrefix(t *testing.T) {
	store := &memAuditLog{}
	audit, err := auditlog.New(context.Background(), testLog, noClients{}, auditconfig.Config{Enable: true}, store)
	require.NoError(t, err)
	db := &deletedTokens{}
	al := &APIListener{
		Logger:       testLog,
		apiServices:  &apiServices{auditLog: audit},
		userService:  users.NewAPIService(users.NewStaticProvider([]*users.User{{Username: "user1"}}), false, 0, -1),
		tokenManager: authorization.NewManager(db),
	}
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/me/tokens/abcd1234", nil)
	req = mux.SetURLVars(req.WithContext(api.WithUser(tenantCtx(tenant.Default), "user1")), map[string]string{routes.ParamTokenPrefix: "abcd1234"})
	w := httptest.NewRecorder()
	al.handleDeleteToken(w, req)
	require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
	assert.Equal(t, []string{"abcd1234"}, db.prefixes)
	require.Len(t, store.entries, 1)
	assert.JSONEq(t, `{"prefix":"abcd1234"}`, store.entries[0].Request)
}
