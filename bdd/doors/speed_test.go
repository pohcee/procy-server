package doors_test

// A first measure of a door's speed (plan connections step 3, task C5), against an ordinary tunnel to the same
// target through the same device: one connection and ten, both ways, with delay added on the Internet legs (the
// clients' connections to rportd, and the tunnel's public port), and the time of a command on the entry client
// during a full-speed transfer. Only with DOORS_SPEED=1, inside a network namespace of its own so that netem may
// delay loopback:
//
//	unshare -rn sh -c 'ip link set lo up && DOORS_SPEED=1 go test ./bdd/doors/ -run TestDoorSpeed -v -count=1 -timeout 30m'
//
// DOORS_SPEED_DELAYS lists the one-way delays in ms (default "0 20 50": 0, 40 and 100 ms added to each leg's round
// trip).

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	speedOne  = 128 << 20 // bytes of one connection
	speedEach = 32 << 20  // bytes of each of ten
)

// sink is a target that sends what a client asks for (8 bytes: how many), or takes what it sends ("up").
func newSink(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var hdr [9]byte
				if _, err := io.ReadFull(c, hdr[:]); err != nil {
					return
				}
				n := int64(binary.BigEndian.Uint64(hdr[1:])) //nolint:gosec // G115: sizes the test itself sends
				if hdr[0] == 'd' {
					_, _ = io.CopyN(c, zeros{}, n)
					return
				}
				_, _ = io.CopyN(io.Discard, c, n)
				_, _ = c.Write([]byte{1})
			}()
		}
	}()
	return l.Addr().String()
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// transfer moves n bytes through addr, down (from the target) or up, and returns the time it took.
func transfer(addr string, down bool, n int64) (time.Duration, error) {
	c, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		return 0, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Minute))
	var hdr [9]byte
	hdr[0] = 'u'
	if down {
		hdr[0] = 'd'
	}
	binary.BigEndian.PutUint64(hdr[1:], uint64(n)) //nolint:gosec // G115: n is a positive test size
	start := time.Now()
	if _, err := c.Write(hdr[:]); err != nil {
		return 0, err
	}
	if down {
		if _, err := io.CopyN(io.Discard, c, n); err != nil {
			return 0, err
		}
	} else {
		if _, err := io.CopyN(c, zeros{}, n); err != nil {
			return 0, err
		}
		var ack [1]byte
		if _, err := io.ReadFull(c, ack[:]); err != nil {
			return 0, err
		}
	}
	return time.Since(start), nil
}

func mibps(n int64, d time.Duration) float64 { return float64(n) / (1 << 20) / d.Seconds() }

// parallel runs ten transfers at once and returns the total rate.
func parallel(addr string, down bool) (float64, error) {
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	start := time.Now()
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := transfer(addr, down, speedEach); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	if err := <-errs; err != nil {
		return 0, err
	}
	return mibps(10*speedEach, time.Since(start)), nil
}

// netem delays the TCP ports on lo by ms each way (0: no delay).
func netem(t *testing.T, ports []int, ms int) {
	run := func(args ...string) {
		out, err := exec.Command("tc", args...).CombinedOutput() //nolint:gosec // G702: fixed tc arguments and test ports
		require.NoError(t, err, "tc %s: %s", strings.Join(args, " "), out)
	}
	_ = exec.Command("tc", "qdisc", "del", "dev", "lo", "root").Run()
	if ms == 0 {
		return
	}
	run("qdisc", "add", "dev", "lo", "root", "handle", "1:", "prio", "bands", "3", "priomap",
		"1", "1", "1", "1", "1", "1", "1", "1", "1", "1", "1", "1", "1", "1", "1", "1")
	run("qdisc", "add", "dev", "lo", "parent", "1:3", "handle", "30:", "netem", "delay", strconv.Itoa(ms)+"ms",
		"limit", "100000")
	for _, p := range ports {
		for _, dir := range []string{"dport", "sport"} {
			run("filter", "add", "dev", "lo", "parent", "1:0", "protocol", "ip", "u32", "match", "ip", dir,
				strconv.Itoa(p), "0xffff", "flowid", "1:3")
		}
	}
}

