// Command probe plays the LAN machines of the failover test (bdd/doors_failover): it opens a new connection to an
// address every -every and keeps -long connections that echo a message every -every, connecting again when one
// ends. It prints one JSON line per event: what the test measures. Every message is unique and must come back as it
// was sent: a byte sent twice, lost or reordered is a "mismatch".
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

type event struct {
	T     time.Time `json:"t"`
	Kind  string    `json:"kind"` // new, drop, mismatch
	Conn  int       `json:"conn,omitempty"`
	OK    bool      `json:"ok"`
	MS    int64     `json:"ms"`
	Error string    `json:"error,omitempty"`
}

var (
	out   = json.NewEncoder(os.Stdout)
	outMu sync.Mutex
	seq   atomic.Int64
)

func emit(e event) {
	outMu.Lock()
	defer outMu.Unlock()
	_ = out.Encode(e)
}

func message() []byte { return []byte(fmt.Sprintf("probe-%d-%d\n", os.Getpid(), seq.Add(1))) }

// roundTrip sends a unique message on c and reads it back.
func roundTrip(c net.Conn, wait time.Duration) error {
	msg := message()
	_ = c.SetDeadline(time.Now().Add(wait))
	if _, err := c.Write(msg); err != nil {
		return err
	}
	got := make([]byte, len(msg))
	if _, err := io.ReadFull(c, got); err != nil {
		return err
	}
	if !bytes.Equal(got, msg) {
		return errMismatch
	}
	return nil
}

var errMismatch = fmt.Errorf("mismatch")

// transfer sends n bytes through one connection to addr while it reads them back, and checks them, within wait.
func transfer(addr string, n int, wait time.Duration) error {
	c, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(wait))
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(i % 251)
	}
	sent := make(chan error, 1)
	go func() {
		for off := 0; off < n; off += 32 << 10 {
			if _, err := c.Write(data[off:min(off+32<<10, n)]); err != nil {
				sent <- err
				return
			}
		}
		sent <- nil
	}()
	got := make([]byte, n)
	if _, err := io.ReadFull(c, got); err != nil {
		return err
	}
	if err := <-sent; err != nil {
		return err
	}
	if !bytes.Equal(got, data) {
		return errMismatch
	}
	return nil
}

func main() {
	addr := flag.String("addr", "", "host:port")
	every := flag.Duration("every", 200*time.Millisecond, "")
	long := flag.Int("long", 4, "long-lived connections")
	wait := flag.Duration("wait", 40*time.Second, "how long one new connection may take")
	bulk := flag.Int("bulk", 0, "send this many bytes through one connection, read them back, report and exit")
	flag.Parse()
	if *bulk > 0 {
		start := time.Now()
		err := transfer(*addr, *bulk, *wait)
		e := event{T: start, Kind: "bulk", OK: err == nil, MS: time.Since(start).Milliseconds()}
		if err != nil {
			e.Error = err.Error()
		}
		emit(e)
		if err != nil {
			os.Exit(1)
		}
		return
	}

	for i := 1; i <= *long; i++ {
		go func() {
			for {
				c, err := net.DialTimeout("tcp", *addr, 5*time.Second)
				if err != nil {
					time.Sleep(*every)
					continue
				}
				for {
					if err := roundTrip(c, 10*time.Second); err != nil {
						kind := "drop"
						if err == errMismatch {
							kind = "mismatch"
						}
						emit(event{T: time.Now(), Kind: kind, Conn: i, Error: err.Error()})
						break
					}
					time.Sleep(*every)
				}
				_ = c.Close()
			}
		}()
	}
	t := time.NewTicker(*every)
	for range t.C {
		go func() {
			start := time.Now()
			c, err := net.DialTimeout("tcp", *addr, 5*time.Second)
			if err == nil {
				err = roundTrip(c, *wait)
				_ = c.Close()
			}
			e := event{T: start, Kind: "new", OK: err == nil, MS: time.Since(start).Milliseconds()}
			if err != nil {
				e.Error = err.Error()
				if err == errMismatch {
					e.Kind = "mismatch"
				}
			}
			emit(e)
		}()
	}
}
