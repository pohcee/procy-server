package recordings

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v3/mem"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/remotedesktop/canvas"
	"github.com/pohcee/procy-server/share/tenant"
)

// Defaults of DesktopOptions.
const (
	DefaultMaxDesktopSessionBytes      = 1 << 30
	DefaultMaxDesktopOrganizationBytes = 10 << 30
	// DesktopSweepEvery is how often the blobs of desktop recordings are swept (see DesktopBlobs.Sweep). Listing a
	// bucket costs, and nothing is urgent there: orphans wait a day anyway.
	DesktopSweepEvery = 6 * time.Hour
)

// DesktopOptions configure the recording of desktops. Zero values mean the defaults.
type DesktopOptions struct {
	// Limits are on the sealed blobs with BlobOverhead, apart from terminals. SessionOutput is not used.
	Limits Limits
	// Every is the least time between two pictures: 1 s if 0, at least 500 ms.
	Every time.Duration
	// Gate is shared by all recorders of the process: at most cap(Gate) of them draw at once. nil: one core.
	Gate chan struct{}
	// Canvas limits what one canvas may hold; canvas.DefaultLimits if zero.
	Canvas canvas.Limits
	// Memory is what all desktop recordings of the process may take, in bytes: DefaultDesktopMemory if 0.
	Memory int64
}

// DefaultDesktopMemory is a quarter of the machine's memory, at least 256 MiB: three desktops of 1920×1080 take about
// 300 MiB at most, one of 4096×2160 about 335 MiB (DesktopMemoryOf).
func DefaultDesktopMemory() int64 {
	total := int64(2 << 30)
	if v, err := mem.VirtualMemory(); err == nil && v.Total > 0 {
		total = int64(v.Total) //nolint:gosec // G115: memory is less than 8 EiB
	}
	return max(total/4, 256<<20)
}

// desktopPartsMemory is what the parts of one recording take while they are cut and stored: the part that fills, one
// that waits, one being stored and its sealed copy.
const desktopPartsMemory = 4 * (PartBytes + PartBytes>>2)

// DesktopMemoryOf is the most that recording a desktop whose screen is width×height takes, unless it grows.
func DesktopMemoryOf(width, height int) int64 {
	return canvas.DesktopMemory(width, height) + canvas.QueueMemory(canvas.FollowerOptions{}) + desktopPartsMemory
}

func (o *DesktopOptions) defaults() {
	if o.Limits.Session <= 0 {
		o.Limits.Session = DefaultMaxDesktopSessionBytes
	}
	if o.Limits.Organization <= 0 {
		o.Limits.Organization = DefaultMaxDesktopOrganizationBytes
	}
	o.Limits.SessionOutput = 0
	if o.Every <= 0 {
		o.Every = time.Second
	}
	o.Every = max(o.Every, 500*time.Millisecond)
	if o.Gate == nil {
		o.Gate = make(chan struct{}, 1)
	}
	if o.Canvas == (canvas.Limits{}) {
		o.Canvas = canvas.DefaultLimits()
	}
	if o.Memory <= 0 {
		o.Memory = DefaultDesktopMemory()
	}
}

// desktopBlobs is where desktop recordings are kept, once the store passed its check.
type desktopBlobs struct {
	mu    sync.Mutex
	blobs *DesktopBlobs
	// ready says whether blobs can be written now: nil if so.
	ready func() error
}

// ErrNoDesktopStore: the server has no store for desktop recordings, or it doesn't work.
var ErrNoDesktopStore = errors2.APIError{ErrCode: "desktop_store_unavailable", HTTPStatus: http.StatusServiceUnavailable,
	Message: "this server can't read or write the store of desktop recordings now (see its log)"}

// SetDesktopStore sets where desktop recordings are kept; ready says whether it can be used now (nil if so).
func (s *Service) SetDesktopStore(blobs *DesktopBlobs, ready func() error) {
	s.desktop.mu.Lock()
	defer s.desktop.mu.Unlock()
	s.desktop.blobs, s.desktop.ready = blobs, ready
}

// DesktopStoreProblem says why desktop recordings can't be stored or read now, nil if they can.
func (s *Service) DesktopStoreProblem() error {
	s.desktop.mu.Lock()
	b, ready := s.desktop.blobs, s.desktop.ready
	s.desktop.mu.Unlock()
	if b == nil {
		return ErrNoDesktopStore
	}
	if ready != nil {
		return ready()
	}
	return nil
}

