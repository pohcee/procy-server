//go:build !sharedstorage_full

package sharedstorage

import (
	"context"
	"time"

	"github.com/pohcee/procy-server/share/storage/gcs"
)

// TODO(shared storage): share/storage v0.2.0 adds gcs.DownscopeRules, ListSoftDeleted and Restore. Once it is
// merged, delete this file and the build constraint of google_gcs_full.go (and of
// server/cloudstorage/shared_wire_full.go).

// Downscope implements Google: with one grant only (gcs.Downscope).
func (g GCS) Downscope(ctx context.Context, source, bucket string, grants []Grant) (string, time.Time, error) {
	if len(grants) != 1 {
		return "", time.Time{}, errNeedsNewGCS
	}
	return gcs.Downscope(ctx, g.HTTP, source, bucket, grants[0].Prefix, grants[0].Write)
}

// ListDeleted implements Google.
func (g GCS) ListDeleted(context.Context, string, string, string) ([]Deleted, error) {
	return nil, errNeedsNewGCS
}

// Restore implements Google.
func (g GCS) Restore(context.Context, string, string, string, int64) error {
	return errNeedsNewGCS
}
