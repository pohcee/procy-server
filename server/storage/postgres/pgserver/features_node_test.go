package pgserver

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// featureOf returns the feature key of the organization's or operator's list in out.
func featureOf(t *testing.T, out map[string]any, key string) map[string]any {
	t.Helper()
	list, ok := out["data"].([]any)
	require.True(t, ok, out["_raw"])
	for _, f := range list {
		if m := f.(map[string]any); m["key"] == key {
			return m
		}
	}
	t.Fatalf("no feature %s: %s", key, out["_raw"])
	return nil
}

func errorOf(t *testing.T, out map[string]any) map[string]any {
	t.Helper()
	errs, ok := out["errors"].([]any)
	require.True(t, ok, out["_raw"])
	require.NotEmpty(t, errs, out["_raw"])
	return errs[0].(map[string]any)
}

// On a server with operators, features are off until an operator turns them on; an administrator asks, an operator
// declines with an answer, the administrator asks again and the operator turns the feature on, which approves it.
// Both audit logs record every step.
func TestOperatorDecline(t *testing.T) {
	h := startNode(t)
	op, alice, viewer := h.login(t, "op"), h.login(t, "alice"), h.login(t, "viewer")
	assert.Equal(t, true, capabilities(t, h, alice)["features"])
	assert.Equal(t, true, capabilities(t, h, op)["features"])

	code, out := h.do(t, http.MethodGet, "/features", alice, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	ps := featureOf(t, out, "procy_storage")
	assert.Equal(t, false, ps["enabled"])
	assert.Equal(t, true, ps["operator_controlled"])
	assert.Nil(t, ps["request"])
	assert.Equal(t, false, featureOf(t, out, "desktop_recordings")["enabled"])

	// administrators only ask; one open request at a time
	code, out = h.do(t, http.MethodPost, "/features/procy_storage/requests", viewer, map[string]any{})
	assert.Equal(t, http.StatusForbidden, code, "the system tenant has no organization routes: %s", out["_raw"])
	code, out = h.do(t, http.MethodPost, "/features/nope/requests", alice, map[string]any{})
	assert.Equal(t, http.StatusNotFound, code, out["_raw"])
	code, out = h.do(t, http.MethodPost, "/features/procy_storage/requests", alice, map[string]any{"message": "No cloud account."})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	id := data(t, out)["id"].(string)
	code, out = h.do(t, http.MethodPost, "/features/procy_storage/requests", alice, map[string]any{})
	assert.Equal(t, http.StatusConflict, code, out["_raw"])
	assert.Equal(t, "request_open", errorOf(t, out)["code"])

	// the operators list it with the organization's name and decline it
	code, out = h.do(t, http.MethodGet, "/operator/feature-requests", alice, nil)
	assert.Equal(t, http.StatusNotFound, code, "not for an organization admin: %s", out["_raw"])
	code, out = h.do(t, http.MethodGet, "/operator/feature-requests", op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	list := out["data"].([]any)
	require.Len(t, list, 1, out["_raw"])
	r := list[0].(map[string]any)
	assert.Equal(t, id, r["id"])
	assert.Equal(t, "a", r["organization"])
	assert.Equal(t, "procy_storage", r["key"])
	assert.Equal(t, "procy_storage", r["feature"])
	assert.Equal(t, "No cloud account.", r["message"])
	assert.Equal(t, "alice", r["created_by"])
	assert.NotEmpty(t, r["organization_name"])

	code, out = h.do(t, http.MethodPost, "/operator/feature-requests/"+id+"/decline", op, map[string]any{"answer": "Not yet."})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, "declined", data(t, out)["status"])
	code, out = h.do(t, http.MethodPost, "/operator/feature-requests/"+id+"/decline", op, map[string]any{"answer": "Not yet."})
	assert.Equal(t, http.StatusNotFound, code, out["_raw"])

	code, out = h.do(t, http.MethodGet, "/features", alice, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	req := featureOf(t, out, "procy_storage")["request"].(map[string]any)
	assert.Equal(t, "declined", req["status"])
	assert.Equal(t, "Not yet.", req["answer"])

	// withdrawn
	code, out = h.do(t, http.MethodPost, "/features/procy_storage/requests", alice, map[string]any{})
	require.Equal(t, http.StatusCreated, code, out["_raw"])
	code, out = h.do(t, http.MethodDelete, "/features/procy_storage/requests", alice, nil)
	require.Equal(t, http.StatusNoContent, code, out["_raw"])
	code, out = h.do(t, http.MethodDelete, "/features/procy_storage/requests", alice, nil)
	assert.Equal(t, http.StatusNotFound, code, out["_raw"])

	var actions []string
	require.NoError(t, h.db.Owner.Select(&actions,
		"SELECT tenant_id || ' ' || application || ' ' || action || ' ' || username FROM auditlog WHERE application LIKE '%feature' ORDER BY id"))
	assert.Equal(t, []string{
		"a organization.feature request alice", "_system operator.organization.feature request alice",
		"a organization.feature decline op", "_system operator.organization.feature decline op",
		"a organization.feature request alice", "_system operator.organization.feature request alice",
		"a organization.feature withdraw alice", "_system operator.organization.feature withdraw alice",
	}, actions)
}

// An operator turning a feature on approves the organization's open request; the limit is per organization.
func TestOperatorApproveClosesRequest(t *testing.T) {
	h := startNode(t)
	op, alice := h.login(t, "op"), h.login(t, "alice")
	code, out := h.do(t, http.MethodPost, "/features/procy_storage/requests", alice, map[string]any{})
	require.Equal(t, http.StatusCreated, code, out["_raw"])

	code, out = h.do(t, http.MethodPut, "/operator/organizations/_system/features/procy_storage", op, map[string]any{"enabled": true})
	assert.Equal(t, http.StatusNotFound, code, out["_raw"])
	code, out = h.do(t, http.MethodPut, "/operator/organizations/nope/features/procy_storage", op, map[string]any{"enabled": true})
	assert.Equal(t, http.StatusNotFound, code, out["_raw"])
	code, out = h.do(t, http.MethodPut, "/operator/organizations/a/features/procy_storage", op, map[string]any{})
	assert.Equal(t, http.StatusBadRequest, code, "enabled is required: %s", out["_raw"])
	code, out = h.do(t, http.MethodPut, "/operator/organizations/a/features/desktop_recordings", op,
		map[string]any{"enabled": true, "limit_bytes": 5})
	assert.Equal(t, http.StatusBadRequest, code, "no limit there: %s", out["_raw"])
	code, out = h.do(t, http.MethodPut, "/operator/organizations/a/features/procy_storage", op,
		map[string]any{"enabled": true, "limit_bytes": 0})
	assert.Equal(t, http.StatusBadRequest, code, "no limit of 0 bytes: %s", out["_raw"])

	code, out = h.do(t, http.MethodPut, "/operator/organizations/a/features/procy_storage", op,
		map[string]any{"enabled": true, "limit_bytes": 50 << 30})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, true, data(t, out)["enabled"])
	assert.EqualValues(t, 50<<30, data(t, out)["settings"].(map[string]any)["limit_bytes"])
	assert.Equal(t, "op", data(t, out)["changed_by"])

	code, out = h.do(t, http.MethodGet, "/operator/feature-requests", op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Empty(t, out["data"], "approved: no longer open")
	code, out = h.do(t, http.MethodGet, "/operator/feature-requests?status=approved", op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Len(t, out["data"], 1)

	code, out = h.do(t, http.MethodGet, "/features", alice, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	ps := featureOf(t, out, "procy_storage")
	assert.Equal(t, true, ps["enabled"])
	assert.Nil(t, ps["request"])
	code, out = h.do(t, http.MethodPost, "/features/procy_storage/requests", alice, map[string]any{})
	assert.Equal(t, http.StatusConflict, code, out["_raw"])
	assert.Equal(t, "already_on", errorOf(t, out)["code"])

	// one organization's switch is its own; null resets the limit
	code, out = h.do(t, http.MethodGet, "/operator/organizations/b/features", op, nil)
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Equal(t, false, featureOf(t, out, "procy_storage")["enabled"])
	code, out = h.do(t, http.MethodPut, "/operator/organizations/a/features/procy_storage", op,
		map[string]any{"enabled": true, "limit_bytes": nil})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	assert.Nil(t, data(t, out)["settings"].(map[string]any)["limit_bytes"])
}

// Desktop recordings are turned on by the operators: an administrator can set a desktop mode only once they are,
// and can always turn desktops' recording off.
func TestDesktopModeNeedsFeature(t *testing.T) {
	h := startNode(t)
	op, alice := h.login(t, "op"), h.login(t, "alice")
	code, out := h.do(t, http.MethodPut, "/recordings/settings", alice,
		map[string]any{"mode": "off", "retention_days": 30, "desktop_mode": "on"})
	require.Equal(t, http.StatusForbidden, code, out["_raw"])
	e := errorOf(t, out)
	assert.Equal(t, "feature_off", e["code"])
	assert.Equal(t, "desktop_recordings", e["detail"])
	assert.Equal(t, map[string]any{"feature": "desktop_recordings"}, e["meta"])

	code, out = h.do(t, http.MethodPut, "/recordings/settings", alice,
		map[string]any{"mode": "off", "retention_days": 30, "desktop_mode": "off"})
	assert.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = h.do(t, http.MethodPut, "/recordings/settings", alice, map[string]any{"mode": "off", "retention_days": 30})
	assert.Equal(t, http.StatusOK, code, "no desktop mode: unchanged: %s", out["_raw"])

	code, out = h.do(t, http.MethodPut, "/operator/organizations/a/features/desktop_recordings", op, map[string]any{"enabled": true})
	require.Equal(t, http.StatusOK, code, out["_raw"])
	code, out = h.do(t, http.MethodPut, "/recordings/settings", alice,
		map[string]any{"mode": "off", "retention_days": 30, "desktop_mode": "on"})
	if code != http.StatusOK {
		// this node can't record desktops (no guacd): refused by the setting, no longer by the feature
		assert.NotEqual(t, "feature_off", errorOf(t, out)["code"], out["_raw"])
	}
}