// Blobs returns the blobs of desktop recordings, nil without a store.
func (s *Service) Blobs() *DesktopBlobs {
	s.desktop.mu.Lock()
	defer s.desktop.mu.Unlock()
	return s.desktop.blobs
}

// DesktopLimits returns the limits of desktop recordings.
func (s *Service) DesktopLimits() Limits { return s.o.Desktop.Limits }

// DesktopEvery is the least time between two pictures.
func (s *Service) DesktopEvery() time.Duration { return s.o.Desktop.Every }

// DesktopUsed returns the stored bytes of the organization's desktop recordings.
func (s *Service) DesktopUsed(ctx context.Context) (int64, error) { return s.store.DesktopUsed(ctx) }

// Why a desktop must be recorded, and the messages of Unavailable for it.
const (
	whyDesktops        = "This organization records remote desktops"
	whyDesktopApproval = "Your approval is for a recorded remote desktop only"
)

// CheckDesktop returns how a new desktop of the organization is recorded. For Required it returns an *Unavailable if
// recording can't start now, so that nobody signs in for nothing.
func (s *Service) CheckDesktop(ctx context.Context) (Mode, error) {
	st, err := s.Setting(ctx)
	if err != nil {
		s.log.Errorf("reading the recording setting: %v", err)
		if s.Problem() != nil {
			return Required, errNoDatabase(whyDesktops)
		}
		return Required, errCannotRecord(whyDesktops)
	}
	if st.Desktop() != Required {
		return st.Desktop(), nil
	}
	return Required, s.canStartDesktop(ctx, whyDesktops)
}

// CheckDesktopApproval returns an *Unavailable if a recording that an approval of a recorded desktop requires can't
// start now, whatever the organization's mode, so that nobody signs in for nothing.
func (s *Service) CheckDesktopApproval(ctx context.Context) error {
	return s.canStartDesktop(ctx, whyDesktopApproval)
}

func (s *Service) canStartDesktop(ctx context.Context, why string) error {
	switch {
	case s.o.Disabled:
		return &Unavailable{why + ", and this server doesn't record them. Ask the server's administrator."}
	case s.Problem() != nil:
		return errNoDatabase(why)
	case s.DesktopStoreProblem() != nil:
		return &Unavailable{why + ", and this server can't store recordings of desktops now. Ask the server's administrator."}
	case s.vault.IsLocked(ctx):
		return errVaultLocked(why)
	}
	used, err := s.store.DesktopUsed(ctx)
	if err != nil {
		s.log.Errorf("reading what desktop recordings use: %v", err)
		return errCannotRecord(why)
	}
	if used+64<<10 > s.o.Desktop.Limits.Organization { // not even a small part would fit
		return &Unavailable{why + ", and the organization's desktop recordings have used all the storage they may. An " +
			"administrator must delete recordings or shorten how long they are kept."}
	}
	return nil
}

