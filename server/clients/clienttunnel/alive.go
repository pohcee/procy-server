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
// While a resumable connection runs over it, the server watches it: it sends the device something every aliveEvery,
// and anything received from the device counts as a sign of life; when nothing came for aliveDead it closes the
// connection, as if it had ended. Then the streams over it report ErrDeviceConnectionLost, and procy gets a pause.
//
// It sends whether or not it hears the device, and whether or not an earlier ping is answered: on a slow line with
// bulk data from the device, the device hears nothing else (SSH adjusts windows only every 96 KiB or so), and a
// ping's answer waits behind data. A ping that wants an answer goes when none is outstanding, else one without
// (x/crypto/ssh serializes only those that want one); at most one of each is on its way.
var (
	aliveEvery = 5 * time.Second  // guarded by aliveMu (tests change it)
	aliveDead  = 20 * time.Second // guarded by aliveMu
)

// clockBase is the monotonic reading read clocks count from: a step of the system clock changes nothing.
var clockBase = time.Now()

// ReadClock is when bytes last arrived on a device's network connection, and whether a read of it failed.
type ReadClock struct {
	last  atomic.Int64 // since clockBase
	broke atomic.Bool  // a read returned an error: the connection is ending
}

func (c *ReadClock) touch() { c.last.Store(int64(time.Since(clockBase))) }

func (c *ReadClock) at() time.Time { return clockBase.Add(time.Duration(c.last.Load())) }

// broken: a read of the connection failed. x/crypto/ssh reads in its own goroutine and ends the connection's channels
// only after that read failed, so a channel's io.EOF seen with broken false was the device's own end.
func (c *ReadClock) broken() bool { return c.broke.Load() }

// TimeReads wraps a device's network connection so that the clock gets the time of each read that returned bytes,
// and learns that a read failed.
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
	if err != nil {
		c.clock.broke.Store(true) // before x/crypto/ssh learns of it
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
	var awaiting, sending atomic.Bool
	var sent time.Time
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
		if idle := time.Since(last()); idle >= dead {
			if dc.onDead != nil {
				dc.onDead(idle)
			}
			_ = conn.Close()
			return
		}
		if time.Since(sent) < every {
			continue
		}
		sent = time.Now()
		switch {
		case awaiting.CompareAndSwap(false, true):
			go func() {
				defer awaiting.Store(false)
				// any answer, also a refusal, is a sign of life
				if _, _, err := conn.SendRequest(comm.RequestTypePing, true, nil); err == nil {
					answered.touch()
				}
			}()
		case sending.CompareAndSwap(false, true):
			go func() {
				defer sending.Store(false)
				_, _, _ = conn.SendRequest(comm.RequestTypePing, false, nil)
			}()
		}
	}
}
