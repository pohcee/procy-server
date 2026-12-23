package accessrequests

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	apierrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/share/logger"
)

// GatingSource is what a public port guard reads, in the process that holds the device: the Store, or in a device
// process the device's role through device_access_gating. Reading also records the device's memberships of the groups
// it matches (Store.DeviceGating).
type GatingSource interface {
	DeviceGating(ctx context.Context, clientID string, matching []string) (Gating, error)
}

// PortGuard refuses public port tunnels to devices that need approved access requests, whoever opens them,
// administrators and the device's own configuration included: a public port is guarded only by its ACL and can't
// check an approval. At a device's connect (Note) and before each public port it records which groups that need
// approval the device matches, so that one it enters and leaves again is still held (Gating).
type PortGuard struct {
	Source GatingSource
	Reader *PolicyReader
	Groups GroupLister
}

// NewPortGuard guards with source (PolicyReader: the last known when it can't be read).
func NewPortGuard(source GatingSource, groups GroupLister, log *logger.Logger) *PortGuard {
	return &PortGuard{Source: source, Reader: NewPolicyReader(log), Groups: groups}
}

// Refuse is a Refusal when client needs approved access requests; when that can't be known (PolicyReader), an
// APIError with clients.ErrCodeAccessRequestUnknown, after which a device's connect skips the tunnel and tries it
// again later; nil otherwise.
func (g *PortGuard) Refuse(client *clientdata.Client) error {
	return g.RefuseIn(contextOf(client), client)
}

func contextOf(client *clientdata.Client) context.Context {
	if ctx := client.GetContext(); ctx != nil {
		return ctx
	}
	return context.Background()
}

// Note records the groups that need approval client matches (at its connect), in the organization of the client's
// context. Failures are logged.
func (g *PortGuard) Note(client *clientdata.Client) { g.NoteIn(contextOf(client), client) }

// NoteIn is Note in the organization of ctx. A device in no client group costs one read of the groups.
func (g *PortGuard) NoteIn(ctx context.Context, client *clientdata.Client) {
	g.noteConnect(ctx, []*clientdata.Client{client}, true)
}

// noteConnect records the memberships of a device in the groups that need approval any of states (what it reported
// at its connects, oldest first) matches. With some (the organization is known to have a policy), a device in no
// client group costs one read of the groups; without, the policies are read for it too. It returns whether the
// organization has a policy, and whether that was read now.
func (g *PortGuard) noteConnect(ctx context.Context, states []*clientdata.Client, some bool) (bool, bool) {
	client := states[len(states)-1]
	groups, err := g.Groups.GetAll(ctx)
	if err != nil {
		g.logNote(client, err)
		return false, false
	}
	var match []string
	for _, st := range states {
		for _, id := range matching(st, groups) {
			if !slices.Contains(match, id) {
				match = append(match, id)
			}
		}
	}
	if len(match) == 0 && some {
		return true, false // nothing to record
	}
	var fresh bool
	gating, err := g.Reader.Read(ctx, []string{client.GetID()}, func() (Gating, error) {
		gt, err := g.Source.DeviceGating(ctx, client.GetID(), match)
		fresh = err == nil
		return gt, err
	})
	if err != nil {
		g.logNote(client, err)
		return false, false
	}
	return len(gating.Policies) > 0, fresh
}

func (g *PortGuard) logNote(client *clientdata.Client, err error) {
	if g.Reader.Log != nil {
		g.Reader.Log.Errorf("access requests: recording the groups of %s: %v", client.GetID(), err)
	}
}

// need records client's memberships and returns the policies it needs approval under.
func (g *PortGuard) need(ctx context.Context, client *clientdata.Client) ([]Policy, error) {
	groups, gerr := g.Groups.GetAll(ctx)
	match := matching(client, groups)
	gating, perr := g.Reader.Read(ctx, []string{client.GetID()}, func() (Gating, error) {
		return g.Source.DeviceGating(ctx, client.GetID(), match)
	})
	if perr == nil && len(gating.Policies) == 0 {
		return nil, nil
	}
	if gerr != nil {
		return nil, gerr
	}
	return needing(gating, perr, client, groups)
}

// RefuseIn is Refuse in the organization of ctx.
func (g *PortGuard) RefuseIn(ctx context.Context, client *clientdata.Client) error {
	req, err := g.need(ctx, client)
	if err != nil {
		return unknownRefusal(client, err)
	}
	if len(req) == 0 {
		return nil
	}
	return Refusal(PublicPortRefusal(client.GetName()))
}

func unknownRefusal(client *clientdata.Client, err error) error {
	return apierrors.APIError{HTTPStatus: http.StatusServiceUnavailable, ErrCode: clients.ErrCodeAccessRequestUnknown,
		Message: fmt.Sprintf("Couldn't check whether the device %s needs approved access requests; trying again later: %v", client.GetName(), err)}
}

// PublicPortRefusal is the message of a refused public port to the device name.
func PublicPortRefusal(name string) string {
	return fmt.Sprintf("The device %s needs approved access requests, so public ports to it are off. Connect with procy connect or in the browser instead.", name)
}

var _ clients.PortGuard = (&PortGuard{}).Refuse

// PortGuard is the PortGuard of the manager's policies and groups.
func (s *Manager) PortGuard() *PortGuard {
	return &PortGuard{Source: s.o.Store, Reader: s.reader, Groups: s.o.Groups}
}

// RefusePublicPort is PortGuard.RefuseIn for the device clientID; nil when there is no such device (the caller
// answers for that).
func (s *Manager) RefusePublicPort(ctx context.Context, clientID string) error {
	c, err := s.o.Clients.GetByID(ctx, clientID)
	if err != nil || c == nil {
		return err
	}
	return s.PortGuard().RefuseIn(ctx, c)
}

// Requires reports whether client, in groups, needs approved access requests under g.
func Requires(g Gating, client *clientdata.Client, groups []*cgroups.ClientGroup) bool {
	return len(requiring(g, client, groups)) > 0
}
