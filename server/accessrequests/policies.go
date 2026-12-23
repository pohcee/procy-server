package accessrequests

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// ErrPoliciesUnknown: the organization's settings can't be read now, and none were read since this process started.
var ErrPoliciesUnknown = errors.New("access requests: the organization's settings can't be read")

// PolicyReader reads what decides the use of devices (Gating: the policies of the organization of ctx, and the
// memberships of the devices asked about) and remembers the last it read of each organization and device. When a read
// fails it answers with that, so that a database that is away for a moment changes nothing for anybody: a policy can
// only change through the same database.
//
// The rule, for a device, when they can't be read now:
//   - the policies were read for the organization since this process started: the device is decided by them and by
//     its memberships last read here (refused where it needs approval, as before otherwise);
//   - nothing was read: a device in no client group can't need approval by a group it matches, and is used as before
//     (a membership this process never read isn't known); a device in a group might, and its use fails as a failure
//     to check (ErrPoliciesUnknown): sessions retry, and a public port the device asked for at its connect is tried
//     again later.
//
// Group membership counts here without the connection state (inGroup).
type PolicyReader struct {
	Log *logger.Logger

	mu    sync.Mutex
	known map[tenant.ID]*knownGating
}

type knownGating struct {
	policies []Policy
	held     map[string][]string
}

// NewPolicyReader logs to log.
func NewPolicyReader(log *logger.Logger) *PolicyReader {
	return &PolicyReader{Log: log, known: map[tenant.ID]*knownGating{}}
}

// Read returns fetch's Gating for clientIDs (nil: every device) in the organization of ctx, fresh or else the last
// read; ErrPoliciesUnknown (wrapped) when neither.
func (r *PolicyReader) Read(ctx context.Context, clientIDs []string, fetch func() (Gating, error)) (Gating, error) {
	tid, _ := tenant.FromContext(ctx)
	g, err := fetch()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.known == nil {
		r.known = map[tenant.ID]*knownGating{}
	}
	k := r.known[tid]
	if err == nil {
		if g.Held == nil {
			g.Held = map[string][]string{}
		}
		if k == nil {
			k = &knownGating{held: map[string][]string{}}
			r.known[tid] = k
		}
		k.policies = g.Policies
		if clientIDs == nil {
			k.held = make(map[string][]string, len(g.Held))
		}
		for _, id := range clientIDs {
			delete(k.held, id)
		}
		for id, groups := range g.Held {
			k.held[id] = groups
		}
		return g, nil
	}
	if k != nil {
		if r.Log != nil {
			r.Log.Errorf("access requests: reading the settings of %q: %v; using those read before", tid, err)
		}
		out := Gating{Policies: k.policies, Held: map[string][]string{}}
		if clientIDs == nil {
			for id, groups := range k.held {
				out.Held[id] = groups
			}
		}
		for _, id := range clientIDs {
			if groups, ok := k.held[id]; ok {
				out.Held[id] = groups
			}
		}
		return out, nil
	}
	return Gating{}, fmt.Errorf("%w: %v", ErrPoliciesUnknown, err)
}

// needing returns the policies that client needs approval under. With the policies unknown (perr), it is
// ErrPoliciesUnknown for a device in a client group, and none for a device in none.
func needing(g Gating, perr error, client *clientdata.Client, groups []*cgroups.ClientGroup) ([]Policy, error) {
	if perr != nil {
		for _, g := range groups {
			if inGroup(client, g) {
				return nil, perr
			}
		}
		return nil, nil
	}
	return requiring(g, client, groups), nil
}

// inGroup is client.BelongsTo(g) without the connection state: a group that matches on it mustn't stop requiring
// approval while the device is offline. A group of connection states alone holds every device.
func inGroup(client *clientdata.Client, g *cgroups.ClientGroup) bool {
	if g == nil || g.Params == nil {
		return false
	}
	if g.Params.ConnectionState == nil || len(*g.Params.ConnectionState) == 0 {
		return client.BelongsTo(g)
	}
	p := *g.Params
	p.ConnectionState = nil
	if p.HasNoParams() {
		return true
	}
	cp := *g
	cp.Params = &p
	return client.BelongsTo(&cp)
}
