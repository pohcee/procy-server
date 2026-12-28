package copy

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
)

// The index is the last state both sides agreed on, per path: what makes two-way decisions possible and re-runs cheap.
// Folders are stored with a trailing slash.

const indexVersion = 1

var (
	bucketFiles   = []byte("files")
	bucketUploads = []byte("uploads")
	bucketMeta    = []byte("meta")

	keyVersion  = []byte("version")
	keyFullList = []byte("full_list") // unix nanoseconds of the last complete bucket listing
	keyNeedFull = []byte("need_full") // the next run must list the bucket (a write found the bucket changed)
	keyIdentity = []byte("identity")  // bucket, prefix and device folder the records are about
	keySeenRun  = []byte("seen_run")  // the last Copy.RunRequested acted on
	keySeenCont = []byte("seen_continue")
	keyHeld     = []byte("held")   // "reason deletes" of the last run, if it was held
	keyBackup   = []byte("backup") // a backup's state (backupState, JSON)
)

// record is one agreed path: the device file had Size, MTime (unix ns, as the device reports it) and content CRC, and
// the object had generation Gen and the same content.
type record struct {
	Dir   bool
	Size  int64
	MTime int64
	CRC   uint32
	Gen   int64
}

func (r record) encode() []byte {
	b := make([]byte, 1, 1+4+3*binary.MaxVarintLen64)
	if r.Dir {
		b[0] = 1
	}
	b = binary.BigEndian.AppendUint32(b, r.CRC)
	b = binary.AppendVarint(b, r.Size)
	b = binary.AppendVarint(b, r.MTime)
	return binary.AppendVarint(b, r.Gen)
}

func decodeRecord(b []byte) (record, error) {
	if len(b) < 5 || b[0] > 1 {
		return record{}, errRecord
	}
	r := record{Dir: b[0] == 1, CRC: binary.BigEndian.Uint32(b[1:])}
	b = b[5:]
	for _, f := range []*int64{&r.Size, &r.MTime, &r.Gen} {
		v, n := binary.Varint(b)
		if n <= 0 {
			return record{}, errRecord
		}
		*f, b = v, b[n:]
	}
	if len(b) != 0 {
		return record{}, errRecord
	}
	return r, nil
}

// uploadSession is a resumable upload in progress, saved before its first byte is sent so that a restart continues it.
type uploadSession struct {
	URI   string `json:"uri"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"` // of the device file
	CRC   uint32 `json:"crc"`
	IfGen int64  `json:"if_gen"`
	Start int64  `json:"start"` // unix seconds; Google keeps a session for a week
}

// index wraps the bbolt file. Changes to files are staged and committed in groups: losing the last group in a crash
// costs only a content compare on the next run (equal size and CRC32C: recorded, nothing copied).
type index struct {
	db *bolt.DB

	flushMu sync.Mutex // one commit at a time; flush returns when what was staged before it is committed
	mu      sync.Mutex
	staged  []stagedOp
	failed  error // the first commit that failed; its operations are staged again
	lost    bool  // tests: a crash, nothing more is committed
	stopped chan struct{}
	done    chan struct{}
}

type stagedOp struct {
	path string
	rec  *record // nil: delete
}

const (
	commitEvery = time.Second
	commitBatch = 512
)

// openIndex opens or creates the index. A damaged or foreign file is moved aside (index.db.damaged) and a new one made;
// rebuilt is then true and the caller compares both sides completely.
func openIndex(path string) (ix *index, rebuilt bool, err error) {
	db, err := openBolt(path)
	if err == nil {
		err = checkIndex(db)
		if err != nil {
			_ = db.Close()
		}
	}
	if err != nil {
		if !isDamage(err) {
			return nil, false, err // busy (another process has it), permissions, disk: not a reason to start over
		}
		if mvErr := os.Rename(path, path+".damaged"); mvErr != nil {
			return nil, false, fmt.Errorf("index damaged (%v), and it can't be moved aside: %w", err, mvErr)
		}
		db, err = openBolt(path)
		if err == nil {
			err = checkIndex(db)
		}
		if err != nil {
			return nil, false, err
		}
		rebuilt = true
	}
	ix = &index{db: db, stopped: make(chan struct{}), done: make(chan struct{})}
	go ix.committer()
	return ix, rebuilt, nil
}