// StartDesktop begins the recording of a desktop; Start.Cols and Rows are the size of its screen as asked. It returns
// an *Unavailable, or another error, if it can't.
func (s *Service) StartDesktop(ctx context.Context, st Start) (*DesktopRecorder, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	why := whyDesktops
	if st.AccessRequestID != "" {
		why = whyDesktopApproval
	}
	if err := s.canStartDesktop(ctx, why); err != nil {
		return nil, err
	}
	o := s.o.Desktop
	reserved := DesktopMemoryOf(st.Cols, st.Rows)
	if !s.memory.Take(reserved) {
		s.log.Infof("recording a desktop of %d×%d: %d of %d MiB of memory for recordings in use", st.Cols, st.Rows,
			s.memory.Used()>>20, s.memory.Limit()>>20)
		return nil, &Unavailable{why + ", and this server records as many desktops now as its memory allows. Try " +
			"again later."}
	}
	started := false
	defer func() {
		if !started {
			s.memory.Give(reserved)
		}
	}()
	key := newDataKey()
	wrapped, err := s.vault.Encrypt(ctx, key)
	if err != nil {
		if s.vault.IsLocked(ctx) {
			return nil, errVaultLocked(why)
		}
		return nil, err
	}
	now := s.o.Now()
	rec := Recording{
		ID: newID(), SessionID: st.SessionID, ClientID: st.ClientID, ClientName: st.ClientName, Username: st.Username,
		Login: st.Login, Kind: KindDesktop, Host: st.Host, Port: st.Port, Cols: st.Cols, Rows: st.Rows,
		StartedAt: now.UTC().Truncate(time.Millisecond), SeenAt: now.UTC(), State: StateRecording, Required: st.Required,
		DataKey: wrapped, AccessRequestID: st.AccessRequestID, PictureEveryMs: int(o.Every.Milliseconds()),
	}
	if err := s.store.Create(ctx, rec); err != nil {
		return nil, err
	}
	r := &DesktopRecorder{
		s: s, ctx: tenant.WithID(context.Background(), tid), tid: tid, rec: rec, key: key, blobs: s.Blobs(),
		limits: o.Limits, every: o.Every, stored: now,
		stop: make(chan struct{}), loopDone: make(chan struct{}), failed: make(chan struct{}), done: make(chan struct{}),
		parts: make(chan desktopPart, 1), stored0: make(chan struct{}),
	}
	wait := desktopMaxWait
	if !st.Required {
		wait = desktopMaxWaitOptional
	}
	r.f = canvas.Follow(canvas.FollowerOptions{Limits: o.Canvas, Every: o.Every, Gate: o.Gate, Write: r.write, MaxWait: wait,
		HoldBack: st.Required, Budget: s.memory, Reserved: reserved, Overhead: desktopPartsMemory})
	started = true
	r.metered = s.o.Meter.Recording(tid, KindDesktop)
	go r.loop()
	go r.storeParts()
	return r, nil
}

// DesktopMemory is the memory desktop recordings take now, and may take (DesktopOptions.Memory).
func (s *Service) DesktopMemory() (used, limit int64) { return s.memory.Used(), s.memory.Limit() }

