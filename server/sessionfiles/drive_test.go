package sessionfiles

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/drives"
	"github.com/pohcee/procy-server/server/drives/drivestest"
)

func (d *device) storage(root string) *drive {
	d.t.Helper()
	s, err := d.files.Storage(d.t.Context(), root)
	require.NoError(d.t, err)
	d.t.Cleanup(func() { _ = s.Close() })
	return s.(*drive)
}

func requireCode(t *testing.T, want string, err error) {
	t.Helper()
	require.Equal(t, want, drivestest.Code(err), "%v", err)
}

// fewChannels is an SSH server that allows only so many channels.
type fewChannels struct {
	Conn
	left atomic.Int32
}

func (c *fewChannels) OpenChannel(name string, data []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	if c.left.Add(-1) < 0 {
		return nil, nil, &ssh.OpenChannelError{Reason: ssh.ResourceShortage, Message: "open failed"}
	}
	return c.Conn.OpenChannel(name, data)
}

func TestDrive(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		for _, channels := range []int32{100, 1, 3} {
			t.Run(fmt.Sprint(channels, " channels"), func(t *testing.T) {
				d := connect(t, serve)
				few := &fewChannels{Conn: d.files.conn}
				few.left.Store(channels)
				d.files.conn = few
				drivestest.CheckStorage(t, d.storage(t.TempDir()), time.Second)
				assert.LessOrEqual(t, d.opened.Load(), min(channels, maxChannels))
				assert.Zero(t, d.crashes.Load())
			})
		}
	})
}

func TestDriveRoot(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connect(t, serve)
		wd, err := os.Getwd()
		require.NoError(t, err)
		home := d.storage("")
		assert.Equal(t, wd, home.root, "where the server starts")
		assert.True(t, home.CaseSensitive())
		assert.True(t, home.Encrypted())

		dir := t.TempDir()
		require.NoError(t, os.WriteFile(dir+"/file", nil, 0o600))
		for root, want := range map[string]*Error{dir + "/none": errNotFound, dir + "/file": errIsFile, "relative": nil, "/a\x00b": nil} {
			_, err := d.files.Storage(t.Context(), root)
			require.Error(t, err)
			if want != nil {
				requireIs(t, want, err)
			}
		}
		s := d.storage(dir)
		for _, err := range []error{s.Remove(t.Context(), "", true), s.Rename(t.Context(), "", "a", true), s.Rename(t.Context(), "file", "", true)} {
			requireCode(t, drives.CodeDenied, err)
		}
	})
}

