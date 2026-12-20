package doors_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/bdd/helpers"
)

// dicomSite is a modality (DCMTK's tools, AE title CT1) and a PACS (dcmqrscp, AE title PACS) with two doors between
// them, set up as docs/content/remote-access/local-doors-dicom.md says: "ct" is the device next to the modality,
// "pacs" the one on the PACS server.
type dicomSite struct {
	*helpers.Pair
	ct, pacs      *helpers.Client
	toPACS, toCT  string // the doors' LAN addresses: to the PACS, and the way back for C-MOVE
	archive       string // where the PACS stores
	pacsAddr      string // the PACS itself
	receivingPort int    // where movescu receives, behind the way back

	// a plain receiver next to the PACS, and the door to it: dcmqrscp takes no study over 1 GiB
	toReceiver, receiverAddr, received string
}

// startPACS starts dcmqrscp with an empty archive. moveTo is the address it connects to for the move destination CT1.
func startPACS(t *testing.T, moveTo string) (addr, archive string) {
	t.Helper()
	dir := t.TempDir()
	archive = filepath.Join(dir, "archive")
	require.NoError(t, os.Mkdir(archive, 0o700))
	port := helpers.FreePort(t)
	host, movePort, err := net.SplitHostPort(moveTo)
	require.NoError(t, err)
	conf := filepath.Join(dir, "dcmqrscp.cfg")
	require.NoError(t, os.WriteFile(conf, []byte(fmt.Sprintf(`NetworkTCPPort = %d
MaxPDUSize = 16384
MaxAssociations = 16
HostTable BEGIN
ct1 = (CT1, %s, %s)
HostTable END
VendorTable BEGIN
VendorTable END
AETable BEGIN
PACS %s RW (10, 1000mb) ANY
AETable END
`, port, host, movePort, archive)), 0o600))
	logFile, err := os.Create(filepath.Join(dir, "dcmqrscp.log"))
	require.NoError(t, err)
	cmd := exec.Command("dcmqrscp", "-v", "+B", "-c", conf) //nolint:gosec // a test's own file
	cmd.Stdout, cmd.Stderr = logFile, logFile
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		logFile.Close()
		if t.Failed() {
			b, _ := os.ReadFile(logFile.Name())
			t.Logf("dcmqrscp:\n%s", b[max(0, len(b)-8000):])
		}
	})
	addr = "127.0.0.1:" + strconv.Itoa(port)
	for i := 0; ; i++ {
		if _, err := dcmtk(5*time.Second, "echoscu", "-aet", "CT1", "-aec", "PACS", "127.0.0.1", strconv.Itoa(port)); err == nil {
			return addr, archive
		}
		require.Less(t, i, 50, "the PACS doesn't start")
		time.Sleep(200 * time.Millisecond)
	}
}

// startReceiver starts storescp, which stores what it gets in dir.
func startReceiver(t *testing.T) (addr, dir string) {
	t.Helper()
	dir = t.TempDir()
	port := strconv.Itoa(helpers.FreePort(t))
	cmd := exec.Command("storescp", "+B", "-od", dir, port) //nolint:gosec // DCMTK's tool
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return "127.0.0.1:" + port, dir
}

// dcmtk runs one of DCMTK's tools and returns what it printed.
func dcmtk(within time.Duration, tool string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	out, err := exec.CommandContext(ctx, tool, args...).CombinedOutput() //nolint:gosec // DCMTK's tools
	if ctx.Err() != nil {
		return string(out), fmt.Errorf("%s isn't done after %s", tool, within)
	}
	return string(out), err
}

// scu runs a DCMTK tool as the modality against the PACS at addr.
func scu(within time.Duration, addr, tool string, options ...string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}
	args := append([]string{"-aet", "CT1", "-aec", "PACS"}, options...)
	if tool == "storescu" { // the files come after the address
		n := len(args) - 1
		return dcmtk(within, tool, append(append(append([]string{}, args[:n]...), host, port), args[n])...)
	}
	return dcmtk(within, tool, append(args, host, port)...)
}

