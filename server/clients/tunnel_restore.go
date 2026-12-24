package clients

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/hashicorp/go-version"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
)

// Tunnels of a device's previous session (opened through the API or the website, or kept from an earlier session)
// are started again when the device connects: from the cached client when this process held it before, from the
// stored client (ClientGetter) when it didn't, as a device process after its restart or a node the device moved to
// (#96). Each one is checked again as a tunnel opened now: the organization's public ports, approved access requests,
// the device's tunnel_allowed and refusals, a paused device, the allowed ports (startTunnel and startClientTunnels).
// Before that, tunnelsToRestore drops what must not come back: a tunnel whose auto-close time passed (it keeps its
// end time), whose idle timeout passed while the device was away (idleSince), and one that would come back weaker
// than it was (an HTTPS proxy, a basic auth or an IP list that can't be set up again here). A tunnel a person
// closed is no longer in the stored client, so it never comes back.

// restoreTunnel is how a tunnel of a client's previous session is started again.
type restoreTunnel struct {
	// id is the tunnel's id, kept when no tunnel of the client has it
	id string
	// createdAt is when the tunnel was first opened; its auto-close time counts from it
	createdAt time.Time
	// idleSince is when the tunnel was last reachable (the device's disconnection, or now when this process held the
	// device until now): its idle timeout counts from it until a connection comes; zero without an idle timeout
	idleSince time.Time
	// randomPort: the server chose the port; another one is chosen when it is taken now
	randomPort bool
}

// storedTunnels returns the tunnels of the stored client clientID, which this process doesn't hold, and when that
// client was disconnected (nil: not known, the record says connected). A store that can't read one client returns
// none; a failed read is logged and returns none: nothing comes back that wasn't checked.
func (s *ClientServiceProvider) storedTunnels(ctx context.Context, clientID string, clog *logger.Logger) ([]*clienttunnel.Tunnel, *time.Time) {
	stored, err := s.GetRepo().Stored(ctx, clientID)
	if err != nil {
		clog.Errorf("client %s: the tunnels of its previous session are not started again: reading them failed: %v", clientID, err)
		return nil, nil
	}
	if stored == nil {
		return nil, nil
	}
	return stored.GetTunnels(), stored.GetDisconnectedAt()
}

// tunnelsToRestore returns the tunnels of prev, a client's previous session, to start again at its connect with own,
// the client's own remotes: those own doesn't take the place of (all of them only when own is among prev, as before;
// none otherwise: the client's configuration changed), without those that must not come back (logged). disconnected
// is when the client was disconnected (nil: not known, see idleSince); held says that this process held the client
// until now. The client is asked whether it still allows each target (tunnel_allowed) when its version can tell; an error is
// returned when that fails or its version can't be read.
func (s *ClientServiceProvider) tunnelsToRestore(ctx context.Context, clog *logger.Logger, clientID string, prev []*clienttunnel.Tunnel,
	disconnected *time.Time, held bool, own []*models.Remote, req *version.Version, conn ssh.Conn,
) ([]*models.Remote, []*restoreTunnel, error) {
	olds := make([]*models.Remote, 0, len(prev))
	for _, t := range prev {
		olds = append(olds, &t.Remote)
	}
	now := time.Now()
	var remotes []*models.Remote
	var restores []*restoreTunnel
	for _, i := range unmatchedOld(olds, s.remotesPortsAllow(ctx, own)) {
		t := prev[i]
		r := t.Remote // a copy: the stored tunnel stays as it is
		rt := &restoreTunnel{id: t.ID, createdAt: t.CreatedAt, randomPort: r.LocalPortRandom}
		why := ""
		switch {
		case r.AutoClose > 0 && t.CreatedAt.IsZero():
			why = "its auto-close time can't be told"
		case r.AutoClose > 0 && !now.Before(t.CreatedAt.Add(r.AutoClose)):
			why = "its auto-close time passed"
		case r.HTTPProxy && !s.tunnelProxyConfig.Enabled:
			why = "the HTTPS proxy is off on this server"
		case r.HTTPProxy && r.HasSubdomainTunnel() && s.caddyAPI == nil:
			why = "its subdomain can't be served by this server"
		case (r.AuthUser != "") != (r.AuthPassword != ""):
			why = "its basic auth is incomplete"
		}
		if why == "" && r.ACL != nil {
			if _, err := clienttunnel.ParseTunnelACL(*r.ACL); err != nil {
				why = fmt.Sprintf("its IP list can't be read: %v", err)
			}
		}
		if why == "" && r.IdleTimeoutMinutes > 0 {
			rt.idleSince = s.idleSince(t, disconnected, held, now)
			if !now.Before(rt.idleSince.Add(time.Duration(r.IdleTimeoutMinutes) * time.Minute)) {
				why = "its idle timeout passed while the device was away"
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

// idleSince is when t, a tunnel of a client's previous session, was reachable last: when the client was
// disconnected; now when this process held it until now; otherwise (stored as connected: its process ended without
// saying so) when this process started, which is no earlier than the end of the previous one when it ran on this
// node, and earlier than the client's disconnection when another node held it then; never before the tunnel was
// opened.
func (s *ClientServiceProvider) idleSince(t *clienttunnel.Tunnel, disconnected *time.Time, held bool, now time.Time) time.Time {
	switch {
	case disconnected != nil:
		return *disconnected
	case held:
		return now
	}
	if t.CreatedAt.After(s.startedAt) {
		return t.CreatedAt
	}
	return s.startedAt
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
