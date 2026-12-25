package smbsource

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	smb2 "github.com/cloudsoda/go-smb2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/client/storage/copy/source"
	"github.com/pohcee/procy-server/share/storage"
)

// samba is a server in Docker, the image of server/drives/smb/testdata. SMB_TEST=docker runs these tests.
type samba struct{ name, host string }

func startSamba(t *testing.T, options ...string) *samba {
	t.Helper()
	if os.Getenv("SMB_TEST") != "docker" {
		t.Skip("SMB_TEST=docker runs this test against Samba")
	}
	const image = "storage-copy-samba"
	s := &samba{name: fmt.Sprintf("storage-copy-%d-%d", os.Getpid(), time.Now().UnixNano())}
	docker(t, "build", "-q", "-t", image, "../../../../../server/drives/smb/testdata")
	docker(t, append([]string{"run", "-d", "--rm", "--name", s.name, "-p", "127.0.0.1::445", image}, options...)...)
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", s.name).Run() })
	s.host = strings.Fields(docker(t, "port", s.name, "445"))[0]
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		fsys, err := s.open(t, "user", "password", "", false)
		require.NoError(c, err)
		_ = fsys.Close()
	}, 30*time.Second, 200*time.Millisecond, "Samba doesn't start")
	return s
}

func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	require.NoError(t, err, "%s", out)
	return strings.TrimSpace(string(out))
}

// open signs in as username. Samba is reached at the published port, but is called "nas".
func (s *samba) open(t *testing.T, username, password, path string, create bool) (source.FS, error) {
	t.Helper()
	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, s.host)
	}
	sh := storage.Share{Host: "nas", Share: "data", Username: username}
	return Opener(dial, sh, password, path)(t.Context(), create)
}

func (s *samba) sh(t *testing.T, command string) string {
	t.Helper()
	return docker(t, "exec", s.name, "sh", "-c", command)
}

