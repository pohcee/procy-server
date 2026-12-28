package cloudstorage

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pohcee/procy-server/server/cluster"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/server/metering"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/tenant"
)

// Vault encrypts and decrypts with the organization's vault key (*vault.Manager); both fail while the vault is locked.
type Vault interface {
	Encrypt(ctx context.Context, plain []byte) (string, error)
	Decrypt(ctx context.Context, encoded string) ([]byte, error)
}

// ShareCredentials gives the smb credential of a device with its secret, for the device to read the share
// (credentials.Service UseForDevice).
type ShareCredentials interface {
	UseForDevice(ctx context.Context, clientID string, id int64) (*credentials.Credential, *credentials.Secret, error)
}

// Device is what the server knows of a device (connected anywhere in the cluster, or as stored).
type Device struct {
	Found     bool
	Connected bool
	Name      string
	Kernel    string // "windows", "linux", … ("" unknown)
	Version   string // of its client
	// StorageVersion and SecretsKey are what its client said at its last connect.
	StorageVersion int
	SecretsKey     string
}

// Supported reports whether the device's client said it takes cloud storage.
func (d Device) Supported() bool {
	_, err := parseSecretsKey(d.SecretsKey)
	return d.StorageVersion >= 1 && err == nil
}

// Devices reads devices (the tenant from ctx).
type Devices interface {
	Device(ctx context.Context, clientID string) (Device, error)
}

// Pusher sends put_storage (dispatch.Dispatcher).
type Pusher interface {
	PutStorage(ctx context.Context, clientID string, req dispatch.StoragePut) (*storage.PutReply, error)
}

// Options make a Service.
type Options struct {
	Store       Store
	Vault       Vault
	Credentials ShareCredentials
	Devices     Devices
	Pusher      Pusher
	// Google mints tokens and checks locations; nil: NoGoogle.
	Google Google
	// Meter counts the bytes devices report (nil: off).
	Meter *metering.Meter
	// Cluster says which tenants there are and who runs the periodic work; nil: cluster.Standalone.
	Cluster cluster.Coordinator
	// Claimer takes the push requests of device processes (Postgres); nil: none (a standalone server pushes itself).
	Claimer PushClaimer
	// Buckets is the server's own access to buckets (add-only locations, locations without a key, backups); nil: GCS{}.
	Buckets Buckets
	// Procy is the server's account for customers ([cloud_storage] customer_account); nil: access "procy" is off.
	Procy *ProcyAccount
	// Backups keeps backups (nil: none are sent to devices); BackupHooks, BackupMailer (alerts) and BackupLink (the
	// link to a backup's page in alerts) may be nil.
	Backups      BackupStore
	BackupHooks  BackupHooks
	BackupMailer BackupMailer
	BackupLink   func(ctx context.Context, backupID string) string
	// Shared resolves the location SharedID (the organization's shared storage); nil: copies and drives into it are
	// refused.
	Shared SharedStorage
	// TokenLifetime caps the tokens handed out; PushInterval is how often devices get their settings again;
	// StatusRetention how long a status nothing was heard of is kept ([cloud_storage]).
	TokenLifetime, PushInterval, StatusRetention time.Duration
	// Debounce is how long a change waits for more changes before the device is sent its settings (default 2 s).
	Debounce time.Duration
	Log      *logger.Logger
	// Now replaces time.Now (tests).
	Now func() time.Time
}

// Service tells devices their cloud storage settings, with fresh secrets: only processes that have the vault make
// one (a standalone server, the api processes of a cluster). It is also the DeviceEvents of a standalone server's
// client listener.
type Service struct {
	o    Options
	life context.Context //nolint:containedctx // the server's: pushes run after the call that caused them returned

	// backupBusy holds the runs a check goes on for (tenant/run id); noMailLogged: that alerts can't be mailed was said
	backupBusy   sync.Map
	backupGoing  sync.WaitGroup
	noMailLogged atomic.Bool

	mu      sync.Mutex
	pending map[clientKey]*pendingPush
	locks   map[clientKey]*sync.Mutex
	asked   map[clientKey]time.Time // the last storage_secrets of each device, to limit them

	tokensMu sync.Mutex
	tokens   map[tokenKey]storage.Token

	// pushing: a PushAll runs (Run starts the next only after it)
	pushing atomic.Bool

	// hidden: the messages of devices' items in Procy storage logged already (hideProcy), to log each once
	hiddenMu sync.Mutex
	hidden   map[string]struct{}
}

type clientKey struct {
	tid tenant.ID
	id  string
}

type pendingPush struct {
	timer   *time.Timer
	retries int // pushes left to try again while the device isn't ready (a device event)
}