// errRecord marks damage of the index file: a record, the version, or something bbolt panicked about.
var errRecord = errors.New("damaged index")

// isDamage tells damage of the file from other failures to open or use it.
func isDamage(err error) bool {
	return errors.Is(err, errRecord) || errors.Is(err, bolt.ErrInvalid) || errors.Is(err, bolt.ErrChecksum) ||
		errors.Is(err, bolt.ErrVersionMismatch)
}

// contain turns a bbolt panic (it panics on some damage) into an errRecord.
func contain(err *error) {
	if p := recover(); p != nil {
		*err = fmt.Errorf("%w: %v", errRecord, p)
	}
}

func openBolt(path string) (db *bolt.DB, err error) {
	defer contain(&err)
	return bolt.Open(path, 0o600, &bolt.Options{Timeout: 5 * time.Second, FreelistType: bolt.FreelistMapType})
}

// checkIndex makes the buckets of a new file, or checks the version and a sample of an existing one.
func checkIndex(db *bolt.DB) (err error) {
	defer contain(&err)
	return db.Update(func(tx *bolt.Tx) error {
		meta := tx.Bucket(bucketMeta)
		if meta == nil {
			if tx.Bucket(bucketFiles) != nil {
				return fmt.Errorf("%w: no version", errRecord)
			}
			var err error
			if meta, err = tx.CreateBucket(bucketMeta); err != nil {
				return err
			}
			if err := meta.Put(keyVersion, []byte{indexVersion}); err != nil {
				return err
			}
		} else if v := meta.Get(keyVersion); len(v) != 1 || v[0] != indexVersion {
			return fmt.Errorf("%w: version %v", errRecord, v)
		}
		for _, name := range [][]byte{bucketFiles, bucketUploads} {
			if _, err := tx.CreateBucketIfNotExists(name); err != nil {
				return err
			}
		}
		// A quick look at the first records: a file that is damaged further in is found when it is read.
		c := tx.Bucket(bucketFiles).Cursor()
		n := 0
		for k, v := c.First(); k != nil && n < 100; k, v = c.Next() {
			if _, err := decodeRecord(v); err != nil {
				return err
			}
			n++
		}
		return nil
	})
}

func (ix *index) committer() {
	defer close(ix.done)
	t := time.NewTicker(commitEvery)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			_ = ix.flush()
		case <-ix.stopped:
			return
		}
	}
}

// put stages a record.
func (ix *index) put(path string, r record) {
	ix.stage(stagedOp{path, &r})
}

// remove stages the removal of a record.
func (ix *index) remove(path string) {
	ix.stage(stagedOp{path: path})
}

func (ix *index) stage(op stagedOp) {
	ix.mu.Lock()
	if ix.lost {
		ix.mu.Unlock()
		return
	}
	ix.staged = append(ix.staged, op)
	full := len(ix.staged) >= commitBatch
	ix.mu.Unlock()
	if full {
		_ = ix.flush()
	}
}

