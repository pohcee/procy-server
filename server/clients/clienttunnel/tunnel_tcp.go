package clienttunnel

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jpillora/sizestr"
	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/tunnelactivity"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
)

type tunnelTCP struct {
	// Declare 64-bit integer before 32-bit for alignment when compiling Go on 32-bit ARM platforms
	lastConnClose int64 // time stored as int64 so it can be used with atomic
	*logger.Logger
	models.Remote
	sshConn ssh.Conn
	acl     atomic.Pointer[TunnelACL] // parsed Remote.ACL field
	bytes   *metering.TunnelBytes     // nil: not metered
	rate    RateFunc                  // nil: not limited
	// activity records the connections (tunnel activity); nil: not recorded
	activity *tunnelactivity.Tunnel
	// used counts a connection the ACL let in (public-port use); nil: not counted. It never blocks.
	used func()

	stopFn                    func()
	connectionIDAutoIncrement atomic.Int64 // accept runs in a goroutine per connection
	connCount                 int32
	wg                        sync.WaitGroup // TODO: verify whether wait group is needed here
}

func newTunnelTCP(logger *logger.Logger, ssh ssh.Conn, remote models.Remote, acl *TunnelACL) *tunnelTCP {
	t := &tunnelTCP{
		Logger:  logger,
		Remote:  remote,
		sshConn: ssh,
	}
	t.SetACL(acl)
	return t
}

func (t *tunnelTCP) Start(ctx context.Context) error {
	t.Logger.Debugf("starting tcp tunnel...")
	t.Logger.Debugf("listening on %+v", t.Local())

	// TODO(m-terel): consider to use ListenTCP
	l, err := net.Listen("tcp", t.Local())
	if err != nil {
		return fmt.Errorf("%s: %s", t.Logger.Prefix(), err)
	}

	ctx, t.stopFn = context.WithCancel(ctx)
	t.wg.Add(1)
	go t.listen(ctx, l)
	return nil
}

func (t *tunnelTCP) Terminate(force bool) error {
	n := atomic.LoadInt32(&t.connCount)
	if !force && n > 0 {
		return fmt.Errorf("tunnel has %d active connection(s)", n)
	}
	if t.stopFn == nil {
		return nil
	}

	t.stopFn()
	t.wg.Wait()
	t.Infof("stopped")
	t.stopFn = nil
	return nil
}

func (t *tunnelTCP) listen(ctx context.Context, l net.Listener) {
	defer func() {
		t.wg.Done()
	}()

	t.Infof("tunnel listening")

	// background goroutine to close the listener when context is canceled
	go func() {
		<-ctx.Done()
		if err := l.Close(); err != nil {
			t.Errorf("Failed to close tunnel listener: %v", err)
			return
		}
		t.Debugf("tunnel listener closed")
	}()

	for {
		conn, err := l.Accept()
		if err != nil {
			// If Done channel was closed then listener was closed by the background goroutine. It causes
			// Accept to return an err. Check the Done channel to see whether it should continue or quit.
			select {
			case <-ctx.Done():
				//listener closed
			default:
				t.Errorf("Failed to accept connection: %v", err)
			}
			return
		}

		tcpAddr, isTCP := conn.RemoteAddr().(*net.TCPAddr)
		acl := t.acl.Load()
		if acl != nil {
			if !isTCP {
				t.Errorf("Unsupported remote address type. Expected net.TCPAddr. %v", conn.RemoteAddr())
				conn.Close()
				continue
			}

			if !acl.CheckAccess(tcpAddr.IP) {
				t.Debugf("Access rejected. Remote addr: %s", tcpAddr)
				t.activity.Deny(tcpAddr.IP, "acl")
				conn.Close()
				continue
			}
		}
		if t.used != nil {
			t.used()
		}
		var rec *tunnelactivity.Conn
		if isTCP {
			rec = t.activity.Open(tcpAddr.IP, tcpAddr.Port)
		}

		t.wg.Add(1)
		go func() {
			t.accept(ctx, conn, rec)
			t.wg.Done()
			atomic.StoreInt64(&t.lastConnClose, time.Now().Unix())
		}()
	}
}

func (t *tunnelTCP) LastActive() time.Time {
	if atomic.LoadInt32(&t.connCount) > 0 {
		return time.Now()
	}
	return time.Unix(atomic.LoadInt64(&t.lastConnClose), 0)
}

// accept pipes src to the tunnel's remote through the device; rec (nil: not recorded) ends with the connection.
func (t *tunnelTCP) accept(ctx context.Context, src io.ReadWriteCloser, rec *tunnelactivity.Conn) {
	defer src.Close()
	atomic.AddInt32(&t.connCount, 1)
	defer atomic.AddInt32(&t.connCount, -1)

	cid := t.connectionIDAutoIncrement.Add(1)
	l := t.Fork("conn#%d", cid)

	l.Debugf("Accept")

	done := make(chan bool)
	// link ctx to conn
	go func() {
		select {
		case <-ctx.Done():
			if src.Close() == nil {
				l.Debugf("closed")
			}
		case <-done:
			// do nothing
		}
	}()

	if t.sshConn == nil {
		l.Debugf("No remote connection")
		rec.Fail("no remote connection")
		return
	}
	// ssh request to open connection to this tunnel's remote
	dst, reqs, err := t.sshConn.OpenChannel("rport", []byte(t.Remote.Remote()))
	if err != nil {
		l.Errorf("Could not establish TCP tunnel: %v", err)
		rec.Fail("could not reach the target: " + err.Error())
		return
	}

	l.Debugf("SSH channel open")
	l.Debugf("from %+v", t.sshConn.RemoteAddr())

	go ssh.DiscardRequests(reqs)
	//then pipe; reads from the channel go toward the user, writes toward the device
	var dstRWC io.ReadWriteCloser = dst
	if t.bytes != nil {
		dstRWC = &countingChannel{ReadWriteCloser: dst, bytes: t.bytes}
	}
	// limited around the counting: counting and limiting share the path of every byte
	dstRWC = newThrottledChannel(ctx, dstRWC, t.rate)
	s, r := chshare.Pipe(src, dstRWC)
	rec.Close(s, r)
	l.Debugf("Close (sent %s received %s)", sizestr.ToString(s), sizestr.ToString(r))
	close(done)
}

// setPortUse counts each connection the ACL lets in with used("tcp"); set before Start.
func (t *tunnelTCP) setPortUse(used func(protocol string)) {
	t.used = func() { used(models.ProtocolTCP) }
}

func (t *tunnelTCP) SetACL(acl *TunnelACL) {
	t.acl.Store(acl)
}

// countingChannel counts the bytes read from the device's channel (toward the user) and written to it (toward the
// device) as they move, so a long session is counted while it runs.
type countingChannel struct {
	io.ReadWriteCloser
	bytes *metering.TunnelBytes
}

func (c *countingChannel) Read(p []byte) (int, error) {
	n, err := c.ReadWriteCloser.Read(p)
	c.bytes.ToUser(int64(n))
	return n, err
}

func (c *countingChannel) Write(p []byte) (int, error) {
	n, err := c.ReadWriteCloser.Write(p)
	c.bytes.ToDevice(int64(n))
	return n, err
}
