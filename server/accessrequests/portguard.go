package accessrequests

import (
	"context"
	"fmt"
	"net/http"

	apierrors "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/cgroups"
	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/share/logger"
)

// PolicySource lists the policies of the organization of ctx: the Store, or in a device process a reader through
// device_access_policies (only GroupID is needed).
type PolicySource interface {
	Policies(ctx context.Context) ([]Policy, error)
}

// PortGuard refuses public port tunnels to devices that need approved access requests, whoever opens them,
// administrators and the device's own configuration included: a public port is guarded only by its ACL and can't
// check an approval.
type PortGuard struct {
	Policies *PolicyReader
	Groups   GroupLister
}

// NewPortGuard guards with the policies of source (PolicyReader: the last known when they can't be read).
func NewPortGuard(source PolicySource, groups GroupLister, log *logger.Logger) *PortGuard {
	return &PortGuard{Policies: NewPolicyReader(source, log), Groups: groups}
}

// Refuse is a Refusal when client needs approved access requests; when that can't be known (PolicyReader), an
// APIError with clients.ErrCodeAccessRequestUnknown, after which a device's connect skips the tunnel and tries it
// again later; nil otherwise.
func (g *PortGuard) Refuse(client *clientdata.Client) error {
	ctx := client.GetContext()
	if ctx == nil {
		ctx = context.Background()
	}
	return g.RefuseIn(ctx, client)
}

// RefuseIn is Refuse in the organization of ctx.
func (g *PortGuard) RefuseIn(ctx context.Context, client *clientdata.Client) error {
	policies, perr := g.Policies.Read(ctx)
	if perr == nil && len(policies) == 0 {
		return nil
	}
	groups, err := g.Groups.GetAll(ctx)
	if err != nil {
		return unknownRefusal(client, err)
	}
	req, err := needing(policies, perr, client, groups)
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
	return &PortGuard{Policies: s.reader, Groups: s.o.Groups}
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

// Requires reports whether client, in groups, needs approved access requests under policies.
func Requires(policies []Policy, client *clientdata.Client, groups []*cgroups.ClientGroup) bool {
	return len(requiring(policies, client, groups)) > 0
}
