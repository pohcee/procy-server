package clients

import (
	"context"
	"fmt"
	"strconv"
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
	return CommonTunnels(cached.GetTunnels(), stored.GetTunnels())
}

// CommonTunnels are the tunnels of a that b has too (the same id, opened at the same time): copies of those of a,
// with the later activity either has (LastActivity). The tunnels of a and b are left as they are.
func CommonTunnels(a, b []*clienttunnel.Tunnel) []*clienttunnel.Tunnel {
	res := make([]*clienttunnel.Tunnel, 0, len(a))
	for _, t := range a {
		for _, u := range b {
			if t.ID == u.ID && t.CreatedAt.Equal(u.CreatedAt) {
				c := *t
				if at := u.LastActivity(); at.After(c.LastActivity()) {
					c.LastActivityAt = &at
				}
				res = append(res, &c)
				break
			}
		}
	}
	return res
}

// tunnelsToRestore returns the tunnels of prev, a client's previous session, to start again at its connect with own,
// the client's own remotes: those own doesn't take the place of (all of them only when own is among prev, as before;
// none otherwise: the client's configuration changed), without those that must not come back (logged). The client
// is asked whether it still allows each target (tunnel_allowed) when its version can tell; an error is returned when
// that fails.
func (s *ClientServiceProvider) tunnelsToRestore(ctx context.Context, clog *logger.Logger, clientID string, prev []*clienttunnel.Tunnel,
	own []*models.Remote, req *version.Version, conn ssh.Conn,
) ([]*models.Remote, []*restoreTunnel, error) {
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
		return nil, nil, nil
	}

	requiredVersion, _ := version.NewVersion("0.6.4")
	if req == nil || !req.GreaterThanOrEqual(requiredVersion) {
		clog.Infof("client %s version %v does not support 'tunnel_allowed' policies. Consider upgrading.", clientID, req)
		return remotes, restores, nil
	}
	allowed, err := s.excludeNotAllowedTunnels(clog, remotes, conn)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to filter tunnels: %v", err)
	}
	keep := make(map[*models.Remote]bool, len(allowed))
	for _, r := range allowed {
		keep[r] = true
	}
	var outR []*models.Remote
	var outT []*restoreTunnel
	for i, r := range remotes {
		if keep[r] {
			outR = append(outR, r)
			outT = append(outT, restores[i])
		}
	}
	return outR, outT, nil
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
