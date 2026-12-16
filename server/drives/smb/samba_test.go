package smb

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/drives"
	"github.com/pohcee/procy-server/server/drives/drivestest"
)

// samba starts a server in Docker, with options of smbd.
type samba struct{ name, addr string }

func startSamba(t *testing.T, options ...string) *samba {
	t.Helper()
	if os.Getenv("SMB_TEST") != "docker" {
		t.Skip("SMB_TEST=docker runs this test against Samba")
	}
	const image = "drives-storage-samba"
	s := &samba{name: fmt.Sprintf("drives-storage-%d-%d", os.Getpid(), time.Now().UnixNano())}
	docker(t, "build", "-q", "-t", image, "testdata")
	docker(t, append([]string{"run", "-d", "--rm", "--name", s.name, "-p", "127.0.0.1::445", image}, options...)...)
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", s.name).Run() })
	s.addr = strings.Fields(docker(t, "port", s.name, "445"))[0]
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		conn, err := net.Dial("tcp", s.addr)
		require.NoError(c, err)
		st, err := Dial(t.Context(), conn, "nas", "data", "", Login{"user", "password"})
		require.NoError(c, err)
		_ = st.Close()
	}, 30*time.Second, 200*time.Millisecond, "Samba doesn't start")
	return s
}

func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	require.NoError(t, err, "%s", out)
	return strings.TrimSpace(string(out))
}

func (s *samba) dial(t *testing.T, share, root string, login Login) (*Storage, error) {
	t.Helper()
	conn, err := net.Dial("tcp", s.addr)
	require.NoError(t, err)
	st, err := Dial(t.Context(), conn, "nas", share, root, login)
	if err == nil {
		t.Cleanup(func() { _ = st.Close() })
	}
	return st, err
}

func (s *samba) open(t *testing.T, root string) *Storage {
	t.Helper()
	st, err := s.dial(t, "data", root, Login{"user", "password"})
	require.NoError(t, err)
	return st
}

// sh runs a command in the container.
func (s *samba) sh(t *testing.T, command string) string {
	t.Helper()
	return docker(t, "exec", s.name, "sh", "-c", command)
}

func TestSamba(t *testing.T) {
	for name, options := range map[string][]string{
		"3.1.1":           nil,
		"3.0.2":           {"--option=server max protocol=SMB3_02"},
		"2.1":             {"--option=server max protocol=SMB2_10"},
		"2.0.2":           {"--option=server min protocol=SMB2_02", "--option=server max protocol=SMB2_02"},
		"must encrypt":    {"--option=server smb encrypt=required"},
		"small transfers": {"--option=smb2 max read=65536", "--option=smb2 max write=65536", "--option=smb2 max trans=65536", "--option=smb2 max credits=64"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := startSamba(t, options...)
			st := s.open(t, "")
			require.NoError(t, st.Mkdir(t.Context(), "check"))
			require.NoError(t, st.Mkdir(t.Context(), "check/root"))
			assert.Equal(t, name[0] != '2', st.Encrypted())
			drivestest.CheckStorage(t, s.open(t, `/check\root/`), 100*time.Nanosecond)
		})
	}
}

func kind(err error) error {
	var e *Error
	if err == nil || !assert.ErrorAs(nopT{}, err, &e) {
		return err
	}
	return e.Kind
}

type nopT struct{}

func (nopT) Errorf(string, ...any) {}

