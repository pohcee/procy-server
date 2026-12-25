package clients

import (
	"context"
	"errors"
	"fmt"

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

// AttributesSaver is a ClientStore shared by several server instances that can write only the tags and labels of
// client id (kept by the server, changed by an administrator) to its stored record, leaving the rest as stored. It
// returns an error for a client that is not stored (deleted meanwhile): it is not brought back.
type AttributesSaver interface {
	SaveAttributes(ctx context.Context, id string, attributes models.Attributes) error
}

// ConnectAttributesReader marks a ClientStore of a process that sees no changes other processes make (a device
// process): at every connect it reads the device's tags and labels from the store, which an administrator may have
// changed since it cached the device.
type ConnectAttributesReader interface {
	ReadsAttributesAtConnect()
}

// ErrClientGone is returned for a change of a client deleted meanwhile.
var ErrClientGone = errors.New("client not found: it was deleted")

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

// SaveAttributes sets the tags and labels of cl, kept by the server, and saves them. A store shared with other
// instances (AttributesSaver) writes them alone under its row lock, before they are set on cl: a concurrent save of
// what the client reported (which takes the stored ones) can't undo them. Other stores save cl whole. A client
// deleted meanwhile is not brought back (ErrClientGone).
func (r *ClientRepository) SaveAttributes(ctx context.Context, cl *clientdata.Client, attributes models.Attributes) error {
	tid, err := tenantOf(ctx)
	if err != nil {
		return err
	}
	if r.getClient(ctx, tid, cl.GetID()) == nil {
		return ErrClientGone
	}
	if a, ok := attributesSaverOf(r.getStore()); ok {
		if err := a.SaveAttributes(context.WithoutCancel(ctx), cl.GetID(), attributes); err != nil {
			return fmt.Errorf("failed to save client: %w", err)
		}
		cl.SetAttributes(attributes)
		r.updateClient(tid, cl)
		if handlerFn := r.GetPostSaveHandlerFn(); handlerFn != nil {
			handlerFn(cl)
		}
		return nil
	}
	previous := cl.GetAttributes()
	cl.SetAttributes(attributes)
	if err := r.save(ctx, cl, saveReported); err != nil {
		cl.SetAttributes(previous)
		return err
	}
	return nil
}

// saveKind is what a save of a client is for.
type saveKind int

const (
	// saveReported: what the client did or reported (connects, disconnects, tunnels)
	saveReported saveKind = iota
	// saveACL: an administrator changed the client's allowed user groups
	saveACL
)

// storeSave writes cl to store: an ACL change only the ACL when the store can (AdminFieldsSaver: what else is cached
// may be older than what another instance stored, e.g. tags and labels), other saves keeping the stored ACL, tags and
// labels when the store can; else cl whole.
func storeSave(ctx context.Context, store ClientStore, cl *clientdata.Client, kind saveKind) error {
	switch kind {
	case saveReported:
		if k, ok := store.(ACLKeepingSaver); ok {
			return k.SaveKeepingACL(ctx, cl)
		}
	case saveACL:
		if a, ok := store.(AdminFieldsSaver); ok {
			return a.SaveAdminFields(ctx, cl)
		}
	}
	return store.Save(ctx, cl)
}

// storedAttributes returns the tags and labels of the stored record of client id, for a client this repository
// doesn't cache or may hold stale: nil when the store has none, or can't read one client (ClientGetter), or the read
// failed (logged: stores shared by several instances keep the stored ones at the save anyway, ACLKeepingSaver).
// absent is true only when the store answered that it has no record of the client (deleted, or never seen).
func (r *ClientRepository) storedAttributes(ctx context.Context, id string, l *logger.Logger) (attrs *models.Attributes, absent bool) {
	getter, ok := r.getStore().(ClientGetter)
	if !ok {
		return nil, false
	}
	c, err := getter.Get(ctx, id, l)
	if err != nil {
		l.Errorf("reading the stored tags and labels of client %s: %v", id, err)
		return nil, false
	}
	if c == nil {
		return nil, true
	}
	a := c.GetAttributes()
	return &a, false
}

// readsAttributesAtConnect reports whether the store wants a device's tags and labels read at every connect
// (ConnectAttributesReader).
func (r *ClientRepository) readsAttributesAtConnect() bool {
	_, ok := r.getStore().(ConnectAttributesReader)
	return ok
}

// attributesSaverOf returns the AttributesSaver of store, also of one wrapped by KeepConnectionStateOnLoad.
func attributesSaverOf(store ClientStore) (AttributesSaver, bool) {
	switch w := store.(type) {
	case keepConnectionState:
		store = w.ClientStore
	case keepConnectionStateGetter:
		store = w.ClientStore
	}
	a, ok := store.(AttributesSaver)
	return a, ok
}
