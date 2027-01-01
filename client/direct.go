package chclient

import (
	"context"
	"encoding/json"

	"github.com/denisbrodbeck/machineid"
	"golang.org/x/crypto/ssh"

	clientdirect "github.com/pohcee/procy-server/client/direct"
	"github.com/pohcee/procy-server/share/comm"
	sharedirect "github.com/pohcee/procy-server/share/direct"
	"github.com/pohcee/procy-server/share/direct/introduce"
	"github.com/pohcee/procy-server/share/session"
)

// setupDirect prepares direct connections. Everything about them is set in Procy (introduce.Settings); without any setting
// and without a tunnel that wants one, nothing runs.
func (c *Client) setupDirect() {
	id := c.configHolder.Client.ID
	if id == "" && c.configHolder.Client.UseSystemID {
		id, _ = machineid.ID() // without one the client doesn't connect either
	}
	m, err := clientdirect.New(id, c.configHolder.Client.DataDir, c.Logger.Fork("direct"))
	if err != nil {
		c.Errorf("No direct connections: %v", err)
		return
	}
	c.direct = m
}

// directVersion is what the client says at connect.
func (c *Client) directVersion() int {
	if c.direct == nil {
		return 0
	}
	return introduce.RelayVersion
}

// directLinks are the direct links to other Procy programs; nil without.
func (c *Client) directLinks() session.Links {
	if c.direct == nil {
		return nil
	}
	return c.direct.Links()
}

// directRefused says why this device's own configuration doesn't let web pages reach target; "": it does. Whoever sets a
// tunnel up in Procy decides who gets in, as with the connections that the server makes itself.
func (c *Client) directRefused(target string) string {
	if !c.configHolder.Connections.AcceptsServer() {
		return "accept_from_server"
	}
	if _, allowed, err := TunnelAllowedAddrs(c.configHolder.Client.TunnelAllowed, target); err != nil || !allowed {
		return "tunnel_allowed"
	}
	return ""
}

// handlePutDirect takes the device's settings for direct connections, and answers when they are in use.
func (c *Client) handlePutDirect(ctx context.Context, r *ssh.Request) {
	var s introduce.Settings
	if err := json.Unmarshal(r.Payload, &s); err != nil {
		comm.ReplyError(c.Logger, r, err)
		return
	}
	why := ""
	if s.Target != "" {
		if why = c.directRefused(s.Target); why != "" {
			c.Errorf("Web pages don't reach %s through a direct tunnel: %s in this device's configuration doesn't allow it", s.Target, why)
			s.Target = ""
		}
	}
	c.directRefusal.Store(&why)
	wait := c.direct.Set(s) // here, so that the last request wins
	go func() { comm.ReplySuccessJSON(c.Logger, r, c.directState(wait(ctx))) }()
}

func (c *Client) directState(s introduce.State) introduce.State {
	if why := c.refusal(); why != "" && s.State == introduce.StateOff {
		s.State, s.Detail = introduce.StateRefused, why
	}
	return s
}

func (c *Client) refusal() string {
	if p := c.directRefusal.Load(); p != nil {
		return *p
	}
	return ""
}

// handleDirectCheck says how direct connections are now.
func (c *Client) handleDirectCheck(ctx context.Context, r *ssh.Request) {
	comm.ReplySuccessJSON(c.Logger, r, c.directState(c.direct.State(ctx, true)))
}

// handleDirectOffer answers a browser's offers.
func (c *Client) handleDirectOffer(ctx context.Context, r *ssh.Request) {
	if c.refusal() != "" {
		comm.ReplySuccessJSON(c.Logger, r, clientdirect.Failed(sharedirect.CodeOwner, "the device's own configuration refuses direct connections"))
		return
	}
	comm.ReplySuccessJSON(c.Logger, r, c.direct.Offer(ctx, r.Payload))
}

func (c *Client) closeDirect() {
	if c.direct != nil {
		c.directClose.Do(c.direct.Close)
	}
}

// handleDirectRelay takes a browser that comes through the server. What it may reach was checked with the setting, and the
// browser's token is checked by the process that serves it.
func (c *Client) handleDirectRelay(ch ssh.NewChannel) {
	if c.direct == nil || c.refusal() != "" {
		_ = ch.Reject(ssh.Prohibited, "this device doesn't take browsers through the server")
		return
	}
	stream, reqs, err := ch.Accept()
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	c.direct.Relay(stream)
}