// flush commits what is staged.
func (ix *index) flush() (err error) {
	ix.flushMu.Lock()
	defer ix.flushMu.Unlock()
	ix.mu.Lock()
	ops := ix.staged
	ix.staged = nil
	failed := ix.failed
	ix.mu.Unlock()
	if len(ops) == 0 {
		return failed
	}
	defer func() {
		if err != nil {
			ix.mu.Lock()
			ix.staged = append(ops, ix.staged...)
			if ix.failed == nil {
				ix.failed = err
			}
			ix.mu.Unlock()
		}
	}()
	return ix.update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketFiles)
		for _, op := range ops {
			var err error
			if op.rec == nil {
				err = b.Delete([]byte(op.path))
			} else {
				err = b.Put([]byte(op.path), op.rec.encode())
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// fail records a failure to commit or read (it makes flush fail).
func (ix *index) fail(err error) {
	ix.mu.Lock()
	if ix.failed == nil {
		ix.failed = err
	}
	ix.mu.Unlock()
}

// update and view are db.Update and db.View that turn a bbolt panic into an error.
func (ix *index) update(f func(tx *bolt.Tx) error) (err error) {
	defer contain(&err)
	return ix.db.Update(f)
}

func (ix *index) view(f func(tx *bolt.Tx) error) (err error) {
	defer contain(&err)
	return ix.db.View(f)
}

func (ix *index) upload(path string) (uploadSession, bool) {
	var u uploadSession
	var ok bool
	_ = ix.view(func(tx *bolt.Tx) error {
		if v := tx.Bucket(bucketUploads).Get([]byte(path)); v != nil {
			ok = json.Unmarshal(v, &u) == nil
		}
		return nil
	})
	return u, ok
}

// setUpload saves a session at once (bbolt syncs every commit).
func (ix *index) setUpload(path string, u uploadSession) error {
	b, err := json.Marshal(u)
	if err != nil {
		return err
	}
	return ix.update(func(tx *bolt.Tx) error { return tx.Bucket(bucketUploads).Put([]byte(path), b) })
}

func (ix *index) dropUpload(path string) error {
	return ix.update(func(tx *bolt.Tx) error { return tx.Bucket(bucketUploads).Delete([]byte(path)) })
}

// dropStaleUploads forgets sessions older than maxAge (Google ends them after a week) and returns how many it dropped.
func (ix *index) dropStaleUploads(now time.Time, maxAge time.Duration) error {
	return ix.update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketUploads)
		var old [][]byte
		_ = b.ForEach(func(k, v []byte) error {
			var u uploadSession
			if json.Unmarshal(v, &u) != nil || now.Sub(time.Unix(u.Start, 0)) > maxAge {
				old = append(old, append([]byte(nil), k...))
			}
			return nil
		})
		for _, k := range old {
			if err := b.Delete(k); err != nil {
				return err
			}
		}
		return nil
	})
}

func (ix *index) identity() string {
	var id string
	_ = ix.view(func(tx *bolt.Tx) error {
		id = string(tx.Bucket(bucketMeta).Get(keyIdentity))
		return nil
	})
	return id
}

// reset forgets every record and upload session and starts over for id.
func (ix *index) reset(id string) error {
	ix.mu.Lock()
	ix.staged = nil
	ix.mu.Unlock()
	return ix.update(func(tx *bolt.Tx) error {
		for _, name := range [][]byte{bucketFiles, bucketUploads} {
			if err := tx.DeleteBucket(name); err != nil && !errors.Is(err, bolt.ErrBucketNotFound) {
				return err
			}
			if _, err := tx.CreateBucket(name); err != nil {
				return err
			}
		}
		meta := tx.Bucket(bucketMeta)
		for _, k := range [][]byte{keyFullList, keyNeedFull} {
			if err := meta.Delete(k); err != nil {
				return err
			}
		}
		return meta.Put(keyIdentity, []byte(id))
	})
}

// get reads the record of path, committed or staged.
func (ix *index) get(path string) (record, bool) {
	ix.mu.Lock()
	for i := len(ix.staged) - 1; i >= 0; i-- {
		if op := ix.staged[i]; op.path == path {
			ix.mu.Unlock()
			if op.rec == nil {
				return record{}, false
			}
			return *op.rec, true
		}
	}
	ix.mu.Unlock()
	var r record
	var ok bool
	_ = ix.view(func(tx *bolt.Tx) error {
		if v := tx.Bucket(bucketFiles).Get([]byte(path)); v != nil {
			var err error
			r, err = decodeRecord(v)
			ok = err == nil
		}
		return nil
	})
	return r, ok
}

// metaJSON reads a JSON value of the meta bucket into v; false if there is none.
func (ix *index) metaJSON(key []byte, v any) (bool, error) {
	var found bool
	err := ix.view(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketMeta).Get(key)
		if b == nil {
			return nil
		}
		found = true
		if err := json.Unmarshal(b, v); err != nil {
			return fmt.Errorf("%w: %s: %v", errRecord, key, err)
		}
		return nil
	})
	return found, err
}

