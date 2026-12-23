package agentaccess_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
	aa "github.com/pohcee/procy-server/server/agentaccess"
)

// An approval of a recorded terminal gives an agent nothing. On a device in a group that allows recorded terminals
// only (every approval there is one of a recorded terminal), an agent's own request is refused, and an approval of
// one of its calls or of a window, made before the group's setting was turned on, no longer lets anything run.

func TestAnAgentCantAskOnARecordedTerminalOnlyDevice(t *testing.T) {
	f := newFixture(t)
	ops, _ := f.agent(f.a, "ops")
	f.script(f.a, "restart", aa.ApprovalAlways, serviceParam(), ops.Agent.ID)
	f.script(f.a, "status", aa.ApprovalNever, nil, ops.Agent.ID)
	f.approval.required["lin1"] = true
	f.approval.recordedOnly["lin1"] = true
	for _, tool := range []string{"restart", "status"} {
		a := args("device", "db-1")
		if tool == "restart" {
			a = args("device", "db-1", "service", "nginx")
		}
		res, err := f.svc.Call(f.a, ops, tool, a, aa.CallMeta{})
		require.NoError(t, err)
		assert.True(t, res.IsError, tool)
		assert.Equal(t, "refused", res.Structured["status"], tool)
		assert.Contains(t, res.Text, "recorded terminal in the browser only", tool)
	}
	assert.Equal(t, 0, f.device.jobCount())
}

func TestACallApprovedBeforeRecordedTerminalsOnlyDoesntRun(t *testing.T) {
	f := newFixture(t)
	ops, _ := f.agent(f.a, "ops")
	f.script(f.a, "restart", aa.ApprovalAlways, serviceParam(), ops.Agent.ID)
	approveRestart(t, f, ops)
	f.approval.recordedOnly["lin1"] = true // a group of the device now allows recorded terminals only

	res, err := f.svc.Call(f.a, ops, "restart", args("device", "db-1", "service", "nginx"), aa.CallMeta{})
	require.NoError(t, err)
	assert.Equal(t, "denied", res.Structured["status"], res.Text)
	assert.Contains(t, res.Text, "recorded terminal in the browser only")
	assert.Equal(t, 0, f.device.jobCount())
}

func TestAWindowApprovedBeforeRecordedTerminalsOnlyLetsNothingRun(t *testing.T) {
	f := newFixture(t)
	ops, _ := f.agent(f.a, "ops")
	f.script(f.a, "status", aa.ApprovalNever, nil, ops.Agent.ID)
	f.approval.required["lin1"] = true
	res, err := f.svc.Call(f.a, ops, "status", args("device", "db-1"), aa.CallMeta{})
	require.NoError(t, err)
	f.approval.decide(res.Structured["access_request_id"].(string), ar.StateApproved, "")
	res, err = f.svc.Call(f.a, ops, "status", args("device", "db-1"), aa.CallMeta{})
	require.NoError(t, err)
	require.False(t, res.IsError, res.Text)
	require.Equal(t, 1, f.device.jobCount())

	f.approval.recordedOnly["lin1"] = true
	res, err = f.svc.Call(f.a, ops, "status", args("device", "db-1"), aa.CallMeta{})
	require.NoError(t, err)
	assert.True(t, res.IsError, res.Text)
	assert.Contains(t, res.Text, "recorded terminal in the browser only")
	assert.Equal(t, 1, f.device.jobCount(), "nothing more ran")
}