func TestDriveLinksAndSpecialFiles(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		ctx, dir, outside := t.Context(), t.TempDir(), t.TempDir()
		require.NoError(t, os.WriteFile(outside+"/file", []byte("outside"), 0o600))
		require.NoError(t, os.Mkdir(outside+"/folder", 0o700))
		require.NoError(t, os.WriteFile(outside+"/folder/in it", nil, 0o600))
		require.NoError(t, os.Mkdir(outside+"/empty", 0o700))
		for name, to := range map[string]string{"file": "/file", "folder": "/folder", "empty": "/empty", "broken": "/none"} {
			require.NoError(t, os.Symlink(outside+to, filepath.Join(dir, name)))
		}
		require.NoError(t, os.Symlink("loop", dir+"/loop"))
		require.NoError(t, syscall.Mkfifo(dir+"/pipe", 0o600))
		require.NoError(t, os.WriteFile(dir+"/not utf-8 \xff", nil, 0o600))
		require.NoError(t, os.WriteFile(dir+"/read only", []byte("r"), 0o400))
		s := connect(t, serve).storage(dir)

		found := map[string]drives.Entry{}
		require.NoError(t, s.List(ctx, "", func(entries []drives.Entry) error {
			for _, e := range entries {
				found[e.Name] = e
				now, err := s.Stat(ctx, e.Name)
				assert.NoError(t, err)
				assert.Equal(t, e, now)
			}
			return nil
		}))
		require.Len(t, found, 4)
		assert.EqualValues(t, 7, found["file"].Size)
		assert.True(t, found["folder"].Dir)
		assert.True(t, found["read only"].ReadOnly)

		_, err := s.Stat(ctx, "broken")
		requireCode(t, drives.CodeNotFound, err)
		_, _, err = s.Open(ctx, "pipe")
		requireCode(t, drives.CodeUnsupported, err)
		_, err = s.Create(ctx, "pipe", 1, 0, nil)
		requireCode(t, drives.CodeUnsupported, err)
		_, err = s.Create(ctx, "broken", 1, 0, nil)
		requireCode(t, drives.CodeExists, err)
		_, err = s.Create(ctx, "read only", 1, 0, nil)
		requireCode(t, drives.CodeReadOnly, err)

		// Writing follows a link. Everything else is about the link.
		drivestest.Write(t, s, "file", []byte("new"), 0, nil)
		got, err := os.ReadFile(outside + "/file")
		require.NoError(t, err)
		assert.Equal(t, "new", string(got))
		fi, err := os.Lstat(dir + "/file")
		require.NoError(t, err)
		assert.NotZero(t, fi.Mode()&os.ModeSymlink)
		assert.Len(t, names(t, outside), 3)

		requireCode(t, drives.CodeNotEmpty, s.Remove(ctx, "folder", true))
		requireCode(t, drives.CodeIsDir, s.Remove(ctx, "empty", false))
		require.NoError(t, s.Remove(ctx, "empty", true))
		require.NoError(t, s.Remove(ctx, "file", false))
		require.NoError(t, s.Rename(ctx, "folder", "renamed", false))
		assert.Len(t, names(t, outside), 3)
		assert.Equal(t, []string{"read only", "renamed"}, drivestest.Names(t, s, ""))
	})
}

// A file that is replaced keeps its permissions. One in a folder that nothing can be added to is rewritten in place.
func TestDriveOverwrite(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		ctx, at := t.Context(), time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC).UnixNano()
		for _, inPlace := range []bool{false, true} {
			t.Run(fmt.Sprint("in place ", inPlace), func(t *testing.T) {
				dir := t.TempDir()
				require.NoError(t, os.WriteFile(dir+"/f", []byte("the old one"), 0o600))
				require.NoError(t, os.Chmod(dir+"/f", 0o764)) //nolint:gosec // a test
				before, err := os.Stat(dir + "/f")
				require.NoError(t, err)
				// kept open: once it is gone, a later replacement could get its inode and look like the same file
				old, err := os.Open(dir + "/f")
				require.NoError(t, err)
				defer old.Close()
				if inPlace {
					if os.Geteuid() == 0 {
						t.Skip("root may do everything")
					}
					require.NoError(t, os.Chmod(dir, 0o500)) //nolint:gosec // a test
					t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
				}
				d := connect(t, serve)
				s := d.storage(dir)
				for _, size := range []int{3 << 20, 0, 5} {
					data := drivestest.Random(size)
					e := drivestest.Write(t, s, "f", data, at, nil)
					assert.Equal(t, drives.Entry{Name: "f", Size: int64(size), MTime: at}, e)
					got, err := os.ReadFile(dir + "/f")
					require.NoError(t, err)
					assert.True(t, bytes.Equal(data, got))
				}
				after, err := os.Stat(dir + "/f")
				require.NoError(t, err)
				assert.Equal(t, before.Mode(), after.Mode())
				assert.Equal(t, inPlace, os.SameFile(before, after))
				if !inPlace {
					return
				}

				_, err = s.Create(ctx, "new", 1, 0, nil)
				requireCode(t, drives.CodeDenied, err)

				begin := func(size int) drives.Writer {
					w, err := s.Create(ctx, "f", int64(size), at+int64(time.Hour), nil)
					require.NoError(t, err)
					e, err := s.Stat(ctx, "f")
					require.NoError(t, err)
					assert.Equal(t, drives.Entry{Name: "f", Size: 5, MTime: at}, e, "nothing is changed before the first byte")
					return w
				}
				require.NoError(t, begin(100).Abort())

				// What is left of it has its time, and a size that tells that it isn't complete: also if all bytes are there.
				for _, written := range []int{50, 100} {
					w := begin(100)
					drivestest.Fill(t, w, drivestest.Random(written))
					requireCode(t, drives.CodeIncomplete, w.Abort())
					e, err := s.Stat(ctx, "f")
					require.NoError(t, err)
					assert.Equal(t, drives.Entry{Name: "f", Size: 101, MTime: at + int64(time.Hour)}, e)
					drivestest.Write(t, s, "f", []byte("again"), at, nil)
				}

				w := begin(100)
				drivestest.Fill(t, w, drivestest.Random(100))
				d.end()
				requireCode(t, drives.CodeIncomplete, w.Abort())
				fi, err := os.Stat(dir + "/f")
				require.NoError(t, err)
				assert.EqualValues(t, 101, fi.Size())
			})
		}
	})
}

