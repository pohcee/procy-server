package chserver

import (
	"context"

	"github.com/pohcee/procy-server/server/doors"
	"github.com/pohcee/procy-server/share/tenant"
)

// DoorsOpts are the parts of the doors service that a node of a cluster brings.
type DoorsOpts struct {
	// Devices reads the doors where Repositories.Doors can't (a device process); nil: Repositories.Doors.
	Devices doors.DeviceStore
	// StoredClient reads the name and key of a client that isn't connected here (doors.ServiceOptions.StoredClient).
	StoredClient func(ctx context.Context, id string) (name, key string)
	// Cluster reaches the nodes of the entry clients (a process that serves the API); nil: none.
	Cluster doors.Cluster
	// Remote reaches exit clients connected to other nodes; nil: only those connected here.
	Remote doors.ExitOpener
}

// setupDoors makes the doors service when [doors] is enabled and the doors can be read: they are stored ([doors]
// enabled opens Repositories.Doors), or cluster reads them; without, nothing of doors is served or sent to any client.
// ctx is the server's.
func (s *Server) setupDoors(ctx context.Context, cluster *DoorsOpts) error {
	if cluster == nil {
		cluster = &DoorsOpts{}
	}
	if !s.config.Doors.Enabled || (s.repos.Doors == nil && cluster.Devices == nil) {
		return nil
	}
	o := doors.ServiceOptions{
		Store:        s.repos.Doors,
		Devices:      cluster.Devices,
		StoredClient: cluster.StoredClient,
		Cluster:      cluster.Cluster,
		Clients:      s.clientService,
		Meter:        s.meter,
		Activity:     s.activity,
		Limits: doors.Limits{
			MaxConnections: s.config.Doors.MaxConnections,
			NewPerSecond:   s.config.Doors.NewPerSecond,
			Burst:          s.config.Doors.Burst,
			MaxPerClient:   s.config.Doors.MaxPerClient,
			SetupTimeout:   s.config.Doors.SetupTimeout,
		},
		Log: s.Logger.Fork("doors"),
	}
	if s.enforcer != nil {
		o.Transfer = s.enforcer
	}
	if cluster.Remote != nil {
		o.Opener = &doors.NodeOpener{Clients: s.clientService, Remote: cluster.Remote}
	}
	svc, err := doors.NewService(o)
	if err != nil {
		return err
	}
	s.doors = svc
	s.peerDoors = peerDoors{Service: svc, life: ctx, changes: newDoorChanges(ctx)}
	return nil
}

// peerDoors is the doors service as other nodes call it.
type peerDoors struct {
	*doors.Service
	life    context.Context //nolint:containedctx // the server's: a change is applied after its call was answered
	changes *doorChanges
}

// PeerChanged implements doors.Node: what the door no longer allows ends at once, also while an entry client that is
// slow to answer put_doors holds up an earlier change; the entry clients are synced after it.
func (p peerDoors) PeerChanged(ctx context.Context, doorID string) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return
	}
	go p.Recheck(tenant.WithID(p.life, tid), doorID)
	p.changes.add(doorChangedHere{p.Service}, tid, doorID)
}

// doorChangedHere applies a change on this node only: the process that made it tells the others.
type doorChangedHere struct{ service *doors.Service }

func (d doorChangedHere) Changed(ctx context.Context, doorID string) {
	d.service.ChangedHere(ctx, doorID)
}

// clientDoors is the doors service for the client listener; a nil interface without doors.
func (s *Server) clientDoors() ClientDoors {
	if s.doors == nil {
		return nil
	}
	return s.doors
}

// apiDoors is the doors service for the API; a nil interface without doors.
func (s *Server) apiDoors() DoorsService {
	if s.doors == nil {
		return nil
	}
	return s.doors
}

// runDoors syncs the entry clients every doors.SyncEvery.
func (s *Server) runDoors(ctx context.Context) {
	if s.doors != nil && s.clientListener != nil {
		go s.doors.Run(ctx)
		s.Infof("tunnels between devices are on")
	}
}
