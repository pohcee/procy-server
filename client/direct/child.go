// Package direct runs the device side of direct connections (share/direct) in a process of its own: rport starts itself
// again as "rport direct". A crash there, or one that is caused from outside, doesn't touch the connection to the server.
package direct

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/pohcee/procy-server/share/direct/daemon"
)

// Command is the first argument with which rport is the process for direct connections.
const Command = "direct"

// Child is "rport direct". It ends when its input does: rport is gone then, however it ended.
func Child() int {
	// rport's log has the time
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}}))
	if err := daemon.Child(os.Stdin, os.Stdout, log); err != nil {
		fmt.Fprintln(os.Stderr, "rport starts this for direct connections; it isn't for the command line:", err)
		return 1
	}
	return 0
}
