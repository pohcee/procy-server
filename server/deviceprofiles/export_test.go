package deviceprofiles

import "context"

// Sync sends a device its settings if it needs them, and SyncAll every device of the tenant, one after another.
func (s *Service) Sync(ctx context.Context, clientID string) error {
	return s.sync(ctx, false, map[string]bool{clientID: true})
}

func (s *Service) SyncAll(ctx context.Context) error { return s.sync(ctx, true, nil) }

func (s *Service) sync(ctx context.Context, all bool, ids map[string]bool) error {
	jobs, err := s.jobs(ctx, all, ids)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if err := s.push(ctx, &j.d, j.set, false); err != nil {
			return err
		}
	}
	return nil
}
