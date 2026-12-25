package procystorage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/pohcee/procy-server/share/storage/gcs"
)

// Bucket is what the jobs do in Procy storage's bucket.
type Bucket interface {
	// Folders lists the folders directly under prefix, each ending with "/".
	Folders(ctx context.Context, prefix string) ([]string, error)
	// Size sums the sizes of the objects under prefix.
	Size(ctx context.Context, prefix string) (bytes, objects int64, err error)
	// Any reports whether there is an object under prefix.
	Any(ctx context.Context, prefix string) (bool, error)
	// DeleteAll deletes every object under prefix and returns how many it deleted.
	DeleteAll(ctx context.Context, prefix string) (int64, error)
}

// Logs reads the usage logs Google writes of Procy storage's bucket (bucket logging, hourly CSV objects).
type Logs interface {
	// List returns the names of the usage log objects (not the daily storage logs).
	List(ctx context.Context) ([]string, error)
	Open(ctx context.Context, name string) (io.ReadCloser, error)
}

// GCSBucket is the Bucket of a gcs.Client.
type GCSBucket struct{ C *gcs.Client }

var errStop = errors.New("stop")

// Folders implements Bucket.
func (b GCSBucket) Folders(ctx context.Context, prefix string) ([]string, error) {
	var out []string
	err := b.C.List(ctx, prefix, "/", nil, func(p string) error {
		out = append(out, p)
		return nil
	})
	return out, err
}

// Size implements Bucket.
func (b GCSBucket) Size(ctx context.Context, prefix string) (bytes, objects int64, err error) {
	if prefix == "" {
		return 0, 0, errors.New("procy storage: no folder to measure")
	}
	err = b.C.List(ctx, prefix, "", func(o gcs.Object) error {
		bytes += o.Size
		objects++
		return nil
	}, nil)
	return bytes, objects, err
}

// Any implements Bucket.
func (b GCSBucket) Any(ctx context.Context, prefix string) (bool, error) {
	if prefix == "" {
		return false, errors.New("procy storage: no folder to look in")
	}
	found := false
	err := b.C.List(ctx, prefix, "", func(gcs.Object) error {
		found = true
		return errStop
	}, nil)
	if errors.Is(err, errStop) {
		err = nil
	}
	return found, err
}

// DeleteAll implements Bucket. It refuses a prefix that isn't a folder, so it never deletes the whole bucket.
func (b GCSBucket) DeleteAll(ctx context.Context, prefix string) (int64, error) {
	if prefix == "" || !strings.HasSuffix(prefix, "/") {
		return 0, fmt.Errorf("procy storage: refusing to delete %q: not a folder", prefix)
	}
	var names []string
	if err := b.C.List(ctx, prefix, "", func(o gcs.Object) error {
		names = append(names, o.Name)
		return nil
	}, nil); err != nil {
		return 0, err
	}
	var n int64
	for _, name := range names {
		if err := b.C.Delete(ctx, name, nil); err != nil && !errors.Is(err, gcs.ErrNotFound) {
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

// UserAgent is the user agent of the server's own requests to the bucket (measuring, deleting): the usage logs
// show it, and what it did is not counted as an organization's use.
const UserAgent = "procy-server-storage/1"

// NewGCS returns the Bucket and Logs (nil without a logs bucket) of cfg, with src's credentials.
func NewGCS(cfg Config, src Source) (Bucket, Logs, error) {
	c, err := gcs.New(gcs.Options{Bucket: cfg.Bucket, Tokens: tokenSource{src}, UserAgent: UserAgent})
	if err != nil {
		return nil, nil, err
	}
	if cfg.LogsBucket == "" {
		return GCSBucket{c}, nil, nil
	}
	lc, err := gcs.New(gcs.Options{Bucket: cfg.LogsBucket, Tokens: tokenSource{src}, UserAgent: UserAgent})
	if err != nil {
		return nil, nil, err
	}
	return GCSBucket{c}, GCSLogs{lc}, nil
}
