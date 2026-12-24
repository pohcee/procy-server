package recordings

import (
	"bytes"
	"context"
	"encoding/base32"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pohcee/procy-server/server/recordings/blobstore"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// The pictures of a desktop recording are kept as blobs outside the database (see blobstore), each sealed with the
// recording's key and bound to its organization, recording and number. The recording's row stays in the database and
// counts its blobs. The order of writes never leaves data that nobody knows of:
//
//   - a blob is counted in its row first, then written; if the write fails, the count is taken back;
//   - deleting marks the row, deletes the blobs, then the row;
//   - the sweeper deletes blobs that no row counts once they are a day old, finishes deletions that stopped halfway,
//     and marks ended recordings whose blobs are gone.

// DesktopRow is what the blobs need of a desktop recording's row.
type DesktopRow struct {
	ID string
	// Blobs is how many blobs the row counts: numbers 0 to Blobs-1.
	Blobs int
	// Ended: the recording takes no more blobs.
	Ended bool
	// Deleting: a deletion started; the row goes once its blobs are gone.
	Deleting bool
	// MissingBlobs is how many of its blobs the sweeper found missing last.
	MissingBlobs int
}

// DesktopRows keeps the rows of desktop recordings. Every method but Tenants is scoped to the tenant of its context.
type DesktopRows interface {
	// Tenants returns the organizations that may have recordings.
	Tenants(ctx context.Context) ([]tenant.ID, error)
	// DesktopRows returns all desktop recordings of the organization.
	DesktopRows(ctx context.Context) ([]DesktopRow, error)
	// CountBlob counts blob p.Seq, which must be the next one (p.Seq == Blobs), of p.StoredBytes in a recording that is
	// being recorded, in its totals and the organization's usage, and keeps p in its list of parts. It returns ErrEnded
	// (also for a recording that is being deleted or gone), ErrSessionFull or ErrOrganizationFull, and counts nothing
	// then. The limits are checked in the same transaction as the count.
	CountBlob(ctx context.Context, id string, p Part, limits Limits) error
	// UncountBlob takes back the count of blob seq, the last one counted, when it couldn't be written.
	UncountBlob(ctx context.Context, id string, seq int, size int64) error
	// StartDelete marks an ended recording as being deleted. It returns ErrNotFound or ErrInProgress; a recording
	// marked already is not an error.
	StartDelete(ctx context.Context, id string) error
	// DeleteRow deletes the row of a recording marked as being deleted. A row that is gone is not an error.
	DeleteRow(ctx context.Context, id string) error
	// MarkMissing records how many of the recording's blobs are missing (0: none).
	MarkMissing(ctx context.Context, id string, missing int) error
}

// Errors of desktop blobs.
var (
	// ErrBlobMissing: the blob of a counted picture is gone.
	ErrBlobMissing = errors.New("recordings: a part of the recording is missing")
	// ErrBlobChanged: the blob was changed, cut short, or belongs to another recording or organization.
	ErrBlobChanged = errors.New("recordings: a part of the recording was changed, or belongs elsewhere")
)

// BlobOverhead is what each blob counts toward the limits in addition to its size.
const BlobOverhead = 256

// OrphanAge is how old a blob that no row counts must be before the sweeper deletes it: a day, so that nothing a
// recorder is writing right now, or a store whose clock is off, loses a blob.
const OrphanAge = 24 * time.Hour

// leftoverAge is how old the parts of an interrupted write must be before they are removed.
const leftoverAge = time.Hour

// MaxBlobPlain is the most a desktop blob holds before it is sealed.
const MaxBlobPlain = blobstore.MaxBlobBytes - 64

const desktopPrefix = "desktop/"

// segment names a tenant or recording in a blob name: as it is if it is short and of a-z, 0-9, '_' and '-', otherwise
// '=' and its bytes in lower-case base32. Two different values never have the same segment, and case can't mix them.
func segment(v string) (string, error) {
	if plainSegment(v) {
		return v, nil
	}
	s := "=" + segmentEncoding.EncodeToString([]byte(v))
	if v == "" || len(s) > 200 {
		return "", fmt.Errorf("recordings: %q can't be part of a blob name", v)
	}
	return s, nil
}

var segmentEncoding = base32.NewEncoding("0123456789abcdefghijklmnopqrstuv").WithPadding(base32.NoPadding)

func plainSegment(v string) bool {
	if v == "" || len(v) > 64 {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// unsegment reverses segment; it refuses what segment wouldn't have made.
func unsegment(s string) (string, bool) {
	if !strings.HasPrefix(s, "=") {
		return s, plainSegment(s)
	}
	b, err := segmentEncoding.DecodeString(s[1:])
	if err != nil || len(b) == 0 {
		return "", false
	}
	if again, err := segment(string(b)); err != nil || again != s {
		return "", false
	}
	return string(b), true
}

// orgBlobPrefix is where the blobs of an organization are.
func orgBlobPrefix(tid tenant.ID) (string, error) {
	t, err := segment(string(tid))
	if err != nil {
		return "", err
	}
	return desktopPrefix + t + "/", nil
}

// recordingBlobPrefix is where the blobs of a recording are.
func recordingBlobPrefix(tid tenant.ID, id string) (string, error) {
	org, err := orgBlobPrefix(tid)
	if err != nil {
		return "", err
	}
	r, err := segment(id)
	if err != nil {
		return "", err
	}
	return org + r + "/", nil
}

// desktopBlobName is the name of blob seq of a recording: desktop/<organization>/<recording>/<seq>, the number with
// ten digits so that names sort by it.
func desktopBlobName(tid tenant.ID, id string, seq int) (string, error) {
	if seq < 0 || seq > 9_999_999_999 {
		return "", fmt.Errorf("recordings: blob number %d out of range", seq)
	}
	p, err := recordingBlobPrefix(tid, id)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s%010d", p, seq), nil
}

// parseDesktopBlobName reverses desktopBlobName.
func parseDesktopBlobName(name string) (tenant.ID, string, int, bool) {
	parts := strings.Split(strings.TrimPrefix(name, desktopPrefix), "/")
	if !strings.HasPrefix(name, desktopPrefix) || len(parts) != 3 || len(parts[2]) != 10 {
		return "", "", 0, false
	}
	tid, ok1 := unsegment(parts[0])
	id, ok2 := unsegment(parts[1])
	seq, err := strconv.Atoi(parts[2])
	if !ok1 || !ok2 || err != nil || seq < 0 || strings.ContainsAny(parts[2], "+-") {
		return "", "", 0, false
	}
	return tenant.ID(tid), id, seq, true
}

// blobAdditionalData binds a sealed blob to its place. Its own domain, so that a blob is never taken for a terminal
// chunk, nor one for the other.
func blobAdditionalData(tid tenant.ID, id string, seq int) []byte {
	return []byte("procy desktop recording\x00" + string(tid) + "\x00" + id + "\x00" + strconv.Itoa(seq))
}

// sealBlob encrypts the picture data of blob seq of a recording with its key.
func sealBlob(key []byte, tid tenant.ID, id string, seq int, plain []byte) ([]byte, error) {
	if len(plain) > MaxBlobPlain {
		return nil, blobstore.ErrTooLarge
	}
	return sealWith(key, blobAdditionalData(tid, id, seq), plain)
}

// openBlob reverses sealBlob.
func openBlob(key []byte, tid tenant.ID, id string, seq int, sealed []byte) ([]byte, error) {
	plain, err := openWith(key, blobAdditionalData(tid, id, seq), sealed)
	if err != nil {
		return nil, ErrBlobChanged
	}
	return plain, nil
}

// BlobTag is the authentication tag of a sealed blob, for the chain of a recording's seal (chainNext).
func BlobTag(sealed []byte) []byte {
	if len(sealed) < TagBytes {
		return nil
	}
	return sealed[len(sealed)-TagBytes:]
}

// DesktopBlobs writes, reads and deletes the blobs of desktop recordings in the order above.
type DesktopBlobs struct {
	rows  DesktopRows
	store blobstore.Store
	now   func() time.Time
	log   *logger.Logger
}

// NewDesktopBlobs returns the blobs of the recordings of rows, kept in store. now and log may be nil.
func NewDesktopBlobs(rows DesktopRows, store blobstore.Store, now func() time.Time, log *logger.Logger) *DesktopBlobs {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = logger.NewLogger("", logger.LogOutput{}, logger.LogLevelError)
	}
	return &DesktopBlobs{rows: rows, store: store, now: now, log: log.Fork("desktop recordings")}
}

// Write seals plain with the recording's key, counts it in the recording's row, and stores it as blob seq. It returns
// the sealed blob (for BlobTag). After an error, the recording takes no more blobs of that number: end it.
func (d *DesktopBlobs) Write(ctx context.Context, key []byte, id string, seq int, plain []byte, limits Limits) ([]byte, error) {
	return d.WritePart(ctx, key, id, Part{Seq: seq}, plain, limits)
}

// WritePart is Write of a part described by p (its Seq, times and screen); its sizes and tag are set here.
func (d *DesktopBlobs) WritePart(ctx context.Context, key []byte, id string, p Part, plain []byte, limits Limits) ([]byte, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	seq := p.Seq
	name, err := desktopBlobName(tid, id, seq)
	if err != nil {
		return nil, err
	}
	sealed, err := sealBlob(key, tid, id, seq, plain)
	if err != nil {
		return nil, err
	}
	size := int64(len(sealed)) + BlobOverhead
	p.PlainBytes, p.StoredBytes, p.Tag = len(plain), size, BlobTag(sealed)
	if err := d.rows.CountBlob(ctx, id, p, limits); err != nil {
		return nil, err
	}
	if err := d.store.Put(ctx, name, sealed); err != nil {
		// Taken back even when ctx ended. If this fails too, the sweeper reports the blob missing; if the write landed
		// after all, the blob isn't counted and the sweeper deletes it.
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if uerr := d.rows.UncountBlob(uctx, id, seq, size); uerr != nil {
			d.log.Errorf("recording %s: taking back blob %d failed: %v", id, seq, uerr)
		}
		return nil, fmt.Errorf("storing a part of the recording: %w", err)
	}
	return sealed, nil
}

// Read returns the picture data of blob seq: ErrBlobMissing if it is gone, ErrBlobChanged if it doesn't open with
// the recording's key at its place.
func (d *DesktopBlobs) Read(ctx context.Context, key []byte, id string, seq int) ([]byte, error) {
	return d.ReadTagged(ctx, key, id, seq, nil)
}

// ReadTagged is Read of a blob whose tag must be tag (nil: any): a blob that opens but isn't the one that was counted
// is ErrBlobChanged too.
func (d *DesktopBlobs) ReadTagged(ctx context.Context, key []byte, id string, seq int, tag []byte) ([]byte, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	name, err := desktopBlobName(tid, id, seq)
	if err != nil {
		return nil, err
	}
	sealed, err := d.store.Get(ctx, name)
	if errors.Is(err, blobstore.ErrNotFound) {
		return nil, ErrBlobMissing
	}
	if err != nil {
		return nil, err
	}
	if tag != nil && !bytes.Equal(BlobTag(sealed), tag) {
		return nil, ErrBlobChanged
	}
	return openBlob(key, tid, id, seq, sealed)
}

// FinishDeletions finishes the deletions of the organization of ctx that were started (StartDelete, or a retention
// that marked them), and returns how many it finished.
func (d *DesktopBlobs) FinishDeletions(ctx context.Context) (int, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return 0, err
	}
	rows, err := d.rows.DesktopRows(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, r := range rows {
		if !r.Deleting {
			continue
		}
		if err := d.finishDelete(ctx, tid, r.ID); err != nil {
			errs = append(errs, err)
			continue
		}
		n++
	}
	return n, errors.Join(errs...)
}

// Delete deletes an ended recording: it marks the row, deletes the blobs, then the row. It returns ErrNotFound or
// ErrInProgress. If it stops halfway, the sweeper finishes.
func (d *DesktopBlobs) Delete(ctx context.Context, id string) error {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return err
	}
	if err := d.rows.StartDelete(ctx, id); err != nil {
		return err
	}
	return d.finishDelete(ctx, tid, id)
}

func (d *DesktopBlobs) finishDelete(ctx context.Context, tid tenant.ID, id string) error {
	prefix, err := recordingBlobPrefix(tid, id)
	if err != nil {
		return err
	}
	if _, err := d.deletePrefix(ctx, prefix); err != nil {
		return err
	}
	return d.rows.DeleteRow(ctx, id)
}

// deletePrefix deletes every blob under prefix, and returns how many.
func (d *DesktopBlobs) deletePrefix(ctx context.Context, prefix string) (int, error) {
	var names []string
	if err := d.store.List(ctx, prefix, func(i blobstore.Info) error {
		names = append(names, i.Name)
		return nil
	}); err != nil {
		return 0, err
	}
	for i, n := range names {
		if err := d.store.Delete(ctx, n); err != nil {
			return i, err
		}
	}
	return len(names), nil
}

// DeleteOrganization deletes every blob of an organization, and returns how many. Call it before the organization's
// rows are deleted; whatever it leaves, the sweeper deletes a day later.
func (d *DesktopBlobs) DeleteOrganization(ctx context.Context, tid tenant.ID) (int, error) {
	prefix, err := orgBlobPrefix(tid)
	if err != nil {
		return 0, err
	}
	return d.deletePrefix(ctx, prefix)
}

// SweepResult is what a sweep did and found.
type SweepResult struct {
	// LeftoversRemoved: parts of interrupted writes.
	LeftoversRemoved int
	// OrphansDeleted: blobs of recordings without a row.
	OrphansDeleted int
	// UncountedDeleted: blobs past the count of their recording's row.
	UncountedDeleted int
	// DeletionsFinished: recordings whose deletion had stopped halfway.
	DeletionsFinished int
	// Missing: ended recordings whose blobs are gone, by organization, with how many are missing.
	Missing map[tenant.ID]map[string]int
	// Unknown: blobs under the prefix of desktop recordings whose names aren't ours; left alone.
	Unknown int
}

// blobsOf is what a sweep found of one recording.
type blobsOf struct {
	seqs   []int
	newest time.Time
}

// Sweep removes leftovers of interrupted writes, deletes blobs without a row that are older than OrphanAge, finishes
// deletions, and marks ended recordings whose blobs are gone. It goes on after an error and returns them all.
func (d *DesktopBlobs) Sweep(ctx context.Context) (SweepResult, error) {
	res := SweepResult{Missing: map[tenant.ID]map[string]int{}}
	var errs []error
	now := d.now()
	if c, ok := d.store.(blobstore.Cleaner); ok {
		n, err := c.RemoveLeftovers(ctx, now.Add(-leftoverAge))
		res.LeftoversRemoved = n
		errs = append(errs, err)
	}

	// Rows first: a blob listed after its row was read can't look orphaned, and a row read before its blobs were listed
	// ended before, so it can't look like it lost blobs that were still being written.
	tids, err := d.rows.Tenants(ctx)
	if err != nil {
		return res, err
	}
	rows := map[tenant.ID]map[string]DesktopRow{}
	for _, tid := range tids {
		list, err := d.rows.DesktopRows(tenant.WithID(ctx, tid))
		if err != nil {
			errs = append(errs, fmt.Errorf("organization %s: %w", tid, err))
			continue
		}
		rows[tid] = map[string]DesktopRow{}
		for _, r := range list {
			rows[tid][r.ID] = r
		}
	}

	found := map[tenant.ID]map[string]*blobsOf{}
	err = d.store.List(ctx, desktopPrefix, func(i blobstore.Info) error {
		tid, id, seq, ok := parseDesktopBlobName(i.Name)
		if !ok {
			res.Unknown++
			return nil
		}
		if found[tid] == nil {
			found[tid] = map[string]*blobsOf{}
		}
		b := found[tid][id]
		if b == nil {
			b = &blobsOf{}
			found[tid][id] = b
		}
		b.seqs = append(b.seqs, seq)
		if i.Modified.After(b.newest) {
			b.newest = i.Modified
		}
		return nil
	})
	if err != nil {
		return res, errors.Join(append(errs, err)...)
	}

	old := func(t time.Time) bool { return t.Before(now.Add(-OrphanAge)) }
	for tid, recs := range found {
		tctx := tenant.WithID(ctx, tid)
		known, read := rows[tid]
		if !read && slices.Contains(tids, tid) {
			continue // its rows couldn't be read: delete nothing
		}
		for id, b := range recs {
			r, ok := known[id]
			switch {
			case !ok && old(b.newest):
				n, err := d.deleteSeqs(tctx, tid, id, b.seqs)
				res.OrphansDeleted += n
				errs = append(errs, err)
			case ok && !r.Deleting && old(b.newest):
				var extra []int
				for _, s := range b.seqs {
					if s >= r.Blobs {
						extra = append(extra, s)
					}
				}
				n, err := d.deleteSeqs(tctx, tid, id, extra)
				res.UncountedDeleted += n
				errs = append(errs, err)
			}
		}
	}

	for tid, known := range rows {
		tctx := tenant.WithID(ctx, tid)
		for id, r := range known {
			if r.Deleting {
				if err := d.finishDelete(tctx, tid, id); err != nil {
					errs = append(errs, fmt.Errorf("finishing the deletion of %s: %w", id, err))
				} else {
					res.DeletionsFinished++
				}
				continue
			}
			if !r.Ended {
				continue
			}
			have := map[int]bool{}
			if b := found[tid][id]; b != nil {
				for _, s := range b.seqs {
					have[s] = true
				}
			}
			missing := 0
			for s := range r.Blobs {
				if !have[s] {
					missing++
				}
			}
			if missing > 0 {
				if res.Missing[tid] == nil {
					res.Missing[tid] = map[string]int{}
				}
				res.Missing[tid][id] = missing
			}
			if missing != r.MissingBlobs {
				if err := d.rows.MarkMissing(tctx, id, missing); err != nil && !errors.Is(err, ErrNotFound) {
					errs = append(errs, err)
				}
			}
		}
	}
	return res, errors.Join(errs...)
}

func (d *DesktopBlobs) deleteSeqs(ctx context.Context, tid tenant.ID, id string, seqs []int) (int, error) {
	for i, s := range seqs {
		name, err := desktopBlobName(tid, id, s)
		if err == nil {
			err = d.store.Delete(ctx, name)
		}
		if err != nil {
			return i, err
		}
	}
	return len(seqs), nil
}
