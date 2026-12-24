package clients

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/go-version"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
)

// Tunnels of a device's previous session (opened through the API or the website, or kept from an earlier session)
// are started again when the device connects (#96). They are those of the stored client (ClientGetter), the one the
// whole cluster sees, and, when this process still holds the client from an earlier session, only those its cached
// client has too: a tunnel closed on another node, or here, doesn't come back. A store that can't read one client
// (a single server without a cluster) has only the cache. Each one is checked again as a tunnel opened now: the
// organization's public ports, approved access requests, the device's tunnel_allowed and refusals, a paused device,
// the allowed ports (startTunnel and startClientTunnels). Before that, tunnelsToRestore drops what must not come
// back: a tunnel opened in another organization, one whose auto-close time passed (it keeps its end time), whose idle
// timeout passed (counted from its last activity, which reconnects don't change), and one that would come back
// weaker than it was (an HTTPS proxy, a basic auth or an IP list that can't be set up again here). A tunnel a person
// closed is no longer in the stored client, so it never comes back.

// restoreTunnel is how a tunnel of a client's previous session is started again.
type restoreTunnel struct {
	// id is the tunnel's id, kept when no tunnel of the client has it
	id string
	// createdAt is when the tunnel was first opened; its auto-close time counts from it
	createdAt time.Time
	// idleSince is the tunnel's last activity: its idle timeout counts from it until a connection comes
	idleSince time.Time
	// autoCloseAt is when the tunnel ends (zero: no auto-close); idleTimeout its idle timeout (zero: none)
	autoCloseAt time.Time
	idleTimeout time.Duration
	// randomPort: the server chose the port; another one is chosen when it is taken now
	randomPort bool
	// giveUpAt is when a start that waits for its device's access check is given up
	giveUpAt time.Time
}

// ended says why the tunnel must not be started at now, "" when it may.
func (rt *restoreTunnel) ended(now time.Time) string {
	switch {
	case !rt.autoCloseAt.IsZero() && !now.Before(rt.autoCloseAt):
		return "its auto-close time passed"
	case rt.idleTimeout > 0 && !now.Before(rt.idleSince.Add(rt.idleTimeout)):
		return "its idle timeout passed"
	}
	return ""
}

// previousTunnels returns the tunnels of client clientID's previous session: those of the stored client, and of
// cached (this process held the client; nil: it didn't) only those the stored client has too, with their activity as
// cached; without a store that can read one client, those of cached. None when the stored client was disconnected
// longer than keep_disconnected_clients (it is a new client, as GetByID says), or when reading it fails (logged):
// nothing comes back that wasn't checked.
func (s *ClientServiceProvider) previousTunnels(ctx context.Context, clientID string, cached *clientdata.Client, clog *logger.Logger) []*clienttunnel.Tunnel {
	repo := s.GetRepo()
	if !repo.CanReadStored() {
		if cached == nil {
			return nil
		}
		return cached.GetTunnels()
	}
	stored, err := repo.Stored(ctx, clientID)
	if err != nil {
		clog.Errorf("client %s: the tunnels of its previous session are not started again: reading them failed: %v", clientID, err)
		return nil
	}
	if stored == nil {
		return nil
	}
	if stored.Obsolete(repo.GetKeepDisconnectedClients()) {
		clog.Infof("client %s: the tunnels of its previous session are not started again: it was away longer than keep_disconnected_clients", clientID)
		return nil
	}
	if cached == nil {
		return stored.GetTunnels()
	}
	// the stored client is the newer: it has what a person changed on another node since
	return CommonTunnels(cached.GetTunnels(), stored.GetTunnels(), true)
}

// CommonTunnels are the tunnels both older and newer have (the same id, opened at the same time), as newer has them
// (its IP list, auth and target: a change made last wins), with the later activity either has (LastActivity). They
// are copies: the tunnels of older and newer are left as they are. When it isn't known which of the two is newer
// (sure false), a tunnel whose copies differ in what reaches it (target, IP list, auth, proxy) isn't among them.
func CommonTunnels(older, newer []*clienttunnel.Tunnel, sure bool) []*clienttunnel.Tunnel {
	res := make([]*clienttunnel.Tunnel, 0, len(newer))
	for _, t := range newer {
		for _, u := range older {
			if t.ID != u.ID || !t.CreatedAt.Equal(u.CreatedAt) {
				continue
			}
			if !sure && !sameAccess(t, u) {
				break
			}
			c := *t
			if at := u.LastActivity(); at.After(c.LastActivity()) {
				c.LastActivityAt = &at
			}
			res = append(res, &c)
			break
		}
	}
	return res
}

// sameAccess says whether a and b, two copies of a tunnel, are reached the same way: the same target, IP list, basic
// auth and proxy.
func sameAccess(a, b *clienttunnel.Tunnel) bool {
	ra, rb := a.Remote, b.Remote
	return ra.Remote() == rb.Remote() && ra.EqualACL(rb.ACL) && ra.AuthUser == rb.AuthUser &&
		ra.AuthPassword == rb.AuthPassword && ra.HTTPProxy == rb.HTTPProxy && ra.TunnelURL == rb.TunnelURL
}

