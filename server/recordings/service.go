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
	"time"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

// Defaults of Options.
const (
	DefaultMaxSessionBytes      = 50 << 20
	DefaultMaxOrganizationBytes = 1 << 30
	DefaultMaxRetentionDays     = 3650
	DefaultRetentionDays        = 90
	// SweepEvery is how often the sweeper looks for interrupted and expired recordings.
	SweepEvery = time.Hour
)

// pageChunks is how many chunks one page of events holds at most: about a megabyte of output.
const pageChunks = 16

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
	Log                  *logger.Logger
	Now                  func() time.Time
	// Expired is told how many recordings of the organization of ctx the sweeper deleted; nil: nobody.
	Expired func(ctx context.Context, n int)
}

// Service manages settings and recordings. Who asks is the caller's to check.
type Service struct {
	store Store
	vault Vault
	o     Options
	log   *logger.Logger
}

// NewService returns a service that keeps recordings in store, their keys encrypted with v.
func NewService(store Store, v Vault, o Options) *Service {
	if o.Limits.Session <= 0 {
		o.Limits.Session = DefaultMaxSessionBytes
	}
	if o.Limits.Organization <= 0 {
		o.Limits.Organization = DefaultMaxOrganizationBytes
	}
	if o.MaxRetentionDays <= 0 {
		o.MaxRetentionDays = DefaultMaxRetentionDays
	}
	if o.DefaultRetentionDays <= 0 {
		o.DefaultRetentionDays = DefaultRetentionDays
	}
	o.DefaultRetentionDays = min(o.DefaultRetentionDays, o.MaxRetentionDays)
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Expired == nil {
		o.Expired = func(context.Context, int) {}
	}
	if o.Log == nil {
		o.Log = logger.NewLogger("", logger.LogOutput{}, logger.LogLevelError)
	}
	return &Service{store: store, vault: v, o: o, log: o.Log.Fork("recordings")}
}

// Limits returns the limits on stored bytes.
func (s *Service) Limits() Limits { return s.o.Limits }

// MaxRetentionDays is the longest retention an organization may choose.
func (s *Service) MaxRetentionDays() int { return s.o.MaxRetentionDays }

// Setting returns the organization's setting, or the default one: off.
func (s *Service) Setting(ctx context.Context) (Setting, error) {
	st, found, err := s.store.Setting(ctx)
	if err != nil {
		return Setting{}, err
	}
	if !found {
		return Setting{Mode: Off, RetentionDays: s.o.DefaultRetentionDays}, nil
	}
	st.RetentionDays = min(st.RetentionDays, s.o.MaxRetentionDays) // the server's maximum may have been lowered
	return st, nil
}

func badRequest(format string, args ...any) error {
	return errors2.APIError{Message: fmt.Sprintf(format, args...), HTTPStatus: http.StatusBadRequest}
}

// PutSetting changes the organization's setting.
func (s *Service) PutSetting(ctx context.Context, mode string, retentionDays int, by string) (Setting, error) {
	m, err := ParseMode(mode)
	if err != nil {
		return Setting{}, badRequest("%v", err)
	}
	if retentionDays < 1 || retentionDays > s.o.MaxRetentionDays {
		return Setting{}, badRequest("retention_days must be from 1 to %d", s.o.MaxRetentionDays)
	}
	st := Setting{Mode: m, RetentionDays: retentionDays, UpdatedAt: s.o.Now().UTC().Truncate(time.Millisecond), UpdatedBy: by}
	if err := s.store.PutSetting(ctx, st); err != nil {
		return Setting{}, err
	}
	return st, nil
}

// Unavailable is returned when a session that must be recorded can't be. Message is for the person.
type Unavailable struct{ Message string }

func (u *Unavailable) Error() string { return u.Message }

func errVaultLocked() *Unavailable {
	return &Unavailable{"This organization records terminal sessions, and the session can't be recorded while the " +
		"vault is locked. An administrator must unlock the vault."}
}

func errFull() *Unavailable {
	return &Unavailable{"This organization records terminal sessions, and its recordings have used all the storage " +
		"they may. An administrator must delete recordings or shorten how long they are kept."}
}

