package logtest

import (
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/share/logger"
)

func TestLog(t *testing.T) {
	var out Log
	l := logger.NewLogger("test", out.Output(), logger.LogLevelInfo)
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() { l.Fork("fork").Infof("hello") }) // forks write to the same log
	}
	wg.Wait()
	l.Debugf("left out")
	assert.Equal(t, 10, strings.Count(out.String(), "info: test: fork: hello\n"))
	assert.NotContains(t, out.String(), "left out")
}
