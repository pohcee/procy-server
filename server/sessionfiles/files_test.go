package sessionfiles

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/contain"
)

// device is an SSH server whose sftp subsystem is served by a function.
type device struct {
	t       *testing.T
	files   *Files
	active  atomic.Int64
	end     context.CancelFunc
	opened  atomic.Int32 // channels
	crashes atomic.Int32
}

func connect(t *testing.T, serve func(ssh.Channel)) *device {
	return connectOver(t, serve, func(c net.Conn) net.Conn { return c })
}

func connectOver(t *testing.T, serve func(ssh.Channel), link func(net.Conn) net.Conn) *device {
	t.Helper()
	d := &device{t: t}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)
	config := &ssh.ServerConfig{NoClientAuth: true}
	config.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		_, channels, reqs, err := ssh.NewServerConn(conn, config)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(reqs)
		for nc := range channels {
			ch, reqs, err := nc.Accept()
			if err != nil {
				return
			}
			d.opened.Add(1)
			go func() {
				for r := range reqs {
					ok := r.Type == "subsystem" && serve != nil
					_ = r.Reply(ok, nil)
					if ok {
						go func() {
							serve(ch)
							_ = ch.Close()
						}()
					}
				}
			}()
		}
	}()
	conn, err := net.Dial("tcp", l.Addr().String())
	require.NoError(t, err)
	c, channels, reqs, err := ssh.NewClientConn(link(conn), "device", &ssh.ClientConfig{HostKeyCallback: ssh.InsecureIgnoreHostKey()}) //nolint:gosec // a test
	require.NoError(t, err)
	client := ssh.NewClient(c, channels, reqs)
	ctx, cancel := context.WithCancel(t.Context())
	d.end = func() { cancel(); _ = client.Close() }
	t.Cleanup(d.end)
	d.files = New(ctx, client, func() { d.active.Add(1) }, func(*contain.Panic) { d.crashes.Add(1) })
	return d
}

const opensshServer = "/usr/lib/openssh/sftp-server"

// servers are the two that the tests run against: that of the sftp package, and the usual one where it is installed.
func servers(t *testing.T, test func(t *testing.T, serve func(ssh.Channel))) {
	t.Run("go", func(t *testing.T) {
		test(t, func(ch ssh.Channel) {
			s, err := sftp.NewServer(ch)
			if err == nil {
				_ = s.Serve()
			}
		})
	})
	t.Run("openssh", func(t *testing.T) {
		if _, err := os.Stat(opensshServer); err != nil {
			t.Skip(err)
		}
		test(t, func(ch ssh.Channel) {
			cmd := exec.Command(opensshServer)
			in, _ := cmd.StdinPipe()
			cmd.Stdout = ch
			if cmd.Start() != nil {
				return
			}
			go func() {
				_, _ = io.Copy(in, ch)
				_ = in.Close()
			}()
			_ = cmd.Wait()
		})
	})
}

func requireIs(t *testing.T, want *Error, err error) {
	t.Helper()
	var e *Error
	require.ErrorAs(t, err, &e)
	require.Equal(t, want, e)
}

func random(t *testing.T, n int) []byte {
	b := make([]byte, n)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return b
}

func (d *device) upload(path string, data []byte, overwrite bool) (*Upload, error) {
	id, err := d.files.PrepareUpload(d.t.Context(), Path(path), int64(len(data)), overwrite)
	if err != nil {
		return nil, err
	}
	u, err := d.files.Upload(d.t.Context(), id, bytes.NewReader(data), func() {})
	state, stateErr := d.files.UploadResult(id)
	require.NoError(d.t, stateErr)
	require.Equal(d.t, err, state.Err)
	require.Equal(d.t, err == nil, state.State == StateDone)
	return u, err
}

func (d *device) download(path string, w io.Writer) (*Download, int64, error) {
	ticket, _, err := d.files.PrepareDownload(d.t.Context(), Path(path))
	if err != nil {
		return nil, 0, err
	}
	dl, err := d.files.Download(d.t.Context(), ticket)
	if err != nil {
		return nil, 0, err
	}
	defer dl.Close()
	n, err := dl.Copy(d.t.Context(), w, func() {})
	_, again := d.files.Download(d.t.Context(), ticket)
	requireIs(d.t, errExpired, again)
	return dl, n, err
}

func (d *device) rename(ctx context.Context, from, to Path) error {
	_, err := d.files.Rename(ctx, from, to)
	return err
}

func names(t *testing.T, dir string) (res []string) {
	list, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, e := range list {
		res = append(res, e.Name())
	}
	return res
}

