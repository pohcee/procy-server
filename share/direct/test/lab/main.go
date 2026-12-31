// lab is for the tests of web/test: the parts around procy-direct. `lab agent` is a program on the device that serves
// streams, and carries requests from a unix socket to procy-direct, as the Procy client would. `lab stun` is a STUN
// server. `lab files` makes test files of random bytes.
package main

import (
	"bufio"
	"crypto/md5"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pohcee/procy-server/share/direct"
	"github.com/pohcee/procy-server/share/direct/stunserver"
)

// secret is what procy-direct wrote for the programs.
var secret string

func main() {
	var err error
	switch os.Args[1] {
	case "agent": // SOCKET ADDRESS FOLDER PROGRAM.json
		var b []byte
		var p direct.Program
		if b, err = os.ReadFile(os.Args[5]); err == nil {
			err = json.Unmarshal(b, &p)
		}
		if err != nil {
			break
		}
		secret = p.Secret
		go func() { log.Fatal(program(os.Args[3], os.Args[4])) }()
		err = signaling(os.Args[2])
	case "stun":
		var c *net.UDPConn
		if c, err = net.ListenUDP("udp", &net.UDPAddr{Port: 3478}); err == nil {
			err = stunserver.Serve(c)
		}
	case "files":
		err = files(os.Args[2], os.Args[3:])
	}
	if err != nil {
		log.Fatal(err)
	}
}

// ask is the first line that a browser sends on a stream, after the Preamble.
type ask struct {
	Op  string `json:"op"`
	ID  string `json:"id"`
	Off int64  `json:"off"`
	FP  string `json:"fp"`
}

func program(addr, folder string) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go func() {
			conn := c.(*net.TCPConn)
			defer conn.Close()
			r := bufio.NewReader(conn)
			var pre direct.Preamble
			var a ask
			for _, v := range []any{&pre, &a} {
				line, err := r.ReadBytes('\n')
				if err != nil || json.Unmarshal(line, v) != nil {
					return
				}
			}
			if pre.Secret != secret || a.FP != pre.Fingerprint {
				fmt.Fprint(conn, "no")
				return
			}
			serve(conn, r, a, folder)
		}()
	}
}

func serve(conn *net.TCPConn, r io.Reader, a ask, folder string) {
	switch a.Op {
	case "file":
		f, err := os.Open(filepath.Join(folder, a.ID))
		if err != nil {
			return
		}
		defer f.Close()
		_, _ = f.Seek(a.Off, io.SeekStart)
		_, _ = io.Copy(conn, f)
	case "files": // many over one stream: {id} lines in, a length and the file out
		in := bufio.NewScanner(r)
		out := bufio.NewWriterSize(conn, 64<<10)
		for in.Scan() {
			b, err := os.ReadFile(filepath.Join(folder, in.Text()))
			if err != nil {
				return
			}
			_ = binary.Write(out, binary.BigEndian, uint32(len(b))) //nolint:gosec // small
			_, _ = out.Write(b)
		}
		_ = out.Flush()
	case "echo":
		_, _ = io.Copy(conn, r)
	case "sum": // answers after the browser's end
		h := md5.New()
		n, _ := io.Copy(h, r)
		fmt.Fprintf(conn, "%d %s", n, hex.EncodeToString(h.Sum(nil)))
	case "endless": // says when it was reset
		n := 0
		b := make([]byte, 64<<10)
		for {
			k, err := conn.Write(b)
			if n += k; err != nil {
				log.Printf("endless: %d bytes, %v", n, err)
				return
			}
		}
	case "reset":
		_, _ = conn.Write(make([]byte, 1000))
		_ = conn.SetLinger(0)
	}
}

func signaling(socket string) error {
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	p := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: "127.0.0.1:7650"})
	return http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "127.0.0.1:7650"
		r.Header.Set("Authorization", "Bearer "+secret)
		r.Header.Del("Origin")
		p.ServeHTTP(w, r)
	}))
}

// files makes name:size files and prints their MD5s as JSON.
func files(dir string, specs []string) error {
	sums := map[string]string{}
	for _, s := range specs {
		i := strings.LastIndexByte(s, ':')
		name := s[:i]
		size, err := strconv.ParseInt(s[i+1:], 10, 64)
		if err != nil {
			return err
		}
		if err = os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			return err
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		h := md5.New()
		if _, err = io.CopyN(io.MultiWriter(f, h), rand.Reader, size); err != nil {
			return err
		}
		if err = f.Close(); err != nil {
			return err
		}
		sums[name] = hex.EncodeToString(h.Sum(nil))
	}
	b, _ := json.Marshal(sums)
	fmt.Println(string(b))
	return nil
}
