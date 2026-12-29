package recordings

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/server/remotedesktop/canvas"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// Defaults of Options.
const (
	DefaultMaxSessionBytes      = 50 << 20
	DefaultMaxOrganizationBytes = 1 << 30
	DefaultMaxSessionOutput     = 1 << 30
	DefaultMaxRetentionDays     = 3650
	DefaultRetentionDays        = 90
	// SweepEvery is how often the sweeper looks for interrupted and expired recordings.
	SweepEvery = time.Hour
)

// A page of events holds at least one chunk, and more while it holds at most pageOutput of output and pageEvents
// events.
const (
	pageChunks = 16
	pageOutput = MaxChunkOutput
	pageEvents = 20000
)

// Vault is what the service needs of the vault (*vault.Manager). Both fail when it is locked or not set up.
type Vault interface {
	Encrypt(ctx context.Context, plain []byte) (string, error)
	Decrypt(ctx context.Context, encoded string) ([]byte, error)
	IsLocked(ctx context.Context) bool
}

// Options of a Service. Values that are zero or less mean the default.
type Options struct {
	Limits               Limits
	MaxRetentionDays     int
	DefaultRetentionDays int
	// MinRetentionDays is the shortest retention an organization may choose; zero: one day.
	MinRetentionDays int
	// Disabled: this server records nothing. Organizations that require recording get no terminals here.
	Disabled bool
	// Mirror keeps a copy of the modes for when the store can't be read; nil: none (Postgres).
	Mirror ModeMirror
	Log    *logger.Logger
	Now    func() time.Time
	// Expired is told how many recordings of the organization of ctx the sweeper deleted; nil: nobody.
	Expired func(ctx context.Context, n int)
	// Meter counts the time recorded (usage metering); nil: off.
	Meter *metering.Meter
	// Restored is told that the organization of ctx got its mode back from the mirror (from what the store said;
	// "" when it had no setting); nil: nobody.
	Restored func(ctx context.Context, from, to Mode)
	// Desktop configures the recording of desktops.
	Desktop DesktopOptions
}

// Service manages settings and recordings. Who asks is the caller's to check.
type Service struct {
	store    Store
	vault    Vault
	o        Options
	log      *logger.Logger
	mirrorMu sync.Mutex
	// mirrorErr is why the last write of the mirror failed; nil when it is up to date.
	mirrorErr error
	// modes caches each organization's mode and end_unrecorded_before for EndUnrecordedBefore.
	modesMu sync.Mutex
	modes   map[tenant.ID]cachedMode
	desktop desktopBlobs
	// closing counts desktop recordings that are closed and not sealed yet (WaitDesktops); closed is closed when it
	// falls to 0. Not a WaitGroup: a desktop may be closed while WaitDesktops waits.
	closingMu sync.Mutex
	closing   int
	closed    chan struct{}
	// memory is what desktop recordings may take (DesktopOptions.Memory).
	memory *canvas.Budget
}

type cachedMode struct {
	mode, desktop Mode
	read          time.Time
}

// NewService returns a service that keeps recordings in store, their keys encrypted with v.
func NewService(store Store, v Vault, o Options) *Service {
	if o.Limits.Session <= 0 {
		o.Limits.Session = DefaultMaxSessionBytes
	}
	if o.Limits.Organization <= 0 {
		o.Limits.Organization = DefaultMaxOrganizationBytes
	}
	if o.Limits.SessionOutput <= 0 {
		o.Limits.SessionOutput = DefaultMaxSessionOutput
	}
	if o.MaxRetentionDays <= 0 {
		o.MaxRetentionDays = DefaultMaxRetentionDays
	}
	if o.DefaultRetentionDays <= 0 {
		o.DefaultRetentionDays = DefaultRetentionDays
	}
	o.MinRetentionDays = min(max(o.MinRetentionDays, 1), o.MaxRetentionDays)
	o.DefaultRetentionDays = min(max(o.DefaultRetentionDays, o.MinRetentionDays), o.MaxRetentionDays)
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Expired == nil {
		o.Expired = func(context.Context, int) {}
	}
	if o.Restored == nil {
		o.Restored = func(context.Context, Mode, Mode) {}
	}
	if o.Log == nil {
		o.Log = logger.NewLogger("", logger.LogOutput{}, logger.LogLevelError)
	}
	o.Desktop.defaults()
	memory := canvas.NewBudget(o.Desktop.Memory)
	return &Service{store: store, vault: v, o: o, log: o.Log.Fork("recordings"), modes: map[tenant.ID]cachedMode{},
		memory: memory}
}

