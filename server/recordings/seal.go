package recordings

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/pohcee/procy-server/share/tenant"
)

// A finished recording is sealed: what it was (who, which device, when, how it ended, how many chunks and bytes) and a
// hash chained over the tags of its chunks are encrypted with its own key and stored with it. A recording whose row or
// chunks were changed, or lost chunks, through the database alone no longer matches its seal. Somebody who controls the
// server, and so the vault key, can make a new seal: the seal doesn't stop them.

// chainNext adds a stored chunk (its seq and authentication tag) to the chain h; nil h starts one.
func chainNext(h []byte, seq int, tag []byte) []byte {
	sum := sha256.New()
	if h == nil {
		sum.Write([]byte("procy recording chain v1"))
	} else {
		sum.Write(h)
	}
	sum.Write(binary.BigEndian.AppendUint64(nil, unsigned(seq)))
	sum.Write(tag)
	return sum.Sum(nil)
}

// sealedRecording is what a seal holds.
type sealedRecording struct {
	V          int    `json:"v"`
	Tenant     string `json:"tenant"`
	ID         string `json:"id"`
	SessionID  string `json:"session_id"`
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	Username   string `json:"username"`
	Login      string `json:"login"`
	Kind       string `json:"kind"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Cols       int    `json:"cols"`
	Rows       int    `json:"rows"`
	Required   bool   `json:"required"`
	// AccessRequestID is left out when empty, so that the seals of recordings without one, made before it existed,
	// still match.
	AccessRequestID string `json:"access_request_id,omitempty"`
	StartedAt       int64  `json:"started_at"`
	EndedAt         int64  `json:"ended_at"`
	State           string `json:"state"`
	EndReason       string `json:"end_reason"`
	DurationMs      int64  `json:"duration_ms"`
	Chunks          int    `json:"chunks"`
	OutputBytes     int64  `json:"output_bytes"`
	StoredBytes     int64  `json:"stored_bytes"`
	Chain           string `json:"chain"`
}

func describe(tid tenant.ID, r Recording, chain []byte) ([]byte, error) {
	if r.EndedAt == nil {
		return nil, errors.New("recordings: only an ended recording is sealed")
	}
	return json.Marshal(sealedRecording{
		V: 1, Tenant: string(tid), ID: r.ID, SessionID: r.SessionID, ClientID: r.ClientID, ClientName: r.ClientName,
		Username: r.Username, Login: r.Login, Kind: r.Kind, Host: r.Host, Port: r.Port, Cols: r.Cols, Rows: r.Rows,
		Required: r.Required, AccessRequestID: r.AccessRequestID, StartedAt: r.StartedAt.UnixMilli(), EndedAt: r.EndedAt.UnixMilli(), State: r.State,
		EndReason: r.EndReason, DurationMs: r.DurationMs, Chunks: r.Chunks, OutputBytes: r.OutputBytes,
		StoredBytes: r.StoredBytes, Chain: hex.EncodeToString(chain),
	})
}

func sealData(tid tenant.ID, id string) []byte {
	return []byte("procy recording seal\x00" + string(tid) + "\x00" + id)
}

// sealRecording returns the seal of an ended recording r, whose chunks make chain.
func sealRecording(key []byte, tid tenant.ID, r Recording, chain []byte) ([]byte, error) {
	plain, err := describe(tid, r, chain)
	if err != nil {
		return nil, err
	}
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	_, _ = rand.Read(nonce)
	return aead.Seal(nonce, nonce, plain, sealData(tid, r.ID)), nil
}

// verifyRecording is true if r and the tags of its chunks match its seal.
func verifyRecording(key []byte, tid tenant.ID, r Recording, tags []ChunkTag) bool {
	aead, err := newAEAD(key)
	if err != nil || len(r.Seal) < aead.NonceSize()+aead.Overhead() {
		return false
	}
	nonce, data := r.Seal[:aead.NonceSize()], r.Seal[aead.NonceSize():]
	sealed, err := aead.Open(nil, nonce, data, sealData(tid, r.ID))
	if err != nil {
		return false
	}
	var chain []byte
	for i, t := range tags {
		if t.Seq != i {
			return false
		}
		chain = chainNext(chain, t.Seq, t.Tag)
	}
	now, err := describe(tid, r, chain)
	return err == nil && bytes.Equal(now, sealed)
}
