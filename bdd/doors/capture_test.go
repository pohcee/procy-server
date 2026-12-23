package doors_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// capture is a tcpdump of one TCP port on the loopback interface.
type capture struct {
	cmd  *exec.Cmd
	file string
}

// startCapture captures port on lo; nil when tcpdump is missing or may not capture here (the checks that need it
// are then skipped, and said so).
func startCapture(t *testing.T, port int) *capture {
	bin, err := exec.LookPath("tcpdump")
	if err != nil {
		t.Log("tcpdump isn't installed: the packet capture checks are skipped")
		return nil
	}
	c := &capture{file: filepath.Join(t.TempDir(), "port-"+strconv.Itoa(port)+".pcap")}
	// --immediate-mode: without it, packets wait in the kernel's buffer for up to a second, and a capture that is
	// stopped right after the traffic has none of them
	c.cmd = exec.Command(bin, "-i", "lo", "--immediate-mode", "-U", "-s", "0", "-w", c.file, "tcp port "+strconv.Itoa(port))
	if err := c.cmd.Start(); err != nil {
		t.Logf("tcpdump can't start (%v): the packet capture checks are skipped", err)
		return nil
	}
	t.Cleanup(c.stop)
	time.Sleep(time.Second)
	if c.cmd.ProcessState != nil || !fileExists(c.file) {
		t.Log("tcpdump may not capture here (no permission): the packet capture checks are skipped")
		c.stop()
		return nil
	}
	return c
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func (c *capture) stop() {
	if c.cmd.Process != nil && c.cmd.ProcessState == nil {
		_ = c.cmd.Process.Signal(os.Interrupt)
		_ = c.cmd.Wait()
	}
}

// has stops the capture and reports whether it holds s.
func (c *capture) has(t *testing.T, s string) bool {
	c.stop()
	b, err := os.ReadFile(c.file)
	if err != nil {
		t.Fatalf("reading the capture: %v", err)
	}
	return bytes.Contains(b, []byte(s))
}