type tokenKey struct {
	tid      tenant.ID
	location string
	// bucket and prefix: a token is for what the location was when it was made (another process may not have heard
	// of a change)
	bucket, prefix string
	write          bool
	key            [32]byte // of the encrypted key: a new key makes new tokens
	addOnly        bool
	access         string
}

func keyHash(secret string) [32]byte { return sha256.Sum256([]byte(secret)) }

// Defaults of the options.
const (
	DefaultDebounce = 2 * time.Second
	// pushLease names the lease of the periodic push, per tenant.
	pushLease = "cloud_storage_push"
	// secretsEvery is how often a device's storage_secrets lead to a push at most.
	secretsEvery = 10 * time.Second
	// retryAfter is how long a push for a device event waits before trying again while the device isn't ready here
	// (its connect not stored yet), up to retries times.
	retryAfter = 5 * time.Second
	retries    = 4
	// tokenMargin: a cached token is used again only if it is valid for PushInterval and this much more.
	tokenMargin = 10 * time.Minute
	// pushTimeout bounds one push (the device's answer included).
	pushTimeout = time.Minute
	// pushParallel is how many devices the periodic push sends to at once.
	pushParallel = 8
)

// NewService returns a Service; life is the server's context (pushes run in it). Run it for the periodic pushes.
func NewService(life context.Context, o Options) (*Service, error) {
	switch {
	case o.Store == nil:
		return nil, errors.New("cloud storage: Store is required")
	case o.Devices == nil:
		return nil, errors.New("cloud storage: Devices is required")
	case o.Pusher == nil:
		return nil, errors.New("cloud storage: Pusher is required")
	}
	if o.Google == nil {
		o.Google = NoGoogle{}
	}
	if o.Buckets == nil {
		o.Buckets = GCS{}
	}
	if o.Cluster == nil {
		o.Cluster = cluster.Standalone{}
	}
	if o.Debounce <= 0 {
		o.Debounce = DefaultDebounce
	}
	if o.TokenLifetime <= 0 {
		o.TokenLifetime = time.Hour
	}
	if o.PushInterval <= 0 {
		o.PushInterval = 30 * time.Minute
	}
	if o.StatusRetention <= 0 {
		o.StatusRetention = 30 * 24 * time.Hour
	}
	if o.Log == nil {
		o.Log = logger.NewLogger("cloud-storage", logger.LogOutput{}, logger.LogLevelError)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if life == nil {
		life = context.Background()
	}
	return &Service{o: o, life: life, pending: map[clientKey]*pendingPush{}, locks: map[clientKey]*sync.Mutex{},
		asked: map[clientKey]time.Time{}, tokens: map[tokenKey]storage.Token{}}, nil
}

// Store is the service's store.
func (s *Service) Store() Store { return s.o.Store }

// Google is the service's Google.
func (s *Service) Google() Google { return s.o.Google }

// Errors of Push: nothing was sent.
var (
	ErrDeviceOffline     = errors.New("the device isn't connected")
	ErrDeviceUnsupported = errors.New("the device's client doesn't take cloud storage")
)

// Changed sends the device clientID of tid its settings after Debounce, once for all changes until then; a device that
// isn't connected gets them when it connects.
func (s *Service) Changed(tid tenant.ID, clientID string) {
	s.schedule(clientKey{tid, clientID}, s.o.Debounce, 0)
}

// ChangedNow is Changed without waiting.
func (s *Service) ChangedNow(tid tenant.ID, clientID string) {
	s.schedule(clientKey{tid, clientID}, 0, 0)
}

// LocationChanged sends every device that uses location id of the tenant of ctx its settings (Changed).
func (s *Service) LocationChanged(ctx context.Context, id string) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return
	}
	uses, err := s.o.Store.LocationUses(ctx, id)
	if err != nil {
		s.o.Log.Errorf("storage location %s of %s changed: its devices: %v", id, tid, err)
		return
	}
	s.forgetTokens(tid, id)
	seen := map[string]bool{}
	for _, u := range uses {
		if !seen[u.ClientID] {
			seen[u.ClientID] = true
			s.Changed(tid, u.ClientID)
		}
	}
}

// schedule pushes to k after delay; retry is how often to try again while the device isn't ready. A push already
// scheduled keeps its time and takes the higher retry.
func (s *Service) schedule(k clientKey, delay time.Duration, retry int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.pending[k]; ok {
		p.retries = max(p.retries, retry)
		return
	}
	p := &pendingPush{retries: retry}
	s.pending[k] = p
	p.timer = time.AfterFunc(delay, func() { s.fire(k) })
}

