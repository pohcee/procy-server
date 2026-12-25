package procystorage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/pohcee/procy-server/share/storage/gcs"
)

// Bucket is what the jobs do in Procy storage's bucket.
type Bucket interface {
	// Folders lists the folders directly under prefix, each ending with "/".
	Folders(ctx context.Context, prefix string) ([]string, error)
	// Size sums the sizes of the objects under prefix.
	Size(ctx context.Context, prefix string) (bytes, objects int64, err error)
	// DeleteAll deletes every object under prefix, as listed when it starts (an object written afterwards stays), and
	// returns how many it deleted. Every so many objects, and every few seconds, it asks goOn (nil: never) whether to
	// go on, and stops with ErrDeleteStopped when it says no.
	DeleteAll(ctx context.Context, prefix string, goOn func(ctx context.Context) (bool, error)) (int64, error)
}

// Logs reads the usage logs Google writes of Procy storage's bucket (bucket logging, hourly CSV objects).
type Logs interface {
	// List returns the names of the usage log objects (not the daily storage logs).
	List(ctx context.Context) ([]string, error)
	Open(ctx context.Context, name string) (io.ReadCloser, error)
}

// GCSBucket is the Bucket of a gcs.Client.
type GCSBucket struct{ C *gcs.Client }

// ErrDeleteStopped: DeleteAll stopped because the deletion is no longer due.
var ErrDeleteStopped = errors.New("procy storage: the deletion was stopped: it is no longer due")

// deleteCheckEvery and deleteCheckAfter are how many objects DeleteAll deletes, and how long it deletes, between two
// checks that the deletion is still due.
var (
	deleteCheckEvery = 100
	deleteCheckAfter = 2 * time.Second
)

// Folders implements Bucket.
func (b GCSBucket) Folders(ctx context.Context, prefix string) ([]string, error) {
	var out []string
	err := b.C.List(ctx, prefix, "/", nil, func(p string) error {
		out = append(out, p)
		return nil
	})
	return out, err
}

// Size implements Bucket: live objects only (soft-deleted ones are not the organization's to count).
func (b GCSBucket) Size(ctx context.Context, prefix string) (bytes, objects int64, err error) {
	if prefix == "" {
		return 0, 0, errors.New("procy storage: no folder to measure")
	}
	return b.C.PrefixSize(ctx, prefix)
}

// DeleteAll implements Bucket. It refuses a prefix that isn't a folder, so it never deletes the whole bucket.
func (b GCSBucket) DeleteAll(ctx context.Context, prefix string, goOn func(ctx context.Context) (bool, error)) (int64, error) {
	if prefix == "" || !strings.HasSuffix(prefix, "/") {
		return 0, fmt.Errorf("procy storage: refusing to delete %q: not a folder", prefix)
	}
	type listed struct {
		name string
		gen  int64
	}
	var objs []listed
	if err := b.C.List(ctx, prefix, "", func(o gcs.Object) error {
		objs = append(objs, listed{o.Name, o.Generation})
		return nil
	}, nil); err != nil {
		return 0, err
	}
	var n int64
	checked := time.Now()
	for i, o := range objs {
		if goOn != nil && i > 0 && (i%deleteCheckEvery == 0 || time.Since(checked) >= deleteCheckAfter) {
			ok, err := goOn(ctx)
			if err != nil {
				return n, err
			}
			if !ok {
				return n, ErrDeleteStopped
			}
			checked = time.Now()
		}
		var gen *int64
		if o.gen > 0 {
			gen = &o.gen
		}
		err := b.C.Delete(ctx, o.name, gen)
		switch {
		case errors.Is(err, gcs.ErrNotFound), errors.Is(err, gcs.ErrPrecondition):
			continue // gone already, or written again since the listing: kept
		case err != nil:
			return n, err
		}
		n++
	}
	return n, nil
}

// GCSLogs is the Logs of a gcs.Client of the logs bucket.
type GCSLogs struct{ C *gcs.Client }

// usageLogName matches the names Google gives usage logs: <prefix>_usage_<YYYY_MM_DD_HH_MM_SS>_<id>_v<n>.
var usageLogName = regexp.MustCompile(`_usage_\d{4}_\d{2}_\d{2}_\d{2}_\d{2}_\d{2}_[^/]*_v\d+$`)

// List implements Logs: the usage logs (not the daily storage logs).
func (l GCSLogs) List(ctx context.Context) ([]string, error) {
	var out []string
	err := l.C.List(ctx, "", "", func(o gcs.Object) error {
		if usageLogName.MatchString(o.Name) {
			out = append(out, o.Name)
		}
		return nil
	}, nil)
	return out, err
}

// Open implements Logs.
func (l GCSLogs) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	return l.C.Read(ctx, name, 0, 0, -1)
}

// NewGCS returns the Bucket and Logs (nil without a logs bucket) of cfg, with src's credentials.
func NewGCS(cfg Config, src Source) (Bucket, Logs, error) {
	c, err := gcs.New(gcs.Options{Bucket: cfg.Bucket, Tokens: tokenSource{src}, UserAgent: cfg.UserAgent()})
	if err != nil {
		return nil, nil, err
	}
	if cfg.LogsBucket == "" {
		return GCSBucket{c}, nil, nil
	}
	lc, err := gcs.New(gcs.Options{Bucket: cfg.LogsBucket, Tokens: tokenSource{src}, UserAgent: cfg.UserAgent()})
	if err != nil {
		return nil, nil, err
	}
	return GCSBucket{c}, GCSLogs{lc}, nil
}