// setMetaJSON saves v as JSON in the meta bucket, at once.
func (ix *index) setMetaJSON(key []byte, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return ix.update(func(tx *bolt.Tx) error { return tx.Bucket(bucketMeta).Put(key, b) })
}

func (ix *index) held() (heldPlan, bool) {
	var h heldPlan
	var ok bool
	_ = ix.view(func(tx *bolt.Tx) error {
		if v := tx.Bucket(bucketMeta).Get(keyHeld); v != nil {
			_, err := fmt.Sscanf(string(v), "%s %d", &h.reason, &h.deletes)
			ok = err == nil
		}
		return nil
	})
	return h, ok
}

// setHeld saves the held plan; nil forgets it.
func (ix *index) setHeld(h *heldPlan) error {
	return ix.update(func(tx *bolt.Tx) error {
		if h == nil {
			return tx.Bucket(bucketMeta).Delete(keyHeld)
		}
		return tx.Bucket(bucketMeta).Put(keyHeld, fmt.Appendf(nil, "%s %d", h.reason, h.deletes))
	})
}

func (ix *index) metaTime(key []byte) time.Time {
	var t time.Time
	_ = ix.view(func(tx *bolt.Tx) error {
		if ns, n := binary.Varint(tx.Bucket(bucketMeta).Get(key)); n > 0 {
			t = time.Unix(0, ns)
		}
		return nil
	})
	return t
}

func (ix *index) setMetaTime(key []byte, t time.Time) error {
	return ix.update(func(tx *bolt.Tx) error {
		if t.IsZero() {
			return tx.Bucket(bucketMeta).Delete(key)
		}
		return tx.Bucket(bucketMeta).Put(key, binary.AppendVarint(nil, t.UnixNano()))
	})
}

// hasRecords reports whether the index has a record of any file or folder.
func (ix *index) hasRecords() (bool, error) {
	var found bool
	err := ix.view(func(tx *bolt.Tx) error {
		k, _ := tx.Bucket(bucketFiles).Cursor().First()
		found = k != nil
		return nil
	})
	return found, err
}

// totals counts the files in the index and their bytes.
func (ix *index) totals() (files, bytes int64, err error) {
	err = ix.view(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketFiles).ForEach(func(_, v []byte) error {
			r, err := decodeRecord(v)
			if err != nil {
				return err
			}
			if !r.Dir {
				files++
				bytes += r.Size
			}
			return nil
		})
	})
	return files, bytes, err
}

// close commits what is staged and closes the file.
func (ix *index) close() error {
	select {
	case <-ix.stopped:
		return nil
	default:
	}
	close(ix.stopped)
	<-ix.done
	err := ix.flush()
	return errors.Join(err, ix.db.Close())
}

// indexCursor reads records in name order inside one read transaction.
type indexCursor struct {
	tx  *bolt.Tx
	c   *bolt.Cursor
	k   []byte
	v   []byte
	err error
}

func (ix *index) cursor() (*indexCursor, error) {
	tx, err := ix.db.Begin(false)
	if err != nil {
		return nil, err
	}
	ic := &indexCursor{tx: tx, c: tx.Bucket(bucketFiles).Cursor()}
	ic.k, ic.v = ic.c.First()
	return ic, nil
}

// peek returns the next path without moving; "" and false at the end.
func (ic *indexCursor) peek() (string, bool) {
	if ic.k == nil {
		return "", false
	}
	return string(ic.k), true
}

// next returns the next record and moves on. Call it only after peek said there is one.
func (ic *indexCursor) next() (string, record) {
	if ic.k == nil {
		return "", record{}
	}
	path := string(ic.k)
	r, err := decodeRecord(ic.v)
	if err != nil && ic.err == nil {
		ic.err = fmt.Errorf("%s: %w", path, err)
	}
	ic.k, ic.v = ic.c.Next()
	return path, r
}

func (ic *indexCursor) close() { _ = ic.tx.Rollback() }
