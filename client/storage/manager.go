package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
)

// Status cadence (storage_status).
const (
	StatusActive   = 30 * time.Second // while a copy runs or a drive has work
	StatusIdle     = 60 * time.Second
	StatusDebounce = time.Second // after a change of state
	// NeedSecretsEvery is the least time between two storage_secrets of one reason.
	NeedSecretsEvery = time.Minute
	// tokenCheckEvery is how often the tokens in use are checked for expiry.
	tokenCheckEvery = time.Minute
	// KeepRemovedIndex is how long the index of a removed copy is kept, in case it comes back.
	KeepRemovedIndex = 7 * 24 * time.Hour
	// removedMarker is the file in a removed copy's folder that says since when.
	removedMarker = "removed"
)

// Conn is the client's connection to the server (an ssh.Conn).
type Conn interface {
	SendRequest(name string, wantReply bool, payload []byte) (bool, []byte, error)
}

// Options make a Manager.
type Options struct {
	Config  clientconfig.StorageConfig
	DataDir string // the client's data_dir; the manager uses <data_dir>/storage
	Key     *SecretsKey
	Logger  *logger.Logger
	// NewEngine makes copy engines; nil: the copy engine of client/storage/copy.
	NewEngine EngineFactory
	Clock     Clock // nil: the real one
	// HelperCandidates are where procy is looked for; nil: beside rport, then [storage] procy_path.
	HelperCandidates []string
	// Protected are [file-reception] protected: folders nothing may be written into.
	Protected []string
	// NoFileReception is [file-reception] enabled = false: copies that write on the device (download, both ways) and
	// cloud drives that aren't read-only are refused.
	NoFileReception bool
	// ConfigFile is the client's configuration file ("" unknown): no copy reads a folder that holds it, nothing is
	// written into its folder.
	ConfigFile string
	// Endpoint is the GCS API's address; "" = Google's (or $STORAGE_EMULATOR_HOST). For tests.
	Endpoint string
	// Proxy is [client] proxy: Google is reached through it too. nil: the environment's proxy, if any.
	Proxy *url.URL
}

// Manager runs the device's copies and cloud drives as the server last asked.
type Manager struct {
	cfg        clientconfig.StorageConfig
	dir        string
	key        *SecretsKey
	log        *logger.Logger
	clock      Clock
	newEngine  EngineFactory
	candidates []string
	rules      rules
	secrets    *secrets
	transport  http.RoundTripper
	proxy      *url.URL // [client] proxy, also given to procy helpers
	endpoint   string

	deviceMu sync.Mutex
	deviceTS gcs.TokenSource

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	connMu        sync.Mutex
	conn          Conn
	serverVersion int

	needMu   sync.Mutex
	lastNeed map[string]time.Time

	helperMu    sync.Mutex
	helperInfo  helperInfo
	helperReady chan struct{}

	putSeq     atomic.Uint64 // NextPutSeq
	secretsMu  sync.Mutex
	secretsSeq uint64 // the newest put whose secrets were merged

	mu             sync.Mutex
	appliedSeq     uint64      // the newest put applied
	suspended      bool        // a server without storage said so: nothing runs until the next put
	resumeConn     Conn        // a put came on this connection before its capabilities: it resumes with them
	put            storage.Put // accepted items only, without Sealed
	refusedCopies  []storage.CopyStatus
	refusedDrives  []storage.DriveStatus
	copies         map[string]*copyRunner
	drives         map[string]*driveRunner
	stopping       map[string]*driveRunner // removed drives, until their helper stopped
	stoppingCopies map[string]*copyRunner  // removed copies, until their engine is closed
	closed         bool

	changedc chan struct{}
}

