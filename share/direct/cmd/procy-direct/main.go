// procy-direct runs the device side of direct connections as a program of its own: it listens on a loopback address for
// offers, and connects browsers' streams to one address on the device. Its configuration is a JSON file (PROTOCOL.md).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/pohcee/procy-server/share/direct"
)

type config struct {
	// Listen is a loopback address.
	Listen string `json:"listen"`
	// Target is the program that serves the browsers, such as 127.0.0.1:8090.
	Target string `json:"target"`
	// Dir has the device's key (key.pem) and what the program needs to know (program.json, direct.Program). Both are
	// made when they aren't there.
	Dir string `json:"dir"`
	// ProgramGroup may read program.json, besides the user that runs this and administrators: a group, on Windows also a user.
	ProgramGroup string   `json:"program_group"`
	STUN         []string `json:"stun"`
	// UDPPort is one that the site forwards to this device, for networks that direct connections can't get through
	// otherwise. OutsidePort is the forwarded one if it's another, and OutsideAddresses are the site's (direct.Port).
	UDPPort          int      `json:"udp_port"`
	OutsidePort      int      `json:"outside_port"`
	OutsideAddresses []string `json:"outside_addresses"`
	// Device is this device's ID and Keys the public keys of whoever signs tokens (direct.ParseKeys). With keys, offers
	// need a token for this device; without, whoever has the secret is trusted to have checked it.
	Device      string            `json:"device"`
	Keys        map[string]string `json:"keys"`
	MaxBrowsers int               `json:"max_browsers"`
	IdleSeconds int               `json:"idle_seconds"`
}

func main() {
	path := flag.String("config", "", "the configuration, a JSON file")
	flag.Parse()
	if err := run(*path); err != nil {
		fmt.Fprintln(os.Stderr, "procy-direct:", err)
		os.Exit(1)
	}
}

func run(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	cfg := config{Listen: "127.0.0.1:7650", Dir: direct.DefaultDir}
	if err = json.Unmarshal(b, &cfg); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	host, _, err := net.SplitHostPort(cfg.Listen)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		return errors.New("listen must be a loopback address with a port, such as 127.0.0.1:7650")
	}
	if err = os.MkdirAll(cfg.Dir, 0o755); err != nil {
		return err
	}
	id, err := direct.LoadOrCreateIdentity(filepath.Join(cfg.Dir, "key.pem"))
	if err != nil {
		return err
	}
	prog, err := direct.WriteProgram(filepath.Join(cfg.Dir, "program.json"), cfg.ProgramGroup, direct.Program{
		V: direct.Version, Device: cfg.Device, Fingerprint: id.Fingerprint(), API: "http://" + cfg.Listen,
	})
	if err != nil {
		return err
	}
	check, err := tokenCheck(cfg)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	svc, err := direct.New(direct.Config{
		Identity: id, Target: cfg.Target, Secret: prog.Secret, STUN: cfg.STUN,
		Port:        direct.Port{Number: cfg.UDPPort, Outside: cfg.OutsidePort, Addresses: cfg.OutsideAddresses},
		MaxSessions: cfg.MaxBrowsers,
		Idle:        time.Duration(cfg.IdleSeconds) * time.Second, CheckToken: check, Logger: log,
	})
	if err != nil {
		return err
	}
	defer svc.Close()
	l, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: svc.API(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		svc.Close()
		_ = srv.Close()
	}()
	log.Info("ready", "listen", l.Addr().String(), "key", svc.Fingerprint())
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func tokenCheck(cfg config) (func(token, fingerprint string) error, error) {
	if len(cfg.Keys) == 0 {
		return nil, nil
	}
	keys, err := direct.ParseKeys(cfg.Keys)
	if err != nil {
		return nil, err
	}
	if cfg.Device == "" {
		return nil, errors.New("keys need device, the ID that tokens are for")
	}
	return func(token, fingerprint string) error {
		c, err := keys.Verify(token, fingerprint, time.Now())
		if err == nil && c.Device != cfg.Device {
			err = errors.New("the token is for another device")
		}
		return err
	}, nil
}
