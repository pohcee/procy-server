package doors

import (
	"io"
	"sync"
	"sync/atomic"

	"github.com/pohcee/procy-server/server/metering"
)

// relay copies a door connection's bytes between the entry's channel and the exit's stream without reading them:
// they are TLS between the two clients. The end of one direction is passed on (CloseWrite) so that the other can
// finish; an error in either closes both.
type relay struct {
	entry, exit     io.ReadWriteCloser
	bytes           *metering.TunnelBytes
	toExit, toEntry atomic.Int64
	closeOnce       sync.Once
}

func newRelay(entry, exit io.ReadWriteCloser, bytes *metering.TunnelBytes) *relay {
	return &relay{entry: entry, exit: exit, bytes: bytes}
}

type closeWriter interface{ CloseWrite() error }

// run copies both ways until both have ended; then both ends are closed.
func (r *relay) run() {
	var wg sync.WaitGroup
	half := func(dst, src io.ReadWriteCloser, n *atomic.Int64, count func(int64)) {
		defer wg.Done()
		_, err := io.Copy(countingWriter{dst, n, count}, src)
		cw, ok := dst.(closeWriter)
		if err != nil || !ok || cw.CloseWrite() != nil {
			r.close()
		}
	}
	wg.Add(2)
	go half(r.exit, r.entry, &r.toExit, r.bytes.ToDevice)
	go half(r.entry, r.exit, &r.toEntry, r.bytes.ToUser)
	wg.Wait()
	r.close()
}

// close closes both ends; run then returns.
func (r *relay) close() {
	r.closeOnce.Do(func() {
		_ = r.entry.Close()
		_ = r.exit.Close()
	})
}

// totals are the bytes copied toward the exit and toward the entry.
func (r *relay) totals() (toExit, toEntry int64) { return r.toExit.Load(), r.toEntry.Load() }

type countingWriter struct {
	w     io.Writer
	n     *atomic.Int64
	count func(int64)
}

func (c countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n.Add(int64(n))
	c.count(int64(n))
	return n, err
}