func TestSambaSignIn(t *testing.T) {
	s := startSamba(t)
	for name, c := range map[string]struct {
		share, root string
		login       Login
		want        error
	}{
		"good":              {"data", "", Login{"user", "password"}, nil},
		"domain":            {"data", "", Login{`NAS\user`, "password"}, nil},
		"this computer":     {"data", "", Login{`.\user`, "password"}, nil},
		"wrong password":    {"data", "", Login{"user", "wrong"}, ErrWrongPassword},
		"no password":       {"data", "", Login{"user", ""}, ErrWrongPassword},
		"unknown user":      {"data", "", Login{"nobody-here", "password"}, ErrWrongPassword},
		"no user":           {"data", "", Login{"", ""}, ErrWrongPassword},
		"disabled":          {"data", "", Login{"disabled", "password"}, ErrSignIn},
		"no share":          {"none", "", Login{"user", "password"}, ErrShareNotFound},
		"share with a path": {"data/sub", "", Login{"user", "password"}, ErrShareNotFound},
		"not allowed":       {"private", "", Login{"user", "password"}, ErrDenied},
		"pipes":             {"IPC$", "", Login{"user", "password"}, ErrShareNotFound},
		"printer":           {"printer", "", Login{"user", "password"}, ErrShareNotFound},
		"no path":           {"data", "none/none", Login{"user", "password"}, ErrPathNotFound},
		"above":             {"data", "sub/../..", Login{"user", "password"}, ErrPathNotFound},
		"path":              {"data", "sub", Login{"user", "password"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := s.dial(t, c.share, c.root, c.login)
			assert.Equal(t, c.want, kind(err), "%v", err)
		})
	}
	s.sh(t, "touch /data/file")
	_, err := s.dial(t, "data", "file", Login{"user", "password"})
	assert.Equal(t, ErrPathNotFound, kind(err), "%v", err)
}

// Others see the old file or the new one, and not something in between, or that it is in use.
func TestSambaKeepsOthersOut(t *testing.T) {
	s := startSamba(t)
	ctx := t.Context()
	a, b := s.open(t, ""), s.open(t, "")
	old := drivestest.Write(t, a, "f", []byte("old"), 0, nil)
	s.sh(t, "chown other /data/f; chmod 664 /data/f; chgrp other /data/f")

	w, err := a.Create(ctx, "f", 2<<20, time.Now().UnixNano(), &drives.Expect{Size: 3, MTime: old.MTime})
	require.NoError(t, err)
	_, _, err = b.Open(ctx, "f")
	assert.Equal(t, drives.CodeInUse, drivestest.Code(err))
	_, err = b.Create(ctx, "f", 1, 0, nil)
	assert.Equal(t, drives.CodeInUse, drivestest.Code(err))
	assert.Equal(t, drives.CodeInUse, drivestest.Code(b.Remove(ctx, "f", false)))
	_, err = b.Stat(ctx, "f")
	assert.NoError(t, err)
	drivestest.Fill(t, w, drivestest.Random(2<<20))
	_, err = w.Commit(ctx)
	require.NoError(t, err)
	got, _ := drivestest.Read(t, b, "f")
	assert.Equal(t, drivestest.Random(2<<20), got)
	assert.Equal(t, "other other 664", s.sh(t, "stat -c '%U %G %a' /data/f"))

	// One that is only open for a moment doesn't matter.
	w, err = a.Create(ctx, "f", 0, 0, nil)
	require.NoError(t, err)
	time.AfterFunc(500*time.Millisecond, func() { _ = w.Abort() })
	_, _, err = b.Open(ctx, "f")
	require.NoError(t, err)
}

// A file that was damaged has the new time and another size, so whoever wrote it can tell that it is their own.
func TestSambaDamagedFile(t *testing.T) {
	s := startSamba(t)
	ctx := t.Context()
	at := time.Date(2026, 3, 4, 5, 6, 7, 123456700, time.UTC).UnixNano()
	for name, size := range map[string]int{"shorter": 100, "longer": 3 << 20} {
		t.Run(name, func(t *testing.T) {
			st := s.open(t, "")
			for _, end := range []string{"abort", "lost"} {
				drivestest.Write(t, st, "f", drivestest.Random(1<<20), 0, nil)
				own := s.open(t, "")
				w, err := own.Create(ctx, "f", int64(size), at, nil)
				require.NoError(t, err)
				drivestest.Fill(t, w, drivestest.Random(size)) // even if only the end is missing
				if end == "abort" {
					assert.Equal(t, drives.CodeIncomplete, drivestest.Code(w.Abort()))
				} else {
					_ = own.conn.Close()
					_, err = w.Commit(ctx)
					assert.Error(t, err)
				}
				var e drives.Entry
				// The server has to notice. Samba then lets others open the file some milliseconds before it has put its
				// time right.
				require.EventuallyWithT(t, func(c *assert.CollectT) {
					f, opened, err := st.Open(ctx, "f")
					require.NoError(c, err)
					e = opened
					assert.NoError(c, f.Close())
					assert.Equal(c, at, e.MTime)
				}, 5*time.Second, 50*time.Millisecond)
				assert.Equal(t, at, e.MTime, end)
				assert.NotEqual(t, int64(size), e.Size, end)
				e, err = st.Stat(ctx, "f")
				require.NoError(t, err)
				assert.Equal(t, at, e.MTime, end)
				// So it can be written again.
				drivestest.Write(t, st, "f", drivestest.Random(size), at, &drives.Expect{Size: e.Size, MTime: at})
			}
		})
	}
}