func TestFolders(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connect(t, serve)
		ctx := t.Context()
		dir, err := filepath.EvalSymlinks(t.TempDir())
		require.NoError(t, err)
		at := func(name string) Path { return Path(dir + "/" + name) }
		require.NoError(t, os.WriteFile(string(at("a.txt")), []byte("hello"), 0o600))
		require.NoError(t, os.WriteFile(string(at("odd\xff\n<b>")), nil, 0o600))
		require.NoError(t, os.Mkdir(string(at("sub")), 0o700))
		require.NoError(t, os.Symlink("sub", string(at("to-sub"))))
		require.NoError(t, os.Symlink("a.txt", string(at("to-file"))))
		require.NoError(t, os.Symlink("nowhere", string(at("to-nowhere"))))

		f, err := d.files.List(ctx, at("sub/../."))
		require.NoError(t, err)
		assert.Equal(t, Path(dir), f.Path)
		got := map[Path]Entry{}
		for _, e := range f.Entries {
			assert.NotNil(t, e.Modified)
			e.Modified = nil
			got[e.Name] = e
		}
		assert.Equal(t, map[Path]Entry{
			"a.txt":        {Name: "a.txt", Kind: KindFile, Size: 5},
			"odd\xff\n<b>": {Name: "odd\xff\n<b>", Kind: KindFile},
			"sub":          {Name: "sub", Kind: KindFolder},
			"to-sub":       {Name: "to-sub", Kind: KindFolder, Link: true},
			"to-file":      {Name: "to-file", Kind: KindFile, Link: true, Size: 5},
			"to-nowhere":   {Name: "to-nowhere", Kind: KindOther, Link: true, Size: 7},
		}, got)

		f, err = d.files.List(ctx, at("to-sub"))
		require.NoError(t, err)
		assert.Contains(t, []Path{at("sub"), at("to-sub")}, f.Path, "not every server resolves links")
		assert.Empty(t, f.Entries)
		home, err := d.files.List(ctx, "")
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(string(home.Path), "/"))
		_, err = d.files.List(ctx, at("none"))
		requireIs(t, errNotFound, err)
		_, err = d.files.List(ctx, at("a.txt"))
		requireIs(t, errIsFile, err)

		require.NoError(t, d.files.CreateFolder(ctx, at("new")))
		requireIs(t, errTaken, d.files.CreateFolder(ctx, at("new")))
		requireIs(t, errTaken, d.files.CreateFolder(ctx, at("a.txt")))
		requireIs(t, errNotFound, d.files.CreateFolder(ctx, at("none/new")))
		requireIs(t, errTaken, d.rename(ctx, at("new"), at("to-nowhere")))
		requireIs(t, errTaken, d.rename(ctx, at("new"), at("a.txt")))
		requireIs(t, errNotFound, d.rename(ctx, at("none"), at("x")))
		require.NoError(t, d.rename(ctx, at("new"), at("x")))
		require.NoError(t, d.rename(ctx, at("odd\xff\n<b>"), at("x/\xfe")))

		_, err = d.files.Delete(ctx, at("x"))
		requireIs(t, errNotEmpty, err)
		e, err := d.files.Delete(ctx, at("x/\xfe"))
		require.NoError(t, err)
		assert.Equal(t, KindFile, e.Kind)
		e, err = d.files.Delete(ctx, at("x"))
		require.NoError(t, err)
		assert.Equal(t, KindFolder, e.Kind)
		e, err = d.files.Delete(ctx, at("to-sub"))
		require.NoError(t, err)
		assert.True(t, e.Link, "the link, not the folder")
		_, err = d.files.Delete(ctx, at("none"))
		requireIs(t, errNotFound, err)
		assert.Equal(t, []string{"a.txt", "sub", "to-file", "to-nowhere"}, names(t, dir))

		for _, p := range []Path{"", "/", "a", "/a/..", "/a\x00"} {
			assert.Error(t, d.files.CreateFolder(ctx, p))
			assert.Error(t, d.rename(ctx, p, at("y")))
			assert.Error(t, d.rename(ctx, at("a.txt"), p))
			_, err := d.files.Delete(ctx, p)
			assert.Error(t, err)
			_, err = d.files.PrepareUpload(ctx, p, 1, true)
			assert.Error(t, err)
			_, _, err = d.files.PrepareDownload(ctx, p)
			assert.Error(t, err)
		}
		assert.EqualValues(t, 1, d.opened.Load(), "one channel does")
	})
}

func TestLargeFolder(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connect(t, serve)
		dir := t.TempDir()
		for i := range 10_000 {
			require.NoError(t, os.WriteFile(fmt.Sprintf("%s/file-%05d", dir, i), nil, 0o600))
		}
		f, err := d.files.List(t.Context(), Path(dir))
		require.NoError(t, err)
		assert.Len(t, f.Entries, 10_000)
	})
}

