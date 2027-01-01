package direct

import (
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"sync"
	"unsafe"

	"github.com/pion/transport/v5"
	"golang.org/x/sys/unix"
)

// One system call for every packet is most of what a fast direct connection costs. Linux takes and gives many of one size
// at once (UDP segmentation and receive offload). batchConn does so beneath the library, which knows single packets only.
const (
	maxBatch    = 60_000 // bytes in one call; a UDP packet can't be larger than 65,507
	maxSegments = 60     // the kernel takes 64
	maxQueued   = 1 << 20
)

type run struct {
	to   netip.AddrPort
	size int // of each packet but the last, which may be smaller
	n    int
	buf  []byte
}

type batchConn struct {
	*net.UDPConn

	wmu     sync.Mutex
	wcond   *sync.Cond
	queue   []*run
	queued  int
	werr    error
	closed  bool
	oneSize bool // the kernel or the network card takes no batches

	rbuf  []byte
	oob   []byte
	rest  []byte // of rbuf, not read yet
	rsize int
	raddr *net.UDPAddr
}

var runs = sync.Pool{New: func() any { return &run{buf: make([]byte, 0, maxBatch)} }}

// batched returns c as it is where the system can't do this.
func batched(c *net.UDPConn) transport.UDPConn {
	raw, err := c.SyscallConn()
	if err != nil {
		return c
	}
	var serr error
	err = raw.Control(func(fd uintptr) {
		if _, serr = unix.GetsockoptInt(int(fd), unix.SOL_UDP, unix.UDP_SEGMENT); serr == nil {
			serr = unix.SetsockoptInt(int(fd), unix.SOL_UDP, unix.UDP_GRO, 1)
		}
	})
	if err != nil || serr != nil {
		return c
	}
	b := &batchConn{UDPConn: c, rbuf: make([]byte, 1<<16), oob: make([]byte, 128)}
	b.wcond = sync.NewCond(&b.wmu)
	go b.send()
	return b
}

// WriteTo queues a packet. An error of the socket shows with a later packet.
func (b *batchConn) WriteTo(p []byte, a net.Addr) (int, error) {
	u, ok := a.(*net.UDPAddr)
	if !ok || len(p) > maxBatch {
		return 0, errors.New("not a UDP packet")
	}
	to := u.AddrPort()
	to = netip.AddrPortFrom(to.Addr().Unmap(), to.Port())
	b.wmu.Lock()
	defer b.wmu.Unlock()
	for b.queued >= maxQueued && !b.closed {
		b.wcond.Wait()
	}
	if b.closed {
		return 0, net.ErrClosed
	}
	if err := b.werr; err != nil {
		b.werr = nil
		return 0, err
	}
	var r *run
	if n := len(b.queue); n > 0 {
		if l := b.queue[n-1]; l.to == to && len(p) <= l.size && len(l.buf) == l.n*l.size && l.n < maxSegments && len(l.buf)+len(p) <= maxBatch {
			r = l
		}
	}
	if r == nil {
		r = runs.Get().(*run)
		*r = run{to: to, size: len(p), buf: r.buf[:0]}
		b.queue = append(b.queue, r)
	}
	r.buf = append(r.buf, p...)
	r.n++
	b.queued += len(p)
	b.wcond.Broadcast()
	return len(p), nil
}

func (b *batchConn) send() {
	oob := make([]byte, unix.CmsgSpace(2))
	for {
		b.wmu.Lock()
		for len(b.queue) == 0 && !b.closed {
			b.wcond.Wait()
		}
		if len(b.queue) == 0 {
			b.wmu.Unlock()
			return
		}
		r := b.queue[0]
		b.queue[0] = nil
		b.queue = b.queue[1:]
		b.wmu.Unlock()

		err := b.write(r, oob)
		b.wmu.Lock()
		b.queued -= len(r.buf)
		if err != nil {
			b.werr = err
		}
		b.wmu.Unlock()
		b.wcond.Broadcast()
		runs.Put(r)
	}
}

func (b *batchConn) write(r *run, oob []byte) error {
	if r.n > 1 && !b.oneSize {
		h := (*unix.Cmsghdr)(unsafe.Pointer(&oob[0])) // #nosec G103 -- as the system's interface wants it
		h.Level, h.Type = unix.SOL_UDP, unix.UDP_SEGMENT
		h.SetLen(unix.CmsgLen(2))
		binary.NativeEndian.PutUint16(oob[unix.CmsgLen(0):], uint16(r.size))
		_, _, err := b.WriteMsgUDPAddrPort(r.buf, oob, r.to)
		if !errors.Is(err, unix.EIO) && !errors.Is(err, unix.EINVAL) && !errors.Is(err, unix.EMSGSIZE) {
			return err
		}
		b.oneSize = true
	}
	var err error
	for p := r.buf; len(p) > 0; {
		n := min(len(p), r.size)
		if _, werr := b.WriteToUDPAddrPort(p[:n], r.to); werr != nil {
			err = werr
		}
		p = p[n:]
	}
	return err
}

// ReadFrom returns one packet. Only one goroutine reads, as the library does.
func (b *batchConn) ReadFrom(p []byte) (int, net.Addr, error) {
	if len(b.rest) == 0 {
		n, on, _, from, err := b.ReadMsgUDPAddrPort(b.rbuf, b.oob)
		if err != nil {
			return 0, nil, err
		}
		b.rest, b.rsize = b.rbuf[:n], max(n, 1)
		if s := segmentSize(b.oob[:on]); s > 0 {
			b.rsize = s
		}
		if b.raddr == nil || b.raddr.AddrPort() != from {
			b.raddr = net.UDPAddrFromAddrPort(from)
		}
	}
	k := min(len(b.rest), b.rsize)
	n := copy(p, b.rest[:k])
	b.rest = b.rest[k:]
	return n, b.raddr, nil
}

func segmentSize(oob []byte) int {
	for len(oob) >= unix.CmsgLen(0) {
		h, data, rest, err := unix.ParseOneSocketControlMessage(oob)
		if err != nil {
			return 0
		}
		if h.Level == unix.SOL_UDP && h.Type == unix.UDP_GRO && len(data) >= 4 {
			return int(binary.NativeEndian.Uint32(data))
		}
		oob = rest
	}
	return 0
}

// Close sends what is queued no more.
func (b *batchConn) Close() error {
	b.wmu.Lock()
	b.closed = true
	b.queue = nil
	b.wmu.Unlock()
	b.wcond.Broadcast()
	return b.UDPConn.Close()
}
