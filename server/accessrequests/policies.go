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

// PolicyReader reads the policies of the organization of ctx and remembers the last list it read of each. When a
// read fails it answers with that list, so that a database that is away for a moment changes nothing for anybody: a
// policy can only change through the same database.
//
// The rule, for a device, when the policies can't be read now:
//   - a list was read for the organization since this process started: the device is decided by that list (refused
//     where it needs approval, as before otherwise);
//   - nothing was read: a device in no client group can't need approval (a policy belongs to a group) and is used as
//     before; a device in a group might, and its use fails as a failure to check (ErrPoliciesUnknown): sessions retry,
//     and a public port the device asked for at its connect is tried again later.
//
// Group membership counts here without the connection state (inGroup).
type PolicyReader struct {
	Source PolicySource
	Log    *logger.Logger

	mu    sync.Mutex
	known map[tenant.ID][]Policy
}

// NewPolicyReader reads from source.
func NewPolicyReader(source PolicySource, log *logger.Logger) *PolicyReader {
	return &PolicyReader{Source: source, Log: log, known: map[tenant.ID][]Policy{}}
}

// Read returns the policies of the organization of ctx, fresh or else the last read; ErrPoliciesUnknown (wrapped)
// when neither.
func (r *PolicyReader) Read(ctx context.Context) ([]Policy, error) {
	tid, _ := tenant.FromContext(ctx)
	list, err := r.Source.Policies(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.known == nil {
		r.known = map[tenant.ID][]Policy{}
	}
	if err == nil {
		r.known[tid] = list
		return list, nil
	}
	if last, ok := r.known[tid]; ok {
		if r.Log != nil {
			r.Log.Errorf("access requests: reading the settings of %q: %v; using those read before", tid, err)
		}
		return last, nil
	}
	return nil, fmt.Errorf("%w: %v", ErrPoliciesUnknown, err)
}

// needing returns the policies that client needs approval under. With the policies unknown (perr), it is
// ErrPoliciesUnknown for a device in a client group, and none for a device in none.
func needing(policies []Policy, perr error, client *clientdata.Client, groups []*cgroups.ClientGroup) ([]Policy, error) {
	if perr != nil {
		for _, g := range groups {
			if inGroup(client, g) {
				return nil, perr
			}
		}
		return nil, nil
	}
	return requiring(policies, client, groups), nil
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
