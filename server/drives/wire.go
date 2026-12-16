package drives

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

// Types of frames. Each is a type, the id of a request and a payload.
const (
	frameMessage = 1 // a request, or its answer (JSON)
	frameData    = 2
	frameEnd     = 3 // of the data of a put
	frameCredit  = 4
	frameCancel  = 5
	headerBytes  = 5
)

// What a drive may have under way.
const (
	Protocol = 1

	maxData     = 256 << 10
	maxRequest  = 32 << 10 // of JSON
	maxRequests = 32
	readWindow  = 4 << 20   // the credit a read starts with
	writeStart  = 256 << 10 // the credit a put starts with
	writeWindow = 4 << 20   // the most it gets
	// readMemory and writeMemory are for all requests together. A put has its first credit without asking, so the
	// computer can use up maxRequests*writeStart on top of writeMemory.
	readMemory  = 12 << 20
	writeMemory = 8 << 20

	// MaxFrame is the largest frame that a computer may send.
	MaxFrame = maxData + headerBytes
	maxPath  = 4 << 10
)

// Limits are what the computer is told about them.
type Limits struct {
	Protocol    int `json:"protocol"`
	ReadWindow  int `json:"read_window"`
	WriteStart  int `json:"write_start"`
	MaxData     int `json:"max_data"`
	MaxRequests int `json:"max_requests"`
}

// TheLimits returns the limits of this server.
func TheLimits() Limits {
	return Limits{Protocol: Protocol, ReadWindow: readWindow, WriteStart: writeStart, MaxData: maxData, MaxRequests: maxRequests}
}

func frame(kind byte, id uint32, payload []byte) []byte {
	b := make([]byte, headerBytes, headerBytes+len(payload))
	putHeader(b, kind, id)
	return append(b, payload...)
}

func putHeader(b []byte, kind byte, id uint32) {
	b[0] = kind
	binary.BigEndian.PutUint32(b[1:], id)
}

func creditFrame(id uint32, n int) []byte {
	return frame(frameCredit, id, binary.BigEndian.AppendUint32(nil, uint32(n))) //nolint:gosec // G115: at most writeWindow
}

type request struct {
	Op      string  `json:"op"`
	Path    string  `json:"path"`
	To      string  `json:"to"`
	Replace bool    `json:"replace"`
	Offset  int64   `json:"offset"`
	Length  int64   `json:"length"`
	Size    int64   `json:"size"`
	MTime   int64   `json:"mtime"`
	Expect  *Expect `json:"expect"`
}

type answer struct {
	Entry *Entry `json:"entry,omitempty"`
	Total *int64 `json:"total,omitempty"`
	Free  *int64 `json:"free,omitempty"`
	Error *Error `json:"error,omitempty"`
}

// CheckPath refuses a path that isn't relative, with slashes and in its shortest form.
func CheckPath(p string) error {
	if p == "" {
		return nil
	}
	if len(p) > maxPath || !utf8.ValidString(p) || strings.ContainsRune(p, 0) {
		return errBadPath
	}
	for part := range strings.SplitSeq(p, "/") {
		if part == "" || part == "." || part == ".." {
			return errBadPath
		}
	}
	return nil
}

var (
	errBadPath  = &Error{CodeBadRequest, "The path isn't valid."}
	errReadOnly = &Error{CodeReadOnly, "This drive is read only."}
	errChanged  = &Error{CodeChanged, "The file was changed on the device meanwhile."}
	errCanceled = &Error{CodeCanceled, "The request was canceled."}
	errRoot     = &Error{CodeDenied, "The drive itself can't be changed."}
)

func (r *request) check(readOnly bool) error {
	if err := CheckPath(r.Path); err != nil {
		return err
	}
	if err := CheckPath(r.To); err != nil {
		return err
	}
	switch r.Op {
	case "list", "stat", "space":
		return nil
	case "read":
		if r.Offset < 0 || r.Length < 0 {
			return &Error{CodeBadRequest, "The part of the file isn't valid."}
		}
		return nil
	case "put", "mkdir", "rmdir", "remove", "rename", "set_time":
	default:
		return &Error{CodeUnsupported, "This server doesn't know the request."}
	}
	switch {
	case readOnly:
		return errReadOnly
	case r.Path == "" || r.Op == "rename" && r.To == "":
		return errRoot
	case r.Size < 0:
		return &Error{CodeBadRequest, "The size isn't valid."}
	}
	return nil
}

func encode(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil { // only strings, numbers and booleans: can't happen
		return []byte(`{"error":{"code":"failed","message":""}}`)
	}
	return b
}

// listFrames calls send with JSON arrays of entries that fit into a frame.
func listFrames(entries []Entry, send func([]byte) error) error {
	var b []byte
	flush := func() error {
		if b == nil {
			return nil
		}
		err := send(append(b, ']'))
		b = nil
		return err
	}
	for i := range entries {
		if !utf8.ValidString(entries[i].Name) {
			continue // JSON would change the name, and then there is no such file
		}
		e := encode(entries[i])
		if len(b)+len(e)+2 > maxData {
			if err := flush(); err != nil {
				return err
			}
		}
		sep := byte(',')
		if b == nil {
			sep = '['
		}
		b = append(append(b, sep), e...)
	}
	return flush()
}

var errProtocol = errors.New("the computer doesn't keep to the protocol")
