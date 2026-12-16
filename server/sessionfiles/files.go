// Package sessionfiles lets a person work with the files of a device over the SSH connection of their terminal: SFTP
// in channels of its own, so with the same account, and only as long as that connection lives.
//
// The device is not trusted: what it answers is bounded, and never ends more than the request. The package knows
// nothing of users or who may do this.
package sessionfiles

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/contain"
)

const (
	// MaxTransfers is how many transfers of a session run at once. An SSH server usually allows ten channels: the
	// shell, one for small requests, these, and some that are still closing.
	MaxTransfers = 4
	maxChannels  = MaxTransfers + 3

	openTimeout    = 20 * time.Second
	requestTimeout = 30 * time.Second
	listTimeout    = 2 * time.Minute
	finishTimeout  = 2 * time.Minute // a slow disk may still have to write much
	silenceTimeout = time.Minute     // of the device, during a transfer
	closeTimeout   = 3 * time.Second
	// preparedFor is how long a transfer waits to be started.
	preparedFor = time.Minute
	// resultFor is how long the end of an upload can be asked for.
	resultFor     = 5 * time.Minute
	maxRemembered = 200

	// maxListBytes is how much a device may send for one folder, where each entry counts for entryCost more: it takes
	// that much memory here, however short it is. That is about 70,000 usual entries.
	maxListBytes = 32 << 20
	entryCost    = 300
	// maxLinks is how many links of a folder are followed, some at once, to tell whether they lead to a folder.
	maxLinks       = 1000
	linksAtOnce    = 16
	stillFreeSpace = 1 << 20
)

// Conn is the SSH connection; an *ssh.Client.
type Conn interface {
	OpenChannel(name string, data []byte) (ssh.Channel, <-chan *ssh.Request, error)
}

// Files are the files that the account of one SSH connection can reach.
type Files struct {
	ctx     context.Context // ends with the connection
	conn    Conn
	active  func() // called whenever bytes are moved
	crashed func(*contain.Panic)
	silence time.Duration // silenceTimeout

	channels chan struct{} // one for each open channel, also those that the device hasn't closed yet
	control  chan struct{} // held by the one small request that runs
	ctl      *channel      // for small requests, kept open; guarded by control

	mu        sync.Mutex
	running   int
	uploads   map[string]*upload
	downloads map[string]*download
}

// New returns the files behind conn. ctx must end when conn does, or when access to it does. active is called whenever
// a transfer moves bytes, and crashed when something here has panicked, outside of the goroutine of a caller. It must end
// the connection.
func New(ctx context.Context, conn Conn, active func(), crashed func(*contain.Panic)) *Files {
	return &Files{
		ctx: ctx, conn: conn, active: active, crashed: crashed, silence: silenceTimeout,
		channels:  make(chan struct{}, maxChannels),
		control:   make(chan struct{}, 1),
		uploads:   map[string]*upload{},
		downloads: map[string]*download{},
	}
}

// channel is an SFTP connection in an SSH channel.
type channel struct {
	*sftp.Client
	f      *Files
	budget *budget
	kill   func() // ends it without waiting for the device
	gone   chan struct{}
}

func (c *channel) isGone() bool {
	select {
	case <-c.gone:
		return true
	default:
		return false
	}
}

// budget limits what can be read while it is on.
type budget struct {
	io.Reader
	on   atomic.Bool
	left atomic.Int64

	// Of the packet that is being read, so that the entries of a folder can be counted before they are decoded.
	head []byte // its length, type, id and the number of entries; at most headBytes
	rest int    // what is still to come after head
}

const (
	headBytes  = 4 + 1 + 4 + 4
	packetName = 104 // SSH_FXP_NAME: entries of a folder
)

func (b *budget) set(n int64) { b.left.Store(n); b.on.Store(true) }
func (b *budget) spent() bool { return b.on.Load() && b.left.Load() < 0 }

func (b *budget) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	cost := int64(n) + entryCost*b.entries(p[:n])
	if b.on.Load() && b.left.Add(-cost) < 0 {
		return 0, errTooMany
	}
	return n, err
}

