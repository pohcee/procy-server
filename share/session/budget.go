// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import "sync/atomic"

// Budget bounds the memory of a set of streams: what receivers promised their senders and not yet used, and what
// senders keep to resend.
type Budget struct {
	max  int64
	used atomic.Int64
}

// NewBudget makes a budget of max bytes.
func NewBudget(size int64) *Budget { return &Budget{max: size} }

// Used is the bytes taken now.
func (b *Budget) Used() int64 { return b.used.Load() }

// Max is the budget's size.
func (b *Budget) Max() int64 { return b.max }

// take takes n bytes if they fit.
func (b *Budget) take(n int64) bool {
	for {
		u := b.used.Load()
		if u+n > b.max {
			return false
		}
		if b.used.CompareAndSwap(u, u+n) {
			return true
		}
	}
}

// takeUpTo takes at most n bytes, as many as fit, and returns how many.
func (b *Budget) takeUpTo(n int64) int64 {
	for n > 0 {
		u := b.used.Load()
		k := min(n, b.max-u)
		if k <= 0 {
			return 0
		}
		if b.used.CompareAndSwap(u, u+k) {
			return k
		}
	}
	return 0
}

func (b *Budget) release(n int64) {
	if n > 0 {
		b.used.Add(-n)
	}
}

// defaultDialBudget is the budget of streams that Dial makes when DialOptions.Budget is nil.
var defaultDialBudget = NewBudget(DefaultDialMemory)