// Limits returns the limits on stored bytes.
func (s *Service) Limits() Limits { return s.o.Limits }

// MaxRetentionDays is the longest retention an organization may choose.
func (s *Service) MaxRetentionDays() int { return s.o.MaxRetentionDays }

// MinRetentionDays is the shortest retention an organization may choose.
func (s *Service) MinRetentionDays() int { return s.o.MinRetentionDays }

// Disabled is true if this server records nothing.
func (s *Service) Disabled() bool { return s.o.Disabled }

// Now is the service's clock.
func (s *Service) Now() time.Time { return s.o.Now() }

// Problem says why the store can't be used, nil if it can.
func (s *Service) Problem() error {
	if p, ok := s.store.(Problem); ok {
		return p.Problem()
	}
	return nil
}

// Setting returns the organization's setting, or the default one: off. When the store can't be read, the mode comes
// from the mirror; without one that answers, the setting is unknown (an error).
func (s *Service) Setting(ctx context.Context) (Setting, error) {
	st, found, err := s.store.Setting(ctx)
	if err != nil {
		return s.mirrored(ctx, err)
	}
	if !found {
		return Setting{Mode: Off, RetentionDays: s.o.DefaultRetentionDays}, nil
	}
	// the server's limits may have changed
	st.RetentionDays = min(max(st.RetentionDays, s.o.MinRetentionDays), s.o.MaxRetentionDays)
	st.PreviousRetentionDays = min(st.PreviousRetentionDays, s.o.MaxRetentionDays)
	return st, nil
}

// mirrored returns the setting by the mirror, for when the store failed with err.
func (s *Service) mirrored(ctx context.Context, err error) (Setting, error) {
	tid, terr := tenant.FromContext(ctx)
	if s.o.Mirror == nil || terr != nil {
		return Setting{}, err
	}
	modes, merr := s.o.Mirror.Modes()
	if merr != nil {
		return Setting{}, fmt.Errorf("%w; and its copy: %w", err, merr)
	}
	c, ok := modes[tid]
	if !ok {
		c.Mode = Off
	}
	return Setting{Mode: c.Mode, RetentionDays: s.o.DefaultRetentionDays, DesktopMode: c.DesktopMode}, nil
}

// strictness orders the modes: Required is the strictest.
func strictness(m Mode) int {
	switch m {
	case Required:
		return 2
	case On:
		return 1
	}
	return 0
}

// SyncMirror makes the store and the mirror agree, then writes the mirror. For each organization the newer of the two
// wins, by the time its mode was chosen; on a tie, or without a time, the stricter mode wins. So a recordings.db that
// was moved away, or restored from an older backup, doesn't turn Required off, and a change an administrator made after
// the backup isn't undone either. A mode the mirror gives back is logged loudly and told to Options.Restored.
//
// A clock that went back can't make a weaker mode win: PutSetting never gives a setting a time before the one it
// replaces, in the store or in the mirror.
func (s *Service) SyncMirror(ctx context.Context) error {
	if s.o.Mirror == nil || s.Problem() != nil {
		return nil
	}
	s.mirrorMu.Lock()
	defer s.mirrorMu.Unlock()
	err := s.syncLocked(ctx)
	s.mirrorErr = err
	return err
}

