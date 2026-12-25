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

const recordLen = 1 + 8 + 8 + 4 + 8

func (r record) encode() []byte {
	b := make([]byte, recordLen)
	if r.Dir {
		b[0] = 1
	}
	binary.BigEndian.PutUint64(b[1:], uint64(r.Size))
	binary.BigEndian.PutUint64(b[9:], uint64(r.MTime))
	binary.BigEndian.PutUint32(b[17:], r.CRC)
	binary.BigEndian.PutUint64(b[21:], uint64(r.Gen))
	return b
}

func decodeRecord(b []byte) (record, error) {
	if len(b) != recordLen || b[0] > 1 {
		return record{}, errors.New("damaged index record")
	}
	return record{
		Dir:   b[0] == 1,
		Size:  int64(binary.BigEndian.Uint64(b[1:])),
		MTime: int64(binary.BigEndian.Uint64(b[9:])),
		CRC:   binary.BigEndian.Uint32(b[17:]),
		Gen:   int64(binary.BigEndian.Uint64(b[21:])),
	}, nil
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

	mu      sync.Mutex
	staged  []stagedOp
	lost    bool // tests: a crash, nothing more is committed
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
		if _, statErr := os.Stat(path); statErr != nil {
			return nil, false, err // nothing to move aside: a real failure (permissions, disk)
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

func openBolt(path string) (db *bolt.DB, err error) {
	defer func() {
		if p := recover(); p != nil { // bbolt panics on some damage
			err = fmt.Errorf("index damaged: %v", p)
		}
	}()
	return bolt.Open(path, 0o600, &bolt.Options{Timeout: 5 * time.Second, FreelistType: bolt.FreelistMapType})
}

// checkIndex makes the buckets of a new file, or checks the version and a sample of an existing one.
func checkIndex(db *bolt.DB) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("index damaged: %v", p)
		}
	}()
	return db.Update(func(tx *bolt.Tx) error {
		meta := tx.Bucket(bucketMeta)
		if meta == nil {
			if tx.Bucket(bucketFiles) != nil {
				return errors.New("index without version")
			}
			var err error
			if meta, err = tx.CreateBucket(bucketMeta); err != nil {
				return err
			}
			if err := meta.Put(keyVersion, []byte{indexVersion}); err != nil {
				return err
			}
		} else if v := meta.Get(keyVersion); len(v) != 1 || v[0] != indexVersion {
			return fmt.Errorf("index version %v", v)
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
func (ix *index) flush() error {
	ix.mu.Lock()
	ops := ix.staged
	ix.staged = nil
	ix.mu.Unlock()
	if len(ops) == 0 {
		return nil
	}
	return ix.db.Update(func(tx *bolt.Tx) error {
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

func (ix *index) get(path string) (record, bool, error) {
	var r record
	var ok bool
	err := ix.db.View(func(tx *bolt.Tx) error {
		v := tx.Bucket(bucketFiles).Get([]byte(path))
		if v == nil {
			return nil
		}
		var err error
		r, err = decodeRecord(v)
		ok = err == nil
		return err
	})
	return r, ok, err
}

func (ix *index) upload(path string) (uploadSession, bool) {
	var u uploadSession
	var ok bool
	_ = ix.db.View(func(tx *bolt.Tx) error {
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
	return ix.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(bucketUploads).Put([]byte(path), b) })
}

func (ix *index) dropUpload(path string) error {
	return ix.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(bucketUploads).Delete([]byte(path)) })
}

// dropStaleUploads forgets sessions older than maxAge (Google ends them after a week) and returns how many it dropped.
func (ix *index) dropStaleUploads(now time.Time, maxAge time.Duration) error {
	return ix.db.Update(func(tx *bolt.Tx) error {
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
	_ = ix.db.View(func(tx *bolt.Tx) error {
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
	return ix.db.Update(func(tx *bolt.Tx) error {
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

func (ix *index) metaTime(key []byte) time.Time {
	var t time.Time
	_ = ix.db.View(func(tx *bolt.Tx) error {
		if v := tx.Bucket(bucketMeta).Get(key); len(v) == 8 {
			t = time.Unix(0, int64(binary.BigEndian.Uint64(v)))
		}
		return nil
	})
	return t
}

func (ix *index) setMetaTime(key []byte, t time.Time) error {
	return ix.db.Update(func(tx *bolt.Tx) error {
		if t.IsZero() {
			return tx.Bucket(bucketMeta).Delete(key)
		}
		b := make([]byte, 8)
		binary.BigEndian.PutUint64(b, uint64(t.UnixNano()))
		return tx.Bucket(bucketMeta).Put(key, b)
	})
}

// totals counts the files in the index and their bytes.
func (ix *index) totals() (files, bytes int64, err error) {
	err = ix.db.View(func(tx *bolt.Tx) error {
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

// next returns the next record and moves on.
func (ic *indexCursor) next() (string, record, bool) {
	if ic.k == nil {
		return "", record{}, false
	}
	path := string(ic.k)
	r, err := decodeRecord(ic.v)
	if err != nil && ic.err == nil {
		ic.err = fmt.Errorf("%s: %w", path, err)
	}
	ic.k, ic.v = ic.c.Next()
	return path, r, true
}

func (ic *indexCursor) close() { _ = ic.tx.Rollback() }
