package recordings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/share/tenant"
)

// ModeCopy is an organization's mode as the mirror keeps it, with when it was chosen (zero: not known).
type ModeCopy struct {
	Mode      Mode
	ChangedAt time.Time
	// DesktopMode is the mode of desktops; "" is off (a copy written before desktops were recorded).
	DesktopMode Mode
}

// ModeMirror keeps a copy of each organization's mode outside the store. When the store can't be read (a damaged
// recordings.db), it still says which organizations require recording: only their terminals are refused then. When the
// store is replaced (moved away, restored from an older backup), it gives the organizations the newer of the two.
type ModeMirror interface {
	// Modes returns the copy. An organization that isn't in it never chose. An error means that the modes can't be
	// known.
	Modes() (map[tenant.ID]ModeCopy, error)
	// SetModes replaces the copy.
	SetModes(map[tenant.ID]ModeCopy) error
}

// FileMirror is a ModeMirror in a JSON file, replaced whole on each change.
type FileMirror struct {
	path string
	// absentIsOff: a missing file means that no organization ever chose (the store was never used).
	absentIsOff bool
	mu          sync.Mutex
}

// NewFileMirror returns the mirror in path. absentIsOff says whether a missing file means that every organization is
// off; otherwise the modes are unknown without it.
func NewFileMirror(path string, absentIsOff bool) *FileMirror {
	return &FileMirror{path: path, absentIsOff: absentIsOff}
}

type mirrorEntry struct {
	Mode        string     `json:"mode"`
	ChangedAt   *time.Time `json:"changed_at,omitempty"`
	DesktopMode string     `json:"desktop_mode,omitempty"`
}

type mirrorFile struct {
	Note    string                    `json:"note"`
	Updated time.Time                 `json:"updated"`
	Modes   map[tenant.ID]mirrorEntry `json:"modes"`
}

func (m *FileMirror) Modes() (map[tenant.ID]ModeCopy, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := os.ReadFile(m.path)
	if errors.Is(err, fs.ErrNotExist) && m.absentIsOff {
		return map[tenant.ID]ModeCopy{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f mirrorFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", m.path, err)
	}
	modes := map[tenant.ID]ModeCopy{}
	for id, e := range f.Modes {
		mode, err := ParseMode(e.Mode)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m.path, err)
		}
		c := ModeCopy{Mode: mode}
		if e.DesktopMode != "" {
			if c.DesktopMode, err = ParseMode(e.DesktopMode); err != nil {
				return nil, fmt.Errorf("%s: %w", m.path, err)
			}
		}
		if e.ChangedAt != nil {
			c.ChangedAt = *e.ChangedAt
		}
		modes[id] = c
	}
	return modes, nil
}

func (m *FileMirror) SetModes(modes map[tenant.ID]ModeCopy) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	f := mirrorFile{Note: "a copy of the recording mode of each organization; the settings are in recordings.db",
		Updated: time.Now().UTC(), Modes: map[tenant.ID]mirrorEntry{}}
	for id, c := range modes {
		e := mirrorEntry{Mode: string(c.Mode)}
		if c.DesktopMode != "" && c.DesktopMode != Off {
			e.DesktopMode = string(c.DesktopMode)
		}
		if !c.ChangedAt.IsZero() {
			at := c.ChangedAt.UTC()
			e.ChangedAt = &at
		}
		f.Modes[id] = e
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(m.path), ".recording-modes-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), m.path)
}

// Problem is implemented by a store that couldn't be opened.
type Problem interface{ Problem() error }

// UnavailableStore is the Store of a server whose recordings database can't be opened: every call fails with why.
// The server still runs; the mirror says which organizations require recording.
type UnavailableStore struct{ err error }

var _ Store = UnavailableStore{}

// NewUnavailableStore returns a store that fails every call with err, as a 503 recordings_unavailable.
func NewUnavailableStore(err error) UnavailableStore {
	return UnavailableStore{errors2.APIError{HTTPStatus: http.StatusServiceUnavailable, ErrCode: "recordings_unavailable",
		Message: "recordings are unavailable on this server: it can't open their database",
		Err:     fmt.Errorf("the recordings database can't be used: %w", err)}}
}

func (u UnavailableStore) Problem() error { return u.err }

func (u UnavailableStore) Setting(context.Context) (Setting, bool, error) {
	return Setting{}, false, u.err
}
func (u UnavailableStore) PutSetting(context.Context, Setting) error           { return u.err }
func (u UnavailableStore) Create(context.Context, Recording) error             { return u.err }
func (u UnavailableStore) Append(context.Context, string, Chunk, Limits) error { return u.err }
func (u UnavailableStore) Touch(context.Context, string) error                 { return u.err }
func (u UnavailableStore) Finish(context.Context, string, string, string, time.Time, int64, []byte) error {
	return u.err
}
func (u UnavailableStore) Get(context.Context, string) (Recording, error) { return Recording{}, u.err }
func (u UnavailableStore) List(context.Context, Filter) ([]Recording, int, error) {
	return nil, 0, u.err
}
func (u UnavailableStore) Values(context.Context, []string) (Values, error) {
	return Values{}, u.err
}
func (u UnavailableStore) Chunks(context.Context, string, int, int) ([]Chunk, error) {
	return nil, u.err
}
func (u UnavailableStore) Tags(context.Context, string) ([]ChunkTag, error)      { return nil, u.err }
func (u UnavailableStore) Times(context.Context, string) ([]ChunkTime, error)    { return nil, u.err }
func (u UnavailableStore) Delete(context.Context, string) error                  { return u.err }
func (u UnavailableStore) Used(context.Context) (int64, error)                   { return 0, u.err }
func (u UnavailableStore) Expire(context.Context, time.Time) (int, error)        { return 0, u.err }
func (u UnavailableStore) Interrupt(context.Context, time.Duration) (int, error) { return 0, u.err }
func (u UnavailableStore) Reconcile(context.Context) (int64, int64, error)       { return 0, 0, u.err }
func (u UnavailableStore) Tenants(context.Context) ([]tenant.ID, error)          { return nil, u.err }
func (u UnavailableStore) DesktopRows(context.Context) ([]DesktopRow, error)     { return nil, u.err }
func (u UnavailableStore) CountBlob(context.Context, string, Part, Limits) error { return u.err }
func (u UnavailableStore) UncountBlob(context.Context, string, int, int64) error { return u.err }
func (u UnavailableStore) StartDelete(context.Context, string) error             { return u.err }
func (u UnavailableStore) DeleteRow(context.Context, string) error               { return u.err }
func (u UnavailableStore) MarkMissing(context.Context, string, int) error        { return u.err }
func (u UnavailableStore) Parts(context.Context, string) ([]Part, error)         { return nil, u.err }
func (u UnavailableStore) FinishDesktop(context.Context, string, string, string, time.Time, int64, []byte) error {
	return u.err
}
func (u UnavailableStore) DesktopUsed(context.Context) (int64, error) { return 0, u.err }
