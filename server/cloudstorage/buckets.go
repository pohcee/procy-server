package cloudstorage

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	errors2 "github.com/pohcee/procy-server/server/api/errors"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
	"github.com/pohcee/procy-server/share/tenant"
)

// Buckets is the server's own access to buckets (src: a key's or the account for customers' token source), for
// backups, add-only locations and locations without a key. Nothing of it is ever sent to a device but downscoped
// tokens.
type Buckets interface {
	// DownscopeRules returns a token of src limited to rules in bucket.
	DownscopeRules(ctx context.Context, src gcs.TokenSource, bucket string, rules []gcs.Rule) (storage.Token, error)
	// ListObjects calls fn for every object under prefix.
	ListObjects(ctx context.Context, src gcs.TokenSource, bucket, prefix string, fn func(gcs.Object) error) error
	// DeleteObject deletes the generation of name; gcs.ErrNotFound when it is gone, gcs.ErrPrecondition when name has
	// another generation now (which is never deleted).
	DeleteObject(ctx context.Context, src gcs.TokenSource, bucket, name string, generation int64) error
	// BucketLabels reads the labels of bucket.
	BucketLabels(ctx context.Context, src gcs.TokenSource, bucket string) (map[string]string, error)
	// CheckAccess is the check of a location with src (Google.Check for keys); with addOnly, a token of the rules
	// devices get tries to delete the check object first (CheckResult.DeviceDelete).
	CheckAccess(ctx context.Context, src gcs.TokenSource, bucket, prefix string, addOnly bool) CheckResult
}

var _ Buckets = GCS{}

func (g GCS) client(src gcs.TokenSource, bucket string) (*gcs.Client, error) {
	return gcs.New(gcs.Options{Bucket: bucket, Endpoint: g.Endpoint, Tokens: src, HTTP: g.HTTP, Attempts: 4,
		Backoff: 500 * time.Millisecond})
}

// DownscopeRules implements Buckets.
func (g GCS) DownscopeRules(ctx context.Context, src gcs.TokenSource, bucket string, rules []gcs.Rule) (storage.Token, error) {
	tok, err := src.Token(ctx)
	if err != nil {
		return storage.Token{}, fmt.Errorf("signing in: %w", err)
	}
	t, exp, err := gcs.DownscopeRules(ctx, g.HTTP, tok, bucket, rules)
	if err != nil {
		return storage.Token{}, fmt.Errorf("limiting the token to the bucket and folder: %w", err)
	}
	return storage.Token{AccessToken: t, Expires: exp}, nil
}

// ListObjects implements Buckets.
func (g GCS) ListObjects(ctx context.Context, src gcs.TokenSource, bucket, prefix string, fn func(gcs.Object) error) error {
	c, err := g.client(src, bucket)
	if err != nil {
		return err
	}
	return c.List(ctx, prefix, "", fn, nil)
}

// DeleteObject implements Buckets.
func (g GCS) DeleteObject(ctx context.Context, src gcs.TokenSource, bucket, name string, generation int64) error {
	if generation <= 0 {
		return errors.New("no generation to delete")
	}
	c, err := g.client(src, bucket)
	if err != nil {
		return err
	}
	return c.Delete(ctx, name, &generation)
}

// BucketLabels implements Buckets.
func (g GCS) BucketLabels(ctx context.Context, src gcs.TokenSource, bucket string) (map[string]string, error) {
	c, err := g.client(src, bucket)
	if err != nil {
		return nil, err
	}
	return c.Labels(ctx)
}