func (s *Service) fire(k clientKey) {
	s.mu.Lock()
	p := s.pending[k]
	delete(s.pending, k)
	s.mu.Unlock()
	if p == nil || s.life.Err() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(tenant.WithID(s.life, k.tid), pushTimeout)
	defer cancel()
	err := s.Push(ctx, k.id)
	switch {
	case err == nil:
	case p.retries > 0 && retryable(err):
		s.schedule(k, retryAfter, p.retries-1)
	case errors.Is(err, ErrDeviceOffline), errors.Is(err, ErrDeviceUnsupported), errors.Is(err, dispatch.ErrClientNotConnected):
		s.o.Log.Debugf("device %s of %s: no cloud storage settings sent: %v", k.id, k.tid, err)
	default:
		s.o.Log.Errorf("device %s of %s: cloud storage settings: %v", k.id, k.tid, err)
	}
}

// retryable: the device may be ready in a moment (its connect not seen here yet, or seen with an older key).
func retryable(err error) bool {
	return errors.Is(err, ErrDeviceOffline) || errors.Is(err, ErrDeviceUnsupported) ||
		errors.Is(err, dispatch.ErrClientNotConnected) || errors.Is(err, dispatch.ErrSecretsKeyChanged) ||
		errors.Is(err, dispatch.ErrStorageUnsupported)
}

// lock serializes the pushes to one device.
func (s *Service) lock(k clientKey) func() {
	s.mu.Lock()
	m, ok := s.locks[k]
	if !ok {
		m = &sync.Mutex{}
		s.locks[k] = m
	}
	s.mu.Unlock()
	m.Lock()
	return m.Unlock
}

// Push sends device clientID (tenant from ctx) its whole cloud storage set now, with fresh secrets, and stores its
// answer. ErrDeviceOffline, ErrDeviceUnsupported: nothing was sent (an old client never gets anything).
func (s *Service) Push(ctx context.Context, clientID string) error {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return err
	}
	defer s.lock(clientKey{tid, clientID})()
	dev, err := s.o.Devices.Device(ctx, clientID)
	switch {
	case err != nil:
		return err
	case !dev.Found, !dev.Connected:
		return ErrDeviceOffline
	case !dev.Supported():
		return ErrDeviceUnsupported
	}
	put, left, problem, err := s.build(ctx, clientID, dev)
	if err != nil {
		return err
	}
	if size := len(mustJSON(put)); size > MaxPutBytes {
		err = fmt.Errorf("the settings are too large to send (%d bytes, at most %d): remove copies or skip patterns", size, MaxPutBytes)
		s.saveFailure(ctx, clientID, left, err)
		return err
	}
	reply, err := s.o.Pusher.PutStorage(ctx, clientID, dispatch.StoragePut{Put: *put, SecretsKey: dev.SecretsKey})
	if err != nil {
		if !errors.Is(err, dispatch.ErrClientNotConnected) && !errors.Is(err, dispatch.ErrStorageUnsupported) {
			s.saveFailure(ctx, clientID, left, err)
		}
		return err
	}
	kinds := map[string]string{}
	for _, c := range put.Copies {
		kinds[c.ID] = KindCopy
	}
	for _, d := range put.Drives {
		kinds[d.ID] = KindDrive
	}
	items := left
	for _, a := range reply.Items {
		kind, ok := kinds[a.ID]
		if !ok {
			continue
		}
		items = append(items, Status{Kind: kind, ID: a.ID, Accept: mustJSON(trimAccept(a))})
	}
	pushed := storage.ItemAccept{ID: clientID, OK: problem == "", Message: problem}
	if problem != "" {
		pushed.Refused = RefusedServer
	}
	items = append(items, Status{Kind: KindDevice, ID: clientID, Accept: mustJSON(pushed)})
	if err := s.o.Store.SaveAccepts(ctx, clientID, items); err != nil {
		return fmt.Errorf("storing the device's answer: %w", err)
	}
	return nil
}

// MaxPutBytes is the most a put_storage may have: below the most an SSH request of the client takes (240 KiB).
const MaxPutBytes = 200 * 1024

// saveFailure keeps that the device couldn't be sent its settings, and why, for the API (DeviceView.PushError).
func (s *Service) saveFailure(ctx context.Context, clientID string, left []Status, err error) {
	a := storage.ItemAccept{ID: clientID, Refused: RefusedServer, Message: truncate(err.Error(), maxMessage)}
	items := append(left, Status{Kind: KindDevice, ID: clientID, Accept: mustJSON(a)})
	if err := s.o.Store.SaveAccepts(ctx, clientID, items); err != nil {
		s.o.Log.Errorf("device %s: storing that its settings couldn't be sent: %v", clientID, err)
	}
}

// RefusedServer is the refusal of an item the server left out of put_storage (its Message says why), and of a device
// whose secrets couldn't all be made.
const RefusedServer = "server"

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

// trimAccept bounds what a device says of an item.
func trimAccept(a storage.ItemAccept) storage.ItemAccept {
	a.Refused = truncate(a.Refused, 32)
	a.Message = truncate(a.Message, maxMessage)
	return a
}

