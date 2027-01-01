// Package daemon runs the device side of direct connections: it listens on a loopback address for offers, and connects
// browsers' streams to one address on the device. cmd/procy-direct is the program; the Procy client runs it as a process
// of its own.
package daemon

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/pohcee/procy-server/share/direct"
	"github.com/pohcee/procy-server/share/direct/introduce"
)

// Config is the JSON configuration (../PROTOCOL.md).
type Config struct {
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
	// Device is this device's ID and Keys the public keys of whoever signs tokens (introduce.ParseKeys): offers need a
	// token for this device. Both are needed, unless UncheckedTokens says that whoever has the secret checks them.
	Device          string            `json:"device"`
	Keys            map[string]string `json:"keys"`
	UncheckedTokens bool              `json:"unchecked_tokens"`
	MaxBrowsers     int               `json:"max_browsers"`
	IdleSeconds     int               `json:"idle_seconds"`
}

// Run runs until ctx is done. It writes what happens to log, and calls ready (which may be nil) when offers can come.
func Run(ctx context.Context, cfg Config, log *slog.Logger, ready func(direct.Program)) error {
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:7650"
	}
	if cfg.Dir == "" {
		cfg.Dir = direct.DefaultDir
	}
	host, _, err := net.SplitHostPort(cfg.Listen)
	if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
		return errors.New("listen must be a loopback address with a port, such as 127.0.0.1:7650")
	}
	check, err := tokenCheck(cfg)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(cfg.Dir, 0o755); err != nil {
		return err
	}
	svc, prog, err := openService(cfg.Dir, cfg.ProgramGroup, cfg.Device, cfg.Listen, direct.Config{
		Target: cfg.Target, STUN: cfg.STUN,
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
	stopped := context.AfterFunc(ctx, func() {
		svc.Close()
		_ = srv.Close()
	})
	defer stopped()
	log.Info("ready", "listen", l.Addr().String(), "key", svc.Fingerprint())
	if ready != nil {
		ready(prog)
	}
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func tokenCheck(cfg Config) (func(token, fingerprint string) error, error) {
	if cfg.UncheckedTokens {
		if len(cfg.Keys) > 0 {
			return nil, errors.New("unchecked_tokens and keys exclude each other")
		}
		return nil, nil
	}
	if len(cfg.Keys) == 0 || cfg.Device == "" {
		return nil, errors.New("keys and device are needed, to check tokens")
	}
	keys, err := introduce.ParseKeys(cfg.Keys)
	if err != nil {
		return nil, err
	}
	return func(token, fingerprint string) error { return checkToken(keys, cfg.Device, token, fingerprint) }, nil
}

func checkToken(keys introduce.Keys, device, token, fingerprint string) error {
	c, err := keys.Verify(token, fingerprint, time.Now())
	if err == nil && c.Device != device {
		err = errors.New("the token is for another device")
	}
	return err
}

// checkRelay is checkToken for a browser that comes through Procy's server.
func checkRelay(keys introduce.Keys, device, token, fingerprint string) error {
	c, err := keys.Verify(token, fingerprint, time.Now())
	switch {
	case err != nil:
		return err
	case c.Device != device:
		return errors.New("the token is for another device")
	case !c.Relayable():
		return errors.New("the token allows direct connections only")
	}
	return nil
}

// openService makes the service with the key and the secret in dir, and tells the program about it there.
func openService(dir, group, device, api string, cfg direct.Config) (*direct.Service, direct.Program, error) {
	var prog direct.Program
	id, err := direct.LoadOrCreateIdentity(filepath.Join(dir, "key.pem"))
	if err != nil {
		return nil, prog, err
	}
	prog, err = direct.WriteProgram(filepath.Join(dir, direct.ProgramFile), group, direct.Program{
		V: direct.Version, Device: device, Target: cfg.Target, Fingerprint: id.Fingerprint(), API: "http://" + api,
	})
	if err != nil {
		return nil, prog, err
	}
	cfg.Identity, cfg.Secret = id, prog.Secret
	svc, err := direct.New(cfg)
	return svc, prog, err
}