// A new file that never was completed doesn't stay.
func TestSambaLostNewFile(t *testing.T) {
	s := startSamba(t)
	own, st := s.open(t, "many"), s.open(t, "many")
	w, err := own.Create(t.Context(), "f", 2<<20, 0, nil)
	require.NoError(t, err)
	drivestest.Fill(t, w, drivestest.Random(2<<20))
	assert.Contains(t, s.sh(t, "ls -A /data/many"), ".part")
	_ = own.conn.Close()
	require.Eventually(t, func() bool { return s.sh(t, "ls -A /data/many") == "" }, 5*time.Second, 50*time.Millisecond)
	assert.Empty(t, drivestest.Names(t, st, ""))
}

func TestSambaSpecials(t *testing.T) {
	s := startSamba(t)
	ctx := t.Context()
	st := s.open(t, "")
	s.sh(t, `cd /data && touch 'colon:x' sub/in-sub locked && chown -R user . && chmod 444 locked && mkdir closed && chmod 0 closed && chown root closed`)
	names := drivestest.Names(t, st, "")
	t.Log(names)
	assert.Contains(t, names, "to-sub")
	assert.NotContains(t, names, "to-nowhere")
	for _, name := range names {
		e, err := st.Stat(ctx, name)
		if assert.NoError(t, err, name) {
			assert.Equal(t, name == "many" || name == "sub" || name == "to-sub" || name == "closed", e.Dir, name)
		}
	}
	assert.Equal(t, []string{"in-sub"}, drivestest.Names(t, st, "to-sub"))
	assert.Equal(t, drives.CodeNotEmpty, drivestest.Code(st.Remove(ctx, "to-sub", true)))
	assert.Equal(t, drives.CodeDenied, drivestest.Code(st.List(ctx, "closed", nil)))
	_, err := st.Create(ctx, "locked", 1, 0, nil)
	assert.Contains(t, []string{drives.CodeReadOnly, drives.CodeDenied}, drivestest.Code(err), "%v", err)

	for _, name := range []string{"a:b", "a*", `a\b`, "a?", "tab\t", "dot.", "space ", "sub/a|"} {
		_, err := st.Create(ctx, name, 1, 0, nil)
		assert.Equal(t, drives.CodeBadName, drivestest.Code(err), name)
		assert.Equal(t, drives.CodeBadName, drivestest.Code(st.Mkdir(ctx, name)), name)
		assert.Equal(t, drives.CodeBadName, drivestest.Code(st.Rename(ctx, "locked", name, false)), name)
	}
	long := strings.Repeat("é", 250)
	drivestest.Write(t, st, long[:250], []byte("a"), 0, nil)
	_, err = st.Create(ctx, long+long, 1, 0, nil)
	assert.Contains(t, []string{drives.CodeBadName, drives.CodeNotFound}, drivestest.Code(err), "%v", err)

	dfs, err := s.dial(t, "dfs", "", Login{"user", "password"})
	require.NoError(t, err)
	assert.Equal(t, []string{"folder"}, drivestest.Names(t, dfs, ""))
	_, _, err = dfs.Open(ctx, "link")
	assert.Contains(t, []string{drives.CodeUnsupported, drives.CodeNotFound}, drivestest.Code(err), "%v", err)
}