// A new file can't always get the owner of the old one.
func TestDriveKeepsOwner(t *testing.T) {
	h := sftp.InMemHandler()
	h.FileList = foreign{h.FileList}
	var asked atomic.Int32
	h.FileCmd = refusing{h.FileCmd, func(q *sftp.Request) error {
		if q.Method == "Setstat" && q.AttrFlags().UidGid {
			assert.EqualValues(t, 7, q.Attributes().UID)
			asked.Add(1)
			return sftp.ErrSSHFxPermissionDenied
		}
		return nil
	}}
	s := connect(t, func(ch ssh.Channel) { _ = sftp.NewRequestServer(ch, h).Serve() }).storage("/")
	drivestest.Write(t, s, "f", []byte("old"), 0, nil)
	drivestest.Write(t, s, "f", []byte("newer"), 0, nil)
	got, _ := drivestest.Read(t, s, "f")
	assert.Equal(t, "newer", string(got))
	assert.Equal(t, []string{"f"}, drivestest.Names(t, s, ""))
	assert.EqualValues(t, 1, asked.Load())
}

// foreign says that /f belongs to somebody else.
type foreign struct{ sftp.FileLister }

type foreignFiles struct{ sftp.ListerAt }

type foreignFile struct{ os.FileInfo }

func (foreignFile) Uid() uint32 { return 7 } //nolint:revive // the sftp package calls it so
func (foreignFile) Gid() uint32 { return 7 }

func (l foreign) Filelist(q *sftp.Request) (sftp.ListerAt, error) {
	files, err := l.FileLister.Filelist(q)
	return foreignFiles{files}, err
}

func (l foreignFiles) ListAt(infos []os.FileInfo, off int64) (int, error) {
	n, err := l.ListerAt.ListAt(infos, off)
	for i, fi := range infos[:n] {
		if fi.Name() == "f" {
			infos[i] = foreignFile{fi}
		}
	}
	return n, err
}

// Without posix-rename, replacing takes several steps.
func TestDriveReplaceInSteps(t *testing.T) {
	require.NoError(t, sftp.SetSFTPExtensions())
	defer func() {
		_ = sftp.SetSFTPExtensions("hardlink@openssh.com", "posix-rename@openssh.com", "statvfs@openssh.com")
	}()
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		s := connect(t, serve).storage(t.TempDir())
		for _, data := range []string{"one", "two"} {
			drivestest.Write(t, s, "a", []byte(data), 0, nil)
			drivestest.Write(t, s, "b", []byte("b"), 0, nil)
			require.NoError(t, s.Rename(t.Context(), "a", "b", true))
			got, _ := drivestest.Read(t, s, "b")
			assert.Equal(t, data, string(got))
			assert.Equal(t, []string{"b"}, drivestest.Names(t, s, ""))
		}
	})
}

