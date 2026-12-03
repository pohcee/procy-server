package pairing

import (
	"context"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/pohcee/procy-server/share/logger"
)

const (
	// publishedTTL is how long a fetched version is served before it is fetched again.
	publishedTTL = 10 * time.Minute
	// publishedRetry is how long a failed fetch waits before the next try.
	publishedRetry = time.Minute
	// publishedTimeout bounds one fetch of VERSION.
	publishedTimeout = 5 * time.Second
	// publishedMaxBytes is more than any version string needs.
	publishedMaxBytes = 64
)

var versionRe = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

// publishedVersion knows the client version published on the stable channel of the downloads site
// (<downloads_url>/rport/stable/VERSION, what the update script installs). Get never waits on the network: it
// returns the last known version and, when that is stale, refreshes it in the background.
type publishedVersion struct {
	url    string
	client *http.Client
	log    *logger.Logger
	now    func() time.Time

	mu         sync.Mutex
	version    string
	nextFetch  time.Time
	refreshing bool
}

func newPublishedVersion(downloadsURL string, log *logger.Logger, now func() time.Time) *publishedVersion {
	if downloadsURL == "" {
		return nil
	}
	return &publishedVersion{
		url:    downloadsURL + "/rport/stable/VERSION",
		client: &http.Client{Timeout: publishedTimeout},
		log:    log,
		now:    now,
	}
}

// Get returns the published version, "" while it is unknown.
func (p *publishedVersion) Get() string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.refreshing && !p.now().Before(p.nextFetch) {
		p.refreshing = true
		go p.refresh()
	}
	return p.version
}

func (p *publishedVersion) refresh() {
	v, err := p.fetch()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refreshing = false
	if err != nil {
		// keep the last known version: a short outage of the downloads site shouldn't hide it
		p.log.Debugf("published client version: %v", err)
		p.nextFetch = p.now().Add(publishedRetry)
		return
	}
	p.version = v
	p.nextFetch = p.now().Add(publishedTTL)
}

type publishedError string

func (e publishedError) Error() string { return string(e) }

func (p *publishedVersion) fetch() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), publishedTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.url, nil)
	if err != nil {
		return "", err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", publishedError(p.url + ": " + resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, publishedMaxBytes+1))
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(body))
	if len(body) > publishedMaxBytes || !versionRe.MatchString(v) {
		return "", publishedError(p.url + ": not a version")
	}
	return strings.TrimPrefix(v, "v"), nil
}
