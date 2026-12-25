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
	_, err = c.Restore(ctx, name, generation)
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
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Authorization", "Bearer "+source)
	req.Header.Set("Content-Type", "application/json")
	if g.UserAgent != "" {
		req.Header.Set("User-Agent", g.UserAgent)
	}
	hc := g.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("short-lived token: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("short-lived token: %w", err)
	}
	switch {
	case res.StatusCode == http.StatusForbidden:
		return "", time.Time{}, ErrTokenCreator
	case res.StatusCode != http.StatusOK:
		return "", time.Time{}, fmt.Errorf("short-lived token: Google answered %s: %s", res.Status, truncate(string(data), 300))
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