// build makes the put_storage of a device: its locations, copies, drives and sealed secrets. left are the statuses
// of items it leaves out (refused by the server); problem says what secrets couldn't be made ("" none).
// locationUse is what the items of a device do with a location.
type locationUse struct {
	ro, rw bool
	// rwDrive: a cloud drive writes (its helper doesn't hold writes while the location is full)
	rwDrive bool
	// folders of the items of shared storage, by use
	roFolders, rwFolders []string
}

// ItemLocationID is the location id sent for an item (copy, cloud drive or backup) of an add-only location: each such
// item gets a location of its own, the location's folder and the item's, so that its tokens reach only that folder.
func ItemLocationID(locationID, itemID string) string { return locationID + ":" + itemID }

// locationTokens adds to secrets the tokens of location l, sent as id, for use u, and returns the problems of those
// it can't get.
func (s *Service) locationTokens(ctx context.Context, tid tenant.ID, id string, l *Location, u *locationUse, shared *SharedPlace,
	dev Device, secrets *storage.Secrets) []string {
	var problems []string
	for _, write := range []bool{false, true} {
		if (write && !u.rw) || (!write && !u.ro) {
			continue
		}
		var tok storage.Token
		var err error
		switch {
		case l.ID == SharedID:
			// cloud drives don't hold writes while full (procy's helper): read only then
			version := dev.StorageVersion * boolInt(!u.rwDrive)
			tok, err = s.sharedToken(ctx, shared, u.roFolders, u.rwFolders, write, version)
		case l.AddOnly || l.Access == AccessProcy:
			tok, err = s.tokenFrom(ctx, tid, l, write)
		default:
			tok, err = s.token(ctx, tid, l, write)
		}
		if err != nil {
			problems = append(problems, fmt.Sprintf("no token for the storage location %q: %v", l.Name, err))
			continue
		}
		if secrets.Tokens == nil {
			secrets.Tokens = map[string]storage.Token{}
		}
		secrets.Tokens[storage.TokenKey(id, write)] = tok
	}
	return problems
}

// deviceBackups returns the backups of the device whose client takes them, with their locations (looked up with
// location), and why the others can't be sent ({id, why}).
func (s *Service) deviceBackups(ctx context.Context, clientID string, dev Device, location func(string) (*Location, error),
	gone func(string) string) (ok []Backup, places []*Location, refused [][2]string, err error) {
	if s.o.Backups == nil || dev.StorageVersion < storage.VersionBackup {
		return nil, nil, nil, nil
	}
	backups, err := s.o.Backups.ListBackups(ctx, clientID)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, b := range backups {
		l, err := location(b.LocationID)
		switch {
		case err != nil:
			return nil, nil, nil, err
		case l == nil:
			refused = append(refused, [2]string{b.ID, gone(b.LocationID)})
		case !l.AddOnly:
			refused = append(refused, [2]string{b.ID, "its storage location isn't add-only"})
		default:
			ok, places = append(ok, b), append(places, l)
		}
	}
	return ok, places, refused, nil
}