func (s *Service) syncLocked(ctx context.Context) error {
	copies, err := s.o.Mirror.Modes()
	if err != nil {
		copies = nil // none yet, or one that can't be read: the store's modes are written again
	}
	tenants, err := s.store.Tenants(ctx)
	if err != nil {
		return err
	}
	all := map[tenant.ID]bool{}
	for _, tid := range tenants {
		all[tid] = true
	}
	for tid := range copies {
		all[tid] = true
	}
	out := map[tenant.ID]ModeCopy{}
	for tid := range all {
		tctx := tenant.WithID(ctx, tid)
		st, found, err := s.store.Setting(tctx)
		if err != nil {
			return err
		}
		c, inCopy := copies[tid]
		if inCopy && copyWins(c, st, found) {
			from := Mode("")
			restored := Setting{Mode: c.Mode, RetentionDays: s.o.DefaultRetentionDays, UpdatedAt: c.ChangedAt, UpdatedBy: "_system"}
			restored.DesktopMode = c.DesktopMode
			if found {
				from = st.Mode
				restored = st
				restored.Mode, restored.UpdatedAt, restored.UpdatedBy = c.Mode, c.ChangedAt, "_system"
				restored.DesktopMode = c.DesktopMode
			}
			if restored.UpdatedAt.IsZero() {
				restored.UpdatedAt = s.o.Now().UTC().Truncate(time.Millisecond)
				if found && !restored.UpdatedAt.After(st.UpdatedAt) {
					restored.UpdatedAt = st.UpdatedAt.Add(time.Millisecond)
				}
			}
			if err := s.store.PutSetting(tctx, restored); err != nil {
				return err
			}
			s.forget(tid)
			if from == "" {
				s.log.Errorf("%s: RECORDING MODE RESTORED: the recordings database has no setting for this organization; "+
					"it is %s again, by the copy next to it (chosen %s)", tid, c.Mode, describeTime(c.ChangedAt))
			} else {
				s.log.Errorf("%s: RECORDING MODE RESTORED: the recordings database said %s (chosen %s), the copy next to it "+
					"%s (chosen %s): it is %s again", tid, from, describeTime(st.UpdatedAt), c.Mode, describeTime(c.ChangedAt), c.Mode)
			}
			s.o.Restored(tctx, from, c.Mode)
			st, found = restored, true
		}
		if found {
			out[tid] = ModeCopy{Mode: st.Mode, ChangedAt: st.UpdatedAt, DesktopMode: st.Desktop()}
		}
	}
	return s.o.Mirror.SetModes(out)
}

func describeTime(t time.Time) string {
	if t.IsZero() {
		return "at an unknown time"
	}
	return t.UTC().Format(time.RFC3339)
}

// copyWins is true if the mirror's c is to replace the store's st (found: the store has one).
func copyWins(c ModeCopy, st Setting, found bool) bool {
	desktop := c.DesktopMode
	if desktop == "" {
		desktop = Off
	}
	if !found {
		return c.Mode != Off || desktop != Off // no setting is off already
	}
	if c.Mode == st.Mode && desktop == st.Desktop() {
		return false
	}
	if c.ChangedAt.IsZero() || st.UpdatedAt.IsZero() || c.ChangedAt.Equal(st.UpdatedAt) {
		return strictness(c.Mode) > strictness(st.Mode) ||
			strictness(c.Mode) == strictness(st.Mode) && strictness(desktop) > strictness(st.Desktop())
	}
	return c.ChangedAt.After(st.UpdatedAt)
}

// MirrorProblem says why the copy of the modes is out of date (its last write failed), nil when it isn't.
func (s *Service) MirrorProblem() error {
	s.mirrorMu.Lock()
	defer s.mirrorMu.Unlock()
	return s.mirrorErr
}

// mirrorTime is when the mirror says the organization of ctx chose its mode; zero when it doesn't say.
func (s *Service) mirrorTime(ctx context.Context) time.Time {
	tid, err := tenant.FromContext(ctx)
	if s.o.Mirror == nil || err != nil {
		return time.Time{}
	}
	copies, err := s.o.Mirror.Modes()
	if err != nil {
		return time.Time{}
	}
	return copies[tid].ChangedAt
}

// ErrConfirmationRequired is returned for a change of the setting that turns recording off or shortens the
// retention, unless it is confirmed.
var ErrConfirmationRequired = errors2.APIError{
	ErrCode:    "confirmation_required",
	HTTPStatus: http.StatusConflict,
	Message: "this change turns recording of terminals or desktops off, or shortens how long recordings are kept: confirm it " +
		"(a shortened retention deletes nothing for 7 days)",
}

// Change says what a new setting changed.
type Change struct {
	TurnedOff bool `json:"turned_off,omitempty"`
	// DesktopTurnedOff: the recording of desktops was turned off.
	DesktopTurnedOff bool `json:"desktop_turned_off,omitempty"`
	// Shortened: recordings are kept less long. Nothing that the retention before kept is deleted until DeletesFrom.
	Shortened   bool      `json:"retention_shortened,omitempty"`
	DeletesFrom time.Time `json:"deletes_from,omitempty"`
}

func badRequest(format string, args ...any) error {
	return errors2.APIError{Message: fmt.Sprintf(format, args...), HTTPStatus: http.StatusBadRequest}
}

// PutSetting changes the organization's setting. A change that turns recording off or shortens the retention must
// be confirmed; a shortened retention deletes nothing that the one before kept for ShorteningGrace.
func (s *Service) PutSetting(ctx context.Context, mode string, retentionDays int, by string, confirmed bool) (Setting, Change, error) {
	return s.PutSettings(ctx, SettingChange{Mode: mode, RetentionDays: retentionDays, By: by, Confirmed: confirmed})
}

