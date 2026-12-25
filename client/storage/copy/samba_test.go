package copy

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/client/storage/copy/source/smbsource"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs/gcstest"
)

func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	require.NoError(t, err, "%s", out)
	return strings.TrimSpace(string(out))
}

// TestSambaTwoWay copies a folder of a real SMB share both ways (SMB_TEST=docker).
func TestSambaTwoWay(t *testing.T) {
	if os.Getenv("SMB_TEST") != "docker" {
		t.Skip("SMB_TEST=docker runs this test against Samba")
	}
	const image = "storage-copy-samba"
	name := fmt.Sprintf("storage-engine-%d-%d", os.Getpid(), time.Now().UnixNano())
	docker(t, "build", "-q", "-t", image, "../../../server/drives/smb/testdata")
	docker(t, "run", "-d", "--rm", "--name", name, "-p", "127.0.0.1::445", image)
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	addr := strings.Fields(docker(t, "port", name, "445"))[0]
	sh := func(cmd string) string { return docker(t, "exec", name, "sh", "-c", cmd) }
	sh("mkdir -p /data/exports/sub && printf one > /data/exports/a.txt && printf two > /data/exports/sub/b.txt && " +
		"touch -d '1 hour ago' /data/exports/a.txt /data/exports/sub/b.txt && chown -R user /data/exports")

	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	fake := gcstest.New(t)
	cfg := Config{
		Copy: storage.Copy{ID: "smb", Direction: storage.BothWays, SourceKind: storage.SourceShare, SourcePath: "exports",
			Share: &storage.Share{Host: "nas", Share: "data", Username: "user"}, Prefix: "nas/"},
		Location: storage.Location{ID: "loc", Bucket: fake.Bucket},
		DataDir:  t.TempDir(), Bucket: fake.Client(t),
		Source: smbsource.Opener(dial, storage.Share{Host: "nas", Share: "data", Username: "user"}, "password", "exports"),
	}
	e, err := New(cfg)
	require.NoError(t, err)
	defer e.Close()
	require.EventuallyWithT(t, func(c *assert.CollectT) { require.NoError(c, e.Run(t.Context())) }, 30*time.Second, 300*time.Millisecond)
	assert.Equal(t, []string{"nas/a.txt", "nas/sub/b.txt"}, fake.Names())

	fake.PutObject("nas/sub/from-cloud.txt", []byte("three"), time.Now().Add(-time.Hour))
	fake.DeleteObject("nas/a.txt")
	require.NoError(t, e.Run(t.Context()))
	assert.Equal(t, "three", sh("cat /data/exports/sub/from-cloud.txt"))
	assert.Equal(t, "gone", sh("test -e /data/exports/a.txt && echo there || echo gone"))
	assert.Equal(t, "", sh("ls -a /data/exports/sub | grep procy || true"), "no temporary files")
	st := e.Status()
	assert.Equal(t, storage.StateUpToDate, st.State, "%+v", st)
	assert.EqualValues(t, 2, st.Files)
}
