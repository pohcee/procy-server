package recordings

import (
	"bytes"
	"compress/flate"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"

	"github.com/pohcee/procy-server/share/tenant"
)

// Sizes of chunks.
const (
	// ChunkBytes is the most events, encoded, that one chunk holds before it is compressed.
	ChunkBytes = 64 << 10
	// maxEvent is what an event adds to its bytes at most: its kind and two varints.
	maxEvent = 1 + 2*binary.MaxVarintLen64
	// maxSealed is the most that a chunk takes stored: deflate adds 5 bytes per 64 KiB block that it can't compress,
	// and GCM its nonce and tag.
	maxSealed = ChunkBytes + maxEvent + 64 + 12 + 16
)

// Event is what a recording holds: output (Output not nil), or a new terminal size.
type Event struct {
	T      int64 // milliseconds since the start
	Output []byte
	Cols   int
	Rows   int
}

const (
	kindOutput = 'o'
	kindResize = 'r'
)

// unsigned is v, which is never negative here.
func unsigned[T int | int64](v T) uint64 { return uint64(max(v, 0)) } //nolint:gosec // not negative

func appendOutput(buf []byte, t int64, p []byte) []byte {
	buf = append(buf, kindOutput)
	buf = binary.AppendUvarint(buf, unsigned(t))
	buf = binary.AppendUvarint(buf, unsigned(len(p)))
	return append(buf, p...)
}

func appendResize(buf []byte, t int64, cols, rows int) []byte {
	buf = append(buf, kindResize)
	buf = binary.AppendUvarint(buf, unsigned(t))
	buf = binary.AppendUvarint(buf, unsigned(cols))
	return binary.AppendUvarint(buf, unsigned(rows))
}

var errBadEvents = errors.New("recordings: a chunk holds events that can't be read")

// decodeEvents reads what appendOutput and appendResize wrote. The output of events shares b's memory.
func decodeEvents(b []byte) ([]Event, error) {
	var events []Event
	next := func() (uint64, bool) {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			return 0, false
		}
		b = b[n:]
		return v, true
	}
	for len(b) > 0 {
		kind := b[0]
		b = b[1:]
		t, ok := next()
		if !ok || t > 1<<53 {
			return nil, errBadEvents
		}
		switch kind {
		case kindOutput:
			n, ok := next()
			if !ok || n > uint64(len(b)) {
				return nil, errBadEvents
			}
			events = append(events, Event{T: int64(t), Output: b[:n:n]})
			b = b[n:]
		case kindResize:
			cols, ok1 := next()
			rows, ok2 := next()
			if !ok1 || !ok2 || cols > 1<<16 || rows > 1<<16 {
				return nil, errBadEvents
			}
			events = append(events, Event{T: int64(t), Cols: int(cols), Rows: int(rows)})
		default:
			return nil, errBadEvents
		}
	}
	return events, nil
}

// dataKeyBytes is the size of the key of a recording: AES-256.
const dataKeyBytes = 32

func newDataKey() []byte {
	key := make([]byte, dataKeyBytes)
	_, _ = rand.Read(key) // never fails
	return key
}

// Compressors are shared, because each takes some hundred kilobytes: a recorder needs one only while it stores a chunk.
var compressors = sync.Pool{New: func() any {
	w, _ := flate.NewWriter(nil, flate.BestSpeed) // the level is valid
	return w
}}

// additionalData binds a sealed chunk to its place: it can't be moved to another organization, recording or position.
func additionalData(tid tenant.ID, id string, seq int) []byte {
	return []byte("procy recording\x00" + string(tid) + "\x00" + id + "\x00" + strconv.Itoa(seq))
}

// seal compresses and encrypts a chunk's events.
func seal(key []byte, tid tenant.ID, id string, seq int, plain []byte) ([]byte, error) {
	var compressed bytes.Buffer
	compressed.Grow(len(plain)/4 + 64)
	w := compressors.Get().(*flate.Writer)
	w.Reset(&compressed)
	_, err := w.Write(plain)
	if err == nil {
		err = w.Close()
	}
	w.Reset(io.Discard) // forget the output buffer
	compressors.Put(w)
	if err != nil {
		return nil, err
	}
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	_, _ = rand.Read(nonce)
	return aead.Seal(nonce, nonce, compressed.Bytes(), additionalData(tid, id, seq)), nil
}

// open reverses seal. A chunk that was changed, moved or sealed with another key is refused.
func open(key []byte, tid tenant.ID, id string, seq int, sealed []byte) ([]byte, error) {
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	if len(sealed) < aead.NonceSize()+aead.Overhead() {
		return nil, errBadChunk
	}
	nonce, data := sealed[:aead.NonceSize()], sealed[aead.NonceSize():]
	compressed, err := aead.Open(nil, nonce, data, additionalData(tid, id, seq))
	if err != nil {
		return nil, errBadChunk
	}
	r := flate.NewReader(bytes.NewReader(compressed))
	defer r.Close()
	// A chunk holds at most ChunkBytes and one event; anything longer isn't one of ours.
	plain, err := io.ReadAll(io.LimitReader(r, ChunkBytes+maxEvent+1))
	if err != nil || len(plain) > ChunkBytes+maxEvent {
		return nil, errBadChunk
	}
	return plain, nil
}

var errBadChunk = errors.New("recordings: a chunk can't be decrypted: it was changed, or belongs elsewhere")

func newAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != dataKeyBytes {
		return nil, fmt.Errorf("recordings: a key of %d bytes, %d expected", len(key), dataKeyBytes)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
