package chclient

import (
	"context"

	"github.com/denisbrodbeck/machineid"
	"golang.org/x/crypto/ssh"

	clientdirect "github.com/pohcee/procy-server/client/direct"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/direct/introduce"
)

// setupDirect starts direct connections ([direct]). A mistake turns them off and is logged; the client runs on.
func (c *Client) setupDirect() {
	cfg := c.configHolder.Direct
	if cfg.Error != "" {
		c.Errorf("Direct connections are off: the [direct] settings can't be used: %s. Everything else works as usual. "+
			"Correct them and restart rport.", cfg.Error)
		return
	}
	if !cfg.Enabled {
		return
	}
	id := c.configHolder.Client.ID
	if id == "" && c.configHolder.Client.UseSystemID {
		id, _ = machineid.ID() // without one the client doesn't connect either
	}
	m, err := clientdirect.Start(cfg, id, c.configHolder.Client.DataDir, c.Logger.Fork("direct"))
	if err != nil {
		c.Errorf("Direct connections are off: %v", err)
		return
	}
	c.direct = m
}

// directVersion is what the client says at connect: 0 without direct connections.
func (c *Client) directVersion() int {
	if c.direct == nil {
		return 0
	}
	return introduce.DeviceVersion
}

// handleDirectOffer answers a browser's offers; it runs in its own goroutine.
func (c *Client) handleDirectOffer(ctx context.Context, r *ssh.Request) {
	comm.ReplySuccessJSON(c.Logger, r, c.direct.Offer(ctx, r.Payload))
}

func (c *Client) closeDirect() {
	if c.direct != nil {
		c.directClose.Do(c.direct.Close)
	}
}
