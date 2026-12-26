package sharedstorage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/pohcee/procy-server/share/storage/gcs"
)

var errEnough = errors.New("enough")

func (g GCS) client(source, bucket string) (*gcs.Client, error) {
	return gcs.New(gcs.Options{Bucket: bucket, Endpoint: g.Endpoint, Tokens: gcs.StaticToken(source), HTTP: g.HTTP,
		UserAgent: g.UserAgent, Attempts: 3, Backoff: 500 * time.Millisecond})
}

// Downscope implements Google (gcs.DownscopeRules).
func (g GCS) Downscope(ctx context.Context, source, bucket string, grants []Grant) (string, time.Time, error) {
	rules := make([]gcs.Rule, 0, len(grants))
	for _, gr := range grants {
		rules = append(rules, gcs.Rule{Prefix: gr.Prefix, Write: gr.Write})
	}
	return gcs.DownscopeRules(ctx, g.HTTP, source, bucket, rules)
}

// ListDeleted implements Google.
func (g GCS) ListDeleted(ctx context.Context, source, bucket, prefix string) ([]Deleted, error) {
	c, err := g.client(source, bucket)
	if err != nil {
		return nil, err
	}
	out := []Deleted{}
	err = c.ListSoftDeleted(ctx, prefix, func(o gcs.Object) error {
		if len(out) >= MaxDeletedListed {
			return errEnough
		}
		out = append(out, Deleted{Name: o.Name, Size: o.Size, Generation: o.Generation, DeletedAt: o.SoftDeleteTime,
			HardDeleteAt: o.HardDeleteTime})
		return nil
	})
	if err == errEnough { //nolint:errorlint // ours, never wrapped
		err = nil
	}
	return out, err
}

// Restore implements Google.
func (g GCS) Restore(ctx context.Context, source, bucket, name string, generation int64) error {
	c, err := g.client(source, bucket)
	if err != nil {
		return err
	}
	// never over a live object (the same file restored already, or one written since): ifGenerationMatch=0
	_, err = c.RestoreIfAbsent(ctx, name, generation)
	if errors.Is(err, gcs.ErrPrecondition) {
		return ErrFileExists
	}
	if errors.Is(err, gcs.ErrNotFound) {
		// restored a moment ago (the restored object has a new generation): done
		return nil
	}
	return err
}

// ShortToken implements Google (iamcredentials generateAccessToken).
func (g GCS) ShortToken(ctx context.Context, source, account string, lifetime time.Duration) (string, time.Time, error) {
	if account == "" {
		return "", time.Time{}, errors.New("no service account to make a short-lived token of")
	}
	base := g.IAMEndpoint
	if base == "" {
		base = "https://iamcredentials.googleapis.com"
	}
	body, err := json.Marshal(map[string]any{"scope": []string{gcs.ScopeCloudPlatform},
		"lifetime": strconv.Itoa(int(lifetime.Seconds())) + "s"})
	if err != nil {
		return "", time.Time{}, err
	}
	u := strings.TrimSuffix(base, "/") + "/v1/projects/-/serviceAccounts/" + url.PathEscape(account) + ":generateAccessToken"
	hc := g.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	var data []byte
	for attempt := 0; ; attempt++ {
		var status int
		status, data, err = g.post(ctx, hc, u, source, body)
		if err == nil {
			err = shortTokenStatus(status, data)
		}
		retry := err != nil && !errors.Is(err, ErrTokenCreator) && !errors.Is(err, ErrIAMAPIOff) &&
			!errors.Is(err, ErrNoAccount) && (status == 0 || status == http.StatusTooManyRequests || status >= 500)
		if !retry || attempt >= 2 {
			break
		}
		select {
		case <-ctx.Done():
			return "", time.Time{}, ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 500 * time.Millisecond):
		}
	}
	if err != nil {
		return "", time.Time{}, err
	}
	var out struct {
		AccessToken string    `json:"accessToken"`
		ExpireTime  time.Time `json:"expireTime"`
	}
	if err := json.Unmarshal(data, &out); err != nil || out.AccessToken == "" {
		return "", time.Time{}, fmt.Errorf("short-lived token: an answer without a token (%v)", err)
	}
	return out.AccessToken, out.ExpireTime, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func (g GCS) post(ctx context.Context, hc *http.Client, u, source string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+source)
	req.Header.Set("Content-Type", "application/json")
	if g.UserAgent != "" {
		req.Header.Set("User-Agent", g.UserAgent)
	}
	res, err := hc.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("short-lived token: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return 0, nil, fmt.Errorf("short-lived token: %w", err)
	}
	return res.StatusCode, data, nil
}

// shortTokenStatus is the error of a generateAccessToken answer (nil for 200).
func shortTokenStatus(status int, data []byte) error {
	if status == http.StatusOK {
		return nil
	}
	var e struct {
		Error struct {
			Status  string `json:"status"`
			Details []struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(data, &e)
	for _, d := range e.Error.Details {
		if d.Reason == "SERVICE_DISABLED" {
			return ErrIAMAPIOff
		}
	}
	switch status {
	case http.StatusForbidden:
		return ErrTokenCreator
	case http.StatusNotFound, http.StatusBadRequest:
		return ErrNoAccount
	}
	return fmt.Errorf("short-lived token: Google answered %d: %s", status, truncate(string(data), 300))
}
