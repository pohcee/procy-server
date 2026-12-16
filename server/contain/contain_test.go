package contain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func breaks(secret string, list []byte, i int) byte {
	if secret == "" {
		return 0
	}
	return list[i]
}

func TestDo(t *testing.T) {
	ran := false
	assert.Nil(t, Do(func() { ran = true }))
	assert.True(t, ran)

	p := Do(func() { breaks("hunter2", []byte("typed"), 7) })
	require.NotNil(t, p)
	text := p.String()
	assert.Contains(t, text, "index out of range [7] with length 5\n\tgithub.com/pohcee/procy-server/server/contain.breaks\n")
	assert.Contains(t, text, "contain_test.go:")
	assert.NotContains(t, text, "contain.Do\n")
	assert.True(t, p.In("github.com/pohcee/procy-server/server/contain"))
	assert.False(t, p.In("github.com/pohcee/procy-server/server"))

	p = Do(func() { panic("the password is hunter2") })
	assert.True(t, strings.HasPrefix(p.String(), "panic: string\n"))
	assert.NotContains(t, p.String(), "hunter2")
	p = Do(func() { _ = strings.Repeat("x", -1) })
	assert.True(t, p.In("github.com/pohcee/procy-server/server/contain"), "not the standard library")
}
