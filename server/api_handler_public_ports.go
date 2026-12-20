package chserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/pohcee/procy-server/server/api"
	apierrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/clients/storedtunnels"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/publicports"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
)

// The organization's public ports setting (connections step 2, I-3): GET for every member, the impact list and the
// change for administrators. Tunnel endpoints check the setting early (checkPublicPorts), so that a refusal comes
// before the device is asked anything; the device process checks again where the port opens.

// publicPortsAPI is what the setting's API needs; nil on an APIListener without a store (no routes, no check).
type publicPortsAPI struct {
	store publicports.Store
	// openers reads who opened ports (nil: none listed); stored the saved tunnels (nil: none listed)
	openers portuse.OpenerReader
	stored  storedtunnels.Provider
	// check and why are publicports.Check and publicports.Why (tests replace them)
	check func(publicports.Mode, models.Remote) *publicports.Refusal
	why   func(publicports.Mode, *string) string
	// version is this node's release, for NodesUpdating
	version string
	now     func() time.Time
}

func newPublicPortsAPI(repos *Repositories) *publicPortsAPI {
	if repos == nil || repos.PublicPorts == nil {
		return nil
	}
	return &publicPortsAPI{store: repos.PublicPorts, openers: repos.PortOpeners, stored: repos.StoredTunnels,
		check: publicports.Check, why: publicports.Why, version: chshare.BuildVersion, now: time.Now}
}

// publicPortsMax is [public_ports] max ("open" when it isn't set).
func (al *APIListener) publicPortsMax() publicports.Mode {
	m, err := publicports.ParseMode(al.config.PublicPorts.Max)
	if err != nil {
		return publicports.Open
	}
	return m
}

// storedPublicPorts is the organization's stored setting; no row reads as open (an organization made by a node of
// an earlier release).
func (al *APIListener) storedPublicPorts(ctx context.Context) (publicports.Setting, error) {
	st, found, err := al.publicPorts.store.Get(ctx)
	if err != nil {
		return publicports.Setting{}, err
	}
	if !found {
		return publicports.Setting{Mode: publicports.Open}, nil
	}
	return st, nil
}

// effectivePublicPorts is the organization's effective mode, read from the store (not cached: the device process
// is the authority, this is an early answer).
func (al *APIListener) effectivePublicPorts(ctx context.Context) (publicports.Mode, error) {
	st, err := al.storedPublicPorts(ctx)
	if err != nil {
		return "", err
	}
	return publicports.Min(st.Mode, al.publicPortsMax()), nil
}

// refusalError is the API error of a refusal.
func refusalError(r *publicports.Refusal) error {
	return apierrors.APIError{HTTPStatus: r.HTTPStatus, ErrCode: r.Code, Message: r.Message}
}

// checkPublicPorts says whether the organization's mode allows a tunnel to remote; nil without the setting. A
// mode that can't be read refuses (ERR_CODE_PUBLIC_PORTS_UNKNOWN).
func (al *APIListener) checkPublicPorts(ctx context.Context, remote models.Remote) error {
	if al.publicPorts == nil {
		return nil
	}
	mode, err := al.effectivePublicPorts(ctx)
	if err != nil {
		al.Errorf("public ports: %v", err)
		return refusalError(publicports.RefusedUnknown)
	}
	if r := al.publicPorts.check(mode, remote); r != nil {
		return refusalError(r)
	}
	return nil
}

// checkStoredTunnelPublicPorts refuses saving a tunnel the mode wouldn't start.
func (al *APIListener) checkStoredTunnelPublicPorts(ctx context.Context, t *storedtunnels.StoredTunnel) error {
	return al.checkPublicPorts(ctx, models.Remote{ACL: t.ACL})
}

type publicPortsPayload struct {
	Mode      publicports.Mode   `json:"mode"`
	Effective publicports.Mode   `json:"effective"`
	Max       publicports.Mode   `json:"max"`
	Choices   []publicports.Mode `json:"choices"`
	UpdatedAt *time.Time         `json:"updated_at"`
	UpdatedBy string             `json:"updated_by"`
}

// publicPortsChanged is the answer of a change: the setting, and the tunnels it closed.
type publicPortsChanged struct {
	publicPortsPayload
	Closed []publicports.Closed `json:"closed"`
}

func (al *APIListener) publicPortsPayload(st publicports.Setting) publicPortsPayload {
	maxMode := al.publicPortsMax()
	p := publicPortsPayload{Mode: st.Mode, Effective: publicports.Min(st.Mode, maxMode), Max: maxMode,
		Choices: []publicports.Mode{}, UpdatedBy: st.UpdatedBy}
	for _, m := range publicports.Modes {
		if m.Rank() <= maxMode.Rank() {
			p.Choices = append(p.Choices, m)
		}
	}
	if !st.UpdatedAt.IsZero() {
		at := st.UpdatedAt.UTC()
		p.UpdatedAt = &at
	}
	return p
}

