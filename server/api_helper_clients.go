package chserver

import (
	"context"

	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/clients/targeting"
	"github.com/pohcee/procy-server/server/dispatch"
)

// The targeting names under their old names.
var (
	ErrRequestIncludesMultipleTargetingParams = targeting.ErrRequestIncludesMultipleTargetingParams
	ErrRequestMissingTargetingParams          = targeting.ErrRequestMissingTargetingParams
	ErrMissingTagsInMultiJobRequest           = targeting.ErrMissingTagsInMultiJobRequest
)

type TargetingParams = targeting.Params

// targets resolves targeting options with the API's client service and client groups.
func (al *APIListener) targets() targeting.Resolver {
	return targeting.Resolver{Clients: al.clientService, Groups: al.clientGroupProvider}
}

func (al *APIListener) getOrderedClientsWithValidation(ctx context.Context, params TargetingParams) ([]*clientdata.Client, int, error) {
	return al.targets().Resolve(ctx, params)
}

// activeClient returns the connected client with the id in the tenant of ctx, or nil. It is for work on a client: for
// one that lost its connection a moment ago it waits a little, as the client is probably connecting again (the server
// it was connected to restarts). Any other client that isn't connected is nil at once.
func (al *APIListener) activeClient(ctx context.Context, id string) (client *clientdata.Client, err error) {
	waiting := false
	al.grace.Retry(ctx, func() bool {
		client, err = al.clientService.GetActiveByID(ctx, id)
		if err != nil || client != nil {
			return false
		}
		if !waiting {
			c, getErr := al.clientService.GetByID(ctx, id)
			if getErr != nil || c == nil || !c.DisconnectedWithin(dispatch.RecentlyConnected) {
				return false
			}
			waiting = true
			al.Infof("client %s lost its connection a moment ago; waiting for it for up to %s", id, al.grace.For)
		}
		return true
	})
	return client, err
}

// activeClientTunnel returns the client as activeClient does, and its tunnel with the id, or nil. The ids of tunnels
// may start over when a client connects again: if it did while this waited, its tunnel is returned only if it is the
// same as the one that had the id before. A tunnel that another process holds and opened a moment ago may be in the
// database before this process hears of it: the client is read again before its tunnel is said not to exist.
func (al *APIListener) activeClientTunnel(ctx context.Context, clientID, tunnelID string) (*clientdata.Client, *clienttunnel.Tunnel, error) {
	before, err := al.clientService.GetByID(ctx, clientID)
	if err != nil || before == nil {
		return nil, nil, err
	}
	if al.clientService.FindTunnel(before, tunnelID) == nil && before.IsConnected() && before.GetConnection() == nil {
		if err := al.clientService.GetRepo().Refresh(ctx, clientID); err != nil {
			return nil, nil, err
		}
		before, err = al.clientService.GetByID(ctx, clientID)
		if err != nil || before == nil {
			return nil, nil, err
		}
	}
	was := ""
	if t := al.clientService.FindTunnel(before, tunnelID); t != nil {
		was = t.Remote.String()
	}
	client, err := al.activeClient(ctx, clientID)
	if err != nil || client == nil {
		return nil, nil, err
	}
	tunnel := al.clientService.FindTunnel(client, tunnelID)
	if tunnel != nil && tunnel.Remote.String() != was {
		tunnel = nil
	}
	return client, tunnel, nil
}