// NewManager makes a manager; Start starts it.
func NewManager(o Options) *Manager {
	m := &Manager{
		cfg: o.Config, dir: filepath.Join(o.DataDir, "storage"), key: o.Key, log: o.Logger, clock: o.Clock,
		newEngine: o.NewEngine, candidates: o.HelperCandidates,
		rules:    newRules(o.Config, o.DataDir, o.Protected).withConfigFile(o.ConfigFile),
		lastNeed: map[string]time.Time{}, helperReady: make(chan struct{}),
		copies: map[string]*copyRunner{}, drives: map[string]*driveRunner{}, stopping: map[string]*driveRunner{},
		stoppingCopies: map[string]*copyRunner{}, changedc: make(chan struct{}, 1),
	}
	if m.clock == nil {
		m.clock = realClock{}
	}
	if m.newEngine == nil {
		m.newEngine = m.copyEngine
	}
	m.rules.noReceive = o.NoFileReception
	m.transport = newTransport(o.Proxy)
	m.proxy = o.Proxy
	m.endpoint = o.Endpoint
	if m.candidates == nil {
		m.candidates = helperCandidates(o.Config.ProcyPath)
	}
	m.secrets = newSecrets(m.clock.Now, m.needSecrets)
	m.ctx, m.cancel = context.WithCancel(context.Background())
	return m
}

// Start looks for procy and starts reporting. Work starts with the first put_storage from a server that has storage.
func (m *Manager) Start() {
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		m.log.Errorf("Can't make %s: %v", m.dir, err)
	}
	m.wg.Add(3)
	go func() {
		defer m.wg.Done()
		h := findHelper(m.ctx, m.candidates)
		h.Checked = m.clock.Now()
		m.setHelper(h)
		close(m.helperReady)
	}()
	go func() {
		defer m.wg.Done()
		m.statusLoop(m.ctx)
	}()
	go func() {
		defer m.wg.Done()
		m.maintain(m.ctx)
	}()
}

// Close stops everything: runs end where they are (they go on at the next start), cloud drives get
// ShutdownDeadline to stop, then their processes are killed.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.cancel()
	m.wg.Wait()
}

func (m *Manager) setHelper(h helperInfo) {
	m.helperMu.Lock()
	old := m.helperInfo
	m.helperInfo = h
	m.helperMu.Unlock()
	if h.usable() {
		m.log.Infof("Cloud drives use %s (procy %s)", h.Path, h.Caps.Procy)
	} else if old.Path != h.Path || old.usable() || old.Checked.IsZero() {
		m.log.Infof("Cloud drives can't be used: %s", h.why())
	}
	if old.usable() != h.usable() {
		m.changed()
	}
}

func (m *Manager) helper() helperInfo {
	m.helperMu.Lock()
	defer m.helperMu.Unlock()
	return m.helperInfo
}

// recheckHelper looks for procy again if the last look is a minute old: it may have been installed meanwhile.
func (m *Manager) recheckHelper(ctx context.Context) {
	if m.clock.Now().Sub(m.helper().Checked) < time.Minute {
		return
	}
	h := findHelper(ctx, m.candidates)
	h.Checked = m.clock.Now()
	m.setHelper(h)
}

// ProtocolVersion is the cloud storage version this client reports at connect (ConnectionRequest.StorageVersion):
// 1 is cloud storage (0.44); 2 also understands Location.Full and HeldStorageFull (shared storage). It is not
// storage.Version, which a server may raise for its own reasons.
const ProtocolVersion = 2

// MinServerVersion is the lowest server StorageVersion that cloud storage works with.
const MinServerVersion = 1

// Connected is called with the server's capabilities: work starts with a server whose StorageVersion is 1 or more.
// A server without storage (StorageVersion 0) stops everything without deleting anything (suspend); work resumes with
// the next put_storage. A plain disconnect changes nothing.
func (m *Manager) Connected(conn Conn, serverVersion int) {
	m.connMu.Lock()
	m.conn, m.serverVersion = conn, serverVersion
	m.connMu.Unlock()
	m.needMu.Lock()
	clear(m.lastNeed) // a new connection may reach a server process that can answer
	m.needMu.Unlock()
	if conn != nil && serverVersion < MinServerVersion {
		m.suspend()
		return
	}
	m.mu.Lock()
	if m.suspended && conn != nil && conn == m.resumeConn {
		m.suspended, m.resumeConn = false, nil
	}
	m.mu.Unlock()
	m.apply()
	m.changed()
}

