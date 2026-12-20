package chclient

import (
	"golang.org/x/crypto/ssh"

	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/models"
)

// What [connections] refuses (share/session/PROTOCOL.md section 9). The device's own rejection is the guarantee;
// the server is told at connect (ConnectionRequest.Refuses) only so that it can answer early and clearly.

// remotesIgnored is logged once when [connections] accept_from_server = false makes the client's own remotes unusable.
const remotesIgnored = "remotes are ignored: [connections] accept_from_server = false"

func (c *Client) acceptsServer() bool {
	return c.configHolder.Connections.AcceptsServer()
}

func (c *Client) acceptsPeople() bool {
	return c.configHolder.Connections.AcceptsPeople()
}

// refuses is ConnectionRequest.Refuses: nil when the client accepts both, so the request is the one of before.
func (c *Client) refuses() []string {
	var r []string
	if !c.acceptsServer() {
		r = append(r, chshare.RefuseServer)
	}
	if !c.acceptsPeople() {
		r = append(r, chshare.RefusePeople)
	}
	return r
}

// requestRemotes is the client's own remotes for the connection request: none when it refuses the server, whose
// public ports they would be (logged once).
func (c *Client) requestRemotes() []*models.Remote {
	remotes := c.configHolder.Client.Tunnels
	if c.acceptsServer() || len(remotes) == 0 {
		return remotes
	}
	c.remotesIgnoredOnce.Do(func() { c.Errorf(remotesIgnored) })
	return nil
}

// rejectRefused rejects ch as refused (ssh.Prohibited, "procy-refused: what"), with a log line.
func (c *Client) rejectRefused(ch ssh.NewChannel, what, setting string) {
	c.Errorf("Rejecting a %s channel: [connections] %s = false", ch.ChannelType(), setting)
	if err := ch.Reject(ssh.Prohibited, chshare.RefusedPrefix+" "+what); err != nil {
		c.Errorf("Failed to reject stream: %v", err)
	}
}