func TestDriveFullDisk(t *testing.T) {
	disk := &smallDisk{}
	disk.room.Store(8 << 20)
	h := sftp.InMemHandler()
	disk.FileCmder, disk.FileWriter = h.FileCmd, h.FilePut
	h.FileCmd, h.FilePut = disk, disk
	s := connect(t, func(ch ssh.Channel) { _ = sftp.NewRequestServer(ch, h).Serve() }).storage("/")

	_, err := s.Create(t.Context(), "big", 20<<20, 0, nil)
	requireCode(t, drives.CodeNoSpace, err)
	w, err := s.Create(t.Context(), "big", 10<<20, 0, nil) // root could
	require.NoError(t, err)
	for off := int64(0); off < 10<<20 && err == nil; off += 1 << 20 {
		_, err = w.WriteAt(make([]byte, 1<<20), off)
	}
	requireCode(t, drives.CodeNoSpace, err)
	require.NoError(t, w.Abort())
	assert.Empty(t, drivestest.Names(t, s, ""))
	drivestest.Write(t, s, "small", make([]byte, 1<<20), 0, nil)
}

func TestDriveLargeFolder(t *testing.T) {
	dir := t.TempDir()
	for i := range 10_000 {
		require.NoError(t, os.WriteFile(fmt.Sprintf("%s/%s %d", dir, strings.Repeat("long name ", 12), i), nil, 0o600))
	}
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		s := connect(t, serve).storage(dir)
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() { assert.Len(t, drivestest.Names(t, s, ""), 10_000) })
		}
		wg.Wait()
		assert.True(t, s.listMemory.TryAcquire(maxListBytes))
	})
}

// status is an answer that something worked (0), ended (1) or failed (4).
func status(code byte) (byte, []byte) {
	return 101, append([]byte{0, 0, 0, code}, append(text(""), text("")...)...)
}

// drivenBy answers the requests for a root folder. The rest, with the name it is about, is for answer.
func drivenBy(answer func(kind byte, body []byte) (byte, []byte)) func(ssh.Channel) {
	var rooted atomic.Int32
	return hostile(func(kind byte, body []byte) (byte, []byte) {
		switch n := rooted.Load(); {
		case kind == 16 && n < 1:
			rooted.Store(1)
			return 104, append(append([]byte{0, 0, 0, 1}, text("/home")...), append(text(""), 0, 0, 0, 0)...)
		case kind == 17 && n < 3: // the folder, and "/HOME"
			rooted.Add(1)
			if n == 2 {
				return status(2)
			}
			return 105, []byte{0, 0, 0, 4, 0, 0, 0x41, 0xff}
		}
		return answer(kind, body)
	})
}