// suspend stops every copy and cloud drive as if removed, but deletes nothing: copies keep their index, drives upload
// what waits (up to RemoveDeadline) and keep their cache. The next put_storage starts them again.
func (m *Manager) suspend() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	m.suspended, m.resumeConn = true, nil
	if len(m.copies)+len(m.drives) > 0 {
		m.log.Infof("The server has no cloud storage: copies and cloud drives stop until it sends their settings again")
	}
	for id, r := range m.copies {
		r.stop()
		delete(m.copies, id)
		m.stoppingCopies[id] = r
		go m.forgetWhenDone(r.done, func() {
			if m.stoppingCopies[id] == r {
				delete(m.stoppingCopies, id)
			}
		})
	}
	for id, r := range m.drives {
		r.suspend(RemoveDeadline)
		delete(m.drives, id)
		m.stopping[id] = r
		go m.forgetWhenDone(r.done, func() {
			if m.stopping[id] == r {
				delete(m.stopping, id)
			}
		})
	}
}

// Disconnected ends reporting on conn. The work goes on.
func (m *Manager) Disconnected(conn Conn) {
	m.connMu.Lock()
	defer m.connMu.Unlock()
	if m.conn == conn {
		m.conn = nil
	}
}

func (m *Manager) connection() (Conn, int) {
	m.connMu.Lock()
	defer m.connMu.Unlock()
	return m.conn, m.serverVersion
}

// NextPutSeq numbers a put_storage in the order it came; the client's request loop takes the number before it hands
// the put to a goroutine (PutSeq), so that the loop never waits for a disk.
func (m *Manager) NextPutSeq() uint64 { return m.putSeq.Add(1) }

// Put is a put_storage from the server: the whole desired set. Items that the client can't take are
// refused in the reply, with the reason, and are not run.
func (m *Manager) Put(put storage.Put) storage.PutReply {
	conn, _ := m.connection()
	return m.PutSeq(m.NextPutSeq(), conn, put)
}

// PutSeq is Put with the number NextPutSeq gave it and the connection it came on. Puts may be checked at the same time; a put whose check ends after
// that of a newer one is answered but not applied (the newer one is the server's wish). A folder whose check takes
// longer than folderCheckTimeout is taken, marked with errSlowCheck, and checked again before each run or start.
func (m *Manager) PutSeq(seq uint64, conn Conn, put storage.Put) storage.PutReply {
	select {
	case <-m.helperReady:
	case <-m.ctx.Done():
	}
	if len(put.Sealed) > 0 {
		if m.key == nil {
			m.log.Errorf("Cloud storage secrets can't be opened: this client has no secrets key")
		} else if s, err := m.key.Open(put.Sealed); err != nil {
			m.log.Errorf("Cloud storage secrets can't be opened: %v", err)
		} else {
			m.secretsMu.Lock()
			newest := seq > m.secretsSeq // an older put's passwords don't replace newer ones
			if newest {
				m.secretsSeq = seq
			}
			for _, k := range m.secrets.merge(s, newest) {
				m.log.Debugf("New token for %s", k)
			}
			m.secretsMu.Unlock()
		}
	}
	locs := map[string]storage.Location{}
	for _, l := range put.Locations {
		locs[l.ID] = l
	}
	h := m.helper()
	var reply storage.PutReply
	accepted := storage.Put{Locations: put.Locations}
	var refusedCopies []storage.CopyStatus
	var refusedDrives []storage.DriveStatus
	slow := map[string]bool{}
	seen := map[string]bool{}
	for _, c := range put.Copies {
		err := checkCopy(c, locs, m.rules)
		if err == nil && seen[c.ID] {
			err = invalidf("id %s is used twice", c.ID)
		}
		seen[c.ID] = true
		if errors.Is(err, errSlowCheck) {
			slow[c.ID], err = true, nil
			m.log.Errorf("Copy %s: %v; it is checked again before it runs", c.ID, errSlowCheck)
		}
		a := refusal(c.ID, err)
		reply.Items = append(reply.Items, a)
		if a.OK {
			accepted.Copies = append(accepted.Copies, c)
		} else {
			m.log.Errorf("Copy %s refused (%s): %s", c.ID, a.Refused, a.Message)
			refusedCopies = append(refusedCopies, storage.CopyStatus{ID: c.ID, State: storage.StateRefused, Message: a.Message})
		}
	}
	for _, d := range put.Drives {
		err := checkDrive(d, locs, m.rules)
		if err == nil && seen[d.ID] {
			err = invalidf("id %s is used twice", d.ID)
		}
		if err == nil && !h.usable() {
			err = fmt.Errorf("%w: %s", errUnsupported, h.why())
		}
		if errors.Is(err, errSlowCheck) && h.usable() {
			slow[d.ID], err = true, nil
			m.log.Errorf("Cloud drive %s: %v; it is checked again before it starts", d.ID, errSlowCheck)
		}
		seen[d.ID] = true
		a := refusal(d.ID, err)
		reply.Items = append(reply.Items, a)
		if a.OK {
			accepted.Drives = append(accepted.Drives, d)
		} else {
			m.log.Errorf("Cloud drive %s refused (%s): %s", d.ID, a.Refused, a.Message)
			refusedDrives = append(refusedDrives, storage.DriveStatus{ID: d.ID, State: storage.DriveNotMounted, Message: a.Message})
		}
	}
	m.mu.Lock()
	if seq < m.appliedSeq {
		m.mu.Unlock()
		m.log.Debugf("A cloud storage put was overtaken by a newer one; the newer one applies")
		return reply
	}
	m.appliedSeq = seq
	m.put, m.refusedCopies, m.refusedDrives = accepted, refusedCopies, refusedDrives
	m.resumeOn(conn)
	m.mu.Unlock()
	m.applyWith(slow)
	m.changed()
	return reply
}

