package publicports

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/server/portuse"
)

func TestImpactOpeners(t *testing.T) {
	now := time.Now()
	openers := []portuse.Opener{
		{Username: "backup-bot", ClientID: "c1", Port: 20123, Protocol: "tcp", OpenedBy: "api", ACLClass: "no_list", Times: 41, LastOpenedAt: now},
		{Username: "ida", ClientID: "c1", Port: 20124, Protocol: "tcp", OpenedBy: "api", ACLClass: "", Times: 1, LastOpenedAt: now},
		{ClientID: "c2", Port: 20200, Protocol: "tcp", OpenedBy: "device", ACLClass: "too_wide", Times: 3, LastOpenedAt: now},
		{ClientID: "c2", Port: 20201, Protocol: "udp", OpenedBy: "stored", ACLClass: "no_list", Times: 3, LastOpenedAt: now},
	}
	name := func(id string) string { return "name-" + id }

	list := &Impact{Mode: List}
	list.AddOpeners(openers, name)
	list.Finish()
	assert.Equal(t, []ImpactOpener{{Username: "backup-bot", ClientID: "c1", ClientName: "name-c1", Port: 20123, Protocol: "tcp",
		OpenedBy: "api", Why: WhyNoList, Times: 41, LastOpenedAt: now}}, list.Openers, "a list no wider than /8 stays")
	assert.Equal(t, []ImpactDevice{{ClientID: "c2", ClientName: "name-c2", Port: 20200, Protocol: "tcp", Why: WhyTooWide,
		LastOpenedAt: now}}, list.Devices, "kept tunnels have their opener listed already")
	assert.NotEmpty(t, list.ETag)
	assert.Equal(t, []ImpactTunnel{}, list.Tunnels)

	off := &Impact{Mode: Off}
	off.AddOpeners(openers, name)
	off.Finish()
	assert.Len(t, off.Openers, 2)
	assert.Equal(t, WhyOff, off.Openers[0].Why)

	open := &Impact{Mode: Open}
	open.AddOpeners(openers, name)
	open.Finish()
	assert.True(t, open.Empty())
	assert.Equal(t, "", open.ETag)
}

func TestImpactETag(t *testing.T) {
	a := &Impact{Mode: Off, Tunnels: []ImpactTunnel{{ClientID: "c1", TunnelID: "1", Port: 20000, Why: WhyOff, OpenConnections: 2}},
		Openers: []ImpactOpener{{Username: "u", ClientID: "c1", Port: 20000, Times: 1, LastOpenedAt: time.Now()}}}
	a.Finish()
	b := &Impact{Mode: Off, Tunnels: []ImpactTunnel{{ClientID: "c1", TunnelID: "1", Port: 20000, Why: WhyOff, OpenConnections: 5}},
		Openers: []ImpactOpener{{Username: "u", ClientID: "c1", Port: 20000, Times: 9, LastOpenedAt: time.Now().Add(time.Hour)}}}
	b.Finish()
	assert.Equal(t, a.ETag, b.ETag, "times and counts don't count")

	c := &Impact{Mode: Off, Tunnels: append(b.Tunnels, ImpactTunnel{ClientID: "c1", TunnelID: "2", Port: 20001, Why: WhyOff}), Openers: b.Openers}
	c.Finish()
	assert.NotEqual(t, a.ETag, c.ETag, "a tunnel added in between")
	d := &Impact{Mode: List, Tunnels: b.Tunnels, Openers: b.Openers}
	d.Finish()
	assert.NotEqual(t, a.ETag, d.ETag, "another mode")
}