func (s *Service) build(ctx context.Context, clientID string, dev Device) (put *storage.Put, left []Status, problem string, err error) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	copies, err := s.o.Store.ListCopies(ctx, clientID)
	if err != nil {
		return nil, nil, "", err
	}
	drives, err := s.o.Store.ListDrives(ctx, clientID)
	if err != nil {
		return nil, nil, "", err
	}
	locs := map[string]*Location{}
	var shared *SharedPlace
	location := func(id string) (*Location, error) {
		if l, ok := locs[id]; ok {
			return l, nil
		}
		if id == SharedID {
			if s.o.Shared == nil {
				locs[id] = nil
				return nil, nil
			}
			p, err := s.o.Shared.DevicePlace(ctx)
			if err != nil {
				return nil, err
			}
			shared = p
			var l *Location
			if p != nil {
				l = sharedLocation(p)
			}
			locs[id] = l
			return l, nil
		}
		l, err := s.o.Store.GetLocation(ctx, id)
		locs[id] = l
		return l, err
	}
	gone := func(id string) string {
		if id == SharedID {
			return "shared storage is off, or its place can't be used now (see its settings)"
		}
		return "its storage location no longer exists"
	}
	put = &storage.Put{Locations: []storage.Location{}, Copies: []storage.Copy{}, Drives: []storage.Drive{}}
	secrets := storage.Secrets{}
	// uses and sent are by the location id sent: sent is the location with the folder its tokens are for
	uses := map[string]*locationUse{}
	sent := map[string]*Location{}
	var problems []string
	refuse := func(kind, id, why string) {
		left = append(left, Status{Kind: kind, ID: id, Accept: mustJSON(storage.ItemAccept{ID: id, Refused: RefusedServer, Message: why})})
	}
	// need notes that item itemID uses folder of l, and returns the location id and folder to send it with: an item of
	// an add-only location gets a location of its own (ItemLocationID) with its folder in the location's.
	need := func(l *Location, itemID, folder string, write bool) (string, string) {
		id := l.ID
		if l.AddOnly && l.ID != SharedID {
			own := *l
			own.Prefix += folder
			id, l, folder = ItemLocationID(l.ID, itemID), &own, ""
		}
		sent[id] = l
		u := uses[id]
		if u == nil {
			u = &locationUse{}
			uses[id] = u
		}
		if write {
			u.rw = true
			u.rwFolders = append(u.rwFolders, folder)
		} else {
			u.ro = true
			u.roFolders = append(u.roFolders, folder)
		}
		return id, folder
	}
	for _, c := range copies {
		l, err := location(c.LocationID)
		if err != nil {
			return nil, nil, "", err
		}
		if l == nil {
			refuse(KindCopy, c.ID, gone(c.LocationID))
			continue
		}
		w := wireCopy(c)
		if c.SourceKind == storage.SourceShare {
			share, password, why := s.share(ctx, clientID, c.CredentialID)
			if why != "" {
				refuse(KindCopy, c.ID, why)
				continue
			}
			w.Share = share
			if password != "" {
				if secrets.Shares == nil {
					secrets.Shares = map[string]string{}
				}
				secrets.Shares[c.ID] = password
			}
		}
		w.LocationID, w.Prefix = need(l, c.ID, c.Prefix, c.Writes())
		put.Copies = append(put.Copies, w)
	}
	for _, d := range drives {
		l, err := location(d.LocationID)
		if err != nil {
			return nil, nil, "", err
		}
		if l == nil {
			refuse(KindDrive, d.ID, gone(d.LocationID))
			continue
		}
		w := wireDrive(d)
		w.LocationID, w.Prefix = need(l, d.ID, d.Prefix, d.Writes())
		uses[w.LocationID].rwDrive = uses[w.LocationID].rwDrive || d.Writes()
		put.Drives = append(put.Drives, w)
	}
	backups, places, refused, err := s.deviceBackups(ctx, clientID, dev, location, gone)
	if err != nil {
		return nil, nil, "", err
	}
	for i, b := range backups {
		w := b.Wire()
		w.LocationID, w.Prefix = need(places[i], b.ID, b.Prefix, true)
		put.Copies = append(put.Copies, w)
	}
	for _, r := range refused {
		refuse(KindCopy, r[0], r[1])
	}
	ids := make([]string, 0, len(uses))
	for id := range uses {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		l := sent[id]
		if id == SharedID {
			put.Locations = append(put.Locations, wireShared(l, shared.Full, dev.StorageVersion))
		} else {
			w := l.Wire()
			w.ID = id
			put.Locations = append(put.Locations, w)
		}
		if l.Access != storage.AccessKey && l.Access != AccessProcy {
			continue
		}
		problems = append(problems, s.locationTokens(ctx, tid, id, l, uses[id], shared, dev, &secrets)...)
	}
	if len(secrets.Tokens) > 0 || len(secrets.Shares) > 0 {
		if put.Sealed, err = Seal(secrets, dev.SecretsKey); err != nil {
			return nil, nil, "", err
		}
	}
	for _, p := range problems {
		s.o.Log.Errorf("device %s of %s: %s", clientID, tid, p)
	}
	if len(problems) > 0 {
		problem = truncate(problems[0], maxMessage)
	}
	return put, left, problem, nil
}

// share returns the share of a copy and its password, or why it can't be used.
func (s *Service) share(ctx context.Context, clientID string, credentialID int64) (*storage.Share, string, string) {
	if s.o.Credentials == nil {
		return nil, "", "this server keeps no saved shared drives"
	}
	c, secret, err := s.o.Credentials.UseForDevice(ctx, clientID, credentialID)
	if err != nil {
		if errors.Is(err, credentials.ErrNotFound) {
			return nil, "", "its saved shared drive no longer exists"
		}
		return nil, "", "its saved shared drive can't be read now (is the vault unlocked?)"
	}
	if c.Type != credentials.TypeSMB || c.Settings.Share == "" {
		return nil, "", "its saved shared drive isn't an smb credential that names a share"
	}
	return &storage.Share{Host: c.Settings.Host, Port: c.Settings.Port, Share: c.Settings.Share, Username: c.Username,
		Domain: c.Domain}, secret.Password, ""
}

