package portuse

import (
	"context"
	"encoding/json"
	"time"

	"github.com/pohcee/procy-server/share/tenant"
)

// Openers: who opened public ports (connections step 2, I-6), one row per organization, user, device, port and
// protocol, kept OpenerRetention. They are read only by the organization's administrators, through the impact list
// of the public ports setting (who would be affected by turning ports down). A device's own remotes and the tunnels
// kept from a device's previous session have no user.

// OpenerRetention is how long an opener is kept after its last open.
const OpenerRetention = 35 * 24 * time.Hour

// OpenerItem is what a node adds to an opener's row: opens to add, the latest one's time and classification.
type OpenerItem struct {
	// Key is unique per item: a store that has taken it ignores it when it comes again.
	Key          string    `json:"key"`
	Tenant       tenant.ID `json:"tenant_id"`
	Username     string    `json:"username"`
	ClientID     string    `json:"client_id"`
	Port         int       `json:"port"`
	Protocol     string    `json:"protocol"`
	OpenedBy     string    `json:"opened_by"`
	ACLClass     string    `json:"acl_class"`
	Refused      string    `json:"refused"`
	Times        int64     `json:"times"`
	LastOpenedAt time.Time `json:"last_opened_at"`
}

// OpenerWriter is a Writer that also stores openers. The Counter writes openers only to a Writer that is one.
type OpenerWriter interface {
	WriteOpeners(ctx context.Context, items []OpenerItem) error
}

// Opener is who opened a public port of the organization, as its administrators read it.
type Opener struct {
	Username     string    `json:"username"`
	ClientID     string    `json:"client_id"`
	Port         int       `json:"port"`
	Protocol     string    `json:"protocol"`
	OpenedBy     string    `json:"opened_by"`
	ACLClass     string    `json:"acl_class"` // publicports.Why(Open, acl) at the last open: "", "no_list" or "too_wide"
	Refused      string    `json:"refused"`   // "": opened; else the code it was refused with
	Times        int64     `json:"times"`
	LastOpenedAt time.Time `json:"last_opened_at"`
}

// OpenerReader reads the openers of the context's tenant last seen since a time.
type OpenerReader interface {
	Openers(ctx context.Context, since time.Time) ([]Opener, error)
}

// Payload returns it as ingest_port_openers takes it (one item of its batch).
func (it OpenerItem) Payload() ([]byte, error) {
	it.OpenedBy = validOpenedBy(it.OpenedBy)
	it.LastOpenedAt = it.LastOpenedAt.UTC()
	return json.Marshal(it)
}

type openerKey struct {
	tenant             tenant.ID
	username, clientID string
	port               int
	protocol           string
}