// SettingChange is a change of an organization's setting. DesktopMode nil leaves the desktops' mode as it is.
type SettingChange struct {
	Mode          string
	RetentionDays int
	DesktopMode   *string
	By            string
	Confirmed     bool
	// CanRecordDesktops says why desktops can't be recorded, nil if they can: checked only when they are turned on.
	CanRecordDesktops func() error
}

// ErrDesktopRecordingUnavailable is returned for turning the recording of desktops on when it can't be.
func ErrDesktopRecordingUnavailable(why string) error {
	return errors2.APIError{ErrCode: "desktop_recording_unavailable", HTTPStatus: http.StatusConflict,
		Message: "desktops can't be recorded now: " + why}
}

// PutSettings changes the organization's setting, as PutSetting, and the mode of desktops.
func (s *Service) PutSettings(ctx context.Context, c SettingChange) (Setting, Change, error) {
	mode, retentionDays, by, confirmed := c.Mode, c.RetentionDays, c.By, c.Confirmed
	m, err := ParseMode(mode)
	if err != nil {
		return Setting{}, Change{}, badRequest("%v", err)
	}
	var desktop Mode
	if c.DesktopMode != nil {
		if desktop, err = ParseMode(*c.DesktopMode); err != nil {
			return Setting{}, Change{}, badRequest("desktop_mode: %v", err)
		}
	}
	if retentionDays < s.o.MinRetentionDays || retentionDays > s.o.MaxRetentionDays {
		return Setting{}, Change{}, badRequest("retention_days must be from %d to %d", s.o.MinRetentionDays, s.o.MaxRetentionDays)
	}
	_, chosen, err := s.store.Setting(ctx)
	if err != nil {
		return Setting{}, Change{}, err
	}
	before, err := s.Setting(ctx)
	if err != nil {
		return Setting{}, Change{}, err
	}
	now := s.o.Now().UTC().Truncate(time.Millisecond)
	kept, _ := before.EffectiveRetentionDays(now)
	if c.DesktopMode == nil {
		desktop = before.Desktop()
	}
	// the first choice of an organization, which has never recorded, changes nothing that exists
	change := Change{TurnedOff: before.Mode != Off && m == Off, Shortened: chosen && retentionDays < before.RetentionDays,
		DesktopTurnedOff: before.Desktop() != Off && desktop == Off}
	if (change.TurnedOff || change.Shortened || change.DesktopTurnedOff) && !confirmed {
		return Setting{}, Change{}, ErrConfirmationRequired
	}
	if desktop != Off && desktop != before.Desktop() && c.CanRecordDesktops != nil {
		if err := c.CanRecordDesktops(); err != nil {
			return Setting{}, Change{}, ErrDesktopRecordingUnavailable(err.Error())
		}
	}
	// never before the setting it replaces, here or in the mirror: a clock that went back must not make an older
	// setting look newer (see SyncMirror)
	at := now
	if floor := laterOf(before.UpdatedAt, s.mirrorTime(ctx)); !at.After(floor) {
		at = floor.Add(time.Millisecond)
	}
	st := Setting{Mode: m, RetentionDays: retentionDays, UpdatedAt: at, UpdatedBy: by, EndUnrecordedBefore: before.EndUnrecordedBefore,
		EndUnrecordedDesktopsBefore: before.EndUnrecordedDesktopsBefore, DesktopMode: desktop}
	switch {
	case change.Shortened:
		st.PreviousRetentionDays, st.RetentionChangedAt = kept, now
		change.DeletesFrom = now.Add(ShorteningGrace)
	case retentionDays < kept: // longer than the setting, shorter than the grace of an earlier shortening keeps
		st.PreviousRetentionDays, st.RetentionChangedAt = kept, before.RetentionChangedAt
	}
	if err := s.store.PutSetting(ctx, st); err != nil {
		return Setting{}, Change{}, err
	}
	s.forgetCtx(ctx)
	if err := s.SyncMirror(ctx); err != nil {
		s.log.Errorf("copying the recording mode next to the recordings: %v", err) // SyncMirror tries again
	}
	return st, change, nil
}

