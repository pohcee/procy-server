package remotesession

import (
	"bytes"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func contents(r *ring) string {
	p := make([]byte, r.end-r.start)
	return string(p[:r.read(p, r.start)])
}

func TestRingKeepsTheLastBytes(t *testing.T) {
	r := newRing(8)
	r.write([]byte("abc"))
	assert.Equal(t, "abc", contents(r))
	r.write([]byte("defghij"))
	assert.Equal(t, "cdefghij", contents(r))
	assert.Equal(t, int64(2), r.start)
	assert.Equal(t, int64(10), r.end)
	r.write([]byte("0123456789ABC"))
	assert.Equal(t, "56789ABC", contents(r))
	assert.Equal(t, int64(23), r.end)
	r.write(nil)
	assert.Equal(t, "56789ABC", contents(r))
}

func TestRingMatchesASliceWhileGrowing(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	r := newRing(20000)
	var all []byte
	for range 400 {
		p := make([]byte, rnd.Intn(900))
		_, _ = rnd.Read(p)
		r.write(p)
		all = append(all, p...)
		require.Equal(t, int64(len(all)), r.end)
		require.Equal(t, int64(max(0, len(all)-20000)), max(0, r.start))
		require.True(t, bytes.Equal(all[r.start:], []byte(contents(r))))
		require.LessOrEqual(t, len(r.buf), 20000)
	}
}

func TestRingResumeAt(t *testing.T) {
	r := newRing(6)
	off, truncated := r.resumeAt(0)
	assert.Equal(t, int64(0), off)
	assert.False(t, truncated)

	r.write([]byte("a€bcd")) // 7 bytes: the first is lost, then the euro sign starts
	off, truncated = r.resumeAt(0)
	assert.Equal(t, int64(1), off)
	assert.True(t, truncated)
	r.write([]byte("e")) // now within the euro sign
	off, truncated = r.resumeAt(0)
	assert.Equal(t, int64(4), off)
	assert.True(t, truncated)
	off, truncated = r.resumeAt(6)
	assert.Equal(t, int64(6), off)
	assert.False(t, truncated)
	off, truncated = r.resumeAt(8)
	assert.Equal(t, int64(8), off)
	assert.False(t, truncated)
	off, truncated = r.resumeAt(9)
	assert.Equal(t, int64(8), off)
	assert.True(t, truncated)

	binary := newRing(6) // not UTF-8 at all: at most three bytes are skipped
	binary.write(bytes.Repeat([]byte{0x80}, 10))
	off, _ = binary.resumeAt(0)
	assert.Equal(t, int64(7), off)
}