// restoreChecksAtOnce is how many tunnel_allowed checks of a client's connect run at once.
const restoreChecksAtOnce = 8

// restoreAtConnect returns the tunnels of client clientID's previous session to start again at its connect (see
// previousTunnels and tunnelsToRestore), cached its client as this process held it (nil: it didn't), own its own
// remotes. It never fails the connect: whatever goes wrong (a store that can't be read, a version that can't be
// read, a check the device can't answer, a panic) means that tunnel, or all of them, don't come back, which is
// logged.
func (s *ClientServiceProvider) restoreAtConnect(ctx context.Context, clog *logger.Logger, clientID string, cached *clientdata.Client,
	own []*models.Remote, clientVersion string, conn ssh.Conn,
) (prev []*clienttunnel.Tunnel, remotes []*models.Remote, restores []*restoreTunnel) {
	defer func() {
		if r := recover(); r != nil {
			clog.Errorf("client %s: the tunnels of its previous session are not started again: %v", clientID, r)
			prev, remotes, restores = nil, nil, nil
		}
	}()
	prev = s.previousTunnels(ctx, clientID, cached, clog)
	if len(prev) == 0 {
		return prev, nil, nil
	}
	v, err := version.NewVersion(clientVersion)
	if err != nil {
		clog.Infof("client %s: the tunnels of its previous session are not started again: its version %q can't be read", clientID, clientVersion)
		return prev, nil, nil
	}
	remotes, restores = s.tunnelsToRestore(ctx, clog, clientID, prev, own, v, conn)
	return prev, remotes, restores
}

// tunnelsToRestore returns the tunnels of prev, a client's previous session, to start again at its connect with own,
// the client's own remotes: those own doesn't take the place of (all of them only when own is among prev, as before;
// none otherwise: the client's configuration changed), without those that must not come back (logged). The client
// is asked whether it still allows each target (tunnel_allowed, allowedByDevice) when its version can tell.
func (s *ClientServiceProvider) tunnelsToRestore(ctx context.Context, clog *logger.Logger, clientID string, prev []*clienttunnel.Tunnel,
	own []*models.Remote, req *version.Version, conn ssh.Conn,
) ([]*models.Remote, []*restoreTunnel) {
	olds := make([]*models.Remote, 0, len(prev))
	for _, t := range prev {
		olds = append(olds, &t.Remote)
	}
	tid, _ := tenant.FromContext(ctx)
	now := time.Now()
	var remotes []*models.Remote
	var restores []*restoreTunnel
	for _, i := range unmatchedOld(olds, s.remotesPortsAllow(ctx, own)) {
		t := prev[i]
		r := t.Remote // a copy: the stored tunnel stays as it is
		rt := &restoreTunnel{id: t.ID, createdAt: t.CreatedAt, randomPort: r.LocalPortRandom,
			idleSince: t.LastActivity(), idleTimeout: time.Duration(r.IdleTimeoutMinutes) * time.Minute}
		if r.AutoClose > 0 {
			rt.autoCloseAt = t.CreatedAt.Add(r.AutoClose)
		}
		why := ""
		switch {
		case t.Tenant != "" && t.Tenant != tid:
			why = "it was opened in another organization"
		case r.AutoClose > 0 && t.CreatedAt.IsZero():
			why = "its auto-close time can't be told"
		case r.IdleTimeoutMinutes > 0 && rt.idleSince.IsZero():
			why = "its last activity can't be told"
		case r.HTTPProxy && !s.tunnelProxyConfig.Enabled:
			why = "the HTTPS proxy is off on this server"
		case r.HTTPProxy && r.HasSubdomainTunnel() && s.caddyAPI == nil:
			why = "its subdomain can't be served by this server"
		case (r.AuthUser != "") != (r.AuthPassword != ""):
			why = "its basic auth is incomplete"
		default:
			why = rt.ended(now)
		}
		if why == "" && r.ACL != nil {
			if _, err := clienttunnel.ParseTunnelACL(*r.ACL); err != nil {
				why = fmt.Sprintf("its IP list can't be read: %v", err)
			}
		}
		if why != "" {
			clog.Infof("client %s: tunnel %s (%s) is not started again: %s", clientID, t.ID, r.Remote(), why)
			continue
		}
		if r.LocalPort == "" {
			r.LocalHost, r.LocalPortRandom = "", false // a port is chosen
		}
		remotes = append(remotes, &r)
		restores = append(restores, rt)
	}
	if len(remotes) == 0 {
		return nil, nil
	}

	requiredVersion, _ := version.NewVersion("0.6.4")
	if !req.GreaterThanOrEqual(requiredVersion) {
		clog.Infof("client %s version %v does not support 'tunnel_allowed' policies. Consider upgrading.", clientID, req)
		return remotes, restores
	}
	allowed := s.allowedByDevice(clog, clientID, remotes, conn)
	var outR []*models.Remote
	var outT []*restoreTunnel
	for i, r := range remotes {
		if allowed[i] {
			outR = append(outR, r)
			outT = append(outT, restores[i])
		}
	}
	return outR, outT
}