func TestDoorSpeed(t *testing.T) {
	if os.Getenv("DOORS_SPEED") != "1" {
		t.Skip("DOORS_SPEED=1 measures (see the comment at the top)")
	}
	sink := newSink(t)
	s := startSiteTo(t, sink, nil)
	s.entry.Configure(entryConf(s.listen, s.target, s.exit.DeviceKey()) + "\n[remote-commands]\n  enabled = true\n")
	s.entry.Stop()
	s.entry.Start()
	d := s.createDoor()
	s.waitStatus(d.ID, "listening", 30*time.Second)
	s.WaitFor("the door to reach the sink", 10*time.Second, func() bool {
		_, err := transfer(s.listen, true, 1)
		return err == nil
	})

	var tun struct {
		LocalPort string `json:"lport"`
	}
	require.Equal(t, http.StatusOK, s.Do(http.MethodPut, "/clients/"+s.exit.ID+"/tunnels?skip-idle-timeout=1&check_port=0&remote="+
		url.QueryEscape(sink), nil, "", &tun))
	tunnelPort, err := strconv.Atoi(tun.LocalPort)
	require.NoError(t, err)
	tunnel := "127.0.0.1:" + tun.LocalPort

	delays := strings.Fields(os.Getenv("DOORS_SPEED_DELAYS"))
	if len(delays) == 0 {
		delays = []string{"0", "20", "50"}
	}
	var report strings.Builder
	fmt.Fprintf(&report, "| added RTT per leg | path | 1 conn down MiB/s | 1 conn up MiB/s | 10 conns down MiB/s | 10 conns up MiB/s |\n|---|---|---|---|---|---|\n")
	for _, ds := range delays {
		ms, err := strconv.Atoi(ds)
		require.NoError(t, err)
		netem(t, []int{s.ServerPort, tunnelPort}, ms)
		for _, path := range []struct{ name, addr string }{{"door", s.listen}, {"tunnel", tunnel}} {
			dd, err := transfer(path.addr, true, speedOne)
			require.NoError(t, err)
			du, err := transfer(path.addr, false, speedOne)
			require.NoError(t, err)
			pd, err := parallel(path.addr, true)
			require.NoError(t, err)
			pu, err := parallel(path.addr, false)
			require.NoError(t, err)
			fmt.Fprintf(&report, "| %d ms | %s | %.1f | %.1f | %.1f | %.1f |\n", 2*ms, path.name,
				mibps(speedOne, dd), mibps(speedOne, du), pd, pu)
		}
	}

	// a command on the entry client while a door transfer runs at full speed
	netem(t, []int{s.ServerPort, tunnelPort}, 20)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = transfer(s.listen, true, 512<<20)
	}()
	time.Sleep(2 * time.Second)
	var cmdTimes []time.Duration
	for range 3 {
		start := time.Now()
		out := runCommand(t, s, s.entry.ID, "/usr/bin/echo procy-command")
		require.Contains(t, out, "procy-command")
		cmdTimes = append(cmdTimes, time.Since(start))
	}
	<-done
	netem(t, nil, 0)
	fmt.Fprintf(&report, "\nA command on the entry client during a full-speed door download (40 ms added RTT): %v\n", cmdTimes)
	t.Log("\n" + report.String())
	if out := os.Getenv("DOORS_SPEED_OUT"); out != "" {
		require.NoError(t, os.WriteFile(out, []byte(report.String()), 0o600)) //nolint:gosec // G703: a path the person running the test chose
	}
}

func runCommand(t *testing.T, s *site, clientID, cmd string) string {
	var started struct {
		JID string `json:"jid"`
	}
	require.Equal(t, http.StatusOK, s.PostJSON("/clients/"+clientID+"/commands", map[string]any{"command": cmd}, &started))
	var job struct {
		Status string `json:"status"`
		Result *struct {
			Stdout string `json:"stdout"`
		} `json:"result"`
	}
	s.WaitFor("the command", 60*time.Second, func() bool {
		return s.Get("/clients/"+clientID+"/commands/"+started.JID, &job) == http.StatusOK && job.Status != "running"
	})
	require.Equal(t, "successful", job.Status)
	return job.Result.Stdout
}