// entries returns how many entries the packets have of which p holds the beginning.
func (b *budget) entries(p []byte) (count int64) {
	for len(p) > 0 {
		if b.rest > 0 {
			n := min(b.rest, len(p))
			b.rest -= n
			p = p[n:]
			continue
		}
		want := headBytes
		if len(b.head) >= 4 {
			want = min(want, 4+int(binary.BigEndian.Uint32(b.head)))
		} else {
			want = 4
		}
		n := min(want-len(b.head), len(p))
		b.head = append(b.head, p[:n]...)
		p = p[n:]
		if len(b.head) < 4 {
			continue
		}
		length := 4 + int(binary.BigEndian.Uint32(b.head))
		if len(b.head) < min(headBytes, length) {
			continue
		}
		if len(b.head) == headBytes && b.head[4] == packetName {
			count += int64(binary.BigEndian.Uint32(b.head[9:]))
		}
		b.rest = length - len(b.head)
		b.head = b.head[:0]
	}
	return count
}

// guardedReader is what the sftp package reads from, in a goroutine of its own.
type guardedReader struct {
	f *Files
	io.Reader
}

func (r guardedReader) Read(p []byte) (n int, err error) {
	if broken := r.f.guard(func() error { n, err = r.Reader.Read(p); return nil }); broken != nil {
		return 0, broken
	}
	return n, err
}

// pipe is what the sftp package writes to and closes.
type pipe struct {
	io.Writer
	kill func()
}

func (p pipe) Close() error { p.kill(); return nil }

// within returns a context that also ends with the connection. Its cause is errEnded then.
func (f *Files) within(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	ctx, fail := context.WithCancelCause(ctx)
	unlink := context.AfterFunc(f.ctx, func() { fail(errEnded) })
	stop := func() { unlink(); fail(nil) }
	if d == 0 {
		return ctx, stop
	}
	ctx, cancel := context.WithTimeout(ctx, d)
	return ctx, func() { cancel(); stop() }
}

// guard runs do, and returns an error in place of a panic. The sftp package doesn't check the length of what it reads in
// an answer, so a bad one makes it panic. That ends the channel at most. Any other panic ends the connection.
func (f *Files) guard(do func() error) (err error) {
	p := contain.Do(func() { err = do() })
	switch {
	case p == nil:
		return err
	case p.In("github.com/pkg/sftp"):
		return errBadAnswer
	}
	f.crashed(p)
	return errEnded
}

// contained is guard for what returns nothing.
func (f *Files) contained(do func()) {
	_ = f.guard(func() error { do(); return nil })
}

// call runs do, guarded, without waiting for it longer than ctx.
func call[T any](ctx context.Context, f *Files, do func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	done := make(chan result, 1)
	go func() {
		var r result
		r.err = f.guard(func() (err error) { r.v, err = do(); return err })
		done <- r
	}()
	select {
	case r := <-done:
		return r.v, r.err
	case <-ctx.Done():
		var none T
		return none, context.Cause(ctx)
	}
}

func run(ctx context.Context, f *Files, do func() error) error {
	_, err := call(ctx, f, func() (struct{}, error) { return struct{}{}, do() })
	return err
}

// open opens a channel. Its place is free again when the device has closed it too.
func (f *Files) open(ctx context.Context) (*channel, error) {
	ctx, cancel := f.within(ctx, openTimeout)
	defer cancel()
	select {
	case f.channels <- struct{}{}:
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, errBusy
		}
		return nil, context.Cause(ctx)
	}
	type result struct {
		c   *channel
		err error
	}
	done := make(chan result, 1)
	abandoned := make(chan struct{})
	go func() {
		var c *channel
		err := f.guard(func() (err error) { c, err = f.start(); return err })
		if c == nil {
			<-f.channels
		} else {
			go func() {
				defer func() { <-f.channels }()
				defer c.kill()
				defer close(c.gone)
				f.contained(func() { _ = c.Wait() }) // until the device closes it too, or the connection ends
			}()
		}
		select {
		case done <- result{c, err}:
		case <-abandoned:
			if c != nil {
				c.kill()
			}
		}
	}()
	select {
	case r := <-done:
		return r.c, r.err
	case <-ctx.Done():
		close(abandoned)
		return nil, context.Cause(ctx)
	}
}

