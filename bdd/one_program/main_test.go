//go:build one_program

package one_program

import (
	"os"
	"testing"
)

// TestMain removes what goBuild built: about 100 MB a folder, in /tmp, which can be in memory.
func TestMain(m *testing.M) {
	code := m.Run()
	buildDirs.Range(func(dir, _ any) bool {
		_ = os.RemoveAll(dir.(string))
		return true
	})
	os.Exit(code)
}