// EndUnrecorded marks the organization's terminals that aren't recorded and are open now to be ended, on every
// server (see Setting.EndUnrecordedBefore). It returns the time it set.
func (s *Service) EndUnrecorded(ctx context.Context) (time.Time, error) {
	_, chosen, err := s.store.Setting(ctx)
	if err != nil {
		return time.Time{}, err
	}
	st, err := s.Setting(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if !chosen || st.Mode != Required {
		return time.Time{}, errors2.APIError{HTTPStatus: http.StatusConflict,
			Message: "the organization doesn't require recording: no terminal is ended for not being recorded"}
	}
	st.EndUnrecordedBefore = s.o.Now().UTC().Truncate(time.Millisecond)
	s.forgetCtx(ctx)
	return st.EndUnrecordedBefore, s.store.PutSetting(ctx, st)
}

// EndUnrecordedDesktops is EndUnrecorded for the organization's desktops, in an organization that requires them to be
// recorded.
func (s *Service) EndUnrecordedDesktops(ctx context.Context) (time.Time, error) {
	_, chosen, err := s.store.Setting(ctx)
	if err != nil {
		return time.Time{}, err
	}
	st, err := s.Setting(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if !chosen || st.Desktop() != Required {
		return time.Time{}, errors2.APIError{HTTPStatus: http.StatusConflict,
			Message: "the organization doesn't require remote desktops to be recorded: no desktop is ended for not being recorded"}
	}
	st.EndUnrecordedDesktopsBefore = s.o.Now().UTC().Truncate(time.Millisecond)
	s.forgetCtx(ctx)
	return st.EndUnrecordedDesktopsBefore, s.store.PutSetting(ctx, st)
}

// EndUnrecordedDesktopsBefore is EndUnrecordedBefore for desktops (Setting.EndUnrecordedDesktopsBefore).
func (s *Service) EndUnrecordedDesktopsBefore(ctx context.Context) (time.Time, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return time.Time{}, err
	}
	now := s.o.Now()
	s.modesMu.Lock()
	c, ok := s.modes[tid]
	s.modesMu.Unlock()
	if ok && c.desktop != Required && now.Sub(c.read) < ModeCacheFor && now.Sub(c.read) >= 0 {
		return time.Time{}, nil
	}
	st, err := s.Setting(ctx)
	if err != nil {
		return time.Time{}, err
	}
	s.modesMu.Lock()
	s.modes[tid] = cachedMode{mode: st.Mode, desktop: st.Desktop(), read: now}
	s.modesMu.Unlock()
	if st.Desktop() != Required {
		return time.Time{}, nil
	}
	return st.EndUnrecordedDesktopsBefore, nil
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// ModeCacheFor is how long EndUnrecordedBefore keeps the mode of an organization that doesn't require recording.
const ModeCacheFor = time.Minute

// EndUnrecordedBefore returns the organization's Setting.EndUnrecordedBefore. Only an organization that requires
// recording has one that matters; for the others it reads the setting at most once per ModeCacheFor, as nothing is
// ended there until recording is made required (on this server at once, on others within ModeCacheFor).
func (s *Service) EndUnrecordedBefore(ctx context.Context) (time.Time, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return time.Time{}, err
	}
	now := s.o.Now()
	s.modesMu.Lock()
	c, ok := s.modes[tid]
	s.modesMu.Unlock()
	if ok && c.mode != Required && now.Sub(c.read) < ModeCacheFor && now.Sub(c.read) >= 0 {
		return time.Time{}, nil
	}
	st, err := s.Setting(ctx)
	if err != nil {
		return time.Time{}, err
	}
	s.modesMu.Lock()
	s.modes[tid] = cachedMode{mode: st.Mode, desktop: st.Desktop(), read: now}
	s.modesMu.Unlock()
	if st.Mode != Required {
		return time.Time{}, nil
	}
	return st.EndUnrecordedBefore, nil
}

func (s *Service) forget(tid tenant.ID) {
	s.modesMu.Lock()
	delete(s.modes, tid)
	s.modesMu.Unlock()
}

func (s *Service) forgetCtx(ctx context.Context) {
	if tid, err := tenant.FromContext(ctx); err == nil {
		s.forget(tid)
	}
}

// Unavailable is returned when a session that must be recorded can't be. Message is for the person.
type Unavailable struct{ Message string }

func (u *Unavailable) Error() string { return u.Message }

// Why a session must be recorded, for the messages of Unavailable.
const (
	whyOrganization = "This organization records terminal sessions"
	whyApproval     = "Your approval is for a recorded terminal only"
)

func errVaultLocked(why string) *Unavailable {
	return &Unavailable{why + ", and the session can't be recorded while the vault is locked. An administrator must " +
		"unlock the vault."}
}

func errFull(why string) *Unavailable {
	return &Unavailable{why + ", and the organization's recordings have used all the storage they may. An " +
		"administrator must delete recordings or shorten how long they are kept."}
}

func errDisabled(why string) *Unavailable {
	return &Unavailable{why + ", and this server doesn't record terminal sessions. Ask the server's administrator."}
}

func errNoDatabase(why string) *Unavailable {
	return &Unavailable{why + ", and this server can't open its recordings database. Ask the server's administrator."}
}

func errCannotRecord(why string) *Unavailable {
	return &Unavailable{why + ", and the session can't be recorded now. Try again later."}
}

// Check returns how a new session of the organization is recorded. For Required it returns an *Unavailable if
// recording can't start now, so that nobody signs in for nothing.
func (s *Service) Check(ctx context.Context) (Mode, error) {
	st, err := s.Setting(ctx)
	if err != nil {
		// The setting may say required: nobody gets an unrecorded session for a database that doesn't answer.
		s.log.Errorf("reading the recording setting: %v", err)
		if s.Problem() != nil {
			return Required, errNoDatabase(whyOrganization)
		}
		return Required, errCannotRecord(whyOrganization)
	}
	if st.Mode != Required {
		return st.Mode, nil
	}
	return Required, s.canStart(ctx, whyOrganization)
}

// CheckApproval returns an *Unavailable if a recording that an approval of a recorded terminal requires can't start
// now, whatever the organization's mode, so that nobody signs in for nothing.
func (s *Service) CheckApproval(ctx context.Context) error {
	return s.canStart(ctx, whyApproval)
}

func (s *Service) canStart(ctx context.Context, why string) error {
	if s.o.Disabled {
		return errDisabled(why)
	}
	if s.Problem() != nil {
		return errNoDatabase(why)
	}
	if s.vault.IsLocked(ctx) {
		return errVaultLocked(why)
	}
	used, err := s.store.Used(ctx)
	if err != nil {
		s.log.Errorf("reading what recordings use: %v", err)
		return errCannotRecord(why)
	}
	if used+maxSealed+ChunkOverhead > s.o.Limits.Organization { // not even one more chunk would fit
		return errFull(why)
	}
	return nil
}

// Start describes a session to record.
type Start struct {
	SessionID  string
	ClientID   string
	ClientName string
	Username   string
	Login      string
	Kind       string
	Host       string
	Port       int
	Cols       int
	Rows       int
	Required   bool
	// AccessRequestID is the approval of a recorded terminal that the session runs under (it requires the recording).
	AccessRequestID string
}

// Start begins a recording. It returns an *Unavailable, or another error, if it can't.
func (s *Service) Start(ctx context.Context, st Start) (*Recorder, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	why := whyOrganization
	if st.AccessRequestID != "" {
		why = whyApproval
	}
	if err := s.canStart(ctx, why); err != nil {
		return nil, err
	}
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
		Login: st.Login, Kind: st.Kind, Host: st.Host, Port: st.Port, Cols: st.Cols, Rows: st.Rows,
		StartedAt: now.UTC().Truncate(time.Millisecond), SeenAt: now.UTC(), State: StateRecording, Required: st.Required,
		DataKey: wrapped, AccessRequestID: st.AccessRequestID,
	}
	if err := s.store.Create(ctx, rec); err != nil {
		return nil, err
	}
	r := &Recorder{
		s: s, ctx: tenant.WithID(context.Background(), tid), tid: tid, rec: rec, key: key, start: now, stored: now, lastResize: -1,
		stop: make(chan struct{}), loopDone: make(chan struct{}), failed: make(chan struct{}),
	}
	if st.Cols > 0 && st.Rows > 0 {
		_ = r.Resize(st.Cols, st.Rows)
		r.resizedAt = time.Time{} // the first size the page sends, fitting its window, is recorded at once
	}
	r.metered = s.o.Meter.Recording(tid, st.Kind)
	go r.loop()
	return r, nil
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

// Get returns a recording.
func (s *Service) Get(ctx context.Context, id string) (Recording, error) { return s.store.Get(ctx, id) }

// Verify returns a recording with its Integrity: whether it matches its seal. It needs the vault.
func (s *Service) Verify(ctx context.Context, id string) (Recording, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return Recording{}, err
	}
	rec, err := s.store.Get(ctx, id)
	if err != nil {
		return Recording{}, err
	}
	if rec.IsDesktop() {
		return s.verifyDesktop(ctx, tid, rec)
	}
	if rec.Seal == nil {
		rec.Integrity = IntegrityUnsealed
		return rec, nil
	}
	if s.vault.IsLocked(ctx) {
		return Recording{}, ErrVaultLocked
	}
	key, err := s.vault.Decrypt(ctx, rec.DataKey)
	if err != nil {
		rec.Integrity = IntegrityChanged // the key itself was changed, or belongs elsewhere
		return rec, nil
	}
	tags, err := s.store.Tags(ctx, id)
	if err != nil {
		return Recording{}, err
	}
	rec.Integrity = IntegrityChanged
	if verifyRecording(key, tid, rec, tags) {
		rec.Integrity = IntegrityVerified
	}
	return rec, nil
}