// resumeOn ends a suspension with a put that came on conn (under mu): at once if conn is the current connection and
// its server has storage; if conn isn't known yet (the put came before its capabilities), when Connected says so. A
// put from an older connection, finished late, never resumes.
func (m *Manager) resumeOn(conn Conn) {
	cur, version := m.connection()
	switch {
	case !m.suspended:
	case conn == cur && version >= MinServerVersion:
		m.suspended, m.resumeConn = false, nil
	case conn != cur:
		m.resumeConn = conn
	}
}

// apply makes the runners match the accepted set, when the connection's server has storage and no server without it
// stopped everything since the last put (suspend).
func (m *Manager) apply() { m.applyWith(nil) }

// applyWith is apply; slow are the items of a new put whose folder check timed out (marked until they are checked).
func (m *Manager) applyWith(slow map[string]bool) {
	_, version := m.connection()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || version < MinServerVersion || m.suspended {
		return
	}
	put := m.put
	locs := map[string]storage.Location{}
	for _, l := range put.Locations {
		locs[l.ID] = l
	}
	tokens, shares := map[string]bool{}, map[string]bool{}
	want := map[string]bool{}
	for _, c := range put.Copies {
		want[c.ID] = true
		loc := locs[c.LocationID]
		if loc.Access == storage.AccessKey {
			tokens[storage.TokenKey(loc.ID, c.Direction != storage.Download)] = true
		}
		if c.SourceKind == storage.SourceShare {
			shares[c.ID] = true
		}
		spec := m.spec(c, loc)
		if r, ok := m.copies[c.ID]; ok {
			r.update(spec)
			if slow[c.ID] {
				r.checkFailed(errSlowCheck)
			}
			continue
		}
		unmarkRemoved(m.copyDir(c.ID))
		r := newCopyRunner(m, spec, m.stoppingCopies[c.ID])
		if slow[c.ID] {
			r.checkFailed(errSlowCheck)
		}
		delete(m.stoppingCopies, c.ID)
		m.copies[c.ID] = r
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			r.run(m.ctx)
		}()
	}
	for id, r := range m.copies {
		if !want[id] {
			r.stop()
			delete(m.copies, id)
			m.stoppingCopies[id] = r
			go m.forgetWhenDone(r.done, func() {
				if m.stoppingCopies[id] == r {
					delete(m.stoppingCopies, id)
				}
			})
			markRemoved(m.copyDir(id), m.clock.Now())
			m.log.Infof("Copy %s removed; its index is kept for %s", id, KeepRemovedIndex)
		}
	}
	for _, d := range put.Drives {
		want[d.ID] = true
		loc := locs[d.LocationID]
		if loc.Access == storage.AccessKey {
			tokens[storage.TokenKey(loc.ID, !d.ReadOnly)] = true
		}
		if r, ok := m.drives[d.ID]; ok {
			r.set(d, loc)
			continue
		}
		r := newDriveRunner(m, d, loc)
		if slow[d.ID] {
			r.st = storage.DriveStatus{ID: d.ID, State: storage.DriveNotMounted, Message: errSlowCheck.Error()}
		}
		m.drives[d.ID] = r
		prev := m.stopping[d.ID]
		delete(m.stopping, d.ID)
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			r.run(m.ctx, prev)
		}()
	}
	for id, r := range m.drives {
		if !want[id] {
			r.remove(RemoveDeadline)
			delete(m.drives, id)
			m.stopping[id] = r
			go m.forgetWhenDone(r.done, func() {
				if m.stopping[id] == r {
					delete(m.stopping, id)
				}
			})
			m.log.Infof("Cloud drive %s removed: it unmounts once what waits is uploaded (up to %s)", id, RemoveDeadline)
		}
	}
	m.secrets.forget(tokens, shares)
	for _, r := range m.drives {
		r.poke() // new tokens
	}
}

