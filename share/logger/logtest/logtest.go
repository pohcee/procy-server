// Package logtest keeps a test's log in memory.
package logtest

import (
	"strings"
	"sync"

	"github.com/pohcee/procy-server/share/logger"
)

// Log is a log that a test reads. Goroutines may still write to it when the test ends.
//
// Use it and not a file that a cleanup closes: in Go 1.26, closing a file on Windows while another goroutine writes to
// it can block for good (see logger.LogOutput.Shutdown; fixed in Go 1.27).
type Log struct {
	mu sync.Mutex
	b  strings.Builder
}

// Output is what loggers take to write to l.
func (l *Log) Output() logger.LogOutput { return logger.NewWriterOutput(l) }

func (l *Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

// String is what was logged so far.
func (l *Log) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}
