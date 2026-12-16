package remotedesktop

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	mathrand "math/rand/v2"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/pohcee/procy-server/server/contain"
)

// How the RDP client inside guacd gets to the device: guacd can only dial an address, so each desktop has a listener
// of its own. Any program on this machine can connect to that too, and must not reach the device through it. guacd is
// therefore given a secret, as the load balancing token that RDP clients send in their very first message. A
// connection that doesn't start with it is closed, and the listener goes on waiting for the right one, so being
// faster than guacd gains nothing. The device is dialed only after that, and never sees the secret.
//
// The other way round, somebody who takes over the port later would be dialed by guacd, but guacd sends the password
// only to the owner of the machine's remembered certificate.

const (
	firstMessageTimeout = 5 * time.Second
	// maxUnproven is how many connections may be about to show the secret. Any one of them makes room for another, not
	// the oldest, so that a program that keeps connecting can't push out guacd, which shows it at once.
	maxUnproven   = 256
	maxConnectMsg = 1024
)

var errNoFreePort = errors.New("no free port for the remote desktop bridge")

// PortRange is where bridges listen. The zero value means any free port.
type PortRange struct{ First, Last int }

// bridge is the listener for one desktop.
type bridge struct {
	ln     net.Listener
	secret string
	// crashed is told of a panic before the right connection was found. One because of another connection ends only that.
	crashed func(*contain.Panic)
}

// newBridge opens a listener at host. It is for one connection.
func newBridge(host string, ports PortRange) (*bridge, error) {
	secret := make([]byte, 32)
	_, _ = rand.Read(secret) // never fails
	b := &bridge{secret: base64.RawURLEncoding.EncodeToString(secret), crashed: func(*contain.Panic) {}}
	count := ports.Last - ports.First + 1
	start := mathrand.IntN(count)
	var err error
	for i := range count {
		port := ports.First + (start+i)%count
		if b.ln, err = net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port))); err == nil {
			return b, nil
		}
	}
	return nil, fmt.Errorf("%w: %w", errNoFreePort, err)
}

func (b *bridge) port() int { return b.ln.Addr().(*net.TCPAddr).Port }

func (b *bridge) close() { _ = b.ln.Close() }

// accept waits for the connection that knows the secret, and closes the listener. request is its first message without
// the secret, to be sent to the device.
func (b *bridge) accept(ctx context.Context) (conn net.Conn, request []byte, err error) {
	defer b.close()
	stop := context.AfterFunc(ctx, b.close)
	defer stop()

	type proven struct {
		conn    net.Conn
		request []byte
	}
	found := make(chan proven) // unbuffered: whoever isn't taken closes its connection
	done := make(chan struct{})
	var mu sync.Mutex
	var waiting []net.Conn
	wait := func(c net.Conn) {
		mu.Lock()
		defer mu.Unlock()
		if len(waiting) == maxUnproven {
			n := mathrand.IntN(maxUnproven)
			_ = waiting[n].Close()
			waiting[n] = waiting[maxUnproven-1]
			waiting = waiting[:maxUnproven-1]
		}
		waiting = append(waiting, c)
	}
	defer func() {
		close(done)
		mu.Lock()
		defer mu.Unlock()
		for _, c := range waiting {
			if c != conn {
				_ = c.Close()
			}
		}
	}()

	failed := make(chan error, 1)
	listen := func() error {
		for {
			c, err := b.ln.Accept()
			if err != nil {
				return err
			}
			wait(c)
			go func() {
				var request []byte
				var err error
				if p := contain.Do(func() { request, err = b.firstMessage(c) }); p != nil {
					b.crashed(p)
					err = errCrashed
				}
				if err == nil {
					select {
					case found <- proven{c, request}:
						return
					case <-done:
					}
				}
				_ = c.Close()
				mu.Lock()
				defer mu.Unlock()
				for i := range waiting {
					if waiting[i] == c {
						waiting = append(waiting[:i:i], waiting[i+1:]...)
						break
					}
				}
			}()
		}
	}
	go func() {
		err := errCrashed
		if p := contain.Do(func() { err = listen() }); p != nil {
			b.crashed(p)
		}
		failed <- err
	}()

	select {
	case p := <-found:
		return p.conn, p.request, nil
	case err := <-failed:
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return nil, nil, err
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
}

// firstMessage reads an RDP connection request, checks that it holds the secret, and returns it without.
func (b *bridge) firstMessage(c net.Conn) ([]byte, error) {
	_ = c.SetReadDeadline(time.Now().Add(firstMessageTimeout))
	msg, err := readTPKT(c, maxConnectMsg)
	if err != nil {
		return nil, err
	}
	_ = c.SetReadDeadline(time.Time{})
	token, rest, err := splitConnectRequest(msg)
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare(token, []byte(b.secret)) != 1 {
		return nil, errors.New("the secret is missing")
	}
	return connectRequest(rest), nil
}

// An X.224 connection request ([MS-RDPBCGR] 2.2.1.1): a TPKT header of 4 bytes, the X.224 header of 7, an optional
// token or cookie that ends with CR LF, and the negotiation request.
const (
	tpktHeader        = 4
	x224Header        = 7
	x224ConnectReq    = 0xe0
	x224ConnectAnswer = 0xd0
)

// readTPKT reads one message including its header.
func readTPKT(r io.Reader, limit int) ([]byte, error) {
	msg := make([]byte, tpktHeader, 64)
	if _, err := io.ReadFull(r, msg); err != nil {
		return nil, err
	}
	size := int(msg[2])<<8 | int(msg[3])
	if msg[0] != 3 || size < tpktHeader+x224Header || size > limit {
		return nil, errNotRDP
	}
	msg = append(msg, make([]byte, size-tpktHeader)...)
	_, err := io.ReadFull(r, msg[tpktHeader:])
	return msg, err
}

// splitConnectRequest returns the token of a connection request, and what follows it.
func splitConnectRequest(msg []byte) (token, rest []byte, err error) {
	if msg[tpktHeader+1]&0xf0 != x224ConnectReq {
		return nil, nil, errNotRDP
	}
	body := msg[tpktHeader+x224Header:]
	token, rest, ok := bytes.Cut(body, []byte("\r\n"))
	if !ok {
		return nil, body, nil
	}
	return token, rest, nil
}

// connectRequest returns a connection request without a token. negotiation is what a client asks for.
func connectRequest(negotiation []byte) []byte {
	size := tpktHeader + x224Header + len(negotiation)
	//nolint:gosec // G115: negotiation is a part of a message of at most maxConnectMsg bytes, or our own
	msg := []byte{3, 0, byte(size >> 8), byte(size), byte(size - tpktHeader - 1), x224ConnectReq, 0, 0, 0, 0, 0}
	return append(msg, negotiation...)
}