func TestDriveHostileDevice(t *testing.T) {
	regular := []byte{0, 0, 0, 5, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0x81, 0xff} // size 64 K, mode
	entries := func(names ...string) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(len(names))) //nolint:gosec // small
		for _, n := range names {
			b = append(append(append(b, text(n)...), text("")...), 0, 0, 0, 4, 0, 0, 0x81, 0xff)
		}
		return b
	}
	// file answers so that a file can be opened, and leaves the rest to other.
	file := func(other func(kind byte) (byte, []byte)) func(byte, []byte) (byte, []byte) {
		var opened atomic.Int32
		return func(kind byte, _ []byte) (byte, []byte) {
			switch kind {
			case 3:
				return 102, text(fmt.Sprint(opened.Add(1)))
			case 7, 8, 17:
				return 105, regular
			case 4, 9, 10, 13, 18:
				return status(0)
			}
			return other(kind)
		}
	}

	t.Run("short answers", func(t *testing.T) {
		for _, kind := range []byte{101, 102, 103, 104, 105, 201, 7} {
			d := connect(t, drivenBy(func(byte, []byte) (byte, []byte) { return kind, nil }))
			s := d.storage("")
			ctx := t.Context()
			_, _, spaceErr := s.Space(ctx)
			_, statErr := s.Stat(ctx, "a")
			_, _, openErr := s.Open(ctx, "a")
			_, createErr := s.Create(ctx, "a", 1, 0, nil)
			for i, err := range []error{
				spaceErr, statErr, openErr, createErr, s.List(ctx, "", nil), s.Mkdir(ctx, "a"), s.Remove(ctx, "a", false),
				s.Rename(ctx, "a", "b", true), s.SetTime(ctx, "a", 1),
			} {
				var known *drives.Error
				assert.ErrorAs(t, err, &known, "answer %d, call %d", kind, i)
			}
			assert.Zero(t, d.crashes.Load())
			_, err := connect(t, hostile(func(byte, []byte) (byte, []byte) { return kind, nil })).files.Storage(ctx, "")
			assert.Error(t, err)
		}
	})
	t.Run("too many entries", func(t *testing.T) {
		for name, each := range map[string][]string{
			"long": make([]string, 100), "tiny": make([]string, 10_000),
		} {
			for i := range each {
				each[i] = strings.Repeat("x", 10_000/len(each))
			}
			many := entries(each...)
			var sent atomic.Int64
			d := connect(t, drivenBy(func(kind byte, _ []byte) (byte, []byte) {
				if kind == 11 {
					return 102, text("h")
				}
				sent.Add(int64(len(many) + entryCost*len(each)))
				return 104, many
			}))
			s := d.storage("")
			for range 2 {
				requireCode(t, drives.CodeUnsupported, s.List(t.Context(), "", nil))
			}
			assert.Less(t, sent.Load(), int64(4*maxListBytes), name)
		}
	})
	t.Run("names with a path", func(t *testing.T) {
		var sent atomic.Bool
		s := connect(t, drivenBy(func(kind byte, _ []byte) (byte, []byte) {
			switch {
			case kind == 11:
				return 102, text("h")
			case kind == 12 && !sent.Swap(true):
				return 104, entries("../../etc/passwd", "..", ".", "", "/", "a\x00b", "\xff", "ok")
			}
			return status(1)
		})).storage("")
		assert.Equal(t, []string{"ok", "passwd"}, drivestest.Names(t, s, ""))
	})
	t.Run("data that wasn't asked for", func(t *testing.T) {
		for _, answer := range [][]byte{{0xff, 0xff, 0xff, 0xff, 1}, append([]byte{0, 1, 0, 0}, make([]byte, 64<<10)...), nil} {
			d := connect(t, drivenBy(file(func(byte) (byte, []byte) { return 103, answer })))
			s := d.storage("")
			f, _, err := s.Open(t.Context(), "a")
			require.NoError(t, err)
			p := make([]byte, 100<<10)
			n, err := f.ReadAt(p[:64<<10], 0)
			if err == nil {
				assert.Equal(t, 64<<10, n)
			}
			assert.Equal(t, make([]byte, 36<<10), p[64<<10:])
			assert.Zero(t, d.crashes.Load())
		}
	})
	t.Run("silence", func(t *testing.T) {
		var silent atomic.Bool
		d := connect(t, drivenBy(file(func(byte) (byte, []byte) { silent.Store(true); return 0, nil })))
		s := d.storage("")
		f, _, err := s.Open(t.Context(), "a")
		require.NoError(t, err)
		w, err := s.Create(t.Context(), "a", 1<<20, 0, nil)
		require.NoError(t, err)

		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		require.ErrorIs(t, s.List(ctx, "", nil), context.DeadlineExceeded)

		ended := make(chan error, 4)
		go func() { _, err := f.ReadAt(make([]byte, 1<<20), 0); ended <- err }()
		go func() { _, err := w.WriteAt(make([]byte, 1<<20), 0); ended <- err }()
		go func() { ended <- s.List(t.Context(), "", nil) }()
		go func() { ended <- s.List(t.Context(), "", nil) }()
		time.Sleep(50 * time.Millisecond)
		assert.True(t, silent.Load())
		assert.Empty(t, ended)
		require.NoError(t, s.Close())
		for range cap(ended) {
			select {
			case err := <-ended:
				requireCode(t, drives.CodeFailed, err)
			case <-time.After(5 * time.Second):
				t.Fatal("still waiting")
			}
		}
		_ = w.Abort()
		_ = f.Close()
		_, err = s.Stat(t.Context(), "a")
		requireCode(t, drives.CodeFailed, err)
		assert.Eventually(t, func() bool { return len(d.files.channels) == 0 }, 5*time.Second, 5*time.Millisecond)
	})
}