// CheckAccess implements Buckets.
func (g GCS) CheckAccess(ctx context.Context, src gcs.TokenSource, bucket, prefix string, addOnly bool) CheckResult {
	res := CheckResult{AddOnly: addOnly}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	c, err := gcs.New(gcs.Options{Bucket: bucket, Endpoint: g.Endpoint, Tokens: src, HTTP: g.HTTP, Attempts: 2,
		Backoff: 500 * time.Millisecond})
	if err != nil {
		res.Error = err.Error()
		return res
	}
	fail := func(what string, err error) {
		if res.Error == "" {
			res.Error = what + ": " + err.Error()
		}
	}
	errOne := errors.New("one is enough")
	err = c.List(ctx, prefix, "/", func(gcs.Object) error { return errOne }, func(string) error { return errOne })
	if err == nil || errors.Is(err, errOne) {
		res.Read = true
	} else {
		fail("listing", err)
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	name := prefix + ".procy-check-" + hex.EncodeToString(rnd[:])
	zero := int64(0)
	o, err := c.Put(ctx, name, bytes.NewReader([]byte{'1'}), 1, gcs.PutOptions{IfGenerationMatch: &zero})
	if err != nil {
		fail("writing "+name, err)
	} else {
		res.Write = true
		gone := false
		if addOnly {
			gone = g.deviceDeletes(ctx, src, bucket, prefix, name, o.Generation, &res)
		}
		if !gone {
			if err := c.Delete(ctx, name, nil); err != nil {
				fail("deleting "+name, err)
			} else {
				res.Delete = true
			}
		} else {
			res.Delete = true
		}
	}
	if days, err := c.SoftDeleteDays(ctx); err != nil {
		fail("reading the bucket's soft delete policy", err)
	} else {
		res.SoftDeleteDays = &days
	}
	return res
}

// deviceDeletes tries to delete name with a token of what devices get of an add-only location, and reports whether
// that deleted it (a bad result: res.Error says so).
func (g GCS) deviceDeletes(ctx context.Context, src gcs.TokenSource, bucket, prefix, name string, gen int64, res *CheckResult) bool {
	tok, err := g.DownscopeRules(ctx, src, bucket, []gcs.Rule{{Prefix: prefix, Write: true, AddOnly: true}})
	if err != nil {
		if res.Error == "" {
			res.Error = "making a device's token: " + err.Error()
		}
		return false
	}
	dc, err := gcs.New(gcs.Options{Bucket: bucket, Endpoint: g.Endpoint, Tokens: gcs.StaticToken(tok.AccessToken), HTTP: g.HTTP,
		Attempts: 1})
	if err != nil {
		return false
	}
	err = dc.Delete(ctx, name, &gen)
	deleted := err == nil
	res.DeviceDelete = &deleted
	if deleted && res.Error == "" {
		res.Error = "a device's token could delete " + name + ": the bucket's access isn't limited as add-only needs"
	}
	return deleted
}

// ---- the server's account for customers

// LabelOrganization is the label that marks a bucket as an organization's own, for locations without a key.
const LabelOrganization = "procy-organization"

// ProcyAccount is the server's account for customers ([cloud_storage] customer_account): locations with access
// AccessProcy use its tokens. Own are the buckets of the server itself, never used so.
type ProcyAccount struct {
	Email  string
	Tokens gcs.TokenSource
	Own    []string
}

// Errors of locations without a key.
var (
	// ErrProcyUnavailable: the server has no account for customers (400 procy_unavailable).
	ErrProcyUnavailable = errors2.APIError{Message: `access: "procy" isn't offered by this server ([cloud_storage] customer_account isn't set)`,
		HTTPStatus: http.StatusBadRequest, ErrCode: "procy_unavailable"}
	// ErrOwnBucket: a bucket of the server itself (400 invalid_storage).
	ErrOwnBucket = errors2.APIError{Message: "bucket: a bucket of this Procy server can't be used", HTTPStatus: http.StatusBadRequest,
		ErrCode: ErrCodeInvalid}
	// ErrNoLabelValue: the organization's id isn't a label value as it is (400 organization_id_not_label): its
	// lower-case form could be another organization's id.
	ErrNoLabelValue = errors2.APIError{Message: `access: "procy" needs an organization id of 1 to 63 lower-case ` +
		`letters, digits, '-' or '_' (a Google label value); this organization's id isn't one`,
		HTTPStatus: http.StatusBadRequest, ErrCode: "organization_id_not_label"}
)

// labelValue is a label value that LabelValue gives only for the id itself.
var labelValue = regexp.MustCompile(`^[a-z0-9_-]{1,63}$`)

// NotMarkedError is 403 bucket_not_marked: the bucket lacks the organization's label.
type NotMarkedError struct {
	Bucket string
	Tenant tenant.ID
}

func (e *NotMarkedError) Error() string { return "the bucket isn't marked as this organization's" }

// Command is what sets the label.
func (e *NotMarkedError) Command() string {
	return "gcloud storage buckets update gs://" + e.Bucket + " --update-labels=" + LabelOrganization + "=" + LabelValue(e.Tenant)
}

// LabelValue is the value of LabelOrganization for tid (label values are in lower case). checkProcyBucket refuses
// ids that aren't their own label value: "Acme" would match the label of "acme".
func LabelValue(tid tenant.ID) string { return strings.ToLower(string(tid)) }

// checkProcyBucket refuses a bucket of the server itself, and one without the label of tid (read with src).
func (s *Service) checkProcyBucket(ctx context.Context, tid tenant.ID, bucket string, src gcs.TokenSource) error {
	p := s.o.Procy
	if p == nil || p.Tokens == nil {
		return ErrProcyUnavailable
	}
	if !labelValue.MatchString(string(tid)) {
		return ErrNoLabelValue
	}
	if slices.Contains(p.Own, bucket) {
		return ErrOwnBucket
	}
	labels, err := s.o.Buckets.BucketLabels(ctx, src, bucket)
	if err != nil {
		return fmt.Errorf("reading the labels of bucket %s with %s: %w", bucket, p.Email, err)
	}
	if labels[LabelOrganization] != LabelValue(tid) {
		return &NotMarkedError{Bucket: bucket, Tenant: tid}
	}
	return nil
}

// CheckProcyLocation checks a location without a key before it is stored: offered, not the server's own bucket, and
// the bucket marked as the organization's (*NotMarkedError).
func (s *Service) CheckProcyLocation(ctx context.Context, l *Location) error {
	tid, err := tenant.FromContext(ctx)
	if err != nil {
		return err
	}
	if s.o.Procy == nil || s.o.Procy.Tokens == nil {
		return ErrProcyUnavailable
	}
	return s.checkProcyBucket(ctx, tid, l.Bucket, s.o.Procy.Tokens)
}

// ProcyEmail is the server's account for customers; "" when it has none.
func (s *Service) ProcyEmail() string {
	if s.o.Procy == nil || s.o.Procy.Tokens == nil {
		return ""
	}
	return s.o.Procy.Email
}

// serverSource is the server's own access to l's bucket: its key's, or the account for customers' (the label checked
// with it when check). Never sent to a device.
func (s *Service) serverSource(ctx context.Context, l *Location, check bool) (gcs.TokenSource, error) {
	switch l.Access {
	case AccessProcy:
		if s.o.Procy == nil || s.o.Procy.Tokens == nil {
			return nil, ErrProcyUnavailable
		}
		if check {
			tid, err := tenant.FromContext(ctx)
			if err != nil {
				return nil, err
			}
			if err := s.checkProcyBucket(ctx, tid, l.Bucket, s.o.Procy.Tokens); err != nil {
				return nil, err
			}
		}
		return s.o.Procy.Tokens, nil
	case storage.AccessKey:
		if l.Secret == "" {
			return nil, errors.New("the location has no key")
		}
		if s.o.Vault == nil {
			return nil, errors.New("this server process has no vault to read the location's key")
		}
		key, err := s.o.Vault.Decrypt(ctx, l.Secret)
		if err != nil {
			return nil, fmt.Errorf("the vault can't decrypt its key (is it unlocked?): %w", err)
		}
		defer clear(key)
		return source(key)
	}
	return nil, errors.New("the server has no access of its own to a location that devices reach with their own credentials")
}

// CheckLocation checks l: the old check (Google.Check) for a key location that isn't add-only; else with the server's
// own access (CheckAccess), a location without a key after its label.
func (s *Service) CheckLocation(ctx context.Context, l *Location) CheckResult {
	if l.Access == storage.AccessKey && !l.AddOnly {
		if s.o.Vault == nil {
			return CheckResult{Error: "this server process has no vault"}
		}
		key, err := s.o.Vault.Decrypt(ctx, l.Secret)
		if err != nil {
			return CheckResult{Error: "the vault can't decrypt the location's key (is it unlocked?)"}
		}
		defer clear(key)
		return s.o.Google.Check(ctx, key, l.Bucket, l.Prefix)
	}
	src, err := s.serverSource(ctx, l, false)
	if err != nil {
		return CheckResult{Error: err.Error(), AddOnly: l.AddOnly}
	}
	if l.Access == AccessProcy {
		tid, _ := tenant.FromContext(ctx)
		err := s.checkProcyBucket(ctx, tid, l.Bucket, src)
		marked := err == nil
		var nm *NotMarkedError
		switch {
		case errors.As(err, &nm):
			return CheckResult{Marked: &marked, AddOnly: l.AddOnly, Error: nm.Error() + ": " + nm.Command()}
		case err != nil:
			return CheckResult{Marked: nil, AddOnly: l.AddOnly, Error: err.Error()}
		}
		res := s.o.Buckets.CheckAccess(ctx, src, l.Bucket, l.Prefix, l.AddOnly)
		res.Marked = &marked
		return res
	}
	return s.o.Buckets.CheckAccess(ctx, src, l.Bucket, l.Prefix, l.AddOnly)
}

// tokenFrom returns a token for devices of an add-only location or one without a key: one cached while it is valid
// long enough, else a new one of the server's own access (the label read first), downscoped to the location's
// folder, add-only for writing when the location is.
func (s *Service) tokenFrom(ctx context.Context, tid tenant.ID, l *Location, write bool) (storage.Token, error) {
	k := tokenKey{tid: tid, location: l.ID, bucket: l.Bucket, prefix: l.Prefix, write: write, addOnly: l.AddOnly,
		access: l.Access, key: keyHash(l.Secret)}
	now := s.o.Now()
	s.tokensMu.Lock()
	tok, ok := s.tokens[k]
	s.tokensMu.Unlock()
	if ok && tok.Expires.Sub(now) > s.o.PushInterval+tokenMargin {
		return tok, nil
	}
	src, err := s.serverSource(ctx, l, true)
	if err != nil {
		return storage.Token{}, err
	}
	tok, err = s.o.Buckets.DownscopeRules(ctx, src, l.Bucket, []gcs.Rule{{Prefix: l.Prefix, Write: write, AddOnly: l.AddOnly && write}})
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

// ImpersonatedSource is a gcs.TokenSource of tokens of Account (scope cloud-platform), made with the tokens of Source
// (iamcredentials generateAccessToken: Source's account needs Service Account Token Creator on Account). A token is
// used until 5 minutes before it ends.
type ImpersonatedSource struct {
	Source  gcs.TokenSource
	Account string
	// Endpoint replaces https://iamcredentials.googleapis.com, HTTP the client (tests).
	Endpoint string
	HTTP     *http.Client

	mu      sync.Mutex
	token   string
	expires time.Time
}

// Token implements gcs.TokenSource.
func (s *ImpersonatedSource) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && time.Until(s.expires) > 5*time.Minute {
		return s.token, nil
	}
	src, err := s.Source.Token(ctx)
	if err != nil {
		return "", fmt.Errorf("the server's own Google token: %w", err)
	}
	base := s.Endpoint
	if base == "" {
		base = "https://iamcredentials.googleapis.com"
	}
	body, err := json.Marshal(map[string]any{"scope": []string{gcs.ScopeCloudPlatform}, "lifetime": "3600s"})
	if err != nil {
		return "", err
	}
	u := strings.TrimSuffix(base, "/") + "/v1/projects/-/serviceAccounts/" + url.PathEscape(s.Account) + ":generateAccessToken"
	hc := s.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+src)
	req.Header.Set("Content-Type", "application/json")
	res, err := hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("a token of %s: %w", s.Account, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("a token of %s: %w", s.Account, err)
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("a token of %s: Google answered %s: %s", s.Account, strconv.Itoa(res.StatusCode), truncate(string(data), 300))
	}
	var out struct {
		AccessToken string    `json:"accessToken"`
		ExpireTime  time.Time `json:"expireTime"`
	}
	if err := json.Unmarshal(data, &out); err != nil || out.AccessToken == "" {
		return "", fmt.Errorf("a token of %s: an answer without a token", s.Account)
	}
	s.token, s.expires = out.AccessToken, out.ExpireTime
	return s.token, nil
}
