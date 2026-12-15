package rdtest

import (
	"bufio"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Instances are guacd that serve one desktop at a time, and a service manager that restarts them.
type Instances struct {
	Socket string

	mu       sync.Mutex
	running  map[string]*Guacd // by port
	restarts []string          // ports
	gate     chan struct{}     // restarts wait for it to be closed
	refuse   bool
}

// NewInstances starts a service manager that knows n guacd, none of which runs yet. It returns their addresses, too.
func NewInstances(t testing.TB, n int) (*Instances, []string) {
	t.Helper()
	m := &Instances{Socket: filepath.Join(t.TempDir(), "restart.sock"), running: map[string]*Guacd{}}
	var addresses []string
	for range n {
		ln, err := net.Listen("tcp", "127.0.0.1:0") // finds a free port
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		addresses = append(addresses, ln.Addr().String())
		m.running[strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)] = nil
	}
	ln, err := net.Listen("unix", m.Socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = ln.Close()
		m.Hold()()
		m.mu.Lock()
		defer m.mu.Unlock()
		m.refuse = true
		for _, g := range m.running {
			if g != nil {
				g.Stop()
			}
		}
	})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go m.serve(c)
		}
	}()
	return m, addresses
}

func (m *Instances) serve(c net.Conn) {
	defer c.Close()
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return
	}
	port := strings.TrimSpace(line)
	m.mu.Lock()
	gate := m.gate
	m.mu.Unlock()
	if gate != nil {
		<-gate
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old, known := m.running[port]
	if !known || m.refuse {
		_, _ = c.Write([]byte("no\n"))
		return
	}
	if old != nil {
		old.Stop()
	}
	m.restarts = append(m.restarts, port)
	if m.running[port], err = listenGuacd("127.0.0.1:" + port); err != nil {
		_, _ = c.Write([]byte("no\n"))
		return
	}
	_, _ = c.Write([]byte("ok\n"))
}

// Hold lets restarts wait until the returned function is called.
func (m *Instances) Hold() (release func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.gate == nil {
		m.gate = make(chan struct{})
	}
	gate := m.gate
	return func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.gate == gate {
			close(gate)
			m.gate = nil
		}
	}
}

// Refuse makes restarts fail, or work again.
func (m *Instances) Refuse(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refuse = on
}

// Restarts returns the ports of the instances that were restarted, in order.
func (m *Instances) Restarts() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.restarts...)
}

// Running returns the guacd at a port, nil if there is none.
func (m *Instances) Running(port string) *Guacd {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running[port]
}