// Calls that are given up leave nothing open or lying around.
func TestDriveCanceled(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(dir+"/f", []byte("f"), 0o600))
		s := connect(t, serve).storage(dir)
		for i := range 200 {
			ctx, cancel := context.WithTimeout(t.Context(), time.Duration(i)*10*time.Microsecond)
			if f, _, err := s.Open(ctx, "f"); err == nil {
				_ = f.Close()
			}
			cancel()
			ctx, cancel = context.WithTimeout(t.Context(), time.Duration(i)*10*time.Microsecond)
			if w, err := s.Create(ctx, "new", 1, 0, nil); err == nil {
				assert.NoError(t, w.Abort())
			} else if !errors.Is(err, context.DeadlineExceeded) {
				assert.NoError(t, err)
			}
			cancel()
		}
		assert.Eventually(t, func() bool { return len(names(t, dir)) == 1 }, 5*time.Second, 10*time.Millisecond)
		for _, l := range s.data {
			assert.Eventually(t, func() bool { return l.waiting.Load() == 0 }, time.Second, time.Millisecond)
		}
	})
}

// late is a connection that delivers what it reads and writes only after a while, however much it is.
type late struct {
	net.Conn
	by  time.Duration
	out chan lateBytes
	in  *io.PipeReader
}

type lateBytes struct {
	b  []byte
	at time.Time
}

func newLate(c net.Conn, by time.Duration) *late {
	r, w := io.Pipe()
	l := &late{Conn: c, by: by, out: make(chan lateBytes, 1<<16), in: r}
	arrived := make(chan lateBytes, 1<<16)
	go func() {
		defer close(arrived)
		for {
			b := make([]byte, 64<<10)
			n, err := c.Read(b)
			if err != nil {
				return
			}
			arrived <- lateBytes{b[:n], time.Now().Add(by)}
		}
	}()
	go func() {
		defer w.Close()
		for p := range arrived {
			time.Sleep(time.Until(p.at))
			if _, err := w.Write(p.b); err != nil {
				return
			}
		}
	}()
	go func() {
		for p := range l.out {
			time.Sleep(time.Until(p.at))
			if _, err := c.Write(p.b); err != nil {
				return
			}
		}
	}()
	return l
}

func (l *late) Read(p []byte) (int, error) { return l.in.Read(p) }
func (l *late) Write(p []byte) (int, error) {
	l.out <- lateBytes{append([]byte{}, p...), time.Now().Add(l.by)}
	return len(p), nil
}

// Requests mustn't wait for each other where the device is far away: 30 ms each way.
func TestDriveFarAway(t *testing.T) {
	servers(t, func(t *testing.T, serve func(ssh.Channel)) {
		d := connectOver(t, serve, func(c net.Conn) net.Conn { return newLate(c, 30*time.Millisecond) })
		s := d.storage(t.TempDir())
		data := drivestest.Random(32 << 20)
		measure := func(what string, most time.Duration, do func()) {
			start := time.Now()
			do()
			took := time.Since(start)
			t.Logf("%s: %s", what, took.Round(time.Millisecond))
			assert.Less(t, took, most, what)
		}
		measure("write 32 MiB", 10*time.Second, func() { drivestest.Write(t, s, "large", data, 0, nil) })
		measure("read 32 MiB", 10*time.Second, func() { drivestest.Read(t, s, "large") })
		measure("write 200 small files", 20*time.Second, func() {
			var wg sync.WaitGroup
			slots := make(chan struct{}, 16)
			for i := range 200 {
				slots <- struct{}{}
				wg.Go(func() { drivestest.Write(t, s, fmt.Sprint(i), []byte("small"), 0, nil); <-slots })
			}
			wg.Wait()
		})
		measure("list", 2*time.Second, func() { assert.Len(t, drivestest.Names(t, s, ""), 201) })
	})
}
