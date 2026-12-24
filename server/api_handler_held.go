package chserver

import (
	"context"
	"errors"
	"net"
	"strconv"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/connect"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/session"
)

// Bounds of one held check: past them the streams are kept this time (the device asks again, and ends them at its
// hold time at the latest).
const (
	heldMaxPeople = 64
	heldMaxPairs  = 256
)

// CheckHeld implements dispatch.HeldChecker: each person's access to each target on the device runs the checks of a
// new connection (connectChecks, approvals bound to a service included), once per person and target in the call. The
// tenant is ctx's and the device is clientID, both from the device's own connection; what held names is the device's
// word: a stream naming nobody or nothing valid is dropped, a person of another organization isn't found here.
func (al *APIListener) CheckHeld(ctx context.Context, clientID string, held []session.HeldStream) ([]session.Drop, error) {
	type pair struct {
		person, host string
		port         int
	}
	verdicts := map[pair]string{} // "": keep
	people := map[string]bool{}
	drops := []session.Drop{}
	var failed error
	for _, h := range held {
		if !clienttunnel.ValidConnectionID(h.ConnectionID) {
			continue // not a stream of ours to name
		}
		host, port, ok := heldTarget(h.Target)
		if h.Person == "" || !ok {
			drops = append(drops, session.Drop{ConnectionID: h.ConnectionID, Code: connect.CodeBadRequest})
			continue
		}
		p := pair{h.Person, host, port}
		code, seen := verdicts[p]
		if !seen {
			if len(verdicts) >= heldMaxPairs || !people[h.Person] && len(people) >= heldMaxPeople {
				continue
			}
			people[h.Person] = true
			use := clients.Use{Kind: clients.UseService, Host: host, Port: port}
			_, _, err := al.connectChecks(ctx, h.Person, clientID, use)
			var r *connect.Refusal
			switch {
			case err == nil:
			case errors.As(err, &r):
				code = connect.EndCode(r.Code)
			default:
				failed = err
			}
			verdicts[p] = code
		}
		if code != "" {
			drops = append(drops, session.Drop{ConnectionID: h.ConnectionID, Code: code})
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