func TestTransfers(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connect(t, serve)
		dir, err := filepath.EvalSymlinks(t.TempDir())
		require.NoError(t, err)
		for _, n := range []int{0, 1, chunkBytes, chunkBytes + 1, 5<<20 + 17} {
			data := random(t, n)
			name := fmt.Sprintf("%s/f%d", dir, n)
			u, err := d.upload(name, data, false)
			require.NoError(t, err)
			assert.Equal(t, &Upload{Path: Path(name), Size: int64(n), Written: int64(n)}, u)
			stored, err := os.ReadFile(name)
			require.NoError(t, err)
			require.True(t, bytes.Equal(data, stored))

			var back bytes.Buffer
			dl, read, err := d.download(name, &back)
			require.NoError(t, err)
			assert.EqualValues(t, n, read)
			require.True(t, bytes.Equal(data, back.Bytes()))
			assert.Equal(t, fmt.Sprintf("f%d", n), dl.Name())
		}
		assert.Positive(t, d.active.Load())
		assert.Len(t, names(t, dir), 5, "nothing else is left")

		// Files of /proc say that they are empty.
		if want, err := os.ReadFile("/proc/version"); err == nil {
			var back bytes.Buffer
			dl, _, err := d.download("/proc/version", &back)
			require.NoError(t, err)
			assert.EqualValues(t, -1, dl.Size)
			assert.Equal(t, string(want), back.String())
		}
		_, _, err = d.download(dir, io.Discard)
		requireIs(t, errNotFile, err)
		_, _, err = d.download("/dev/zero", io.Discard)
		requireIs(t, errNotFile, err)
		_, _, err = d.download(dir+"/none", io.Discard)
		requireIs(t, errNotFound, err)
	})
}

func TestOverwrite(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connect(t, serve)
		dir, err := filepath.EvalSymlinks(t.TempDir())
		require.NoError(t, err)
		name := dir + "/run.sh"
		require.NoError(t, os.WriteFile(name, []byte("old"), 0o600))
		require.NoError(t, os.Chmod(name, 0o710))
		require.NoError(t, os.Symlink("run.sh", dir+"/link"))

		_, err = d.upload(name, []byte("new"), false)
		requireIs(t, errExists, err)
		u, err := d.upload(dir+"/link", []byte("newer"), true)
		require.NoError(t, err)
		assert.True(t, u.Replaced)
		b, err := os.ReadFile(name)
		require.NoError(t, err)
		assert.Equal(t, "newer", string(b))
		fi, err := os.Stat(name)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o710), fi.Mode())
		to, err := os.Readlink(dir + "/link")
		require.NoError(t, err)
		assert.Equal(t, "run.sh", to)

		require.NoError(t, os.Mkdir(dir+"/folder", 0o700))
		_, err = d.upload(dir+"/folder", nil, true)
		requireIs(t, errIsFolder, err)
		require.NoError(t, os.Symlink("none", dir+"/nowhere"))
		_, err = d.upload(dir+"/nowhere", nil, true)
		requireIs(t, errTaken, err)
		_, err = d.upload(dir+"/none/x", nil, true)
		requireIs(t, errNotFound, err)

		// Somebody creates the file while it is uploaded.
		id, err := d.files.PrepareUpload(t.Context(), Path(dir+"/late"), 3, false)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(dir+"/late", []byte("theirs"), 0o600))
		_, err = d.files.Upload(t.Context(), id, strings.NewReader("abc"), func() {})
		requireIs(t, errExists, err)
		b, _ = os.ReadFile(dir + "/late")
		assert.Equal(t, "theirs", string(b))
		assert.Equal(t, []string{"folder", "late", "link", "nowhere", "run.sh"}, names(t, dir))

		if os.Geteuid() == 0 {
			return
		}
		// A file that may be written to, in a folder that may not.
		require.NoError(t, os.Chmod(dir, 0o500))    //nolint:gosec // a folder
		defer func() { _ = os.Chmod(dir, 0o700) }() //nolint:gosec // a folder
		_, err = d.upload(name, []byte("in place"), true)
		require.NoError(t, err)
		b, _ = os.ReadFile(name)
		assert.Equal(t, "in place", string(b))
		id, err = d.files.PrepareUpload(t.Context(), Path(name), 100, true)
		require.NoError(t, err)
		_, err = d.files.Upload(t.Context(), id, strings.NewReader("half"), func() {})
		var incomplete *Error
		require.ErrorAs(t, err, &incomplete)
		assert.Equal(t, CodeIncomplete, incomplete.Code)
		assert.Contains(t, incomplete.Message, "is incomplete now")
		_, err = d.upload(dir+"/new", nil, true)
		requireIs(t, errDenied, err)
		_, err = d.files.Delete(t.Context(), Path(name))
		requireIs(t, errDenied, err)
		requireIs(t, errDenied, d.files.CreateFolder(t.Context(), Path(dir+"/x")))
	})
}

// slowBody gives some bytes, and then waits until it is unblocked.
type slowBody struct {
	data    io.Reader
	waiting chan struct{}
	once    sync.Once
	stop    chan struct{}
}

func newSlowBody(n int) *slowBody {
	return &slowBody{data: bytes.NewReader(make([]byte, n)), waiting: make(chan struct{}), stop: make(chan struct{})}
}

func (b *slowBody) Read(p []byte) (int, error) {
	if n, _ := b.data.Read(p); n > 0 {
		return n, nil
	}
	b.once.Do(func() { close(b.waiting) })
	<-b.stop
	return 0, os.ErrDeadlineExceeded
}
func (b *slowBody) unblock() { close(b.stop) }

