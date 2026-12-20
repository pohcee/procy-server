package publicports

import (
	"context"

	"github.com/pohcee/procy-server/share/tenant"
)

// Effective is tid's effective mode: the lower of its stored mode (Open when it has no row) and Max. The value is
// cached per tenant until Expire or Forget (never after DontCache). When the store can't be read and nothing is cached, it is the last mode
// read for tid unless the setting changed since (Policy: known); with none, an error, which refuses new ports and
// closes none. A nil Policy reads Open for every tenant; a Policy without a store reads Max.
func (p *Policy) Effective(ctx context.Context, tid tenant.ID) (Mode, error) {
	return p.effective(ctx, tid, true)
}

// fresh is Effective without the fallback: a cached mode or one read now (enforcement acts on nothing older).
func (p *Policy) fresh(ctx context.Context, tid tenant.ID) (Mode, error) {
	return p.effective(ctx, tid, false)
}

func (p *Policy) effective(ctx context.Context, tid tenant.ID, fallback bool) (Mode, error) {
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
	gen, changes := p.gen, p.changes
	p.mu.Unlock()

	st, ok, err := p.store.Get(tenant.WithID(ctx, tid))
	if err != nil {
		if fallback {
			p.mu.Lock()
			m, known := p.known[tid] // none once Forget has dropped it, even during this read
			p.mu.Unlock()
			if known {
				if p.log != nil {
					p.log.Errorf("public ports: can't read the setting of %q, the last known (%s) applies: %v", tid, m, err)
				}
				return m, nil
			}
		}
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
	// an Expire or a Forget since the read began: the value may be older than the change, so it isn't cached; after
	// a Forget it isn't the fallback either
	if p.gen == gen && !p.uncached {
		p.cache[tid] = m
	}
	if p.changes == changes {
		p.known[tid] = m
	}
	return m, nil
}
