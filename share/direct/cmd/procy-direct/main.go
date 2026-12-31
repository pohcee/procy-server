// procy-direct runs the device side of direct connections as a program of its own. Its configuration is a JSON file
// (PROTOCOL.md).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/pohcee/procy-server/share/direct/daemon"
)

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
	var cfg daemon.Config
	if err = json.Unmarshal(b, &cfg); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return daemon.Run(ctx, cfg, slog.New(slog.NewTextHandler(os.Stderr, nil)), nil)
}
