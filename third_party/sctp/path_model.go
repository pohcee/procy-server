// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package sctp

import "time"

// pathModel says how far the congestion window goes down when a packet is lost. The standard halves it every time, so
// a line that loses a packet now and then stays nearly empty over a distance. Here the window goes down to what the
// path carried lately (its best rate times its shortest round trip), as TCP Westwood does: what is above that only
// waits in a router. When more than a few packets of a round trip are lost, the path is full, and the window goes
// down as CUBIC's does (RFC 9438), once per recovery.
//
// It is in use when CwndCAStep is set. Changed by Procy: see PROCY.md. The association's lock covers it.
type pathModel struct {
	rates     [10]float64 // bytes per second, of the last round trips
	next      int
	since     time.Time // when the round began that is being counted
	delivered int       // bytes, in that round
	lost      int       // packets, in that round and the one before
	lostPrev  int
	sentPrev  int // packets delivered in the round before
	cut       bool
}

const (
	lossKeep      = 0.97 // of the window, at most, after any loss
	fullKeep      = 0.7  // of the window, when the path is full
	fullShare     = 0.02 // of the packets of a round trip: more lost than this, and it is full
	fullPackets   = 4    // and at least this many
	shortestRound = 10 * time.Millisecond
)

// acked counts what arrived.
func (p *pathModel) acked(bytes int, mtu uint32, rtt time.Duration, now time.Time) {
	if p.since.IsZero() {
		p.since = now

		return
	}
	p.delivered += bytes
	took := now.Sub(p.since)
	if took < max(rtt, shortestRound) {
		return
	}
	p.rates[p.next] = float64(p.delivered) / took.Seconds()
	p.next = (p.next + 1) % len(p.rates)
	p.sentPrev = p.delivered / int(mtu)
	p.since, p.delivered, p.lost, p.lostPrev = now, 0, 0, p.lost
}

// afterLoss is the window after the first loss of a recovery.
func (p *pathModel) afterLoss(cwnd uint32, minRTT time.Duration) uint32 {
	p.cut = false
	var best float64
	for _, r := range p.rates {
		best = max(best, r)
	}
	carried := best * minRTT.Seconds()

	return uint32(min(max(carried, float64(cwnd)/2), float64(cwnd)*lossKeep))
}

// lostOne counts a lost packet. It is true once per recovery, when the path is full.
func (p *pathModel) lostOne(mtu uint32) bool {
	p.lost++
	lost := p.lost + p.lostPrev
	sent := lost + p.sentPrev + p.delivered/int(mtu)
	if p.cut || lost < fullPackets || float64(lost) <= fullShare*float64(sent) {
		return false
	}
	p.cut = true

	return true
}
