package publicports

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// Ports are the public ports a process holds (the client service of the device process).
type Ports interface {
	// CloseRefusedPorts closes the tunnels of tid held by this process that mode refuses, with their connections.
	CloseRefusedPorts(ctx context.Context, tid tenant.ID, mode Mode) ([]Closed, error)
	// PortTenants are the tenants whose clients this process holds.
	PortTenants() []tenant.ID
}

// ProcessEnforcer is the Enforcer of a process: it closes what a tenant's effective mode, read afresh, no longer
// allows among the ports the process holds.
//
// An enforcement whose read of the setting fails is retried in the background (waits from RetryFirstWait to
// RetryLongestWait, one retry per tenant) until a read succeeds, so that a lowered setting is always enforced
// eventually; a later change that fails too keeps the same retry going, from the shortest wait again. Retries run only once SetLifetime is
// called, and end with its context.
type ProcessEnforcer struct {
	policy *Policy
	ports  Ports
	log    *logger.Logger

	mu       sync.Mutex
	life     context.Context // nil: no retries
	retryMin time.Duration
	retryMax time.Duration
	retry    map[tenant.ID]uint64 // the tenants being retried: how often a retry was asked for
}

// The waits between the retries of an enforcement whose read failed.
const (
	RetryFirstWait   = time.Second
	RetryLongestWait = 30 * time.Second
)

// errRead marks an enforcement that failed because the setting couldn't be read (retried).
type errRead struct{ error }

func (e errRead) Unwrap() error { return e.error }

var _ Enforcer = (*ProcessEnforcer)(nil)

// NewEnforcer closes the ports of ports that policy no longer allows.
func NewEnforcer(policy *Policy, ports Ports, log *logger.Logger) *ProcessEnforcer {
	return &ProcessEnforcer{policy: policy, ports: ports, log: log, retryMin: RetryFirstWait, retryMax: RetryLongestWait,
		retry: map[tenant.ID]uint64{}}
}

// Policy is the policy e reads the modes from.
func (e *ProcessEnforcer) Policy() *Policy {
	if e == nil {
		return nil
	}
	return e.policy
}

// Enforce drops tid's cached mode and its fallback (the setting changed: Policy.Forget), reads it again and closes
// what it refuses. A read error closes nothing.
func (e *ProcessEnforcer) Enforce(ctx context.Context, tid tenant.ID) ([]Closed, error) {
	if e == nil {
		return nil, nil
	}
	e.policy.Forget(tid)
	closed, err := e.enforce(ctx, tid)
	e.retryIfUnread(tid, err)
	return closed, err
}

// enforce closes what tid's mode, cached or read now, refuses; never the fallback of a failed read (an error, which
// closes nothing).
func (e *ProcessEnforcer) enforce(ctx context.Context, tid tenant.ID) ([]Closed, error) {
	mode, err := e.policy.fresh(ctx, tid)
	if err != nil {
		return nil, errRead{err}
	}
	closed, err := e.ports.CloseRefusedPorts(ctx, tid, mode)
	if len(closed) > 0 && e.log != nil {
		e.log.Infof("public ports of %q are %s: closed %d tunnel(s)", tid, mode, len(closed))
	}
	return closed, err
}

// EnforceAll enforces every tenant whose clients the process holds (at start, after a reset of the change feed, and
// at a device process's recheck): each mode is read again (Policy.Expire: the fallback of a failed read is kept;
// the caller forgets first what may have changed); errors are logged.
func (e *ProcessEnforcer) EnforceAll(ctx context.Context) {
	if e == nil {
		return
	}
	for _, tid := range e.ports.PortTenants() {
		e.policy.Expire(tid)
		_, err := e.enforce(ctx, tid)
		if err != nil && e.log != nil {
			e.log.Errorf("public ports of %q not enforced: %v", tid, err)
		}
		e.retryIfUnread(tid, err)
	}
}

// SetLifetime turns the retries on: they run until ctx ends. Call it once the process runs.
func (e *ProcessEnforcer) SetLifetime(ctx context.Context) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.life = ctx
}

// SetRetryBackoff sets the shortest and the longest wait between retries (tests).
func (e *ProcessEnforcer) SetRetryBackoff(minWait, maxWait time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.retryMin, e.retryMax = minWait, maxWait
}

// retries is how many tenants are being retried.
func (e *ProcessEnforcer) retries() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.retry)
}

// retryIfUnread retries the enforcement of tid when err says its setting couldn't be read.
func (e *ProcessEnforcer) retryIfUnread(tid tenant.ID, err error) {
	var unread errRead
	if !errors.As(err, &unread) {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.life == nil {
		return
	}
	asks, running := e.retry[tid]
	e.retry[tid] = asks + 1
	if !running {
		go e.retryLoop(e.life, tid, e.retryMin, e.retryMax)
	}
}

// retryLoop enforces tid again, waiting longer each time, until a read succeeds with no retry asked for since the
// attempt began, or ctx ends.
func (e *ProcessEnforcer) retryLoop(ctx context.Context, tid tenant.ID, minWait, maxWait time.Duration) {
	wait := minWait
	e.mu.Lock()
	asks := e.retry[tid]
	e.mu.Unlock()
	for {
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			e.mu.Lock()
			delete(e.retry, tid)
			e.mu.Unlock()
			return
		case <-t.C:
		}
		_, err := e.enforce(ctx, tid)
		var unread errRead
		failed := errors.As(err, &unread)
		if err != nil && e.log != nil {
			e.log.Errorf("public ports of %q not enforced (retried): %v", tid, err)
		}

		e.mu.Lock()
		now := e.retry[tid]
		switch {
		case now != asks: // a later change failed too: from the shortest wait again
			asks, wait = now, minWait
		case failed:
			wait = min(2*wait, maxWait)
		default:
			delete(e.retry, tid)
			e.mu.Unlock()
			return
		}
		e.mu.Unlock()
	}
}