func TestUploadThatBreaks(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connect(t, serve)
		dir := t.TempDir()
		name := dir + "/f"
		require.NoError(t, os.WriteFile(name, []byte("old"), 0o600))
		start := func(ctx context.Context, body io.Reader, unblock func()) (*Upload, error) {
			id, err := d.files.PrepareUpload(t.Context(), Path(name), 1<<20, true)
			require.NoError(t, err)
			return d.files.Upload(ctx, id, body, unblock)
		}
		untouched := func() {
			t.Helper()
			b, err := os.ReadFile(name)
			require.NoError(t, err)
			require.Equal(t, "old", string(b))
			require.Equal(t, []string{"f"}, names(t, dir))
		}
		for _, n := range []int{0, 100, 1<<20 - 1, 1<<20 + 1} {
			_, err := start(t.Context(), bytes.NewReader(make([]byte, n)), func() {})
			requireIs(t, errStopped, err)
			untouched()
		}
		ctx, cancel := context.WithCancel(t.Context())
		body := newSlowBody(100_000)
		go func() {
			<-body.waiting
			assert.Len(t, names(t, dir), 2)
			cancel()
		}()
		u, err := start(ctx, body, body.unblock)
		requireIs(t, errStopped, err)
		assert.Less(t, u.Written, int64(1<<20))
		untouched()

		// The session ends.
		body = newSlowBody(100_000)
		go func() {
			<-body.waiting
			d.end()
		}()
		_, err = start(t.Context(), body, body.unblock)
		requireIs(t, errEnded, err)
		b, err := os.ReadFile(name)
		require.NoError(t, err)
		require.Equal(t, "old", string(b))
		_, err = d.files.List(t.Context(), "")
		requireIs(t, errEnded, err)
	})
}

type slowWriter struct {
	waiting chan struct{}
	once    sync.Once
	stop    chan struct{}
}

func (w *slowWriter) Write([]byte) (int, error) {
	w.once.Do(func() { close(w.waiting) })
	<-w.stop
	return 0, os.ErrDeadlineExceeded
}

// smallDisk is a device whose disk has room for some bytes. The usual server only says "failure" when it is full.
type smallDisk struct {
	sftp.FileCmder
	sftp.FileWriter
	room, used atomic.Int64
}

type smallFile struct {
	io.WriterAt
	d *smallDisk
}

func (d *smallDisk) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	w, err := d.FileWriter.Filewrite(r)
	return smallFile{w, d}, err
}

func (f smallFile) WriteAt(p []byte, off int64) (int, error) {
	if f.d.used.Add(int64(len(p))) > f.d.room.Load() {
		return 0, sftp.ErrSSHFxFailure
	}
	return f.WriterAt.WriteAt(p, off)
}

func (d *smallDisk) Filecmd(r *sftp.Request) error {
	if r.Method == "Remove" {
		d.used.Store(0)
	}
	return d.FileCmder.Filecmd(r)
}

func (d *smallDisk) StatVFS(*sftp.Request) (*sftp.StatVFS, error) {
	free := uint64(max(d.room.Load()-d.used.Load(), 0))                                      //nolint:gosec // not negative
	return &sftp.StatVFS{Frsize: 1, Blocks: 1 << 40, Bfree: free + 5<<20, Bavail: free}, nil // a part is for root
}

func TestFullDisk(t *testing.T) {
	disk := &smallDisk{}
	disk.room.Store(8 << 20)
	h := sftp.InMemHandler()
	disk.FileCmder, disk.FileWriter = h.FileCmd, h.FilePut
	h.FileCmd, h.FilePut = disk, disk
	d := connect(t, func(ch ssh.Channel) { _ = sftp.NewRequestServer(ch, h).Serve() })

	_, err := d.files.PrepareUpload(t.Context(), "/big", 20<<20, false)
	requireIs(t, errDiskFull, err)
	_, err = d.upload("/big", make([]byte, 10<<20), false)
	requireIs(t, errDiskFull, err)
	folder, err := d.files.List(t.Context(), "/")
	require.NoError(t, err)
	require.Empty(t, folder.Entries)
	_, err = d.upload("/small", make([]byte, 1<<20), false)
	require.NoError(t, err)
}

// refusing is a device that does something before a command, or refuses it.
type refusing struct {
	sftp.FileCmder
	before func(*sftp.Request) error
}

func (r refusing) Filecmd(q *sftp.Request) error {
	if err := r.before(q); err != nil {
		return err
	}
	return r.FileCmder.Filecmd(q)
}