// Times returns where each chunk of a recording starts, for seeking.
func (s *Service) Times(ctx context.Context, id string) ([]ChunkTime, error) {
	if _, err := s.store.Get(ctx, id); err != nil {
		return nil, err
	}
	return s.store.Times(ctx, id)
}

// List returns recordings, newest first, and how many fit f.
func (s *Service) List(ctx context.Context, f Filter) ([]Recording, int, error) {
	if f.Limit <= 0 || f.Limit > MaxListLimit {
		f.Limit = MaxListLimit
	}
	f.Offset = max(f.Offset, 0)
	return s.store.List(ctx, f)
}

// Values returns what the recordings of clientIDs (nil: of every device) can be filtered by.
func (s *Service) Values(ctx context.Context, clientIDs []string) (Values, error) {
	return s.store.Values(ctx, clientIDs)
}

// Delete deletes a recording that has ended. Of a desktop recording, the blobs go first; ErrDeleting says that the
// recording is gone from the list, but its blobs couldn't all be deleted now.
func (s *Service) Delete(ctx context.Context, id string) error {
	rec, err := s.store.Get(ctx, id)
	if err != nil {
		return err
	}
	if rec.IsDesktop() {
		return s.deleteDesktop(ctx, id)
	}
	return s.store.Delete(ctx, id)
}

