package accessrequests_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ar "github.com/pohcee/procy-server/server/accessrequests"
)

type failingPolicies struct{}

func (failingPolicies) Policies(context.Context) ([]ar.Policy, error) { return nil, errors.New("down") }

func TestPortGuard(t *testing.T) {
	h := newHarness(t, true)
	guard := h.m.PortGuard()
	requireRefused(t, guard.RefuseIn(ctxA, h.clients["c1"]), "a device of the group: refused for everyone")
	assert.NoError(t, guard.RefuseIn(ctxA, h.clients["c3"]), "another group's device")
	assert.NoError(t, h.m.RefusePublicPort(ctxA, "unknown"), "no such device: the caller answers")
	requireRefused(t, h.m.RefusePublicPort(ctxA, "c2"))

	off := newHarness(t, false)
	assert.NoError(t, off.m.PortGuard().RefuseIn(ctxA, off.clients["c1"]), "off: as before")

	// what can't be read refuses (a device's connect skips refused tunnels; it doesn't fail)
	failing := ar.PortGuard{Policies: failingPolicies{}, Groups: fakeGroups{group("site", "c1")}}
	err := failing.RefuseIn(ctxA, h.clients["c3"])
	require.Error(t, err)
	assert.True(t, ar.IsRefusal(err))
}