// WaitDesktops waits until the desktop recordings that were closed are stored and sealed, or ctx ends: for a server
// that stops, after its sessions were closed.
func (s *Service) WaitDesktops(ctx context.Context) error {
	s.closingMu.Lock()
	done := s.closed
	if s.closing == 0 {
		done = nil
	}
	s.closingMu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// closeStarts counts a desktop recording that is closed and not sealed yet; closeEnds, one that is sealed.
func (s *Service) closeStarts() {
	s.closingMu.Lock()
	defer s.closingMu.Unlock()
	if s.closing == 0 {
		s.closed = make(chan struct{})
	}
	s.closing++
}

func (s *Service) closeEnds() {
	s.closingMu.Lock()
	defer s.closingMu.Unlock()
	s.closing--
	if s.closing == 0 {
		close(s.closed)
	}
}

// DesktopParts returns where each part of a desktop recording starts, for seeking.
func (s *Service) DesktopParts(ctx context.Context, id string) ([]Part, error) {
	if _, err := s.store.Get(ctx, id); err != nil {
		return nil, err
	}
	parts, err := s.store.Parts(ctx, id)
	if parts == nil {
		parts = []Part{}
	}
	return parts, err
}

// verifyDesktop sets rec.Integrity by its seal and the tags of its parts.
func (s *Service) verifyDesktop(ctx context.Context, tid tenant.ID, rec Recording) (Recording, error) {
	if rec.DesktopSeal == nil {
		rec.Integrity = IntegrityUnsealed
		return rec, nil
	}
	if s.vault.IsLocked(ctx) {
		return Recording{}, ErrVaultLocked
	}
	key, err := s.vault.Decrypt(ctx, rec.DataKey)
	if err != nil {
		rec.Integrity = IntegrityChanged
		return rec, nil
	}
	parts, err := s.store.Parts(ctx, rec.ID)
	if err != nil {
		return Recording{}, err
	}
	rec.Integrity = IntegrityChanged
	if verifyRecording(key, tid, desktopSealed(rec), partTags(parts)) {
		rec.Integrity = IntegrityVerified
	}
	return rec, nil
}

// Errors of replaying.
var (
	ErrTerminalRecording = errors2.APIError{ErrCode: "terminal_recording", HTTPStatus: http.StatusConflict,
		Message: "this is a terminal's recording: replay it with /events"}
	ErrDesktopRecording = errors2.APIError{ErrCode: "desktop_recording", HTTPStatus: http.StatusConflict,
		Message: "this is a remote desktop's recording: replay it with /pictures"}
)

// PicturesPage is a page of a desktop recording (GET /recordings/{id}/pictures).
type PicturesPage struct {
	Version int       `json:"version"`
	Events  []Picture `json:"events"`
	Next    int       `json:"next"`
	Done    bool      `json:"done"`
	Gaps    []Gap     `json:"gaps"`
}

// Picture is an event of a desktop recording, as the API gives it.
type Picture struct {
	T   int64  `json:"t"`
	K   string `json:"k"`
	X   int    `json:"x"`
	Y   int    `json:"y"`
	W   int    `json:"w,omitempty"`
	H   int    `json:"h,omitempty"`
	Img []byte `json:"img,omitempty"`
}

// Gap is a stretch of a recording that can't be replayed.
type Gap struct {
	FromPart int    `json:"from_part"`
	ToPart   int    `json:"to_part"`
	FromT    int64  `json:"from_t"`
	ToT      int64  `json:"to_t"`
	Reason   string `json:"reason"`
}

// Reasons of a Gap.
const (
	GapMissing  = "missing"
	GapChanged  = "changed"
	GapAfterGap = "after_gap"
	// GapUnreadable: the part is as the server stored it (its tag is right), but it isn't a valid recording: a fault
	// of the server that wrote it, not a change.
	GapUnreadable = "unreadable"
)

// PicturesPageBytes is about the most image data a page holds (before base64), so that the page stays near 4 MB. A
// page always holds at least one part.
const PicturesPageBytes = 3 << 20

var kindNames = map[canvas.Kind]string{canvas.KindScreen: "screen", canvas.KindTiles: "tiles",
	canvas.KindPointer: "pointer", canvas.KindPlace: "place"}

// Pictures returns a page of a desktop recording from part from on or, with at >= 0, from the last part that starts
// with a whole picture at or before at milliseconds. Each part is read from the store, checked against its tag, opened
// with the recording's key and checked as the format says; a part that fails is named in Gaps, and the page goes on at
// the next part with a whole picture.
func (s *Service) Pictures(ctx context.Context, id string, from int, at int64) (PicturesPage, error) {
	rec, err := s.store.Get(ctx, id)
	if err != nil {
		return PicturesPage{}, err
	}
	if !rec.IsDesktop() {
		return PicturesPage{}, ErrTerminalRecording
	}
	blobs := s.Blobs()
	if blobs == nil {
		return PicturesPage{}, ErrNoDesktopStore
	}
	parts, err := s.store.Parts(ctx, id)
	if err != nil {
		return PicturesPage{}, err
	}
	if at >= 0 {
		from = 0
		for _, p := range parts {
			if p.AtMs > at {
				break
			}
			if p.Screen {
				from = p.Seq
			}
		}
	}
	page := PicturesPage{Version: canvas.Version, Events: []Picture{}, Gaps: []Gap{}, Next: max(from, 0)}
	if page.Next >= len(parts) {
		page.Next, page.Done = len(parts), true
		return page, nil
	}
	if s.vault.IsLocked(ctx) {
		return PicturesPage{}, ErrVaultLocked
	}
	key, err := s.vault.Decrypt(ctx, rec.DataKey)
	if err != nil {
		return PicturesPage{}, fmt.Errorf("recording %s: its key: %w", id, err)
	}
	size := 0
	i := page.Next
	for i < len(parts) && (i == page.Next || size < PicturesPageBytes) {
		p := parts[i]
		if p.Seq != i {
			return PicturesPage{}, fmt.Errorf("recording %s: part %d is not in its list", id, i)
		}
		events, n, err := s.readPart(ctx, blobs, key, id, p)
		if err != nil {
			reason := GapChanged
			switch {
			case errors.Is(err, ErrBlobMissing):
				reason = GapMissing
			case errors.Is(err, ErrBlobChanged):
			case errors.Is(err, canvas.ErrFormat):
				reason = GapUnreadable
			default: // the store doesn't answer: nothing is named that may be there
				s.log.Errorf("recording %s: reading part %d: %v", id, i, err)
				return PicturesPage{}, ErrNoDesktopStore
			}
			// up to the next whole picture: what is between can't be drawn without this part
			j := i + 1
			for j < len(parts) && !parts[j].Screen {
				j++
			}
			to := p.EndMs
			if j < len(parts) {
				to = parts[j].AtMs
			}
			page.Gaps = append(page.Gaps, Gap{FromPart: i, ToPart: i, FromT: p.AtMs, ToT: to, Reason: reason})
			if j > i+1 {
				page.Gaps = append(page.Gaps, Gap{FromPart: i + 1, ToPart: j - 1, FromT: parts[i+1].AtMs, ToT: to, Reason: GapAfterGap})
			}
			i = j
			continue
		}
		page.Events = append(page.Events, events...)
		size += n
		i++
	}
	page.Next = i
	page.Done = i >= len(parts)
	return page, nil
}

// readPart returns the events of a part, and the bytes of its images.
func (s *Service) readPart(ctx context.Context, blobs *DesktopBlobs, key []byte, id string, p Part) ([]Picture, int, error) {
	plain, err := blobs.ReadTagged(ctx, key, id, p.Seq, p.Tag)
	if err != nil {
		return nil, 0, err
	}
	r := bytes.NewReader(plain)
	if _, err := canvas.NewDecoder(io.LimitReader(r, 4)); err != nil { // the part's own header
		return nil, 0, err
	}
	d, err := canvas.ContinueDecoder(r, canvas.Version, p.Width, p.Height)
	if err != nil {
		return nil, 0, err
	}
	var out []Picture
	size := 0
	for {
		e, err := d.Next()
		if err == io.EOF {
			return out, size, nil
		}
		if err != nil {
			return nil, 0, err
		}
		pic := Picture{T: e.At.Milliseconds(), K: kindNames[e.Kind], X: e.X, Y: e.Y}
		if e.Kind == canvas.KindScreen || e.Kind == canvas.KindTiles {
			pic.W, pic.H = e.Width, e.Height
		}
		if e.Image != nil {
			pic.Img = bytes.Clone(e.Image)
			size += len(e.Image)
		}
		out = append(out, pic)
	}
}

// deleteDesktop deletes a desktop recording that has ended: its blobs first. It returns ErrDeleting if the row is
// marked but its blobs couldn't all be deleted now (the sweeper finishes).
func (s *Service) deleteDesktop(ctx context.Context, id string) error {
	blobs := s.Blobs()
	if blobs == nil {
		if err := s.store.StartDelete(ctx, id); err != nil {
			return err
		}
		return ErrDeleting
	}
	err := blobs.Delete(ctx, id)
	if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrInProgress) {
		s.log.Errorf("deleting recording %s: %v (finished by the sweeper)", id, err)
		return ErrDeleting
	}
	return err
}