// Used returns the stored bytes of the organization's recordings.
func (s *Service) Used(ctx context.Context) (int64, error) { return s.store.Used(ctx) }

// Page is a part of a recording's events. Next is the seq to ask for next; Done says that all that is stored now was
// given (a recording that is still being recorded gets more later).
type Page struct {
	Events []Event `json:"events"`
	Next   *int    `json:"next"`
	Done   bool    `json:"done"`
}

// MarshalJSON writes {"t":…,"o":"<base64>"} for output and {"t":…,"cols":…,"rows":…} for a size.
func (e Event) MarshalJSON() ([]byte, error) {
	if e.Output != nil {
		return json.Marshal(struct {
			T int64  `json:"t"`
			O string `json:"o"`
		}{e.T, base64.StdEncoding.EncodeToString(e.Output)})
	}
	return json.Marshal(struct {
		T    int64 `json:"t"`
		Cols int   `json:"cols"`
		Rows int   `json:"rows"`
	}{e.T, e.Cols, e.Rows})
}

// ErrVaultLocked is returned for replaying while the vault is locked.
var ErrVaultLocked = errors2.APIError{
	Message:    "recordings can't be replayed while the vault is locked: an administrator must unlock it",
	HTTPStatus: http.StatusConflict,
}

// Events returns the events of a recording from chunk from on.
func (s *Service) Events(ctx context.Context, id string, from int) (Page, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return Page{}, err
	}
	rec, err := s.store.Get(ctx, id)
	if err != nil {
		return Page{}, err
	}
	if rec.IsDesktop() {
		return Page{}, ErrDesktopRecording
	}
	if from < 0 {
		from = 0
	}
	page := Page{Events: []Event{}}
	if from >= rec.Chunks {
		page.Done = true
		page.Next = &from
		return page, nil
	}
	if s.vault.IsLocked(ctx) {
		return Page{}, ErrVaultLocked
	}
	key, err := s.vault.Decrypt(ctx, rec.DataKey)
	if err != nil {
		return Page{}, fmt.Errorf("recording %s: its key: %w", id, err)
	}
	chunks, err := s.store.Chunks(ctx, id, from, pageChunks)
	if err != nil {
		return Page{}, err
	}
	next, output := from, 0
	for _, c := range chunks {
		if next > from && (output+c.OutputBytes > pageOutput || len(page.Events) >= pageEvents-MaxChunkEvents) {
			break
		}
		if c.Seq != next {
			return Page{}, fmt.Errorf("recording %s: chunk %d is missing", id, next)
		}
		plain, err := open(key, tid, id, c.Seq, c.Data)
		if err != nil {
			return Page{}, fmt.Errorf("recording %s, chunk %d: %w", id, c.Seq, err)
		}
		events, err := decodeEvents(plain)
		if err != nil {
			return Page{}, fmt.Errorf("recording %s, chunk %d: %w", id, c.Seq, err)
		}
		page.Events = append(page.Events, events...)
		output += c.OutputBytes
		next++
	}
	page.Next = &next
	page.Done = next >= rec.Chunks
	return page, nil
}

