package direct

import (
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

// peerWindow is how much of a stream between two Procy programs may be on its way.
const peerWindow = 4 << 20

var errStreamBroken = errors.New("the direct connection broke")

// dataConn is one end of a stream between two Procy programs. Unlike a browser's, its channel is closed by the side that
// opened it, after both ended or one closed: what was written before Close arrives, as with TCP.
type dataConn struct {
	dc     *webrtc.DataChannel
	opener bool

	mu       sync.Mutex
	cond     *sync.Cond
	in       [][]byte
	unread   int64 // bytes of in, with those that may still come: at most peerWindow
	taken    int64 // read, and not said yet
	inEnd    bool  // nothing more comes
	credit   int64
	wclosed  bool
	closed   bool  // Close was called
	err      error // the channel is gone
	gone     chan struct{}
	goneOnce sync.Once
}

func newDataConn(dc *webrtc.DataChannel, opener bool) *dataConn {
	c := &dataConn{dc: dc, opener: opener, credit: peerWindow, gone: make(chan struct{})}
	c.cond = sync.NewCond(&c.mu)
	dc.OnMessage(c.onMessage)
	dc.OnClose(c.end)
	return c
}

func (c *dataConn) end() {
	c.goneOnce.Do(func() {
		c.mu.Lock()
		c.err = errStreamBroken
		c.mu.Unlock()
		close(c.gone)
		c.cond.Broadcast()
	})
}

func (c *dataConn) onMessage(m webrtc.DataChannelMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.cond.Broadcast()
	if !m.IsString {
		c.unread += int64(len(m.Data))
		if c.inEnd || c.unread > peerWindow {
			go c.drop()
			return
		}
		if !c.closed {
			c.in = append(c.in, m.Data)
		}
		return
	}
	msg, err := decodeMessage(m.Data)
	switch {
	case err != nil:
		go c.drop()
	case msg.Error != "": // the other end closed; what it wrote before is in
		c.inEnd = true
		c.wclosed = true
		if c.closed {
			go c.drop()
		} else {
			go c.dropWhenRead()
		}
	case msg.End:
		c.inEnd = true
	case msg.More > 0:
		c.credit = min(c.credit+msg.More, peerWindow)
	}
}

// drop closes the channel at once.
func (c *dataConn) drop() {
	_ = c.dc.Close()
	c.end()
}

// dropWhenRead closes it at once too: the bytes to read are here.
func (c *dataConn) dropWhenRead() { _ = c.dc.Close() }

func (c *dataConn) Read(p []byte) (int, error) {
	c.mu.Lock()
	for len(c.in) == 0 && !c.inEnd && c.err == nil && !c.closed {
		c.cond.Wait()
	}
	switch {
	case c.closed:
		c.mu.Unlock()
		return 0, net.ErrClosed
	case len(p) == 0:
		c.mu.Unlock()
		return 0, nil
	case len(c.in) > 0:
	case c.inEnd:
		c.mu.Unlock()
		return 0, io.EOF
	default:
		err := c.err
		c.mu.Unlock()
		return 0, err
	}
	n := copy(p, c.in[0])
	if c.in[0] = c.in[0][n:]; len(c.in[0]) == 0 {
		c.in[0] = nil
		c.in = c.in[1:]
	}
	c.taken += int64(n)
	more := int64(0)
	if c.taken >= peerWindow/8 && !c.inEnd {
		more, c.taken = c.taken, 0
		c.unread -= more
	}
	c.mu.Unlock()
	if more > 0 {
		_ = c.dc.SendText(message{More: more}.encode()) // a channel that is gone is seen by the next Read
	}
	return n, nil
}

func (c *dataConn) Write(p []byte) (int, error) {
	n := 0
	for len(p) > 0 {
		c.mu.Lock()
		for c.credit == 0 && !c.wclosed && c.err == nil && !c.closed {
			c.cond.Wait()
		}
		switch {
		case c.closed || c.wclosed:
			c.mu.Unlock()
			return n, net.ErrClosed
		case c.err != nil:
			err := c.err
			c.mu.Unlock()
			return n, err
		}
		k := int(min(int64(len(p)), c.credit, maxMessage))
		c.credit -= int64(k)
		c.mu.Unlock()
		if err := c.dc.Send(p[:k]); err != nil { // copies it
			return n, err
		}
		n += k
		p = p[k:]
	}
	return n, nil
}

func (c *dataConn) CloseWrite() error {
	c.mu.Lock()
	was := c.wclosed || c.closed || c.err != nil
	c.wclosed = true
	c.mu.Unlock()
	if was {
		return nil
	}
	return c.dc.SendText(message{End: true}.encode())
}

// Close ends both directions. The other end still gets what was written.
func (c *dataConn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.in = nil
	gone := c.err != nil
	c.mu.Unlock()
	c.cond.Broadcast()
	if gone || c.dc.SendText(message{Error: CodeClosed}.encode()) != nil {
		c.drop()
		return nil
	}
	go func() { // the other end closes the channel when it has everything
		t := time.NewTimer(endedGrace)
		defer t.Stop()
		select {
		case <-c.gone:
		case <-t.C:
		}
		c.drop()
	}()
	return nil
}