func errCannotRecord() *Unavailable {
	return &Unavailable{"This organization records terminal sessions, and the session can't be recorded now. " +
		"Try again later."}
}

// Check returns how a new session of the organization is recorded. For Required it returns an *Unavailable if
// recording can't start now, so that nobody signs in for nothing.
func (s *Service) Check(ctx context.Context) (Mode, error) {
	st, err := s.Setting(ctx)
	if err != nil {
		// The setting may say required: nobody gets an unrecorded session for a database that doesn't answer.
		s.log.Errorf("reading the recording setting: %v", err)
		return Required, errCannotRecord()
	}
	if st.Mode != Required {
		return st.Mode, nil
	}
	return Required, s.canStart(ctx)
}

func (s *Service) canStart(ctx context.Context) error {
	if s.vault.IsLocked(ctx) {
		return errVaultLocked()
	}
	used, err := s.store.Used(ctx)
	if err != nil {
		s.log.Errorf("reading what recordings use: %v", err)
		return errCannotRecord()
	}
	if used+maxSealed > s.o.Limits.Organization { // not even one more chunk would fit
		return errFull()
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
}

// Start begins a recording. It returns an *Unavailable, or another error, if it can't.
func (s *Service) Start(ctx context.Context, st Start) (*Recorder, error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.canStart(ctx); err != nil {
		return nil, err
	}
	key := newDataKey()
	wrapped, err := s.vault.Encrypt(ctx, key)
	if err != nil {
		if s.vault.IsLocked(ctx) {
			return nil, errVaultLocked()
		}
		return nil, err
	}
	now := s.o.Now()
	rec := Recording{
		ID: newID(), SessionID: st.SessionID, ClientID: st.ClientID, ClientName: st.ClientName, Username: st.Username,
		Login: st.Login, Kind: st.Kind, Host: st.Host, Port: st.Port, Cols: st.Cols, Rows: st.Rows,
		StartedAt: now.UTC().Truncate(time.Millisecond), SeenAt: now.UTC(), State: StateRecording, Required: st.Required,
		DataKey: wrapped,
	}
	if err := s.store.Create(ctx, rec); err != nil {
		return nil, err
	}
	r := &Recorder{
		s: s, ctx: tenant.WithID(context.Background(), tid), tid: tid, rec: rec, key: key, start: now, stored: now,
		stop: make(chan struct{}), loopDone: make(chan struct{}), failed: make(chan struct{}),
	}
	if st.Cols > 0 && st.Rows > 0 {
		_ = r.Resize(st.Cols, st.Rows)
	}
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

// List returns recordings, newest first, and how many fit f.
func (s *Service) List(ctx context.Context, f Filter) ([]Recording, int, error) {
	if f.Limit <= 0 || f.Limit > MaxListLimit {
		f.Limit = MaxListLimit
	}
	f.Offset = max(f.Offset, 0)
	return s.store.List(ctx, f)
}

// Delete deletes a recording that has ended.
func (s *Service) Delete(ctx context.Context, id string) error { return s.store.Delete(ctx, id) }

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
	next := from
	for _, c := range chunks {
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
		if _, err := s.store.Interrupt(tctx, now.Add(-StaleAfter)); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", tid, err))
			continue
		}
		st, err := s.Setting(tctx)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", tid, err))
			continue
		}
		n, err := s.store.Expire(tctx, now.Add(-time.Duration(st.RetentionDays)*24*time.Hour))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", tid, err))
			continue
		}
		if n > 0 {
			s.o.Expired(tctx, n)
		}
		deleted += n
	}
	return deleted, errors.Join(errs...)
}

// Run sweeps now and every SweepEvery until ctx ends.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(SweepEvery)
	defer ticker.Stop()
	for {
		if n, err := s.Sweep(ctx); err != nil && ctx.Err() == nil {
			s.log.Errorf("sweeping recordings: %v", err)
		} else if n > 0 {
			s.log.Infof("deleted %d recordings past their retention", n)
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}
