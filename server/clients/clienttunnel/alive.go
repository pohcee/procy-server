package clienttunnel

import (
	"net"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/comm"
)

// A device's connection can be lost without an end the server sees (a NAT or a proxy that stops passing anything).
// While a resumable connection runs over it, the server watches it: anything received from the device counts as a sign
// of life; when nothing came for aliveEvery it pings the device (a request every client answers), and when nothing
// came for aliveDead it closes the connection, as if it had ended. Then the streams over it report
// ErrDeviceConnectionLost, and procy gets a pause.
var (
	aliveEvery = 10 * time.Second // guarded by aliveMu (tests change it)
	aliveDead  = 20 * time.Second // guarded by aliveMu
)

// ReadClock is when bytes last arrived on a device's network connection.
type ReadClock struct{ last atomic.Int64 } // unix nanoseconds

func (c *ReadClock) touch() { c.last.Store(time.Now().UnixNano()) }

func (c *ReadClock) at() time.Time { return time.Unix(0, c.last.Load()) }

// TimeReads wraps a device's network connection so that the clock gets the time of each read that returned bytes.
func TimeReads(conn net.Conn) (net.Conn, *ReadClock) {
	c := &ReadClock{}
	c.touch()
	return &clockConn{Conn: conn, clock: c}, c
}

type clockConn struct {
	net.Conn
	clock *ReadClock
}

func (c *clockConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.clock.touch()
	}
	return n, err
}

// deviceConn is what the server registered about a device's SSH connection (Register).
type deviceConn struct {
	clock  *ReadClock
	onDead func(idle time.Duration) // before the connection is closed as lost; nil: nothing
}

var deviceConns sync.Map // ssh.Conn → deviceConn

// Register gives the read clock of conn's network connection, and what to do when conn is closed as lost (log it).
// The returned func forgets them; call it when conn ended.
func Register(conn ssh.Conn, clock *ReadClock, onDead func(idle time.Duration)) (forget func()) {
	deviceConns.Store(conn, deviceConn{clock: clock, onDead: onDead})
	return func() { deviceConns.Delete(conn) }
}

// aliveWatch watches one device connection while resumable streams run over it.
type aliveWatch struct {
	n    int // streams that want it; guarded by aliveMu
	stop chan struct{}
}

var (
	aliveMu sync.Mutex
	alive   = map[ssh.Conn]*aliveWatch{}
)

// keepAlive watches conn until the returned func is called (once per call of keepAlive); one watch per connection.
func keepAlive(conn ssh.Conn) (release func()) {
	aliveMu.Lock()
	w := alive[conn]
	if w == nil {
		w = &aliveWatch{stop: make(chan struct{})}
		alive[conn] = w
		go w.run(conn, aliveEvery, aliveDead)
	}
	w.n++
	aliveMu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			aliveMu.Lock()
			defer aliveMu.Unlock()
			if w.n--; w.n == 0 {
				delete(alive, conn)
				close(w.stop)
			}
		})
	}
}

func (w *aliveWatch) run(conn ssh.Conn, every, dead time.Duration) {
	var dc deviceConn
	if v, ok := deviceConns.Load(conn); ok {
		dc = v.(deviceConn)
	}
	answered := &ReadClock{} // the device's answers to pings, for a connection without a clock
	answered.touch()
	last := func() time.Time {
		t := answered.at()
		if dc.clock != nil && dc.clock.at().After(t) {
			t = dc.clock.at()
		}
		return t
	}
	var pinging atomic.Bool
	var pinged time.Time
	gone := connGone(conn)
	tick := time.NewTicker(every / 4)
	defer tick.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-gone:
			return
		case <-tick.C:
		}
		idle := time.Since(last())
		switch {
		case idle >= dead:
			if dc.onDead != nil {
				dc.onDead(idle)
			}
			_ = conn.Close()
			return
		case idle >= every && time.Since(pinged) >= every && !pinging.Load():
			pinging.Store(true)
			pinged = time.Now()
			go func() {
				defer pinging.Store(false)
				// any answer, also a refusal, is a sign of life; it waits behind the device's earlier requests' answers
				if _, _, err := conn.SendRequest(comm.RequestTypePing, true, nil); err == nil {
					answered.touch()
				}
			}()
		}
	}
}
