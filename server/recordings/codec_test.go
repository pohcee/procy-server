package recordings

import (
	"bytes"
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEventsRoundTrip(t *testing.T) {
	var buf []byte
	buf = appendResize(buf, 0, 80, 24)
	buf = appendOutput(buf, 5, []byte("hello\r\n"))
	buf = appendOutput(buf, 70000, []byte{0xc3}) // the first half of é
	buf = appendOutput(buf, 70001, []byte{0xa9})
	buf = appendResize(buf, 1<<40, 2000, 2000)
	buf = appendOutput(buf, 1<<40, nil)

	events, err := decodeEvents(buf)
	require.NoError(t, err)
	assert.Equal(t, []Event{
		{T: 0, Cols: 80, Rows: 24},
		{T: 5, Output: []byte("hello\r\n")},
		{T: 70000, Output: []byte{0xc3}},
		{T: 70001, Output: []byte{0xa9}},
		{T: 1 << 40, Cols: 2000, Rows: 2000},
		{T: 1 << 40, Output: []byte{}},
	}, events)
}

func TestDecodeEventsRefusesGarbage(t *testing.T) {
	for name, b := range map[string][]byte{
		"unknown kind":   {'x', 0},
		"short output":   append(appendOutput(nil, 1, []byte("abc"))[:4], 0),
		"no length":      {'o', 1},
		"no rows":        {'r', 1, 80},
		"huge length":    {'o', 1, 0xff, 0xff, 0xff, 0xff, 0x0f},
		"no time at all": {'o'},
	} {
		_, err := decodeEvents(b)
		assert.Error(t, err, name)
	}
}

func TestSealOpen(t *testing.T) {
	key := newDataKey()
	plain := bytes.Repeat([]byte("secret output line\r\n"), 4000)
	blocks, err := appendBlock(nil, plain[:BlockBytes/2])
	require.NoError(t, err)
	blocks, err = appendBlock(blocks, plain[BlockBytes/2:])
	require.NoError(t, err)
	sealed, err := seal(key, "a", "rec1", 3, blocks)
	require.NoError(t, err)
	assert.False(t, bytes.Contains(sealed, []byte("secret")), "nothing in clear")
	assert.Less(t, len(sealed), len(plain)/10, "compressed")

	got, err := open(key, "a", "rec1", 3, sealed)
	require.NoError(t, err)
	assert.Equal(t, plain, got)

	// bound to the organization, the recording and the place, and to the key
	for name, try := range map[string]func() ([]byte, error){
		"other seq":          func() ([]byte, error) { return open(key, "a", "rec1", 4, sealed) },
		"other recording":    func() ([]byte, error) { return open(key, "a", "rec2", 3, sealed) },
		"other organization": func() ([]byte, error) { return open(key, "b", "rec1", 3, sealed) },
		"other key":          func() ([]byte, error) { return open(newDataKey(), "a", "rec1", 3, sealed) },
		"changed": func() ([]byte, error) {
			bad := bytes.Clone(sealed)
			bad[len(bad)-1] ^= 1
			return open(key, "a", "rec1", 3, bad)
		},
		"short": func() ([]byte, error) { return open(key, "a", "rec1", 3, sealed[:5]) },
	} {
		_, err := try()
		assert.Error(t, err, name)
	}
}

func TestSealRandomDataStaysBounded(t *testing.T) {
	key := newDataKey()
	plain := make([]byte, BlockBytes+maxEvent)
	_, _ = rand.Read(plain)
	blocks, err := appendBlock(nil, plain)
	require.NoError(t, err)
	sealed, err := seal(key, "a", "r", 0, blocks)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(sealed), maxSealed, "incompressible data grows by a few bytes only")
	got, err := open(key, "a", "r", 0, sealed)
	require.NoError(t, err)
	assert.Equal(t, plain, got)
}

func TestOpenRefusesTooMuch(t *testing.T) {
	key := newDataKey()
	zeros := make([]byte, BlockBytes)
	var blocks []byte
	for range MaxChunkOutput/BlockBytes + 2 {
		var err error
		blocks, err = appendBlock(blocks, zeros)
		require.NoError(t, err)
	}
	sealed, err := seal(key, "a", "r", 0, blocks)
	require.NoError(t, err)
	_, err = open(key, "a", "r", 0, sealed)
	assert.Error(t, err, "more output than a chunk holds")

	big, err := appendBlock(nil, make([]byte, 2*BlockBytes))
	require.NoError(t, err)
	sealed, err = seal(key, "a", "r", 0, big)
	require.NoError(t, err)
	_, err = open(key, "a", "r", 0, sealed)
	assert.Error(t, err, "a block larger than a block may be")
}