// token returns a token for location l: one cached while it is valid long enough, else a new one from its key.
func (s *Service) token(ctx context.Context, tid tenant.ID, l *Location, write bool) (storage.Token, error) {
	k := tokenKey{tid: tid, location: l.ID, bucket: l.Bucket, prefix: l.Prefix, write: write, key: keyHash(l.Secret),
		access: l.Access}
	now := s.o.Now()
	s.tokensMu.Lock()
	tok, ok := s.tokens[k]
	s.tokensMu.Unlock()
	if ok && tok.Expires.Sub(now) > s.o.PushInterval+tokenMargin {
		return tok, nil
	}
	if l.Secret == "" {
		return storage.Token{}, errors.New("the location has no key")
	}
	if s.o.Vault == nil {
		return storage.Token{}, errors.New("this server process has no vault to read the location's key")
	}
	key, err := s.o.Vault.Decrypt(ctx, l.Secret)
	if err != nil {
		return storage.Token{}, fmt.Errorf("the vault can't decrypt its key (is it unlocked?): %w", err)
	}
	defer clear(key)
	tok, err = s.o.Google.Token(ctx, key, l.Bucket, l.Prefix, write)
	if err != nil {
		return storage.Token{}, err
	}
	if limit := now.Add(s.o.TokenLifetime); tok.Expires.IsZero() || tok.Expires.After(limit) {
		tok.Expires = limit
	}
	s.tokensMu.Lock()
	s.tokens[k] = tok
	s.tokensMu.Unlock()
	return tok, nil
}

// forgetTokens drops the cached tokens of a location (it changed or was deleted).
func (s *Service) forgetTokens(tid tenant.ID, locationID string) {
	s.tokensMu.Lock()
	defer s.tokensMu.Unlock()
	for k := range s.tokens {
		if k.tid == tid && k.location == locationID {
			delete(s.tokens, k)
		}
	}
}

func wireCopy(c Copy) storage.Copy {
	w := storage.Copy{ID: c.ID, LocationID: c.LocationID, Prefix: c.Prefix, SourceKind: c.SourceKind,
		SourcePath: c.SourcePath, Direction: c.Direction, Deletions: c.Deletions, Conflicts: c.Conflicts,
		IntervalS: c.IntervalS, WindowFrom: c.WindowFrom, WindowTo: c.WindowTo, RateKbps: c.RateKbps,
		Skip: c.Skip, MaxDeletePct: c.MaxDeletePct, Paused: c.Paused}
	if c.RunRequestedAt != nil {
		w.RunRequested = c.RunRequestedAt.UTC()
	}
	if c.ContinueRequestedAt != nil {
		w.ContinueRequested = c.ContinueRequestedAt.UTC()
	}
	return w
}

func wireDrive(d Drive) storage.Drive {
	return storage.Drive{ID: d.ID, LocationID: d.LocationID, Prefix: d.Prefix, Mount: d.Mount, ReadOnly: d.ReadOnly,
		AllUsers: d.AllUsers, CacheMaxMB: d.CacheMaxMB, CacheMinFreeMB: d.CacheMinFreeMB, CacheAgeH: d.CacheAgeH,
		SaveAfterS: d.SaveAfterS, FreshS: d.FreshS}
}

// ---- events of devices (the client listener)

// DeviceEvents is what the client listener tells of devices that take cloud storage (clientdata.Client
// StorageConnection); ctx has the device's tenant. A standalone server's (and an api process's) is the Service, a
// device process's a Relay.
type DeviceEvents interface {
	// Connected: the device connected and takes cloud storage.
	Connected(ctx context.Context, clientID string)
	// Report: the device sent storage_status.
	Report(ctx context.Context, clientID string, r storage.Report)
	// NeedSecrets: the device sent storage_secrets.
	NeedSecrets(ctx context.Context, clientID string, n storage.NeedSecrets)
}

var _ DeviceEvents = (*Service)(nil)

func (s *Service) Connected(ctx context.Context, clientID string) {
	if tid, err := tenant.FromContext(ctx); err == nil {
		s.schedule(clientKey{tid, clientID}, 0, retries)
	}
}

func (s *Service) Report(ctx context.Context, clientID string, r storage.Report) {
	if s.o.Shared != nil && (len(r.Copies) > 0 || len(r.Drives) > 0) && s.o.Shared.InProcy(ctx) {
		r = s.hideProcy(ctx, clientID, r)
	}
	inc := SaveReport(ctx, s.o.Store, s.o.Meter, s.o.Log, clientID, r)
	if s.o.Shared != nil && len(inc) > 0 {
		s.sharedWrote(ctx, clientID, inc)
	}
	s.backupReports(ctx, clientID, r)
}

