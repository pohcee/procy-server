package recordings

import (
	"context"
	"time"
)

// A desktop recording is a row of session_recordings of KindDesktop. Its pictures (format of
// server/remotedesktop/canvas) are kept in parts, each a blob outside the database (see DesktopBlobs), and listed in
// desktop_recording_parts with their times and authentication tags: the seal chains those tags, so a recording is
// verified without reading its blobs, and each blob is checked against its tag when it is replayed.
//
// Each part starts with the format's header and holds whole frames. A part that starts with a whole picture (Screen)
// can be replayed on its own; the others need the size of the screen before them (Width, Height).
//
// A desktop row keeps chunks, stored_bytes and seal at zero, so that a server of 0.36 counts nothing of it in the
// terminals' usage, replays nothing, and reads it as unsealed. Its sizes are in blobs and desktop_bytes, its seal in
// desktop_seal.

// Part is a stored part of a desktop recording.
type Part struct {
	Seq   int   `json:"seq" db:"seq"`
	AtMs  int64 `json:"t" db:"at_ms"`      // of its first event, since the start
	EndMs int64 `json:"end_t" db:"end_ms"` // of its last event
	// Screen: it starts with a whole picture.
	Screen bool `json:"screen" db:"screen"`
	// Width and Height of the screen at its start; 0 before the first whole picture.
	Width       int    `json:"-" db:"width"`
	Height      int    `json:"-" db:"height"`
	PlainBytes  int    `json:"-" db:"plain_bytes"`
	StoredBytes int64  `json:"-" db:"stored_bytes"` // sealed, with BlobOverhead
	Tag         []byte `json:"-" db:"tag"`
}

// DesktopStore keeps the rows of desktop recordings (see Store).
type DesktopStore interface {
	DesktopRows
	// Parts returns the parts of a recording, in order.
	Parts(ctx context.Context, id string) ([]Part, error)
	// FinishDesktop ends a desktop recording that is being recorded or interrupted, with its seal.
	FinishDesktop(ctx context.Context, id, state, reason string, endedAt time.Time, durationMs int64, seal []byte) error
	// DesktopUsed is the stored bytes of all desktop recordings of the organization (with BlobOverhead per blob).
	DesktopUsed(ctx context.Context) (int64, error)
}

// desktopRecording returns r as the seal describes it: its parts as chunks.
func desktopSealed(r Recording) Recording {
	r.Chunks, r.StoredBytes, r.Seal = r.Blobs, r.DesktopBytes, r.DesktopSeal
	return r
}

// partTags returns the tags of parts for the seal's chain.
func partTags(parts []Part) []ChunkTag {
	tags := make([]ChunkTag, len(parts))
	for i, p := range parts {
		tags[i] = ChunkTag{Seq: p.Seq, Tag: p.Tag}
	}
	return tags
}