// Without posix-rename, replacing takes three steps. The old file or the new one is there whatever happens.
func TestReplaceInSteps(t *testing.T) {
	require.NoError(t, sftp.SetSFTPExtensions())
	defer func() {
		_ = sftp.SetSFTPExtensions("hardlink@openssh.com", "posix-rename@openssh.com", "statvfs@openssh.com")
	}()
	contents := func(d *device) map[string]string {
		t.Helper()
		folder, err := d.files.List(t.Context(), "/")
		require.NoError(t, err)
		res := map[string]string{}
		for _, e := range folder.Entries {
			var b bytes.Buffer
			_, _, err := d.download("/"+string(e.Name), &b)
			require.NoError(t, err)
			name := string(e.Name)
			if strings.HasPrefix(name, ".f.") {
				name = path.Ext(name)
			}
			res[name] = b.String()
		}
		return res
	}
	for name, c := range map[string]struct {
		refuse func(step int) bool
		cancel bool
		want   error
		left   map[string]string
	}{
		"works":            {left: map[string]string{"f": "new"}},
		"browser goes":     {cancel: true, left: map[string]string{"f": "new"}},
		"can't move old":   {refuse: func(step int) bool { return step == 1 }, want: errFailed, left: map[string]string{"f": "old"}},
		"can't move new":   {refuse: func(step int) bool { return step == 2 }, want: errFailed, left: map[string]string{"f": "old"}},
		"can't move again": {refuse: func(step int) bool { return step >= 2 }, want: errNotRestored, left: map[string]string{".old": "old", ".part": "new"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := sftp.InMemHandler()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var armed atomic.Bool
			step := 0
			h.FileCmd = refusing{h.FileCmd, func(q *sftp.Request) error {
				if !armed.Load() || q.Method != "Rename" {
					return nil
				}
				step++
				if c.cancel && step == 1 {
					cancel()
					time.Sleep(50 * time.Millisecond)
				}
				if c.refuse != nil && c.refuse(step) {
					return sftp.ErrSSHFxFailure
				}
				return nil
			}}
			d := connect(t, func(ch ssh.Channel) { _ = sftp.NewRequestServer(ch, h).Serve() })
			_, err := d.upload("/f", []byte("old"), false)
			require.NoError(t, err)
			armed.Store(true)
			id, err := d.files.PrepareUpload(t.Context(), "/f", 3, true)
			require.NoError(t, err)
			_, err = d.files.Upload(ctx, id, strings.NewReader("new"), func() {})
			if c.want == nil {
				require.NoError(t, err)
			} else {
				require.Equal(t, c.want, err)
			}
			require.Equal(t, c.left, contents(d))
		})
	}
}

func TestManyUploads(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connect(t, serve)
		dir := t.TempDir()
		for i := range maxRemembered + 10 {
			_, err := d.upload(fmt.Sprintf("%s/%d", dir, i), []byte("x"), false)
			require.NoError(t, err, i)
		}
		for range maxRemembered {
			_, err := d.files.PrepareUpload(t.Context(), Path(dir+"/new"), 1, false)
			require.NoError(t, err)
		}
		_, err := d.files.PrepareUpload(t.Context(), Path(dir+"/new"), 1, false)
		requireIs(t, errBusy, err)
	})
}

func TestRenameOfCase(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connect(t, serve)
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(dir+"/readme", []byte("a"), 0o600))
		require.NoError(t, os.WriteFile(dir+"/README", []byte("b"), 0o600))
		requireIs(t, errTaken, d.rename(t.Context(), Path(dir+"/readme"), Path(dir+"/README")))
		b, err := os.ReadFile(dir + "/README")
		require.NoError(t, err)
		require.Equal(t, "b", string(b))
		require.NoError(t, os.Remove(dir+"/README"))
		require.NoError(t, d.rename(t.Context(), Path(dir+"/readme"), Path(dir+"/README")))
	})
	// A device where they are the same
	status := func(code byte) []byte { return append([]byte{0, 0, 0, code}, append(text(""), text("")...)...) }
	var renamed atomic.Bool
	read := false
	d := connect(t, hostile(func(kind byte, _ []byte) (byte, []byte) {
		switch kind {
		case 7: // lstat
			return 105, []byte{0, 0, 0, 0}
		case 11: // opendir
			return 102, text("h")
		case 12: // readdir
			if read = !read; read {
				return 104, append(append([]byte{0, 0, 0, 1}, text("readme")...), append(text(""), 0, 0, 0, 0)...)
			}
			return 101, status(1)
		case 18:
			renamed.Store(true)
		}
		return 101, status(0)
	}))
	require.NoError(t, d.rename(t.Context(), "/a/readme", "/a/README"))
	require.True(t, renamed.Load())
}

func TestDownloadEndsWithSession(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connect(t, serve)
		name := t.TempDir() + "/f"
		require.NoError(t, os.WriteFile(name, random(t, 20<<20), 0o600))
		ticket, size, err := d.files.PrepareDownload(t.Context(), Path(name))
		require.NoError(t, err)
		assert.EqualValues(t, 20<<20, size)
		dl, err := d.files.Download(t.Context(), ticket)
		require.NoError(t, err)
		defer dl.Close()
		w := &slowWriter{waiting: make(chan struct{}), stop: make(chan struct{})}
		go func() {
			<-w.waiting
			d.end()
		}()
		_, err = dl.Copy(t.Context(), w, func() { close(w.stop) })
		requireIs(t, errEnded, err)
	})
}