// start opens a channel and starts SFTP in it. It may wait for the device until the connection ends.
func (f *Files) start() (*channel, error) {
	ch, reqs, err := f.conn.OpenChannel("session", nil)
	if err != nil {
		var refused *ssh.OpenChannelError
		if errors.As(err, &refused) {
			return nil, &Error{errBroken.Status, "", "The SSH server of this device doesn't allow another channel for files."}
		}
		return nil, errBroken
	}
	go f.contained(func() { ssh.DiscardRequests(reqs) })
	go f.contained(func() { _, _ = io.Copy(io.Discard, ch.Stderr()) }) // or it fills the channel
	var once sync.Once
	// Closing waits for the connection, which may be stuck.
	kill := func() { once.Do(func() { go f.contained(func() { _ = ch.Close() }) }) }
	works := false
	defer func() {
		if !works { // also after a panic
			kill()
		}
	}()

	ok, err := ch.SendRequest("subsystem", true, ssh.Marshal(struct{ Name string }{"sftp"}))
	if err != nil || !ok {
		return nil, errNoSFTP
	}
	b := &budget{Reader: ch}
	client, err := sftp.NewClientPipe(guardedReader{f, b}, pipe{ch, kill}, sftp.MaxPacketUnchecked(chunkBytes))
	if err != nil {
		// The server accepts the request also if it can't run the SFTP program. It then closes the channel, or a login
		// script has printed something.
		kill()
		_, _ = io.Copy(io.Discard, ch)
		return nil, errNoSFTP
	}
	works = true
	return &channel{Client: client, f: f, budget: b, kill: kill, gone: make(chan struct{})}, nil
}

// request runs one small request at a time, on a channel that is kept for the next one.
func request[T any](ctx context.Context, f *Files, d time.Duration, do func(*channel) (T, error)) (T, error) {
	var none T
	ctx, cancel := f.within(ctx, d)
	defer cancel()
	select {
	case f.control <- struct{}{}:
	case <-ctx.Done():
		return none, f.explain(context.Cause(ctx))
	}
	defer func() { <-f.control }()

	if f.ctl != nil && f.ctl.isGone() {
		f.ctl = nil
	}
	if f.ctl == nil {
		c, err := f.open(ctx)
		if err != nil {
			return none, f.explain(err)
		}
		f.ctl = c
	}
	c := f.ctl
	v, err := call(ctx, f, func() (T, error) { return do(c) })
	var known *Error
	if c.budget.spent() {
		err = errTooMany
	}
	if err != nil && !isStatus(err) && (!errors.As(err, &known) || known == errBadAnswer || known == errTooMany || known == errEnded) {
		// An answer may still be on its way, or there won't be any more.
		c.kill()
		f.ctl = nil
	}
	return v, f.explain(err)
}

// explain returns err for the person. Everything fails when the connection is over, in one way or another.
func (f *Files) explain(err error) error {
	if err != nil && f.ctx.Err() != nil {
		return errEnded
	}
	return explain(err)
}

func requestOnly(ctx context.Context, f *Files, do func(*channel) error) error {
	_, err := request(ctx, f, requestTimeout, func(c *channel) (struct{}, error) { return struct{}{}, do(c) })
	return err
}

// Kinds of entries.
const (
	KindFolder = "folder"
	KindFile   = "file"
	KindOther  = "other" // a device, a pipe, a link that leads nowhere
)

// Entry is something in a folder. For a link, the rest is about what it leads to.
type Entry struct {
	Name     Path       `json:"name"`
	Kind     string     `json:"kind"`
	Link     bool       `json:"link,omitempty"`
	Size     int64      `json:"size"`
	Modified *time.Time `json:"modified,omitempty"`
}

// Folder is a folder with what is in it, in no order.
type Folder struct {
	Path    Path    `json:"path"` // absolute; most devices also resolve links
	Entries []Entry `json:"entries"`
}

func entryOf(name string, fi os.FileInfo) Entry {
	e := Entry{Name: Path(name), Kind: KindOther, Size: max(0, fi.Size())}
	switch {
	case fi.IsDir():
		e.Kind, e.Size = KindFolder, 0
	case fi.Mode().IsRegular():
		e.Kind = KindFile
	}
	if t := fi.ModTime(); t.Unix() > 0 {
		t = t.UTC()
		e.Modified = &t
	}
	return e
}

// List returns a folder. An empty path is the home folder; others may be relative to it.
func (f *Files) List(ctx context.Context, p Path) (*Folder, error) {
	if err := p.checkText(); err != nil {
		return nil, err
	}
	if p == "" {
		p = "."
	}
	return request(ctx, f, listTimeout, func(c *channel) (*Folder, error) {
		full, err := c.RealPath(string(p))
		if err != nil {
			return nil, err
		}
		if len(full) > maxPath {
			return nil, errBadAnswer
		}
		infos, err := c.readDir(full, maxListBytes)
		if err != nil {
			if isStatus(err) {
				if fi, statErr := c.Stat(full); statErr == nil && !fi.IsDir() {
					return nil, errIsFile
				}
			}
			return nil, err
		}
		folder := &Folder{Path: Path(full), Entries: make([]Entry, 0, len(infos))}
		var links []int
		for _, fi := range infos {
			name := fi.Name()
			if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
				continue
			}
			e := entryOf(name, fi)
			if fi.Mode()&os.ModeSymlink != 0 {
				e.Link = true
				links = append(links, len(folder.Entries))
			}
			folder.Entries = append(folder.Entries, e)
		}
		follow(c, folder, links[:min(len(links), maxLinks)])
		return folder, nil
	})
}