// handleGetPublicPorts handles GET /organization/public-ports (every member).
func (al *APIListener) handleGetPublicPorts(w http.ResponseWriter, req *http.Request) {
	st, err := al.storedPublicPorts(req.Context())
	if err != nil {
		al.jsonError(w, err)
		return
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(al.publicPortsPayload(st)))
}

// impact is what mode would refuse in the organization of ctx.
func (al *APIListener) publicPortsImpact(ctx context.Context, mode publicports.Mode) (*publicports.Impact, error) {
	pp := al.publicPorts
	im := &publicports.Impact{Mode: mode}
	all := al.clientService.GetAll(ctx)
	names := make(map[string]string, len(all))
	for _, c := range all {
		names[c.GetID()] = c.GetName()
	}
	name := func(id string) string { return names[id] }
	for _, c := range all {
		if c.IsConnected() {
			for _, t := range c.GetTunnels() {
				r := t.Remote
				why := pp.why(mode, r.ACL)
				if why == publicports.WhyAllowed {
					continue
				}
				port, _ := strconv.Atoi(r.LocalPort)
				it := publicports.ImpactTunnel{ClientID: c.GetID(), ClientName: c.GetName(), TunnelID: t.ID, Port: port,
					Protocol: r.Protocol, ACL: aclString(r.ACL), Owner: r.Owner, Why: why}
				n, err := al.openConnections(ctx, c.GetID(), t.ID)
				if err != nil {
					return nil, err
				}
				it.OpenConnections = n
				im.Tunnels = append(im.Tunnels, it)
			}
		}
		if pp.stored != nil {
			saved, err := pp.stored.List(ctx, c.GetID(), nil)
			if err != nil {
				return nil, fmt.Errorf("stored tunnels: %w", err)
			}
			for _, s := range saved {
				if why := pp.why(mode, s.ACL); why != publicports.WhyAllowed {
					im.Stored = append(im.Stored, publicports.ImpactStored{ClientID: c.GetID(), ClientName: c.GetName(), ID: s.ID,
						Name: s.Name, ACL: aclString(s.ACL), Why: why})
				}
			}
		}
	}
	if pp.openers != nil {
		openers, err := pp.openers.Openers(ctx, pp.now().Add(-publicports.ImpactWindow))
		if err != nil {
			return nil, err
		}
		im.AddOpeners(openers, name)
	}
	im.Finish()
	return im, nil
}

// openConnections counts the open connections of a tunnel in the tunnel activity (0 when it is off).
func (al *APIListener) openConnections(ctx context.Context, clientID, tunnelID string) (int64, error) {
	if al.tunnelActivity == nil {
		return 0, nil
	}
	_, n, err := al.tunnelActivity.List(ctx, tunnelactivity.Filter{ClientID: clientID, TunnelID: tunnelID,
		State: tunnelactivity.StateActive, Status: []tunnelactivity.Status{tunnelactivity.StatusAllowed}, Limit: 1})
	return n, err
}

func aclString(acl *string) string {
	if acl == nil {
		return ""
	}
	return *acl
}

func parsePublicPortsMode(s string) (publicports.Mode, error) {
	m, err := publicports.ParseMode(s)
	if err != nil {
		return "", apierrors.APIError{HTTPStatus: http.StatusBadRequest, Message: err.Error()}
	}
	return m, nil
}

// handleGetPublicPortsImpact handles GET /organization/public-ports/impact?mode= (administrators).
func (al *APIListener) handleGetPublicPortsImpact(w http.ResponseWriter, req *http.Request) {
	mode, err := parsePublicPortsMode(req.URL.Query().Get("mode"))
	if err != nil {
		al.jsonError(w, err)
		return
	}
	im, err := al.publicPortsImpact(req.Context(), publicports.Min(mode, al.publicPortsMax()))
	if err != nil {
		al.jsonError(w, err)
		return
	}
	im.Mode = mode
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(im))
}

// confirmPayload is the 409 of a change that needs confirming: the error, and the impact in meta.impact.
type confirmPayload struct {
	Errors []api.ErrorPayloadItem `json:"errors"`
	Meta   struct {
		Impact *publicports.Impact `json:"impact"`
	} `json:"meta"`
}

