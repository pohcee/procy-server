package doors_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/bdd/helpers"
)

// webSite is a warehouse and an ERP server with two doors between them, set up as
// docs/content/remote-access/tcp-tunnel.md says: "warehouse" is the device at the warehouse, "erp" the one on the ERP
// server. nginx serves the ERP's files and, at the warehouse, takes files the ERP sends back; curl is the client. Any
// TCP protocol goes through a door unchanged: HTTP stands in for them here because both its ends are common, real
// programs.
type webSite struct {
	*helpers.Pair
	warehouse, erp     *helpers.Client
	toERP, toWarehouse string // the doors' LAN addresses: to the ERP, and the way back to the warehouse
	erpAddr, erpFiles  string // the ERP's web server and the files it serves and takes
	recvAddr, received string // the web server at the warehouse that takes the files the ERP sends back
	accessLog          string // nginx's log of both, with the connections open at each request
}

// startWebServer starts nginx with two servers: the ERP, which serves erpFiles, and the receiver, which stores into
// received. Both take uploads (PUT).
func startWebServer(t *testing.T) (erpAddr, erpFiles, recvAddr, received, accessLog string) {
	t.Helper()
	dir := t.TempDir()
	erpFiles, received = filepath.Join(dir, "erp"), filepath.Join(dir, "received")
	require.NoError(t, os.Mkdir(erpFiles, 0o700))
	require.NoError(t, os.Mkdir(received, 0o700))
	erpPort, recvPort := helpers.FreePort(t), helpers.FreePort(t)
	accessLog = filepath.Join(dir, "access.log")
	user := ""
	if os.Geteuid() == 0 {
		user = "user root;" // the test's directories are only the test's own
	}
	server := func(port int, root string) string {
		return fmt.Sprintf(`
  server {
    listen 127.0.0.1:%d;
    root %s;
    dav_methods PUT;
    create_full_put_path on;
  }`, port, root)
	}
	conf := filepath.Join(dir, "nginx.conf")
	require.NoError(t, os.WriteFile(conf, []byte(fmt.Sprintf(`%s
daemon off;
pid %s/nginx.pid;
error_log %s/error.log info;
events { worker_connections 1024; }
http {
  default_type application/octet-stream;
  log_format open '$status $request_method $uri $connections_active';
  access_log %s open;
  sendfile on;
  client_max_body_size 0;
  keepalive_timeout 300s;
  %s
  %s
}
`, user, dir, dir, accessLog, server(erpPort, erpFiles), server(recvPort, received))), 0o600))
	cmd := exec.Command("nginx", "-p", dir, "-e", filepath.Join(dir, "error.log"), "-c", conf) //nolint:gosec // a test's own file
	out, err := os.Create(filepath.Join(dir, "nginx.out"))
	require.NoError(t, err)
	cmd.Stdout, cmd.Stderr = out, out
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		// SIGTERM, so that the master stops its workers too
		_ = cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
		out.Close()
		if t.Failed() {
			o, _ := os.ReadFile(out.Name())
			b, _ := os.ReadFile(filepath.Join(dir, "error.log"))
			t.Logf("nginx:\n%s%s", o, b[max(0, len(b)-8000):])
		}
	})
	erpAddr, recvAddr = "127.0.0.1:"+strconv.Itoa(erpPort), "127.0.0.1:"+strconv.Itoa(recvPort)
	for i := 0; ; i++ {
		if up(erpAddr) && up(recvAddr) {
			return erpAddr, erpFiles, recvAddr, received, accessLog
		}
		require.Less(t, i, 50, "nginx doesn't start")
		time.Sleep(200 * time.Millisecond)
	}
}

func up(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err == nil {
		c.Close()
	}
	return err == nil
}

// curl runs curl, failing on HTTP errors, and returns what it printed.
func curl(within time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	out, err := exec.CommandContext(ctx, "curl", append([]string{"-sS", "--fail"}, args...)...).CombinedOutput() //nolint:gosec // the test's own arguments
	if ctx.Err() != nil {
		return string(out), fmt.Errorf("curl isn't done after %s", within)
	}
	return string(out), err
}

