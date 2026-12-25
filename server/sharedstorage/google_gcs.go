package sharedstorage

import (
	"context"
	"errors"
	"time"

	"github.com/pohcee/procy-server/share/storage/gcs"
)

var errEnough = errors.New("enough")

func (g GCS) client(source, bucket string) (*gcs.Client, error) {
	return gcs.New(gcs.Options{Bucket: bucket, Endpoint: g.Endpoint, Tokens: gcs.StaticToken(source), HTTP: g.HTTP,
		UserAgent: g.UserAgent, Attempts: 3, Backoff: 500 * time.Millisecond})
}

// Downscope implements Google (gcs.DownscopeRules).
func (g GCS) Downscope(ctx context.Context, source, bucket string, grants []Grant) (string, time.Time, error) {
	rules := make([]gcs.Rule, 0, len(grants))
	for _, gr := range grants {
		rules = append(rules, gcs.Rule{Prefix: gr.Prefix, Write: gr.Write})
	}
	return gcs.DownscopeRules(ctx, g.HTTP, source, bucket, rules)
}

// ListDeleted implements Google.
func (g GCS) ListDeleted(ctx context.Context, source, bucket, prefix string) ([]Deleted, error) {
	c, err := g.client(source, bucket)
	if err != nil {
		return nil, err
	}
	out := []Deleted{}
	err = c.ListSoftDeleted(ctx, prefix, func(o gcs.Object) error {
		if len(out) >= MaxDeletedListed {
			return errEnough
		}
		out = append(out, Deleted{Name: o.Name, Size: o.Size, Generation: o.Generation, DeletedAt: o.SoftDeleteTime,
			HardDeleteAt: o.HardDeleteTime})
		return nil
	})
	if err == errEnough { //nolint:errorlint // ours, never wrapped
		err = nil
	}
	return out, err
}

// Restore implements Google.
func (g GCS) Restore(ctx context.Context, source, bucket, name string, generation int64) error {
	c, err := g.client(source, bucket)
	if err != nil {
		return err
	}
	_, err = c.Restore(ctx, name, generation)
	if errors.Is(err, gcs.ErrNotFound) {
		// restored a moment ago (the restored object has a new generation): done
		return nil
	}
	return err
}