// hideProcy returns r with the messages of the device's items in shared storage (in Procy storage) hidden
// (HideProcyMessage), logging what was hidden.
func (s *Service) hideProcy(ctx context.Context, clientID string, r storage.Report) storage.Report {
	copies, err := s.o.Store.ListCopies(ctx, clientID)
	drives, derr := s.o.Store.ListDrives(ctx, clientID)
	if err := errors.Join(err, derr); err != nil {
		// unknown which are in shared storage: every item's messages are hidden rather than show the operators'
		s.o.Log.Errorf("device %s: reading its items to hide Procy storage's details in its report: %v", clientID, err)
	}
	shared := map[string]bool{}
	for _, c := range copies {
		shared[StatusKey(KindCopy, c.ID)] = c.LocationID == SharedID
	}
	for _, d := range drives {
		shared[StatusKey(KindDrive, d.ID)] = d.LocationID == SharedID
	}
	in := func(kind, id string) bool {
		v, known := shared[StatusKey(kind, id)]
		return v || !known
	}
	tid, _ := tenant.FromContext(ctx)
	logged := func(kind, id, before, after string) {
		if before != after && s.firstHidden(string(tid)+"/"+clientID+"/"+kind+"/"+id, before) {
			s.o.Log.Infof("device %s of %s: %s %s in Procy storage reported (hidden from the organization): %s",
				clientID, tid, kind, id, truncate(before, maxMessage))
		}
	}
	out := r
	out.Copies = make([]storage.CopyStatus, len(r.Copies))
	for i, c := range r.Copies {
		out.Copies[i] = c
		if in(KindCopy, c.ID) {
			h := hideCopyStatus(c)
			logged(KindCopy, c.ID, c.Message, h.Message)
			for j := range h.Errors {
				logged(KindCopy, c.ID, c.Errors[j].Message, h.Errors[j].Message)
			}
			out.Copies[i] = h
		}
	}
	out.Drives = make([]storage.DriveStatus, len(r.Drives))
	for i, d := range r.Drives {
		out.Drives[i] = d
		if in(KindDrive, d.ID) {
			h := hideDriveStatus(d)
			logged(KindDrive, d.ID, d.Message, h.Message)
			for j := range h.Errors {
				logged(KindDrive, d.ID, d.Errors[j].Message, h.Errors[j].Message)
			}
			out.Drives[i] = h
		}
	}
	return out
}

// firstHidden reports whether msg is new for item key since it was last logged (devices report every minute).
func (s *Service) firstHidden(key, msg string) bool {
	s.hiddenMu.Lock()
	defer s.hiddenMu.Unlock()
	if s.hidden == nil || len(s.hidden) > 10000 {
		s.hidden = map[string]struct{}{}
	}
	k := key + "\x00" + msg
	if _, ok := s.hidden[k]; ok {
		return false
	}
	s.hidden[k] = struct{}{}
	return true
}

// sharedWrote tells shared storage what the device's copies and cloud drives into it uploaded since their last
// report (inc), so that Procy storage counts it toward the organization's limit at once.
func (s *Service) sharedWrote(ctx context.Context, clientID string, inc map[string]Totals) {
	var up int64
	copies, err := s.o.Store.ListCopies(ctx, clientID)
	if err == nil {
		for _, c := range copies {
			if c.LocationID == SharedID {
				up = saturatingAdd(up, inc[StatusKey(KindCopy, c.ID)].Up)
			}
		}
	}
	drives, derr := s.o.Store.ListDrives(ctx, clientID)
	if derr == nil {
		for _, d := range drives {
			if d.LocationID == SharedID {
				up = saturatingAdd(up, inc[StatusKey(KindDrive, d.ID)].Up)
			}
		}
	}
	if err := errors.Join(err, derr); err != nil {
		s.o.Log.Errorf("device %s: reading its items to count what it wrote into shared storage: %v", clientID, err)
	}
	if up = min(up, MaxReportIncrease); up > 0 {
		s.o.Shared.DeviceWrote(ctx, up)
	}
}

func (s *Service) NeedSecrets(ctx context.Context, clientID string, n storage.NeedSecrets) {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return
	}
	k := clientKey{tid, clientID}
	now := s.o.Now()
	s.mu.Lock()
	last := s.asked[k]
	s.asked[k] = now
	s.mu.Unlock()
	delay := max(0, secretsEvery-now.Sub(last))
	s.o.Log.Debugf("device %s of %s asks for cloud storage secrets (%s)", clientID, tid, truncate(n.Reason, 32))
	s.schedule(k, delay, retries)
}

// ---- periodic work

// Run sends every device with copies or drives its settings every PushInterval (fresh tokens), prunes old
// statuses, and, with a Claimer, takes the push requests of device processes, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(s.o.PushInterval)
	defer tick.Stop()
	var sweep <-chan time.Time
	if s.o.Claimer != nil {
		t := time.NewTicker(sweepEvery)
		defer t.Stop()
		sweep = t.C
		s.Sweep(ctx)
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if s.pushing.CompareAndSwap(false, true) {
				go func() {
					defer s.pushing.Store(false)
					s.PushAll(ctx)
				}()
			}
		case <-sweep:
			s.Sweep(ctx)
		}
	}
}