// Sweep marks recordings whose server stopped as interrupted, and deletes those older than their organization keeps
// them, in every organization. It returns how many it deleted.
func (s *Service) Sweep(ctx context.Context) (deleted int, err error) {
	tenants, err := s.store.Tenants(ctx)
	if err != nil {
		return 0, err
	}
	now := s.o.Now()
	var errs []error
	for _, tid := range tenants {
		tctx := tenant.WithID(ctx, tid)
		if before, after, err := s.store.Reconcile(tctx); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", tid, err))
			continue
		} else if before != after {
			s.log.Errorf("%s: the usage of recordings was %d bytes, the recordings hold %d: corrected", tid, before, after)
		}
		if _, err := s.store.Interrupt(tctx, StaleAfter); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", tid, err))
			continue
		}
		st, err := s.Setting(tctx)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", tid, err))
			continue
		}
		days, _ := st.EffectiveRetentionDays(now)
		n, err := s.store.Expire(tctx, now.Add(-time.Duration(days)*24*time.Hour))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", tid, err))
			continue
		}
		if n > 0 {
			s.o.Expired(tctx, n)
		}
		deleted += n
		if err := s.finishDeletions(tctx); err != nil {
			errs = append(errs, fmt.Errorf("%s: deleting desktop recordings: %w", tid, err))
		}
	}
	return deleted, errors.Join(errs...)
}

// MirrorRetryEvery is how often a copy of the modes whose write failed is written again.
var MirrorRetryEvery = time.Minute

// Run sweeps now and every SweepEvery until ctx ends, and keeps the copy of the modes up to date: every SweepEvery, and
// every MirrorRetryEvery while its last write failed.
func (s *Service) Run(ctx context.Context) {
	retry := MirrorRetryEvery
	ticker := time.NewTicker(SweepEvery)
	defer ticker.Stop()
	retries := time.NewTicker(retry)
	defer retries.Stop()
	desktops := time.NewTicker(DesktopSweepEvery)
	defer desktops.Stop()
	sweep := true
	for {
		if p := s.Problem(); p != nil {
			if sweep {
				s.log.Errorf("RECORDINGS ARE UNAVAILABLE: %v. Nothing is recorded or replayed. Terminals of organizations "+
					"that require recording, by the copy of the settings next to the database, are refused; others go on "+
					"unrecorded. Restore or remove the file and restart.", p)
			}
		} else if sweep || s.MirrorProblem() != nil {
			if err := s.SyncMirror(ctx); err != nil && ctx.Err() == nil {
				s.log.Errorf("COPYING THE RECORDING MODES next to the recordings failed, trying again in %v: %v", retry, err)
			}
		}
		if sweep && s.Problem() == nil {
			s.sweepAndLog(ctx)
		}
		select {
		case <-ticker.C:
			sweep = true
		case <-retries.C:
			sweep = false
		case <-desktops.C:
			sweep = false
			s.sweepDesktopsAndLog(ctx)
		case <-ctx.Done():
			return
		}
	}
}

func (s *Service) sweepDesktopsAndLog(ctx context.Context) {
	res, err := s.SweepDesktops(ctx)
	if err != nil && ctx.Err() == nil {
		s.log.Errorf("sweeping the store of desktop recordings: %v", err)
	}
	for tid, missing := range res.Missing {
		s.log.Errorf("%s: %d desktop recordings have parts missing from their store", tid, len(missing))
	}
	if n := res.OrphansDeleted + res.UncountedDeleted + res.LeftoversRemoved; n > 0 {
		s.log.Infof("deleted %d parts of desktop recordings that no recording counts", n)
	}
}

func (s *Service) sweepAndLog(ctx context.Context) {
	if n, err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
		s.log.Errorf("sweeping recordings: %v", err)
	} else if n > 0 {
		s.log.Infof("deleted %d recordings past their retention", n)
	}
}
