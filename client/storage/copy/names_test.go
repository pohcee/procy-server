package copy

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNames(t *testing.T) {
	for name, windowsOK := range map[string]bool{
		"report.pdf": true, "a b": true, "émile": true, ".hidden": true, "COM10": true, "CONSOLE": true,
		"con": false, "NUL.txt": false, "com1": false, "LPT9.log": false, "COM¹": false, "conin$": false,
		"a:b": false, "a*": false, "q?": false, `x"`: false, "<": false, ">": false, "p|q": false, `a\b`: false,
		"dot.": false, "space ": false, "tab\t": false,
	} {
		assert.Equal(t, windowsOK, checkLocalName(name, true) == nil, name)
		assert.NoError(t, checkLocalName(name, false), name)
	}
	for _, name := range []string{"", ".", "..", "a/b", "nul\x00"} {
		assert.Error(t, checkLocalName(name, false), name)
		assert.Error(t, checkLocalName(name, true), name)
	}
	assert.NoError(t, checkLocalPath("a/b/c.txt", true))
	assert.NoError(t, checkLocalPath("a/b/", true))
	assert.Error(t, checkLocalPath("a/con/c.txt", true))
	assert.NoError(t, checkLocalPath("a/con/c.txt", false))

	assert.NoError(t, checkObjectPath("a/b.txt", 10))
	assert.NoError(t, checkObjectPath("a/b/", 10))
	for _, p := range []string{"a//b", "/a", "a/./b", "../a", "a/..", "a\nb", "a\rb", "\xff"} {
		assert.Error(t, checkObjectPath(p, 0), p)
	}
	assert.NoError(t, checkObjectPath(strings.Repeat("x", 1000), 24))
	assert.ErrorIs(t, checkObjectPath(strings.Repeat("x", 1000), 25), errNameLong)
}