func startDicomSite(t *testing.T) *dicomSite {
	root := helpers.FindProjectRoot(t)
	rportd, rport := helpers.Build(t, filepath.Join(root, "cmd/rportd")), helpers.Build(t, filepath.Join(root, "cmd/rport"))
	s := &dicomSite{Pair: helpers.StartPairWith(t, rportd, rport, helpers.PairOptions{ServerConf: doorsServerConf})}
	s.toPACS = "127.0.0.1:" + strconv.Itoa(helpers.FreePort(t))
	s.toCT = "127.0.0.1:" + strconv.Itoa(helpers.FreePort(t))
	s.receivingPort = helpers.FreePort(t)
	receiving := "127.0.0.1:" + strconv.Itoa(s.receivingPort)
	s.pacsAddr, s.archive = startPACS(t, s.toCT)
	s.toReceiver = "127.0.0.1:" + strconv.Itoa(helpers.FreePort(t))
	s.receiverAddr, s.received = startReceiver(t)

	s.ct, s.pacs = s.NewClient(rport, "ct-gateway"), s.NewClient(rport, "pacs-gateway")
	s.ct.Configure("")
	s.pacs.Configure("")
	ctKey, pacsKey := s.ct.DeviceKey(), s.pacs.DeviceKey()
	// each device is the entry of one door and the exit of the other
	conf := func(listen, target, exitTarget, otherKey string) string {
		return fmt.Sprintf(`
[doors]
  enabled = true
[[doors.entry]]
  listen = '%s'
  target = '%s'
  exit_key = '%s'
[[doors.exit]]
  target = '%s'
  entry_keys = ['%s']
`, listen, target, otherKey, exitTarget, otherKey)
	}
	s.ct.Configure(conf(s.toPACS, s.pacsAddr, receiving, pacsKey) + fmt.Sprintf(
		"[[doors.entry]]\n  listen = '%s'\n  target = '%s'\n  exit_key = '%s'\n", s.toReceiver, s.receiverAddr, pacsKey))
	s.pacs.Configure(conf(s.toCT, receiving, s.pacsAddr, ctKey) + fmt.Sprintf(
		"[[doors.exit]]\n  target = '%s'\n  entry_keys = ['%s']\n", s.receiverAddr, ctKey))
	s.pacs.Start()
	s.ct.Start()
	return s
}

func (s *dicomSite) door(name string, entry *helpers.Client, listen string, exit *helpers.Client, target string) string {
	var d door
	require.Equal(s.T, http.StatusCreated, s.PostJSON("/doors", map[string]any{
		"name": name, "entry_client_id": entry.ID, "listen": listen, "sources": []string{"127.0.0.0/8"},
		"exit_client_id": exit.ID, "target": target,
	}, &d))
	s.WaitFor("door "+name+" to listen", 30*time.Second, func() bool {
		return s.Get("/doors/"+d.ID, &d) == http.StatusOK && d.Status == "listening"
	})
	return d.ID
}