// recheck checks a copy's folder again, before a run.
func (m *Manager) recheck(c storage.Copy) error {
	if c.SourceKind != storage.SourceFolder {
		return nil
	}
	return m.rules.folder(c.SourcePath, c.Direction != storage.Upload)
}

// forgetWhenDone calls f under mu once done is closed.
func (m *Manager) forgetWhenDone(done <-chan struct{}, f func()) {
	<-done
	m.mu.Lock()
	defer m.mu.Unlock()
	f()
}

// spec is the engine spec of c.
func (m *Manager) spec(c storage.Copy, loc storage.Location) EngineSpec {
	s := EngineSpec{Copy: c, Location: loc, DataDir: m.copyDir(c.ID), MaxParallel: m.cfg.Parallel()}
	if loc.Access == storage.AccessKey {
		key := storage.TokenKey(loc.ID, c.Direction != storage.Download)
		s.Tokens = tokenSource{s: m.secrets, key: key}
		s.HTTP = &http.Client{Transport: rejectWatch{base: m.transport, s: m.secrets, key: key}}
	} else {
		s.HTTP = &http.Client{Transport: m.transport}
	}
	if c.SourceKind == storage.SourceShare {
		s.SharePassword, _ = m.secrets.share(c.ID)
	}
	return s
}

// needSecrets sends storage_secrets, at most once a NeedSecretsEvery per reason.
func (m *Manager) needSecrets(reason string) {
	conn, version := m.connection()
	if conn == nil || version < MinServerVersion {
		return
	}
	m.needMu.Lock()
	now := m.clock.Now()
	if last, ok := m.lastNeed[reason]; ok && now.Sub(last) < NeedSecretsEvery {
		m.needMu.Unlock()
		return
	}
	m.lastNeed[reason] = now
	m.needMu.Unlock()
	b, _ := json.Marshal(storage.NeedSecrets{Reason: reason})
	if _, _, err := conn.SendRequest(storage.SecretsRequest, false, b); err != nil {
		m.log.Debugf("Can't ask for cloud storage secrets: %v", err)
	}
}

// changed says that the state of an item changed: a report goes out after StatusDebounce.
func (m *Manager) changed() {
	select {
	case m.changedc <- struct{}{}:
	default:
	}
}

// Report is the status of every item.
func (m *Manager) Report() storage.Report {
	m.mu.Lock()
	copies := make([]*copyRunner, 0, len(m.copies))
	for _, c := range m.put.Copies {
		if r, ok := m.copies[c.ID]; ok {
			copies = append(copies, r)
		}
	}
	drives := make([]*driveRunner, 0, len(m.drives))
	for _, d := range m.put.Drives {
		if r, ok := m.drives[d.ID]; ok {
			drives = append(drives, r)
		}
	}
	rep := storage.Report{
		Copies: append([]storage.CopyStatus{}, m.refusedCopies...),
		Drives: append([]storage.DriveStatus{}, m.refusedDrives...),
	}
	m.mu.Unlock()
	for _, r := range copies {
		rep.Copies = append(rep.Copies, r.status())
	}
	for _, r := range drives {
		rep.Drives = append(rep.Drives, r.status())
	}
	h := m.helper()
	rep.Features = []string{"copy"}
	if h.usable() {
		rep.Features = append(rep.Features, "drive")
	}
	rep.Procy = h.Caps.Procy
	return rep
}