// What is under way when the connection ends doesn't hang, and Done tells.
func TestSambaEnds(t *testing.T) {
	s := startSamba(t)
	st := s.open(t, "")
	drivestest.Write(t, st, "f", drivestest.Random(1<<20), 0, nil)
	f, _, err := st.Open(t.Context(), "f")
	require.NoError(t, err)
	docker(t, "pause", s.name)
	failed := make(chan error, 3)
	go func() { _, err := f.ReadAt(make([]byte, 100), 0); failed <- err }()
	go func() { _, err := st.Stat(context.Background(), "f"); failed <- err }()
	go func() { failed <- st.List(context.Background(), "", func([]drives.Entry) error { return nil }) }()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err = st.Stat(ctx, "f")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	st.ping(100 * time.Millisecond) // nobody answers, so it ends
	docker(t, "unpause", s.name)
	for range 3 {
		select {
		case err := <-failed:
			assert.Equal(t, drives.CodeFailed, drivestest.Code(err))
		case <-time.After(5 * time.Second):
			t.Fatal("still waiting")
		}
	}
	<-st.Done()
}

// far returns conn with a delay in each direction, and without a limit to what is on its way.
func far(t *testing.T, conn net.Conn, delay time.Duration) net.Conn {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	near, err := net.Dial("tcp", l.Addr().String())
	require.NoError(t, err)
	middle, err := l.Accept()
	require.NoError(t, err)
	type part struct {
		b  []byte
		at time.Time
	}
	pass := func(dst, src net.Conn) {
		parts := make(chan part, 1<<14)
		go func() {
			defer close(parts)
			for {
				b := make([]byte, 64<<10)
				n, err := src.Read(b)
				if err != nil {
					return
				}
				parts <- part{b[:n], time.Now().Add(delay)}
			}
		}()
		for p := range parts {
			time.Sleep(time.Until(p.at))
			if _, err := dst.Write(p.b); err != nil {
				break
			}
		}
		_ = dst.Close()
	}
	go pass(conn, middle)
	go pass(middle, conn)
	return near
}

func heap() uint64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// With 60 ms to the server and back, as through a device that is far away.
func TestSambaSpeed(t *testing.T) {
	s := startSamba(t)
	conn, err := net.Dial("tcp", s.addr)
	require.NoError(t, err)
	st, err := Dial(t.Context(), far(t, conn, 30*time.Millisecond), "nas", "data", "", Login{"user", "password"})
	require.NoError(t, err)
	defer st.Close()
	speed := func(what string, size int, do func()) {
		start := time.Now()
		do()
		mbs := float64(size) / (1 << 20) / time.Since(start).Seconds()
		t.Logf("%s: %.0f MB/s", what, mbs)
		assert.Greater(t, mbs, 15.0, what)
	}
	const size = 200 << 20
	data := drivestest.Random(size)
	speed("write, 4 MiB at once", size, func() { drivestest.Write(t, st, "large", data, 0, nil) })

	// Reads like the engine, and keeps nothing.
	f, _, err := st.Open(t.Context(), "large")
	require.NoError(t, err)
	before, most := heap(), uint64(0)
	speed("read, 4 MiB at once", size, func() {
		var wg sync.WaitGroup
		slots := make(chan struct{}, 4)
		for off := 0; off < size; off += 1 << 20 {
			slots <- struct{}{}
			wg.Go(func() {
				p := make([]byte, 1<<20)
				_, err := f.ReadAt(p, int64(off))
				assert.NoError(t, err)
				assert.True(t, bytes.Equal(p, data[off:off+1<<20]))
				<-slots
			})
			if off%(20<<20) == 0 {
				most = max(most, heap())
			}
		}
		wg.Wait()
	})
	t.Logf("memory for reading: %.1f MiB", float64(most-before)/(1<<20))

	start := time.Now()
	require.NoError(t, st.Mkdir(t.Context(), "small"))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 16)
	const files = 200
	for i := range files {
		slots <- struct{}{}
		wg.Go(func() {
			drivestest.Write(t, st, fmt.Sprintf("small/%d", i), []byte("small"), 0, &drives.Expect{Absent: true})
			<-slots
		})
	}
	wg.Wait()
	t.Logf("%d small files, 16 at once: %v to write", files, time.Since(start).Round(time.Millisecond))
	start = time.Now()
	assert.Len(t, drivestest.Names(t, st, "small"), files)
	t.Logf("list: %v", time.Since(start).Round(time.Millisecond))
}