// shrinking makes a file shorter as soon as some of it was read.
type shrinking struct{ name string }

func (s shrinking) Write(p []byte) (int, error) { return len(p), os.Truncate(s.name, 100) }

func TestDownloadOfFileThatChanges(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connect(t, serve)
		name := t.TempDir() + "/f"
		require.NoError(t, os.WriteFile(name, random(t, 20<<20), 0o600))
		_, _, err := d.download(name, shrinking{name})
		requireIs(t, errChanged, err)
	})
}

func TestLimits(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connect(t, serve)
		dir := t.TempDir()
		var bodies []*slowBody
		var wg sync.WaitGroup
		for i := range MaxTransfers {
			id, err := d.files.PrepareUpload(t.Context(), Path(fmt.Sprintf("%s/%d", dir, i)), 1<<20, false)
			require.NoError(t, err)
			b := newSlowBody(10)
			bodies = append(bodies, b)
			wg.Go(func() {
				_, err := d.files.Upload(t.Context(), id, b, func() {})
				assert.Error(t, err)
			})
			<-b.waiting
			_, err = d.files.Upload(t.Context(), id, strings.NewReader("x"), func() {})
			requireIs(t, errExpired, err)
		}
		_, err := d.files.PrepareUpload(t.Context(), Path(dir+"/x"), 1, false)
		requireIs(t, errBusy, err)
		_, _, err = d.files.PrepareDownload(t.Context(), Path(dir+"/x"))
		requireIs(t, errBusy, err)
		_, err = d.files.List(t.Context(), Path(dir))
		require.NoError(t, err, "browsing goes on")
		for _, b := range bodies {
			b.unblock()
		}
		wg.Wait()
		// Channels are given back.
		for i := range 3 * maxChannels {
			_, err := d.upload(fmt.Sprintf("%s/again-%d", dir, i), []byte("x"), false)
			require.NoError(t, err)
		}
	})
}

func TestNoSFTP(t *testing.T) {
	for name, serve := range map[string]func(ssh.Channel){
		"refused":          nil,
		"program missing":  func(ssh.Channel) {},
		"login script":     func(ch ssh.Channel) { _, _ = io.WriteString(ch, "Welcome to this machine!\n") },
		"another protocol": func(ch ssh.Channel) { _, _ = ch.Write([]byte{0, 0, 0, 5, 2, 0, 0, 0, 9}) },
	} {
		t.Run(name, func(t *testing.T) {
			d := connect(t, serve)
			for range 2 * maxChannels {
				_, err := d.files.List(t.Context(), "")
				requireIs(t, errNoSFTP, err)
			}
		})
	}
}

// hostile answers requests with whatever answer returns (type, payload after the id).
func hostile(answer func(kind byte, body []byte) (byte, []byte)) func(ssh.Channel) {
	packet := func(ch io.Writer, kind byte, body []byte) error {
		b := binary.BigEndian.AppendUint32(nil, uint32(len(body)+1)) //nolint:gosec // small
		_, err := ch.Write(append(append(b, kind), body...))
		return err
	}
	return func(ch ssh.Channel) {
		for {
			var head [5]byte
			if _, err := io.ReadFull(ch, head[:]); err != nil {
				return
			}
			body := make([]byte, binary.BigEndian.Uint32(head[:4])-1)
			if _, err := io.ReadFull(ch, body); err != nil {
				return
			}
			var err error
			if head[4] == 1 { // init
				err = packet(ch, 2, []byte{0, 0, 0, 3})
			} else if kind, rest := answer(head[4], body[4:]); kind != 0 {
				err = packet(ch, kind, append(append([]byte{}, body[:4]...), rest...))
			}
			if err != nil {
				return
			}
		}
	}
}

func text(s string) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(s))), s...) //nolint:gosec // small
}

