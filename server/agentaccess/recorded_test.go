package agentaccess_test

import (
	"testing"
	"time"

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
	assert.Contains(t, res.Text, "recorded sessions on the website only")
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

// A call that needed a person's approval stops when its own approval ends while it runs, or no longer lets the agent
// in (L2).
func TestAnApprovedCallStopsWhenItsApprovalEnds(t *testing.T) {
	for name, end := range map[string]func(f *fixture, id string){
		"ended":                  func(f *fixture, id string) { f.approval.end(id) },
		"recorded terminal only": func(f *fixture, _ string) { f.approval.setRecordedOnly("lin1") },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.device.finish = nil // the script never ends
			ops, _ := f.agent(f.a, "ops")
			f.script(f.a, "restart", aa.ApprovalAlways, serviceParam(), ops.Agent.ID)
			id := approveRestart(t, f, ops)
			done := make(chan *aa.Result, 1)
			go func() {
				res, err := f.svc.Call(f.a, ops, "restart", args("device", "db-1", "service", "nginx"), aa.CallMeta{})
				assert.NoError(t, err)
				done <- res
			}()
			require.Eventually(t, func() bool { return f.device.jobCount() == 1 }, 5*time.Second, 5*time.Millisecond)
			end(f, id)
			select {
			case res := <-done:
				assert.Equal(t, aa.CallCancelled, res.Structured["status"], res.Text)
				assert.Contains(t, res.Text, "approval")
			case <-time.After(5 * time.Second):
				t.Fatal("the call kept running")
			}
		})
	}
}

// A call that ends on its own is never reported as stopped, though its approval ends right after it (L2).
func TestAnApprovedCallThatFinishesIsNotStopped(t *testing.T) {
	f := newFixture(t)
	ops, _ := f.agent(f.a, "ops")
	f.script(f.a, "restart", aa.ApprovalAlways, serviceParam(), ops.Agent.ID)
	for i := range 20 {
		approveRestart(t, f, ops)
		res, err := f.svc.Call(f.a, ops, "restart", args("device", "db-1", "service", "nginx"), aa.CallMeta{})
		require.NoError(t, err)
		require.False(t, res.IsError, "%d: %s", i, res.Text)
	}
}
