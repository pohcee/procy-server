package publicports

import (
	"context"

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
type ProcessEnforcer struct {
	policy *Policy
	ports  Ports
	log    *logger.Logger
}

var _ Enforcer = (*ProcessEnforcer)(nil)

// NewEnforcer closes the ports of ports that policy no longer allows.
func NewEnforcer(policy *Policy, ports Ports, log *logger.Logger) *ProcessEnforcer {
	return &ProcessEnforcer{policy: policy, ports: ports, log: log}
}

// Policy is the policy e reads the modes from.
func (e *ProcessEnforcer) Policy() *Policy {
	if e == nil {
		return nil
	}
	return e.policy
}

// Enforce drops tid's cached mode, reads it again and closes what it refuses. A read error closes nothing.
func (e *ProcessEnforcer) Enforce(ctx context.Context, tid tenant.ID) ([]Closed, error) {
	if e == nil {
		return nil, nil
	}
	e.policy.Forget(tid)
	mode, err := e.policy.Effective(ctx, tid)
	if err != nil {
		return nil, err
	}
	closed, err := e.ports.CloseRefusedPorts(ctx, tid, mode)
	if len(closed) > 0 && e.log != nil {
		e.log.Infof("public ports of %q are %s: closed %d tunnel(s)", tid, mode, len(closed))
	}
	return closed, err
}

// EnforceAll enforces every tenant whose clients the process holds (at start, and when changes may have been
// missed); errors are logged.
func (e *ProcessEnforcer) EnforceAll(ctx context.Context) {
	if e == nil {
		return
	}
	for _, tid := range e.ports.PortTenants() {
		if _, err := e.Enforce(ctx, tid); err != nil && e.log != nil {
			e.log.Errorf("public ports of %q not enforced: %v", tid, err)
		}
	}
}