func TestHostileDevice(t *testing.T) {
	const (
		readdir = 12
		handle  = 102
		data    = 103
		names   = 104
		attrs   = 105
	)
	regular := append([]byte{0, 0, 0, 5}, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0x81, 0xff) // size 64 K, mode
	onePath := append(append([]byte{0, 0, 0, 1}, text("/home")...), append(text(""), 0, 0, 0, 0)...)

	t.Run("short answers", func(t *testing.T) {
		for _, kind := range []byte{101, handle, data, names, attrs, 201, 7} {
			d := connect(t, hostile(func(byte, []byte) (byte, []byte) { return kind, nil }))
			_, err := d.files.List(t.Context(), "")
			assert.Error(t, err)
			_, err = d.files.Delete(t.Context(), "/a")
			assert.Error(t, err)
			_, _, err = d.files.PrepareDownload(t.Context(), "/a")
			assert.Error(t, err)
			_, err = d.files.PrepareUpload(t.Context(), "/a", 1, true)
			assert.Error(t, err)
			assert.Zero(t, d.crashes.Load())
		}
	})
	t.Run("countless attributes", func(t *testing.T) {
		for _, count := range [][]byte{{0xff, 0xff, 0xff, 0xff}, {0, 0x98, 0x96, 0x80}} {
			d := connect(t, hostile(func(byte, []byte) (byte, []byte) { return attrs, append([]byte{0x80, 0, 0, 0}, count...) }))
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			_, err := d.files.Delete(t.Context(), "/a")
			assert.Error(t, err)
			runtime.ReadMemStats(&after)
			assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(20<<20))
		}
	})
	t.Run("many tiny entries", func(t *testing.T) {
		const each = 19_000
		many := append([]byte{0, 0, each >> 8, each & 0xff}, bytes.Repeat(append(append(text("a"), text("")...), 0, 0, 0, 0), each)...)
		var sent atomic.Int64
		d := connect(t, hostile(func(kind byte, _ []byte) (byte, []byte) {
			switch kind {
			case 11:
				return handle, text("h")
			case readdir:
				sent.Add(each)
				return names, many
			}
			return names, onePath
		}))
		_, err := d.files.List(t.Context(), "")
		requireIs(t, errTooMany, err)
		assert.Less(t, sent.Load(), int64(200_000))
	})
	t.Run("silence in a transfer", func(t *testing.T) {
		d := connect(t, hostile(func(kind byte, _ []byte) (byte, []byte) {
			switch kind {
			case 3:
				return handle, text("h")
			case 5, 6:
				return 0, nil
			case 7, 8, 17:
				return attrs, regular
			}
			return 101, append([]byte{0, 0, 0, 0}, append(text(""), text("")...)...)
		}))
		d.files.silence = 100 * time.Millisecond
		ticket, _, err := d.files.PrepareDownload(t.Context(), "/a")
		require.NoError(t, err)
		res, err := d.files.Download(t.Context(), ticket)
		require.NoError(t, err)
		_, err = res.Copy(t.Context(), io.Discard, func() {})
		requireIs(t, errTimeout, err)
		res.Close()
		d.files.uploads["id"] = &upload{path: "/a", target: "/a", size: 10 << 20, state: StateWaiting, expiresAt: time.Now().Add(time.Hour)}
		_, err = d.files.Upload(t.Context(), "id", bytes.NewReader(make([]byte, 10<<20)), func() {})
		requireIs(t, errTimeout, err)
		assert.Zero(t, d.files.running)
	})
	t.Run("endless folder", func(t *testing.T) {
		entry := append(append(text(strings.Repeat("x", 200)), text("")...), 0, 0, 0, 0)
		many := []byte{0, 0, 1, 0}
		for range 256 {
			many = append(many, entry...)
		}
		d := connect(t, hostile(func(kind byte, _ []byte) (byte, []byte) {
			switch kind {
			case 11:
				return handle, text("h")
			case readdir:
				return names, many
			}
			return names, onePath
		}))
		_, err := d.files.List(t.Context(), "")
		requireIs(t, errTooMany, err)
		_, err = d.files.List(t.Context(), "")
		requireIs(t, errTooMany, err)
	})
	t.Run("data longer than asked for", func(t *testing.T) {
		d := connect(t, hostile(func(kind byte, _ []byte) (byte, []byte) {
			switch kind {
			case 3:
				return handle, text("h")
			case 5:
				return data, []byte{0xff, 0xff, 0xff, 0xff, 1}
			case 4:
				return 101, append(make([]byte, 4), append(text(""), text("")...)...)
			}
			return attrs, regular
		}))
		_, _, err := d.download("/a", io.Discard)
		requireIs(t, errBroken, err)
	})
	t.Run("silent", func(t *testing.T) {
		d := connect(t, hostile(func(byte, []byte) (byte, []byte) { return 0, nil }))
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		_, err := d.files.List(ctx, "")
		requireIs(t, errTimeout, err)
	})
	t.Run("names with a path", func(t *testing.T) {
		sent := false
		d := connect(t, hostile(func(kind byte, _ []byte) (byte, []byte) {
			switch kind {
			case 11:
				return handle, text("h")
			case 4:
				return 101, append(make([]byte, 4), append(text(""), text("")...)...)
			case readdir:
				if sent {
					return 101, append([]byte{0, 0, 0, 1}, append(text(""), text("")...)...)
				}
				sent = true
				b := []byte{0, 0, 0, 5}
				for _, n := range []string{"../../etc/passwd", "..", "/", "a\x00b", "ok"} {
					b = append(append(append(b, text(n)...), text("")...), 0, 0, 0, 0)
				}
				return names, b
			}
			return names, onePath
		}))
		f, err := d.files.List(t.Context(), "")
		require.NoError(t, err)
		var got []Path
		for _, e := range f.Entries {
			got = append(got, e.Name)
		}
		assert.Equal(t, []Path{"passwd", "ok"}, got)
	})
}

// slowLink is a connection that moves so many bytes in a second, with a long queue.
type slowLink struct {
	net.Conn
	out chan []byte
	in  *io.PipeReader
}

