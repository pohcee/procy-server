// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
)

// encodeMessage is v as a big-endian uint16 length and JSON.
func encodeMessage(v any) ([]byte, error) {
	j, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(j) > MaxMessage {
		return nil, fmt.Errorf("message of %d bytes, more than %d", len(j), MaxMessage)
	}
	return append(binary.BigEndian.AppendUint16(make([]byte, 0, 2+len(j)), uint16(len(j))), j...), nil // #nosec G115 -- len(j) <= MaxMessage
}

func writeMessage(w io.Writer, v any) error {
	b, err := encodeMessage(v)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

// errBadMessage is a message that arrived but can't be read.
type errBadMessage struct{ error }

// readMessage reads exactly one message and nothing after it.
func readMessage(r io.Reader, v any) error {
	var n [2]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return err
	}
	l := binary.BigEndian.Uint16(n[:])
	if l > MaxMessage {
		return errBadMessage{fmt.Errorf("message of %d bytes, more than %d", l, MaxMessage)}
	}
	b := make([]byte, l)
	if _, err := io.ReadFull(r, b); err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return errBadMessage{err}
	}
	return nil
}
