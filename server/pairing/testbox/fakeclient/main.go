// Command fakeclient stands in for the rport client in the pairing script tests (see testbox). Its version
// and behavior are set when it is built:
//
//	go build -ldflags "-X main.version=0.31.0 -X main.mode=good"
//
// It answers --version and --service. Run with -c CONFIG, mode "good" appends a connection line to the
// config's log_file and keeps running, "noconnect" keeps running without one, "nostart" exits with 1.
package main

import (
	"fmt"
	"os"
	"regexp"
	"time"
)

var (
	version = "0.0.0"
	mode    = "good"
)

var logFileRe = regexp.MustCompile(`(?m)^\s*log_file\s*=\s*["']([^"']*)["']`)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--version":
			fmt.Printf("version %s\n", version)
			return
		case "--service":
			return
		}
	}
	conf := "/etc/rport/rport.conf"
	if len(os.Args) > 2 && os.Args[1] == "-c" {
		conf = os.Args[2]
	}
	switch mode {
	case "nostart":
		fmt.Fprintln(os.Stderr, "config error")
		os.Exit(1)
	case "good":
		line := time.Now().UTC().Format("2006/01/02 15:04:05") + " info: client: Connected to 127.0.0.1:1 within 1ms\n"
		out := os.Stdout
		if b, err := os.ReadFile(conf); err == nil { //nolint:gosec // G703: a test stand-in reads the config it is given
			if m := logFileRe.FindSubmatch(b); m != nil && len(m[1]) > 0 {
				if f, err := os.OpenFile(string(m[1]), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o640); err == nil { //nolint:gosec // G703: as above
					out = f
				}
			}
		}
		_, _ = out.WriteString(line)
	}
	for {
		time.Sleep(time.Hour)
	}
}
