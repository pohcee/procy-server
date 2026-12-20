package chserver

import (
	"context"

	"github.com/pohcee/procy-server/server/doors"
)

// setupDoors makes the doors service when [doors] is enabled and the doors are stored ([doors] enabled opens
// Repositories.Doors); nil otherwise, and then nothing of doors is served or sent to any client.
func (s *Server) setupDoors() error {
	if !s.config.Doors.Enabled || s.repos.Doors == nil {
		return nil
	}
	o := doors.ServiceOptions{
		Store:    s.repos.Doors,
		Clients:  s.clientService,
		Meter:    s.meter,
		Activity: s.activity,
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
	svc, err := doors.NewService(o)
	if err != nil {
		return err
	}
	s.doors = svc
	return nil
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
		s.Infof("local doors are on")
	}
}
