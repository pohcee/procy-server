package chserver

import (
	"context"
	"time"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/server/portuse"
	"github.com/pohcee/procy-server/server/scheduler"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	"github.com/pohcee/procy-server/share/logger"
)

// tunnelActivityRetentionInterval is how often a standalone server deletes the tunnel activity past its retention.
const tunnelActivityRetentionInterval = time.Hour

// setupTunnelActivity makes the recorder of the connections to this server's tunnels, when [server] tunnel_activity
// is on, the server holds tunnels (withTunnels: it has a client listener) and has somewhere to write them.
func (s *Server) setupTunnelActivity(withTunnels bool) {
	w := s.repos.TunnelActivityWriter
	if !s.config.Server.TunnelActivity || !withTunnels || w == nil {
		return
	}
	if _, discard := w.(tunnelactivity.Discard); discard {
		return
	}
	s.activity = tunnelactivity.New(tunnelactivity.Options{
		NodeID: s.cluster.NodeID(),
		Writer: w,
		Log:    logger.NewLogger("tunnel-activity", s.config.Logging.LogOutput, s.config.Logging.LogLevel),
	})
	if p, ok := s.clientService.(*clients.ClientServiceProvider); ok {
		p.SetTunnelActivity(s.activity)
	}
	// which public ports are opened and used is recorded with the tunnel activity, through the same storage
	if pw := s.repos.PortUseWriter; pw != nil {
		s.portUse = portuse.New(portuse.Options{
			NodeID: s.cluster.NodeID(),
			Writer: pw,
			Log:    logger.NewLogger("port-use", s.config.Logging.LogOutput, s.config.Logging.LogLevel),
		})
		if p, ok := s.clientService.(*clients.ClientServiceProvider); ok {
			p.SetPortUse(s.portUse)
		}
	}
}

// runTunnelActivity writes what the tunnels record until ctx is done and, standalone, deletes it after
// tunnelactivity.Retention.
func (s *Server) runTunnelActivity(ctx context.Context) {
	if s.activity != nil {
		go s.activity.Run(ctx)
		s.Infof("tunnel activity is on: connections to tunnels are recorded")
	}
	if s.portUse != nil {
		go s.portUse.Run(ctx)
	}
	if s.activityStore != nil {
		go scheduler.Run(ctx, s.Logger.Fork("tunnel-activity-retention"), tunnelActivityRetention{s.activityStore}, tunnelActivityRetentionInterval)
	}
}

// tunnelActivityRetention deletes the tunnel activity older than tunnelactivity.Retention (standalone).
type tunnelActivityRetention struct {
	store *tunnelactivity.SQLiteStore
}

func (t tunnelActivityRetention) Run(ctx context.Context) error {
	_, err := t.store.DeleteBefore(ctx, time.Now().Add(-tunnelactivity.Retention))
	return err
}
