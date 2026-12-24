// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"time"
)

// Frames of a resumable stream, inside one attachment's TLS (PROTOCOL.md, section 10.3).
const (
	frameData  = 0x01 // uint16 length (1..maxPayload), bytes
	frameAck   = 0x02 // uint64 offset read by the application (FIN counted), uint64 limit the sender may send to
	frameFin   = 0x03 // uint64 offset: this direction ends here; the FIN takes one offset
	frameAbort = 0x04 // none: the stream ends now by intent
	frameEnd   = 0x05 // none, device → person only: the device ended the stream cleanly (it has everything)

	maxPayload = 16384 - 3 // a DATA frame fits one TLS record
	ackLen     = 1 + 8 + 8
	finLen     = 1 + 8

	ackEvery   = 64 << 10              // ACK at once after this many bytes were read
	ackDelay   = 20 * time.Millisecond // else this long after the first unacknowledged read
	writeBatch = 64 << 10              // bytes of frames per write to an attachment
)

type frame struct {
	typ        byte
	payload    []byte // DATA; valid until release
	off, limit uint64 // ACK, FIN
	pooled     *[]byte
}

// release gives a DATA frame's buffer back.
func (f *frame) release() {
	if f.pooled != nil {
		chunkPool.Put(f.pooled)
		f.pooled, f.payload = nil, nil
	}
}

// frameReader reads frames; an idle one holds only a small read buffer (payloads use pooled chunks).
type frameReader struct {
	r   *bufio.Reader
	hdr [16]byte
}

func newFrameReader(r io.Reader) *frameReader {
	return &frameReader{r: bufio.NewReaderSize(r, 4<<10)}
}

// next reads one frame. A frame that breaks the protocol is an error wrapping ErrProtocol; any other error is the
// attachment's.
func (fr *frameReader) next() (frame, error) {
	t, err := fr.r.ReadByte()
	if err != nil {
		return frame{}, err
	}
	switch t {
	case frameData:
		if _, err := io.ReadFull(fr.r, fr.hdr[:2]); err != nil {
			return frame{}, err
		}
		n := int(binary.BigEndian.Uint16(fr.hdr[:2]))
		if n == 0 || n > maxPayload {
			return frame{}, fmt.Errorf("%w: DATA of %d bytes", ErrProtocol, n)
		}
		p := chunkPool.Get().(*[]byte)
		if _, err := io.ReadFull(fr.r, (*p)[:n]); err != nil {
			chunkPool.Put(p)
			return frame{}, err
		}
		return frame{typ: t, payload: (*p)[:n], pooled: p}, nil
	case frameAck:
		if _, err := io.ReadFull(fr.r, fr.hdr[:16]); err != nil {
			return frame{}, err
		}
		return frame{typ: t, off: binary.BigEndian.Uint64(fr.hdr[:8]), limit: binary.BigEndian.Uint64(fr.hdr[8:16])}, nil
	case frameFin:
		if _, err := io.ReadFull(fr.r, fr.hdr[:8]); err != nil {
			return frame{}, err
		}
		return frame{typ: t, off: binary.BigEndian.Uint64(fr.hdr[:8])}, nil
	case frameAbort, frameEnd:
		return frame{typ: t}, nil
	}
	return frame{}, fmt.Errorf("%w: frame type %#x", ErrProtocol, t)
}

func appendAck(b []byte, off, limit uint64) []byte {
	b = append(b, frameAck)
	b = binary.BigEndian.AppendUint64(b, off)
	return binary.BigEndian.AppendUint64(b, limit)
}

func appendFin(b []byte, off uint64) []byte {
	return binary.BigEndian.AppendUint64(append(b, frameFin), off)
}

func appendData(b, p []byte) []byte {
	b = binary.BigEndian.AppendUint16(append(b, frameData), uint16(len(p))) // #nosec G115 -- len(p) <= maxPayload
	return append(b, p...)
}
