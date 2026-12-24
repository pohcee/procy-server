package chserver

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/connect"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/session"
	"github.com/pohcee/procy-server/share/tenant"
)

// Bounds of the held checks of one process: past them the streams are kept this time (the device asks again, and
// ends them at its hold time at the latest).
const (
	heldMaxPeople = 32 // people checked in one call
	heldMaxPairs  = 64 // people and targets checked in one call
	// heldRunning is how many calls run at once in this process, heldPerTenant of them for one organization: one
	// organization's devices can't keep the others' checks from running.
	heldRunning   = 8
	heldPerTenant = 2
)

// heldDropCode is the code of every drop a held check answers, whatever the reason: the device needs no more, and
// learns nothing about the person (the reason is in this server's log).
const heldDropCode = connect.CodeAccessLost

// heldSlots bounds the running held checks, per process and per organization.
type heldSlots struct {
	mu      sync.Mutex
	running int
	tenants map[tenant.ID]int
}

func (h *heldSlots) take(tid tenant.ID) (release func(), ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.tenants == nil {
		h.tenants = map[tenant.ID]int{}
	}
	if h.running >= heldRunning || h.tenants[tid] >= heldPerTenant {
		return nil, false
	}
	h.running++
	h.tenants[tid]++
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.running--
		if h.tenants[tid]--; h.tenants[tid] == 0 {
			delete(h.tenants, tid)
		}
	}, true
}

// errHeldBusy: too many held checks run; the streams are kept this time.
var errHeldBusy = errors.New("too many held checks at once")

// CheckHeld implements dispatch.HeldChecker: each person's access to each target on the device runs the checks of a
// new connection (approvals bound to a service included). The device's part is checked once per call, the person's
// once per person, the access once per person and target. The tenant is ctx's and the device is clientID, both from
// the device's own connection; what held names is the device's word: a stream naming nobody or nothing valid is
// dropped, a person of another organization isn't found here.
func (al *APIListener) CheckHeld(ctx context.Context, clientID string, held []session.HeldStream) ([]session.Drop, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	release, ok := al.heldSlots.take(tid)
	if !ok {
		return nil, errHeldBusy
	}
	defer release()

	drops := []session.Drop{}
	drop := func(id, why string) {
		al.Debugf("held check of device %s: connection %s ends: %s", clientID, id, why)
		drops = append(drops, session.Drop{ConnectionID: id, Code: heldDropCode})
	}
	// the device's part, for every stream
	if _, err := al.connectDevice(ctx, clientID); err != nil {
		var r *connect.Refusal
		if !errors.As(err, &r) {
			return nil, err
		}
		for _, h := range held {
			if clienttunnel.ValidConnectionID(h.ConnectionID) {
				drop(h.ConnectionID, r.Code)
			}
		}
		return drops, nil
	}
	groups, err := al.clientGroupProvider.GetAll(ctx)
	if err != nil {
		return nil, err
	}

	type person struct {
		ctx context.Context
		u   *users.User
		err error
	}
	type pair struct {
		person, host string
		port         int
	}
	people := map[string]*person{}
	verdicts := map[pair]error{}
	var failed error
	for _, h := range held {
		if !clienttunnel.ValidConnectionID(h.ConnectionID) {
			continue // not a stream of ours to name
		}
		host, port, ok := heldTarget(h.Target)
		if h.Person == "" || !ok {
			drop(h.ConnectionID, "no valid person or target")
			continue
		}
		p := people[h.Person]
		if p == nil {
			if len(people) >= heldMaxPeople {
				continue
			}
			p = &person{}
			p.ctx, p.u, p.err = al.connectPerson(ctx, h.Person)
			people[h.Person] = p
		}
		k := pair{h.Person, host, port}
		verdict, seen := verdicts[k]
		switch {
		case seen:
		case p.err != nil:
			verdict = p.err
		case len(verdicts) >= heldMaxPairs:
			continue
		default:
			_, verdict = al.connectAccess(p.ctx, p.u, groups, clientID, clients.Use{Kind: clients.UseService, Host: host, Port: port})
		}
		verdicts[k] = verdict
		var r *connect.Refusal
		switch {
		case verdict == nil:
		case errors.As(verdict, &r):
			drop(h.ConnectionID, r.Code)
		default:
			failed = verdict
		}
	}
	if len(drops) == 0 && failed != nil {
		return nil, failed
	}
	return drops, nil
}

// heldTarget is a held stream's target "host:port", checked as a connection's.
func heldTarget(target string) (string, int, bool) {
	host, p, err := net.SplitHostPort(target)
	if err != nil {
		return "", 0, false
	}
	port, err := strconv.Atoi(p)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, false
	}
	if dispatch.CheckStreamRequest(dispatch.StreamRequest{Host: host, Port: port}) != nil {
		return "", 0, false
	}
	return host, port, true
}
