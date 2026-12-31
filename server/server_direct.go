package chserver

import (
	"context"
	"net"

	"github.com/pohcee/procy-server/share/direct/stunserver"
)

// runSTUN answers on [direct] stun_listen until ctx ends. A port that can't be opened is logged: everything else runs.
func (s *Server) runSTUN(ctx context.Context) {
	listen := s.config.Direct.STUNListen
	if listen == "" {
		return
	}
	pc, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp", listen)
	if err != nil {
		s.Errorf("[direct] stun_listen: %v", err)
		return
	}
	conn := pc.(*net.UDPConn)
	context.AfterFunc(ctx, func() { _ = conn.Close() })
	s.Infof("STUN answers on %s", conn.LocalAddr())
	go func() { _ = stunserver.Serve(conn) }()
}