func TestSamba(t *testing.T) {
	s := startSamba(t)
	ctx := t.Context()
	s.sh(t, "mkdir -p /data/copy/a && printf hello > /data/copy/a/f.txt && printf old > /data/copy/a/target.txt "+
		"&& ln -s a /data/copy/to-a && ln -s a/f.txt /data/copy/to-file && ln -s /etc /data/copy/out "+
		"&& mkfifo /data/copy/fifo && chown -R user /data/copy")

	_, err := s.open(t, "user", "password", "copy/none", false)
	assert.ErrorIs(t, err, source.ErrRootMissing)
	_, err = s.open(t, "user", "password", "copy/a/f.txt", false)
	assert.ErrorIs(t, err, ErrBadPath)
	_, err = s.open(t, "user", "wrong", "copy", false)
	assert.ErrorIs(t, err, ErrWrongPassword)
	_, err = s.open(t, "disabled", "password", "copy", false)
	assert.ErrorIs(t, err, ErrSignIn)

	fsys, err := s.open(t, "user", "password", `\copy\`, false)
	require.NoError(t, err)
	defer fsys.Close()

	entries, err := fsys.ReadDir(ctx, "")
	require.NoError(t, err)
	kinds := map[string]source.Kind{}
	for _, e := range entries {
		kinds[e.Name] = e.Kind
	}
	assert.Equal(t, source.Dir, kinds["a"])
	// Samba shows a link as what it leads to, unless the client speaks its POSIX extensions, and doesn't show links out of
	// the share ("wide links = no"). The kinds of real reparse points are tested with smbtest.
	assert.Equal(t, source.Dir, kinds["to-a"])
	assert.Equal(t, source.File, kinds["to-file"])
	assert.NotContains(t, kinds, "out")
	assert.Contains(t, []source.Kind{source.Link, source.Other}, kinds["fifo"], "a pipe is never copied")
	_, err = fsys.Open(ctx, "fifo")
	assert.Error(t, err)

	e, err := fsys.Stat(ctx, "a/f.txt")
	require.NoError(t, err)
	assert.Equal(t, source.Entry{Name: "f.txt", Kind: source.File, Size: 5, MTime: e.MTime}, e)
	_, err = fsys.Stat(ctx, "a/none")
	assert.ErrorIs(t, err, fs.ErrNotExist)
	e, err = fsys.Stat(ctx, "")
	require.NoError(t, err)
	assert.Equal(t, source.Dir, e.Kind)

	r, err := fsys.Open(ctx, "a/f.txt")
	require.NoError(t, err)
	b, err := io.ReadAll(r)
	require.NoError(t, err)
	assert.Equal(t, "hello", string(b))
	p := make([]byte, 3)
	n, err := r.ReadAt(p, 1)
	require.NoError(t, err)
	assert.Equal(t, "ell", string(p[:n]))
	n, err = r.ReadAt(p, 3)
	assert.Equal(t, io.EOF, err)
	assert.Equal(t, "lo", string(p[:n]))
	e, err = r.Stat()
	require.NoError(t, err)
	assert.EqualValues(t, 5, e.Size)
	require.NoError(t, r.Close())
	_, err = fsys.Open(ctx, "a")
	assert.Error(t, err, "a folder isn't read")

	// A download: a hidden temporary file, its time, then in place of the old one.
	w, err := fsys.CreateTemp(ctx, "a")
	require.NoError(t, err)
	info, err := fsys.(*smbFS).share.Lstat(`copy\` + strings.ReplaceAll(w.Name(), "/", `\`))
	require.NoError(t, err)
	assert.NotZero(t, info.(*smb2.FileStat).FileAttributes&smb2.AttributeHidden, "hidden while written")
	assert.True(t, strings.HasPrefix(w.Name(), "a/"))
	assert.True(t, source.IsTemp(w.Name()[2:]))
	_, err = w.Write([]byte("new content"))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	mtime := time.Date(2026, 1, 2, 3, 4, 5, 600_000_000, time.UTC)
	require.NoError(t, fsys.Chtimes(ctx, w.Name(), mtime))
	require.NoError(t, fsys.Rename(ctx, w.Name(), "a/target.txt"))
	assert.Equal(t, "new content", s.sh(t, "cat /data/copy/a/target.txt"))
	e, err = fsys.Stat(ctx, "a/target.txt")
	require.NoError(t, err)
	assert.True(t, e.MTime.Equal(mtime), "%v", e.MTime)
	assert.EqualValues(t, 11, e.Size)
	assert.NotContains(t, s.sh(t, "ls -a /data/copy/a"), source.TempPrefix)
	info, err = fsys.(*smbFS).share.Lstat(`copy\a\target.txt`)
	require.NoError(t, err)
	assert.Zero(t, info.(*smb2.FileStat).FileAttributes&smb2.AttributeHidden, "not hidden any more")
	_, err = fsys.Stat(ctx, w.Name())
	assert.ErrorIs(t, err, fs.ErrNotExist)

	// A new file, renamed to a new name.
	w, err = fsys.CreateTemp(ctx, "")
	require.NoError(t, err)
	require.NoError(t, w.Close())
	require.NoError(t, fsys.Rename(ctx, w.Name(), "empty.txt"))
	e, err = fsys.Stat(ctx, "empty.txt")
	require.NoError(t, err)
	assert.Equal(t, source.File, e.Kind)
	assert.Zero(t, e.Size)

	require.NoError(t, fsys.MkdirAll(ctx, "x/y/z"))
	require.NoError(t, fsys.MkdirAll(ctx, "x/y/z"), "again")
	e, err = fsys.Stat(ctx, "x/y/z")
	require.NoError(t, err)
	assert.Equal(t, source.Dir, e.Kind)
	assert.Error(t, fsys.Remove(ctx, "x/y"), "not empty")
	require.NoError(t, fsys.Remove(ctx, "x/y/z"))
	require.NoError(t, fsys.Remove(ctx, "empty.txt"))
	_, err = fsys.Stat(ctx, "empty.txt")
	assert.ErrorIs(t, err, fs.ErrNotExist)
	require.NoError(t, fsys.Remove(ctx, "to-file"))
	assert.Equal(t, "hello", s.sh(t, "cat /data/copy/a/f.txt"), "only the link goes")
	assert.Error(t, fsys.Remove(ctx, ""))
	_, err = fsys.Stat(ctx, "../a")
	assert.Error(t, err)

	// Many at once, as the engine does.
	errs := make(chan error, 40)
	for i := range 40 {
		go func() {
			_, err := fsys.Stat(ctx, "a/f.txt")
			if i%2 == 0 {
				_, err = fsys.ReadDir(ctx, "a")
			}
			errs <- err
		}()
	}
	for range 40 {
		assert.NoError(t, <-errs)
	}

	// A download into a folder that isn't there yet.
	_, err = s.open(t, "user", "password", "new/folder", false)
	assert.ErrorIs(t, err, source.ErrRootMissing)
	made, err := s.open(t, "user", "password", "new/folder", true)
	require.NoError(t, err)
	w, err = made.CreateTemp(ctx, "")
	require.NoError(t, err)
	_, err = w.Write([]byte("downloaded"))
	require.NoError(t, err)
	require.NoError(t, w.Close())
	require.NoError(t, made.Rename(ctx, w.Name(), "f"))
	require.NoError(t, made.Close())
	assert.Equal(t, "downloaded", s.sh(t, "cat /data/new/folder/f"))

	require.NoError(t, fsys.Close())
	_, err = fsys.Stat(ctx, "a/f.txt")
	assert.Error(t, err, "closed")
}

func TestSambaGuest(t *testing.T) {
	s := startSamba(t, "--option=map to guest = bad user", "--option=guest ok = yes")
	_, err := s.open(t, "nobody-here", "x", "", false)
	assert.ErrorIs(t, err, ErrInsecure)
}

func TestSambaEncrypted(t *testing.T) {
	s := startSamba(t, "--option=server smb encrypt=required")
	fsys, err := s.open(t, "user", "password", "", false)
	require.NoError(t, err)
	defer fsys.Close()
	assert.True(t, fsys.(*smbFS).share.Encrypted())
	_, err = fsys.ReadDir(t.Context(), "sub")
	require.NoError(t, err)
}