// readDir is ReadDir for a device that may have or invent any number of entries.
func (c *channel) readDir(p string, limit int64) ([]os.FileInfo, error) {
	c.budget.set(limit)
	defer func() {
		if !c.budget.spent() {
			c.budget.on.Store(false)
		}
	}()
	return c.ReadDir(p)
}

// follow completes the entries of links with what they lead to. One that leads nowhere stays as it is.
func follow(c *channel, folder *Folder, links []int) {
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(linksAtOnce, len(links)) {
		wg.Go(func() {
			for i := range next {
				_ = c.f.guard(func() error {
					e := &folder.Entries[i]
					if fi, err := c.Stat(join(string(folder.Path), string(e.Name))); err == nil {
						*e = entryOf(string(e.Name), fi)
						e.Link = true
					}
					return nil
				})
			}
		})
	}
	for _, i := range links {
		next <- i
	}
	close(next)
	wg.Wait()
}

func join(dir, name string) string { return strings.TrimSuffix(dir, "/") + "/" + name }

// CreateFolder creates one folder.
func (f *Files) CreateFolder(ctx context.Context, p Path) error {
	if err := p.check(); err != nil {
		return err
	}
	return requestOnly(ctx, f, func(c *channel) error {
		err := c.Mkdir(string(p))
		if err != nil && isStatus(err) {
			if _, statErr := c.Lstat(string(p)); statErr == nil {
				return errTaken
			}
		}
		return err
	})
}

// Rename renames or moves something, and returns what. It never replaces anything.
func (f *Files) Rename(ctx context.Context, from, to Path) (Entry, error) {
	if err := from.check(); err != nil {
		return Entry{}, err
	}
	if err := to.check(); err != nil {
		return Entry{}, err
	}
	return request(ctx, f, requestTimeout, func(c *channel) (Entry, error) {
		e, err := c.entry(from)
		if err != nil {
			return e, err
		}
		if _, err := c.Lstat(string(to)); err == nil {
			if same, err := c.isSame(from, to); err != nil || !same {
				return e, cmp.Or(err, error(errTaken))
			}
		}
		return e, c.Rename(string(from), string(to))
	})
}

// isSame is true if to is only there because from is: on some systems "readme" is also "README".
func (c *channel) isSame(from, to Path) (bool, error) {
	dir := path.Dir(string(from))
	if from == to || !strings.EqualFold(string(from), string(to)) || path.Dir(string(to)) != dir {
		return false, nil
	}
	infos, err := c.readDir(dir, maxListBytes)
	for _, fi := range infos {
		if fi.Name() == to.base() {
			return false, nil
		}
	}
	return err == nil, err
}

// entry returns what is at p itself, without following a link.
func (c *channel) entry(p Path) (Entry, error) {
	fi, err := c.Lstat(string(p))
	if err != nil {
		return Entry{}, err
	}
	e := entryOf(p.base(), fi)
	e.Link = fi.Mode()&os.ModeSymlink != 0
	return e, nil
}

// Delete deletes a file, a link or an empty folder, and returns what it was.
func (f *Files) Delete(ctx context.Context, p Path) (Entry, error) {
	if err := p.check(); err != nil {
		return Entry{}, err
	}
	return request(ctx, f, requestTimeout, func(c *channel) (Entry, error) {
		e, err := c.entry(p)
		if err != nil {
			return e, err
		}
		if e.Kind != KindFolder {
			return e, c.Remove(string(p))
		}
		if err = c.RemoveDirectory(string(p)); err != nil && isStatus(err) && !errors.Is(err, os.ErrPermission) && !errors.Is(err, os.ErrNotExist) {
			err = errNotEmpty
		}
		return e, err
	})
}

// space returns the free bytes of the file system of p, and those that everyone but root may use; -1 if the device
// doesn't tell.
func (c *channel) space(p string) (free, available int64) {
	if _, ok := c.HasExtension("statvfs@openssh.com"); !ok {
		return -1, -1
	}
	s, err := c.StatVFS(p)
	if err != nil || s.Blocks == 0 || s.Frsize == 0 || max(s.Bfree, s.Bavail) > (1<<63-1)/s.Frsize {
		return -1, -1
	}
	return int64(s.Bfree * s.Frsize), int64(s.Bavail * s.Frsize) //nolint:gosec // checked above
}