// handlePutPublicPorts handles PUT /organization/public-ports {"mode": …, "confirm": etag} (administrators).
func (al *APIListener) handlePutPublicPorts(w http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	var in struct {
		Mode    string `json:"mode"`
		Confirm string `json:"confirm"`
	}
	if err := parseRequestBody(req.Body, &in); err != nil {
		al.jsonError(w, err)
		return
	}
	mode, err := parsePublicPortsMode(in.Mode)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	maxMode := al.publicPortsMax()
	if mode.Rank() > maxMode.Rank() {
		al.jsonErrorResponseWithErrCode(w, http.StatusBadRequest, publicports.ErrCodeAboveMax,
			fmt.Sprintf("This server allows at most %q for public ports.", maxMode))
		return
	}
	user, err := al.getUserModelForAuth(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	cur, err := al.storedPublicPorts(ctx)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	from, to := publicports.Min(cur.Mode, maxMode), publicports.Min(mode, maxMode)
	var im *publicports.Impact
	if to.Rank() < from.Rank() {
		// lowering: every node must enforce it, and the administrator must have seen what it closes
		if nc, ok := al.publicPorts.store.(publicports.NodesChecker); ok {
			updating, err := nc.NodesUpdating(ctx, al.publicPorts.version)
			if err != nil {
				al.jsonError(w, err)
				return
			}
			if updating {
				al.jsonErrorResponseWithErrCode(w, http.StatusConflict, publicports.ErrCodeNodesUpdating, publicports.MsgNodesUpdating)
				return
			}
		}
		if im, err = al.publicPortsImpact(ctx, to); err != nil {
			al.jsonError(w, err)
			return
		}
		if !im.Empty() && in.Confirm != im.ETag {
			im.Mode = mode
			out := confirmPayload{Errors: []api.ErrorPayloadItem{{Code: publicports.ErrCodeConfirm,
				Title: "Confirm what turning public ports down closes."}}}
			out.Meta.Impact = im
			al.writeJSONResponse(w, http.StatusConflict, out)
			return
		}
	}
	st, err := al.publicPorts.store.Set(ctx, mode, user.Username)
	if err != nil {
		al.jsonError(w, err)
		return
	}
	closed := al.closePublicPorts(req, im)
	al.auditLog.Entry(auditlog.ApplicationOrganizationPublicPorts, auditlog.ActionUpdate).WithHTTPRequest(req).
		WithRequest(map[string]any{"from": cur.Mode, "to": mode}).WithResponse(map[string]any{"closed": len(closed)}).Save()
	p := publicPortsChanged{publicPortsPayload: al.publicPortsPayload(st), Closed: closed}
	if p.Closed == nil {
		p.Closed = []publicports.Closed{}
	}
	al.writeJSONResponse(w, http.StatusOK, api.NewSuccessPayload(p))
}

// portsEnforcer closes, in this process, what a tenant's mode no longer allows (ClientServiceProvider).
type portsEnforcer interface {
	EnforcePorts(ctx context.Context, tid tenant.ID) ([]publicports.Closed, error)
}

// closeAtOnce is how many tunnels closeTunnelsOf closes at the same time.
const closeAtOnce = 32

// closeTunnelsOf closes the tunnels of im through the dispatcher and returns those that are closed, in im's order.
// Several at a time, so that a node that doesn't answer doesn't hold up the tunnels on the others.
func (al *APIListener) closeTunnelsOf(req *http.Request, im *publicports.Impact) []publicports.Closed {
	if im == nil {
		return nil
	}
	ctx := req.Context()
	done := make([]bool, len(im.Tunnels))
	var g errgroup.Group
	g.SetLimit(closeAtOnce)
	for i, t := range im.Tunnels {
		g.Go(func() error {
			err := al.dispatcher.CloseTunnel(ctx, t.ClientID, t.TunnelID, true)
			switch {
			case err == nil:
				// closed here: audited here (the device process audits only what its own enforcement closes)
				al.auditLog.Entry(auditlog.ApplicationClientTunnel, auditlog.ActionDelete).WithHTTPRequest(req).
					WithClientID(t.ClientID).WithID(t.TunnelID).WithRequest(map[string]any{"reason": "public_ports"}).Save()
			case errors.Is(err, dispatch.ErrTunnelNotFound):
				// already closed by the device process's own enforcement (the change feed was quicker), which
				// audited it: listed, not audited again
			default:
				if !errors.Is(err, context.Canceled) {
					al.Debugf("public ports: tunnel %s of %s: %v", t.TunnelID, t.ClientID, err)
				}
				return nil
			}
			done[i] = true
			return nil
		})
	}
	_ = g.Wait()
	var closed []publicports.Closed
	for i, t := range im.Tunnels {
		if done[i] {
			closed = append(closed, publicports.Closed{ClientID: t.ClientID, ClientName: t.ClientName, TunnelID: t.TunnelID,
				Port: t.Port, Protocol: t.Protocol, ACL: t.ACL, Why: t.Why, Connections: int(t.OpenConnections)})
		}
	}
	return closed
}

// closePublicPorts closes the tunnels of im (the impact the administrator confirmed) at once, through the
// dispatcher (on whichever node holds each device), and on a standalone server what else this process holds that
// the new mode refuses. In a cluster the device processes' change feed watchers close the rest. Each closed tunnel
// is in the audit log.
func (al *APIListener) closePublicPorts(req *http.Request, im *publicports.Impact) []publicports.Closed {
	ctx := req.Context()
	closed := al.closeTunnelsOf(req, im)
	if _, clustered := al.publicPorts.store.(publicports.NodesChecker); clustered {
		return closed
	}
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return closed
	}
	var more []publicports.Closed
	switch e := al.clientService.(type) {
	case portsEnforcer:
		more, err = e.EnforcePorts(ctx, tid)
	case publicports.Enforcer:
		more, err = e.Enforce(ctx, tid)
	}
	if err != nil {
		al.Errorf("public ports: %v", err)
	}
	return append(closed, more...)
}