// TestDicom sends made-up studies through doors with DCMTK (plan connections step 3, task T1). It needs DCMTK and a
// few GB of disk, so it only runs with RPORT_TEST_DICOM=1: use dicom.sh.
func TestDicom(t *testing.T) {
	if os.Getenv("RPORT_TEST_DICOM") == "" {
		t.Skip("RPORT_TEST_DICOM isn't set (run bdd/doors/dicom.sh)")
	}
	s := startDicomSite(t)
	toPACS := s.door("ct to pacs", s.ct, s.toPACS, s.pacs, s.pacsAddr)
	s.door("pacs to ct", s.pacs, s.toCT, s.ct, "127.0.0.1:"+strconv.Itoa(s.receivingPort))

	s.door("ct to receiver", s.ct, s.toReceiver, s.pacs, s.receiverAddr)

	files := t.TempDir()
	ctStudy, bigStudy, firstStudy := testUIDRoot+".1", testUIDRoot+".2", testUIDRoot+".3"
	ctFiles, big, first := filepath.Join(files, "ct"), filepath.Join(files, "big.dcm"), filepath.Join(files, "first.dcm")
	require.NoError(t, os.Mkdir(ctFiles, 0o700))
	want := map[string]int{}
	ct := func(study string, n int) image {
		return image{sopClass: ctImageStorage, study: study, instance: n, rows: 512, cols: 512, bits: 16, frames: 1}
	}
	var ctBytes int64
	for n := 1; n <= 200; n++ {
		want[ct(ctStudy, n).write(t, filepath.Join(ctFiles, fmt.Sprintf("%03d.dcm", n)))]++
		ctBytes += ct(ctStudy, n).pixelBytes()
	}
	ctSums := map[string]int{}
	for sum, n := range want {
		ctSums[sum] = n
	}
	want[ct(firstStudy, 1000).write(t, first)]++
	large := image{sopClass: multiframeByteStorage, study: bigStudy, instance: 2000, rows: 1024, cols: 1024, bits: 8, frames: 1100}
	require.Greater(t, large.pixelBytes(), int64(1<<30))
	wantLarge := map[string]int{large.write(t, big): 1}

	// the captures only see a few messages: a capture of the large studies would fill the disk
	relayed, lan := startCapture(t, s.ServerPort), startCapture(t, portOf(t, s.toPACS))
	out, err := scu(10*time.Second, s.toPACS, "echoscu", "-v")
	require.NoError(t, err, out)
	require.Contains(t, out, "Success")
	out, err = scu(time.Minute, s.toPACS, "storescu", "-R", first)
	require.NoError(t, err, out)
	find := []string{"-S", "-k", "QueryRetrieveLevel=STUDY", "-k", "PatientName", "-k", "StudyInstanceUID=" + firstStudy}
	out, err = scu(10*time.Second, s.toPACS, "findscu", append([]string{"-v"}, find...)...)
	require.NoError(t, err, out)
	require.Contains(t, out, marker, "the study is found")
	require.NotNil(t, relayed, "tcpdump must be able to capture here")
	require.NotNil(t, lan)
	assert.True(t, lan.has(t, marker), "the name is plain on the LAN port (the check can fail)")
	assert.False(t, relayed.has(t, marker), "the name isn't readable on the server's client port")

	out, err = scu(10*time.Minute, s.toPACS, "storescu", "-R", "+sd", ctFiles)
	require.NoError(t, err, out)
	assert.Equal(t, want, pixelSums(t, s.archive), "the PACS has every file, with the same pixel data")
	out, err = scu(20*time.Minute, s.toReceiver, "storescu", "-R", big)
	require.NoError(t, err, out)
	assert.Equal(t, wantLarge, pixelSums(t, s.received), "the file over 1 GiB, with the same pixel data")

	// speed, with the receiver, which is faster than the PACS
	speed := func(addr string, bytes int64, files ...string) float64 {
		started := time.Now()
		out, err := scu(20*time.Minute, addr, "storescu", append([]string{"-R"}, files...)...)
		require.NoError(t, err, out)
		return mibps(bytes, time.Since(started))
	}
	for range 3 {
		t.Logf("MiB/s through the door and without it: 200 CT images %.0f and %.0f; one file of %d MiB %.0f and %.0f",
			speed(s.toReceiver, ctBytes, "+sd", ctFiles), speed(s.receiverAddr, ctBytes, "+sd", ctFiles),
			large.pixelBytes()>>20, speed(s.toReceiver, large.pixelBytes(), big), speed(s.receiverAddr, large.pixelBytes(), big))
	}

	t.Run("C-MOVE through the second door", func(t *testing.T) {
		received := t.TempDir()
		out, err := scu(10*time.Minute, s.toPACS, "movescu", "-S", "-aem", "CT1", "+P", strconv.Itoa(s.receivingPort),
			"-od", received, "-k", "QueryRetrieveLevel=STUDY", "-k", "StudyInstanceUID="+ctStudy)
		require.NoError(t, err, out)
		assert.Equal(t, ctSums, pixelSums(t, received))
	})

	t.Run("the server's log lacks the name", func(t *testing.T) {
		b, err := os.ReadFile(s.ServerLog())
		require.NoError(t, err)
		assert.NotContains(t, string(b), marker)
	})

	t.Run("with the door off, C-ECHO fails at once", func(t *testing.T) {
		require.Equal(t, http.StatusOK, s.Do(http.MethodPut, "/doors/"+toPACS, jsonBody(map[string]any{
			"name": "ct to pacs", "entry_client_id": s.ct.ID, "listen": s.toPACS, "sources": []string{"127.0.0.0/8"},
			"exit_client_id": s.pacs.ID, "target": s.pacsAddr, "enabled": false,
		}), "application/json", nil))
		s.WaitFor("the door to close", 5*time.Second, func() bool {
			c, err := net.DialTimeout("tcp", s.toPACS, time.Second)
			if err == nil {
				c.Close()
			}
			return err != nil
		})
		started := time.Now()
		out, err := scu(10*time.Second, s.toPACS, "echoscu")
		assert.Error(t, err, out)
		assert.Less(t, time.Since(started), 2*time.Second)
		out, err = scu(10*time.Second, s.pacsAddr, "echoscu")
		assert.NoError(t, err, "the PACS itself still answers: %s", out)
	})
}