// active reports whether anything runs now.
func (m *Manager) active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.copies {
		if r.active() {
			return true
		}
	}
	for _, r := range m.drives {
		if r.active() {
			return true
		}
	}
	return false
}

func (m *Manager) sendStatus() {
	conn, version := m.connection()
	if conn == nil || version < MinServerVersion {
		return
	}
	b, err := json.Marshal(m.Report())
	if err != nil {
		m.log.Errorf("Can't encode the cloud storage status: %v", err)
		return
	}
	if _, _, err := conn.SendRequest(storage.StatusRequest, false, b); err != nil {
		m.log.Debugf("Can't send the cloud storage status: %v", err)
	}
}

// statusLoop sends storage_status every StatusActive while something runs, StatusIdle when not, and
// StatusDebounce after a change.
func (m *Manager) statusLoop(ctx context.Context) {
	for {
		every := StatusIdle
		if m.active() {
			every = StatusActive
		}
		select {
		case <-ctx.Done():
			return
		case <-m.clock.After(every):
		case <-m.changedc:
			select {
			case <-ctx.Done():
				return
			case <-m.clock.After(StatusDebounce):
			}
			select { // changes during the wait are in this report
			case <-m.changedc:
			default:
			}
		}
		m.sendStatus()
	}
}

// maintain checks the tokens in use every minute and removes the index of copies removed long ago once a day.
func (m *Manager) maintain(ctx context.Context) {
	m.cleanup()
	lastCleanup := m.clock.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.clock.After(tokenCheckEvery):
		}
		m.secrets.check(m.tokensInUse())
		if m.clock.Now().Sub(lastCleanup) >= 24*time.Hour {
			m.cleanup()
			lastCleanup = m.clock.Now()
		}
	}
}

func (m *Manager) tokensInUse() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	locs := map[string]storage.Location{}
	for _, l := range m.put.Locations {
		locs[l.ID] = l
	}
	var keys []string
	for _, c := range m.put.Copies {
		if l := locs[c.LocationID]; l.Access == storage.AccessKey {
			keys = append(keys, storage.TokenKey(l.ID, c.Direction != storage.Download))
		}
	}
	for _, d := range m.put.Drives {
		if l := locs[d.LocationID]; l.Access == storage.AccessKey {
			keys = append(keys, storage.TokenKey(l.ID, !d.ReadOnly))
		}
	}
	return keys
}

// safeID: item IDs name folders in data_dir.
var safeID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// copyDir is the folder of a copy's index: <data_dir>/storage/copies/<id> (cloud drives' caches are in
// <data_dir>/storage/drives/<id>).
func (m *Manager) copyDir(id string) string { return filepath.Join(m.dir, "copies", id) }

func markRemoved(dir string, now time.Time) {
	if _, err := os.Stat(dir); err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, removedMarker), []byte(now.UTC().Format(time.RFC3339)), 0o600)
}

func unmarkRemoved(dir string) {
	_ = os.Remove(filepath.Join(dir, removedMarker))
}

// cleanup deletes the folders of copies removed more than KeepRemovedIndex ago.
func (m *Manager) cleanup() {
	entries, err := os.ReadDir(filepath.Join(m.dir, "copies"))
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := m.copyDir(e.Name())
		b, err := os.ReadFile(filepath.Join(dir, removedMarker))
		if err != nil {
			continue
		}
		at, err := time.Parse(time.RFC3339, string(b))
		if err != nil || m.clock.Now().Sub(at) < KeepRemovedIndex {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			m.log.Errorf("Can't remove the index of removed copy %s: %v", e.Name(), err)
		}
	}
}