// curlSum downloads with curl and returns the SHA-256 of what it got, and how many bytes.
func curlSum(within time.Duration, args ...string) (string, int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	cmd := exec.CommandContext(ctx, "curl", append([]string{"-sS", "--fail"}, args...)...) //nolint:gosec // the test's own arguments
	sum := sha256.New()
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	r, err := cmd.StdoutPipe()
	if err != nil {
		return "", 0, err
	}
	if err := cmd.Start(); err != nil {
		return "", 0, err
	}
	n, copyErr := io.Copy(sum, r)
	if err := cmd.Wait(); err != nil {
		return "", n, fmt.Errorf("%w: %s", err, errOut.String())
	}
	return hex.EncodeToString(sum.Sum(nil)), n, copyErr
}

// writeFile writes size bytes of seeded noise to path and returns their SHA-256.
func writeFile(t *testing.T, path string, seed, size int64) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	sum := sha256.New()
	noise := rand.New(rand.NewSource(seed)) //nolint:gosec // test data, nothing secret
	_, err = io.CopyN(io.MultiWriter(w, sum), noise, size)
	require.NoError(t, err)
	require.NoError(t, w.Flush())
	return hex.EncodeToString(sum.Sum(nil))
}

func fileSum(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	sum := sha256.New()
	_, err = io.Copy(sum, f)
	require.NoError(t, err)
	return hex.EncodeToString(sum.Sum(nil))
}

func startWebSite(t *testing.T) *webSite {
	root := helpers.FindProjectRoot(t)
	rportd, rport := helpers.Build(t, filepath.Join(root, "cmd/rportd")), helpers.Build(t, filepath.Join(root, "cmd/rport"))
	s := &webSite{Pair: helpers.StartPair(t, rportd, rport)}
	s.toERP = "127.0.0.1:" + strconv.Itoa(helpers.FreeFixedPort(t))
	s.toWarehouse = "127.0.0.1:" + strconv.Itoa(helpers.FreeFixedPort(t))
	s.erpAddr, s.erpFiles, s.recvAddr, s.received, s.accessLog = startWebServer(t)

	s.warehouse, s.erp = s.NewClient(rport, "warehouse-gateway"), s.NewClient(rport, "erp-gateway")
	s.warehouse.Configure("")
	s.erp.Configure("")
	warehouseKey, erpKey := s.warehouse.DeviceKey(), s.erp.DeviceKey()
	// each device is the entry of one door and the exit of the other
	conf := func(listen, target, exitTarget, otherKey string) string {
		return fmt.Sprintf(`
[[doors.entry]]
  listen = '%s'
  target = '%s'
  exit_key = '%s'
[[doors.exit]]
  target = '%s'
  entry_keys = ['%s']
`, listen, target, otherKey, exitTarget, otherKey)
	}
	s.warehouse.Configure(conf(s.toERP, s.erpAddr, s.recvAddr, erpKey))
	s.erp.Configure(conf(s.toWarehouse, s.recvAddr, s.erpAddr, warehouseKey))
	s.erp.Start()
	s.warehouse.Start()
	return s
}

func (s *webSite) door(name string, entry *helpers.Client, listen string, exit *helpers.Client, target string) string {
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

// mostOpen is the most connections nginx had open at one request whose line contains what.
func (s *webSite) mostOpen(t *testing.T, what string) int {
	t.Helper()
	b, err := os.ReadFile(s.accessLog)
	require.NoError(t, err)
	most := 0
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 4 && strings.Contains(line, what) {
			n, err := strconv.Atoi(f[3])
			require.NoError(t, err, line)
			most = max(most, n)
		}
	}
	return most
}