// ErrDeleting: a desktop recording is marked as being deleted, but its blobs couldn't all be deleted now.
var ErrDeleting = errors.New("recordings: the recording is being deleted")

// finishDeletions deletes the blobs and rows of the organization's desktop recordings marked as being deleted.
func (s *Service) finishDeletions(ctx context.Context) error {
	blobs := s.Blobs()
	if blobs == nil || s.DesktopStoreProblem() != nil {
		return nil // a server with a store does it
	}
	_, err := blobs.FinishDeletions(ctx)
	return err
}

// SweepDesktops sweeps the store of desktop recordings (see DesktopBlobs.Sweep).
func (s *Service) SweepDesktops(ctx context.Context) (SweepResult, error) {
	blobs := s.Blobs()
	if blobs == nil || s.DesktopStoreProblem() != nil {
		return SweepResult{}, nil
	}
	return blobs.Sweep(ctx)
}

// DeleteOrganizationDesktops deletes the blobs of every desktop recording of an organization, before its rows go.
func (s *Service) DeleteOrganizationDesktops(ctx context.Context, tid tenant.ID) (int, error) {
	blobs := s.Blobs()
	if blobs == nil {
		return 0, nil
	}
	return blobs.DeleteOrganization(ctx, tid)
}

// Store returns the service's store.
func (s *Service) Store() Store { return s.store }
