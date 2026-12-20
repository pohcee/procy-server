package publicports

import (
	"context"

	"github.com/pohcee/procy-server/share/tenant"
)

// Effective is tid's effective mode: the lower of its stored mode (Open when it has no row) and Max. The value is
// cached per tenant until Forget. An error (the store couldn't be read and nothing is cached) refuses new ports and
// closes none. A nil Policy reads Open for every tenant; a Policy without a store reads Max.
func (p *Policy) Effective(ctx context.Context, tid tenant.ID) (Mode, error) {
	if p == nil {
		return Open, nil
	}
	if p.store == nil {
		return p.max, nil
	}
	p.mu.Lock()
	if m, ok := p.cache[tid]; ok {
		p.mu.Unlock()
		return m, nil
	}
	gen := p.gen
	p.mu.Unlock()

	st, ok, err := p.store.Get(tenant.WithID(ctx, tid))
	if err != nil {
		if p.log != nil {
			p.log.Errorf("public ports: can't read the setting of %q: %v", tid, err)
		}
		return "", err
	}
	stored := Open
	if ok {
		stored = st.Mode
	}
	m := Min(stored, p.max)

	p.mu.Lock()
	defer p.mu.Unlock()
	// a Forget since the read began: the value may be older than the change, so it isn't kept
	if p.gen == gen {
		p.cache[tid] = m
	}
	return m, nil
}