// rawHalfClosed sends request through addr, ends its side's writing at once, and returns the whole answer: it only
// ends when nginx, which keeps a connection open for 300 s, has seen the end of the request and closed its side.
func rawHalfClosed(t *testing.T, addr string, request []byte) (*http.Response, []byte, time.Duration) {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 5*time.Second)
	require.NoError(t, err)
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Minute))
	started := time.Now()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = c.Write(request)
		_ = c.(*net.TCPConn).CloseWrite()
	}()
	got, err := io.ReadAll(c)
	took := time.Since(started)
	wg.Wait()
	require.NoError(t, err, "the end came back")
	resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(got)), nil)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp, body, took
}

// TestHTTP sends a web server's files and uploads to it through doors, with nginx and curl: contents byte for byte,
// a file over 1 GiB each way, many connections at once, and half-close. It needs nginx, curl and a few GB of disk,
// so it only runs with RPORT_TEST_HTTP=1: use http.sh.
func TestHTTP(t *testing.T) {
	if os.Getenv("RPORT_TEST_HTTP") == "" {
		t.Skip("RPORT_TEST_HTTP isn't set (run bdd/doors/http.sh)")
	}
	s := startWebSite(t)
	toERP := s.door("warehouse to erp", s.warehouse, s.toERP, s.erp, s.erpAddr)
	s.door("erp to warehouse", s.erp, s.toWarehouse, s.warehouse, s.recvAddr)

	const orders, orderSize = 100, 2 << 20
	want := map[string]string{} // path below the ERP's files: SHA-256
	for n := 1; n <= orders; n++ {
		p := fmt.Sprintf("orders/%03d.bin", n)
		want[p] = writeFile(t, filepath.Join(s.erpFiles, p), int64(n), orderSize)
	}
	large := int64(1100 << 20)
	require.Greater(t, large, int64(1<<30))
	big := filepath.Join(s.erpFiles, "big.bin")
	bigSum := writeFile(t, big, 2000, large)
	require.NoError(t, os.WriteFile(filepath.Join(s.erpFiles, "order.txt"), []byte("order 4711 for "+marker+"\n"), 0o600))

	// the captures only see a few requests: a capture of the large files would fill the disk
	relayed, lan := startCapture(t, s.ServerPort), startCapture(t, portOf(t, s.toERP))
	require.NotNil(t, relayed, "tcpdump must be able to capture here")
	require.NotNil(t, lan)
	out, err := curl(10*time.Second, "http://"+s.toERP+"/order.txt")
	require.NoError(t, err, out)
	require.Contains(t, out, marker)
	assert.True(t, lan.has(t, marker), "the marker is plain on the LAN port")
	assert.False(t, relayed.has(t, marker), "the marker isn't readable on the server's client port")

	t.Run("many downloads at once", func(t *testing.T) {
		var wg sync.WaitGroup
		got := make(chan [2]string, orders)
		for p := range want {
			wg.Add(1)
			go func() {
				defer wg.Done()
				// slowed down, so that the downloads overlap
				sum, _, err := curlSum(5*time.Minute, "--limit-rate", "1M", "http://"+s.toERP+"/"+p)
				if err != nil {
					sum = err.Error()
				}
				got <- [2]string{p, sum}
			}()
		}
		wg.Wait()
		close(got)
		have := map[string]string{}
		for g := range got {
			have[g[0]] = g[1]
		}
		assert.Equal(t, want, have, "every file, byte for byte")
		most := s.mostOpen(t, "GET /orders/")
		t.Logf("at most %d connections open at once", most)
		assert.GreaterOrEqual(t, most, orders/2, "the downloads were open at the same time")
	})

	t.Run("many uploads at once, the way back", func(t *testing.T) {
		var wg sync.WaitGroup
		errs := make(chan error, orders)
		for p := range want {
			wg.Add(1)
			go func() {
				defer wg.Done()
				out, err := curl(5*time.Minute, "--limit-rate", "1M", "-T", filepath.Join(s.erpFiles, p),
					"http://"+s.toWarehouse+"/"+p)
				if err != nil {
					errs <- fmt.Errorf("%s: %w: %s", p, err, out)
				}
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
		for p, sum := range want {
			assert.Equal(t, sum, fileSum(t, filepath.Join(s.received, p)), p)
		}
		assert.GreaterOrEqual(t, s.mostOpen(t, "PUT /orders/"), orders/2, "the uploads were open at the same time")
	})

	t.Run("a file over 1 GiB each way", func(t *testing.T) {
		sum, n, err := curlSum(20*time.Minute, "http://"+s.toERP+"/big.bin")
		require.NoError(t, err)
		assert.Equal(t, large, n)
		assert.Equal(t, bigSum, sum, "downloaded byte for byte")
		out, err := curl(20*time.Minute, "-T", big, "http://"+s.toWarehouse+"/big.bin")
		require.NoError(t, err, out)
		assert.Equal(t, bigSum, fileSum(t, filepath.Join(s.received, "big.bin")), "uploaded byte for byte")
	})

	t.Run("half-close", func(t *testing.T) {
		order, err := os.ReadFile(filepath.Join(s.erpFiles, "orders/001.bin"))
		require.NoError(t, err)
		// the request ends, the answer still comes, and the end of the request reaches nginx, which then closes
		resp, body, took := rawHalfClosed(t, s.toERP, []byte("GET /orders/001.bin HTTP/1.1\r\nHost: erp\r\n\r\n"))
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.True(t, bytes.Equal(order, body), "the file, byte for byte")
		assert.Less(t, took, time.Minute, "nginx saw the end of the request")
		// an upload, with the end right after its body
		put := append([]byte(fmt.Sprintf("PUT /half.bin HTTP/1.1\r\nHost: warehouse\r\nContent-Length: %d\r\n\r\n", len(order))), order...)
		resp, _, took = rawHalfClosed(t, s.toWarehouse, put)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
		assert.Less(t, took, time.Minute)
		assert.Equal(t, want["orders/001.bin"], fileSum(t, filepath.Join(s.received, "half.bin")))
	})

	t.Run("speed", func(t *testing.T) {
		speed := func(addr, path string, bytes int64) float64 {
			started := time.Now()
			_, _, err := curlSum(20*time.Minute, "http://"+addr+"/"+path)
			require.NoError(t, err)
			return mibps(bytes, time.Since(started))
		}
		for range 3 {
			t.Logf("MiB/s through the door and without it: one file of %d MiB %.0f and %.0f",
				large>>20, speed(s.toERP, "big.bin", large), speed(s.erpAddr, "big.bin", large))
		}
	})

	t.Run("the server's log lacks the marker", func(t *testing.T) {
		b, err := os.ReadFile(s.ServerLog())
		require.NoError(t, err)
		assert.NotContains(t, string(b), marker)
	})

	t.Run("with the door off, a request fails at once", func(t *testing.T) {
		require.Equal(t, http.StatusOK, s.Do(http.MethodPut, "/doors/"+toERP, jsonBody(map[string]any{
			"name": "warehouse to erp", "entry_client_id": s.warehouse.ID, "listen": s.toERP, "sources": []string{"127.0.0.0/8"},
			"exit_client_id": s.erp.ID, "target": s.erpAddr, "enabled": false,
		}), "application/json", nil))
		s.WaitFor("the door to close", 5*time.Second, func() bool {
			c, err := net.DialTimeout("tcp", s.toERP, time.Second)
			if err == nil {
				c.Close()
			}
			return err != nil
		})
		started := time.Now()
		out, err := curl(10*time.Second, "http://"+s.toERP+"/order.txt")
		assert.Error(t, err, out)
		assert.Less(t, time.Since(started), 2*time.Second)
		out, err = curl(10*time.Second, "http://"+s.erpAddr+"/order.txt")
		assert.NoError(t, err, "the ERP itself still answers: %s", out)
	})
}