// forgetOld drops expired tokens and old storage_secrets marks, so that the maps don't grow with every location and
// device ever seen.
func (s *Service) forgetOld() {
	now := s.o.Now()
	s.tokensMu.Lock()
	for k, t := range s.tokens {
		if !t.Expires.After(now) {
			delete(s.tokens, k)
		}
	}
	s.tokensMu.Unlock()
	s.mu.Lock()
	for k, at := range s.asked {
		if now.Sub(at) > secretsEvery {
			delete(s.asked, k)
		}
	}
	s.mu.Unlock()
}

// sweepEvery is how often the push requests of device processes are looked for, besides the change feed.
const sweepEvery = 30 * time.Second

// PushAll sends every device with copies or drives of every tenant this process holds the push lease of its
// settings, and prunes the tenant's old statuses.
func (s *Service) PushAll(ctx context.Context) {
	s.forgetOld()
	tenants, err := s.o.Cluster.Tenants(ctx)
	if err != nil {
		s.o.Log.Errorf("cloud storage: tenants: %v", err)
		return
	}
	for _, tid := range tenants {
		ok, err := s.o.Cluster.Lease(ctx, pushLease, tid, s.o.PushInterval+time.Minute)
		if err != nil || !ok {
			continue
		}
		tctx := tenant.WithID(ctx, tid)
		if n, err := s.o.Store.PruneStatus(tctx, s.o.Now().Add(-s.o.StatusRetention)); err != nil {
			s.o.Log.Errorf("cloud storage of %s: pruning statuses: %v", tid, err)
		} else if n > 0 {
			s.o.Log.Debugf("cloud storage of %s: %d old statuses pruned", tid, n)
		}
		ids, err := s.o.Store.ClientsWithItems(tctx)
		if err != nil {
			s.o.Log.Errorf("cloud storage of %s: devices: %v", tid, err)
			continue
		}
		s.pushEach(tctx, tid, ids)
	}
}

func (s *Service) pushEach(ctx context.Context, tid tenant.ID, ids []string) {
	sem := make(chan struct{}, pushParallel)
	var wg sync.WaitGroup
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-sem; wg.Done() }()
			pctx, cancel := context.WithTimeout(ctx, pushTimeout)
			defer cancel()
			if err := s.Push(pctx, id); err != nil && !errors.Is(err, ErrDeviceOffline) && !errors.Is(err, ErrDeviceUnsupported) &&
				!errors.Is(err, dispatch.ErrClientNotConnected) {
				s.o.Log.Errorf("device %s of %s: cloud storage settings: %v", id, tid, err)
			}
		}()
	}
	wg.Wait()
}

// Sweep takes the pending push requests of device processes of every tenant (Claimer) and pushes.
func (s *Service) Sweep(ctx context.Context) {
	if s.o.Claimer == nil {
		return
	}
	tenants, err := s.o.Cluster.Tenants(ctx)
	if err != nil {
		s.o.Log.Errorf("cloud storage: tenants: %v", err)
		return
	}
	for _, tid := range tenants {
		tctx := tenant.WithID(ctx, tid)
		ids, err := s.o.Claimer.PendingPushes(tctx)
		if err != nil {
			s.o.Log.Errorf("cloud storage of %s: push requests: %v", tid, err)
			continue
		}
		for _, id := range ids {
			s.claim(tctx, tid, id)
		}
	}
}

// claim takes the push requests of a device and pushes when this process got them.
func (s *Service) claim(ctx context.Context, tid tenant.ID, clientID string) {
	reasons, err := s.o.Claimer.ClaimPushes(ctx, clientID)
	if err != nil {
		s.o.Log.Errorf("device %s of %s: cloud storage push request: %v", clientID, tid, err)
		return
	}
	if len(reasons) > 0 {
		s.schedule(clientKey{tid, clientID}, 0, retries)
	}
}

// EntityPushes is the change feed's entity of push requests (table storage_pushes, keyed by client id).
const EntityPushes = "storage_pushes"

var _ cluster.Watcher = (*Service)(nil)

// OnChanges takes the push requests that device processes wrote, and processes the backups they stored reports of.
func (s *Service) OnChanges(_ context.Context, changes []cluster.Change) {
	s.onBackupChanges(changes)
	if s.o.Claimer == nil {
		return
	}
	for _, c := range changes {
		if c.Entity != EntityPushes || c.Op == cluster.OpDelete {
			continue
		}
		go s.claim(tenant.WithID(s.life, c.Tenant), c.Tenant, c.Key)
	}
}

// OnReset looks for every pending push request.
func (s *Service) OnReset(context.Context) {
	if s.o.Claimer != nil {
		go s.Sweep(s.life)
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