// restoreCheckFor is how long, in all, the tunnel_allowed checks of a client's connect may take (the client gives up
// a connect after 30 s).
const restoreCheckFor = 10 * time.Second

// allowedByDevice asks the device whether it still allows the target of each of remotes (tunnel_allowed), at most
// restoreChecksAtOnce at once and restoreCheckFor (s.restoreCheckFor in tests) in all. A target is allowed only when the device said so (or it
// doesn't know the request, as clients before 0.6.4); an error, or no answer in time, means it isn't (logged).
func (s *ClientServiceProvider) allowedByDevice(clog *logger.Logger, clientID string, remotes []*models.Remote, conn ssh.Conn) []bool {
	type answer struct {
		i       int
		allowed bool
		err     error
	}
	answers := make(chan answer, len(remotes))
	slots := make(chan struct{}, restoreChecksAtOnce)
	limit := cmp.Or(s.restoreCheckFor, restoreCheckFor)
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	timedOut := make(chan struct{})
	for i, r := range remotes {
		go func() {
			select {
			case slots <- struct{}{}:
			case <-timedOut:
				return
			}
			defer func() { <-slots }()
			defer func() {
				if p := recover(); p != nil {
					answers <- answer{i: i, err: fmt.Errorf("%v", p)}
				}
			}()
			ok, err := clienttunnel.IsAllowed(r.Remote(), conn, s.log())
			answers <- answer{i: i, allowed: ok, err: err}
		}()
	}
	allowed := make([]bool, len(remotes))
	done := make([]bool, len(remotes))
	for n := 0; n < len(remotes); n++ {
		select {
		case a := <-answers:
			done[a.i] = true
			switch {
			case a.err != nil && strings.Contains(a.err.Error(), "unknown request"):
				// a device without the check (as before: it allows them all)
				allowed[a.i] = true
			case a.err != nil:
				clog.Infof("client %s: tunnel to %s is not started again: the device's tunnel_allowed check failed: %v", clientID, remotes[a.i].Remote(), a.err)
			case !a.allowed:
				clog.Infof("Tunnel %q is no longer allowed by client config, removing.", remotes[a.i])
			default:
				allowed[a.i] = true
			}
		case <-deadline.C:
			close(timedOut)
			for i, d := range done {
				if !d {
					clog.Infof("client %s: tunnel to %s is not started again: the device's tunnel_allowed check didn't answer within %s", clientID, remotes[i].Remote(), limit)
				}
			}
			return allowed
		}
	}
	return allowed
}

// restorePort decides the public port of remote, a tunnel started again: its own when it is allowed and free; when
// it isn't, another one if the server had chosen it (remote is changed to get one), or none (an error: the tunnel
// isn't started again). Call it after the port distributor's Refresh.
func (s *ClientServiceProvider) restorePort(remote *models.Remote, rt *restoreTunnel, clog *logger.Logger) error {
	if !remote.IsLocalSpecified() {
		return nil
	}
	port, err := strconv.Atoi(remote.LocalPort)
	why := ""
	switch {
	case err != nil:
		why = fmt.Sprintf("its port %q is invalid", remote.LocalPort)
	case !s.portDistributor.IsPortAllowed(port):
		why = fmt.Sprintf("its port %d is not among the allowed ports", port)
	case s.portDistributor.IsPortBusy(remote.Protocol, port):
		why = fmt.Sprintf("its port %d is in use", port)
	}
	if why == "" {
		return nil
	}
	if !rt.randomPort {
		return fmt.Errorf("%s", why)
	}
	clog.Infof("tunnel %s: %s; another port is chosen", rt.id, why)
	remote.LocalHost, remote.LocalPort, remote.LocalPortRandom = "", "", false
	return nil
}

// unmatchedOld returns the indexes of the old tunnels that should be established again given the updated (the
// client's own) remotes: none when an updated remote is not among old (the client's configuration changed), the old
// ones no updated remote matches otherwise. An updated remote without a local address matches an old one whose port
// the server chose.
func unmatchedOld(old, updated []*models.Remote) []int {
	if len(updated) > len(old) {
		return nil
	}

	oldMarked := make([]bool, len(old))

	// at first check new with local specified. It's done at first to cover a case when a new tunnel was specified
	// with a port that is among random ports in old tunnels.
loop1:
	for _, curNew := range updated {
		if curNew.IsLocalSpecified() {
			for i, curOld := range old {
				if !oldMarked[i] && curNew.String() == curOld.String() {
					oldMarked[i] = true
					continue loop1
				}
			}
			return nil
		}
	}

	// then check without local
loop2:
	for _, curNew := range updated {
		if !curNew.IsLocalSpecified() {
			for i, curOld := range old {
				if !oldMarked[i] && curOld.LocalPortRandom && curNew.Remote() == curOld.Remote() && curNew.EqualACL(curOld.ACL) {
					oldMarked[i] = true
					continue loop2
				}
			}
			return nil
		}
	}

	var res []int
	for i, marked := range oldMarked {
		if !marked {
			res = append(res, i)
		}
	}
	return res
}
