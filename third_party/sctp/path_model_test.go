// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package sctp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestPathModel(t *testing.T) {
	const (
		mtu    = 1200
		rtt    = 40 * time.Millisecond
		window = 400 * mtu
	)
	now := time.Unix(1, 0)
	var p pathModel
	// nothing measured yet: half, as always
	assert.Equal(t, uint32(window/2), p.afterLoss(window, rtt))

	round := func(bytes int) {
		for range 10 {
			now = now.Add(rtt / 10)
			p.acked(bytes/10, mtu, rtt, now)
		}
	}
	p.acked(0, mtu, rtt, now)
	for range 12 {
		round(window)
	}
	// the path carries the whole window: a packet lost now and then takes next to nothing
	assert.InDelta(t, window*lossKeep, p.afterLoss(window, rtt), window/50)
	for range 3 {
		assert.False(t, p.lostOne(mtu))
	}
	// a third of the window only waits somewhere
	assert.InDelta(t, window, p.afterLoss(window*3/2, rtt), window/50)
	// never less than half
	assert.Equal(t, uint32(window*5), p.afterLoss(window*10, rtt))

	// many are lost in a round trip: the path is full, said once per recovery
	full := 0
	for range 100 {
		if p.lostOne(mtu) {
			full++
		}
	}
	assert.Equal(t, 1, full)
	p.afterLoss(window, rtt)
	assert.True(t, p.lostOne(mtu))

	// and forgotten two round trips later
	round(window)
	round(window)
	round(window)
	p.afterLoss(window, rtt)
	assert.False(t, p.lostOne(mtu))
}
