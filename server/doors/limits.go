package doors

import (
	"time"

	"golang.org/x/time/rate"
)

// rateLimiter limits the new connections of one door: perSecond on average, burst at once.
type rateLimiter struct{ l *rate.Limiter }

func newRateLimiter(perSecond, burst int) *rateLimiter {
	return &rateLimiter{l: rate.NewLimiter(rate.Limit(perSecond), burst)}
}

func (r *rateLimiter) allow() bool { return r.l.Allow() }

// giveBack undoes one allow.
func (r *rateLimiter) giveBack() { r.l.AllowN(time.Now(), -1) }
