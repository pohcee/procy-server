package clients

import (
	"context"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
)

// AdminFieldsSaver is a ClientStore shared by several server instances that can write only the fields admins set on
// a client (its allowed user groups) to its stored record, leaving the rest as stored. It returns an error for a
// client that is not stored (deleted meanwhile): it is not brought back.
type AdminFieldsSaver interface {
	SaveAdminFields(ctx context.Context, c *clientdata.Client) error
}

// AttributesSaver is a ClientStore shared by several server instances that can write only the tags and labels of a
// client (kept by the server, changed by an administrator) to its stored record, leaving the rest as stored. It returns
// an error for a client that is not stored (deleted meanwhile): it is not brought back.
type AttributesSaver interface {
	SaveAttributes(ctx context.Context, c *clientdata.Client) error
}

// ACLKeepingSaver is a ClientStore shared by several server instances that can save a client keeping the stored
// allowed user groups, tags and labels (and setting them on c), for saves that report what the client did or said:
// they must not write back what an administrator changed on another instance meanwhile.
type ACLKeepingSaver interface {
	SaveKeepingACL(ctx context.Context, c *clientdata.Client) error
}

// SaveAdmin saves a client after an admin changed its allowed user groups: unlike Save, a store shared with other
// instances writes the ACL as given.
func (r *ClientRepository) SaveAdmin(ctx context.Context, cl *clientdata.Client) error {
	return r.save(ctx, cl, saveACL)
}

// SaveAttributes saves a client after its tags and labels were changed on the server: unlike Save, a store shared with
// other instances writes them as given (and only them).
func (r *ClientRepository) SaveAttributes(ctx context.Context, cl *clientdata.Client) error {
	return r.save(ctx, cl, saveAttributes)
}

// saveKind is what a save of a client is for.
type saveKind int

const (
	// saveReported: what the client did or reported (connects, disconnects, tunnels)
	saveReported saveKind = iota
	// saveACL: an administrator changed the client's allowed user groups
	saveACL
	// saveAttributes: the client's tags and labels were changed on the server
	saveAttributes
)

// storeSave writes cl to store: a change of tags and labels only them when the store can, an ACL change as given,
// other saves keeping the stored ACL, tags and labels when the store can.
func storeSave(ctx context.Context, store ClientStore, cl *clientdata.Client, kind saveKind) error {
	switch kind {
	case saveReported:
		if k, ok := store.(ACLKeepingSaver); ok {
			return k.SaveKeepingACL(ctx, cl)
		}
	case saveAttributes:
		if a, ok := store.(AttributesSaver); ok {
			return a.SaveAttributes(ctx, cl)
		}
	case saveACL:
	}
	return store.Save(ctx, cl)
}

// storedAttributes returns the tags and labels of the stored record of client id, for a client this repository
// doesn't cache: nil when the store has none, or can't read one client (ClientGetter), or the read failed (logged:
// stores shared by several instances keep the stored ones at the save anyway, ACLKeepingSaver).
func (r *ClientRepository) storedAttributes(ctx context.Context, id string, l *logger.Logger) *models.Attributes {
	getter, ok := r.getStore().(ClientGetter)
	if !ok {
		return nil
	}
	c, err := getter.Get(ctx, id, l)
	if err != nil {
		l.Errorf("reading the stored tags and labels of client %s: %v", id, err)
		return nil
	}
	if c == nil {
		return nil
	}
	a := c.GetAttributes()
	return &a
}