func newSlowLink(c net.Conn, bytesPerSecond int) *slowLink {
	move := func(n int) { time.Sleep(time.Duration(float64(n) / float64(bytesPerSecond) * float64(time.Second))) }
	r, w := io.Pipe()
	l := &slowLink{Conn: c, out: make(chan []byte, 1<<16), in: r}
	arrived := make(chan []byte, 1<<16)
	go func() {
		defer close(arrived)
		for {
			b := make([]byte, 4<<10)
			n, err := c.Read(b)
			if err != nil {
				return
			}
			arrived <- b[:n]
		}
	}()
	go func() {
		defer w.Close()
		for b := range arrived {
			move(len(b))
			if _, err := w.Write(b); err != nil {
				return
			}
		}
	}()
	go func() {
		for b := range l.out {
			for len(b) > 0 {
				n := min(len(b), 4<<10)
				move(n)
				if _, err := c.Write(b[:n]); err != nil {
					return
				}
				b = b[n:]
			}
		}
	}()
	return l
}

func (l *slowLink) Read(p []byte) (int, error) { return l.in.Read(p) }
func (l *slowLink) Write(p []byte) (int, error) {
	l.out <- append([]byte{}, p...)
	return len(p), nil
}

// On a slow link, something else on the same connection stays quick during a transfer.
func TestOthersStayQuick(t *testing.T) {
	const speed = 1 << 20
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connectOver(t, serve, func(c net.Conn) net.Conn { return newSlowLink(c, speed) })
		name := t.TempDir() + "/f"
		require.NoError(t, os.WriteFile(name, random(t, 2<<20), 0o600))
		measure := func(what string, transfer func() error) {
			done := make(chan error, 1)
			start := time.Now()
			go func() { done <- transfer() }()
			time.Sleep(time.Second)
			var worst time.Duration
			for {
				select {
				case err := <-done:
					require.NoError(t, err)
					took := time.Since(start)
					t.Logf("%s: others wait %s at most; %.0f %% of the speed", what, worst, 100*2/took.Seconds())
					assert.Less(t, worst, time.Second, "this is three requests, one after the other")
					assert.Less(t, took, 6*time.Second)
					return
				default:
				}
				asked := time.Now()
				_, err := d.files.List(t.Context(), "/nowhere")
				var known *Error
				require.True(t, errors.As(err, &known))
				worst = max(worst, time.Since(asked))
				time.Sleep(50 * time.Millisecond)
			}
		}
		measure("download", func() error { _, _, err := d.download(name, io.Discard); return err })
		measure("upload", func() error { _, err := d.upload(name, make([]byte, 2<<20), true); return err })
	})
}

// brokenConn panics when a channel is opened, or used.
type brokenConn struct{ open bool }

type brokenChannel struct{ ssh.Channel }

func (brokenConn) reqs() <-chan *ssh.Request { c := make(chan *ssh.Request); close(c); return c }

func (c brokenConn) OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	if c.open {
		panic("hunter2")
	}
	return brokenChannel{}, c.reqs(), nil
}

// A panic of ours ends the connection, which is told of it. One for a bad answer, in the sftp package, doesn't.
func TestPanicEndsTheConnection(t *testing.T) {
	for name, conn := range map[string]Conn{"open": brokenConn{true}, "use": brokenConn{}} {
		t.Run(name, func(t *testing.T) {
			ctx, end := context.WithCancel(t.Context())
			defer end()
			crashed := make(chan *contain.Panic, 10)
			f := New(ctx, conn, func() {}, func(p *contain.Panic) { crashed <- p; end() })
			_, err := f.List(t.Context(), "/")
			requireIs(t, errEnded, err)
			assert.NotContains(t, (<-crashed).String(), "hunter2")
			assert.Eventually(t, func() bool { return len(f.channels) == 0 && len(f.control) == 0 }, time.Second, time.Millisecond)
		})
	}

	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connect(t, serve)
		target := t.TempDir() + "/file"
		ctx, cancel := context.WithCancel(t.Context())
		id, err := d.files.PrepareUpload(ctx, Path(target), 1<<20, false)
		require.NoError(t, err)
		body, in := io.Pipe()
		go func() { _, _ = in.Write([]byte("x")); cancel() }()
		_, err = d.files.Upload(ctx, id, body, func() { _ = body.Close(); panic("hunter2") })
		require.Error(t, err)
		assert.EqualValues(t, 1, d.crashes.Load())
		assert.Eventually(t, func() bool { return len(d.files.channels) <= 1 }, time.Second, time.Millisecond, "one for requests")

		// This one is in the goroutine of the request, where net/http recovers.
		id, err = d.files.PrepareUpload(t.Context(), Path(target), 1, false)
		require.NoError(t, err)
		require.Panics(t, func() { _, _ = d.files.Upload(t.Context(), id, nil, func() {}) })
		d.files.mu.Lock()
		defer d.files.mu.Unlock()
		for _, u := range d.files.uploads {
			assert.Equal(t, StateFailed, u.state)
		}
	})
}
