package storage

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	storagecopy "github.com/pohcee/procy-server/client/storage/copy"
	"github.com/pohcee/procy-server/client/storage/copy/source"
	"github.com/pohcee/procy-server/client/storage/copy/source/smbsource"
	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/storage/gcs"
)

// newTransport is the HTTP transport to Google, shared by every copy: gcs's timeouts, and the proxy of [client]
// proxy when set (else the environment's).
func newTransport(proxy *url.URL) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	t.TLSHandshakeTimeout = 15 * time.Second
	t.ResponseHeaderTimeout = 2 * time.Minute
	if proxy != nil {
		t.Proxy = http.ProxyURL(proxy)
	}
	return t
}

// deviceTokens are the device's own Google credentials ([storage] google_credentials, ...), kept once found: the
// source caches its token. A failure is tried again at the next use (the file may be put there later).
func (m *Manager) deviceTokens() (gcs.TokenSource, error) {
	m.deviceMu.Lock()
	defer m.deviceMu.Unlock()
	if m.deviceTS != nil {
		return m.deviceTS, nil
	}
	ts, err := gcs.DeviceCredentials(m.cfg.GoogleCredentials)
	if err != nil {
		return nil, fmt.Errorf("this device's Google credentials can't be used: %w", err)
	}
	m.deviceTS = ts
	return ts, nil
}

// bucket is the GCS client of an item.
func (m *Manager) bucket(loc storage.Location, tokens TokenSource, hc *http.Client) (*gcs.Client, error) {
	var ts gcs.TokenSource = tokens
	if loc.Access == storage.AccessDevice {
		var err error
		if ts, err = m.deviceTokens(); err != nil {
			return nil, err
		}
	}
	return gcs.New(gcs.Options{Bucket: loc.Bucket, Endpoint: m.endpoint, Tokens: ts, HTTP: hc, UserAgent: "procy-client/" + chshare.BuildVersion})
}

// copyEngine makes the engine of client/storage/copy.
func (m *Manager) copyEngine(s EngineSpec) (Engine, error) {
	b, err := m.bucket(s.Location, s.Tokens, s.HTTP)
	if err != nil {
		return nil, err
	}
	var src source.Opener
	switch s.Copy.SourceKind {
	case storage.SourceFolder:
		src = source.Local(s.Copy.SourcePath)
	case storage.SourceShare:
		if s.Copy.Share == nil {
			return nil, errors.New("a shared drive without its settings")
		}
		d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
		src = smbsource.Opener(d.DialContext, *s.Copy.Share, s.SharePassword, s.Copy.SourcePath)
	default:
		return nil, fmt.Errorf("source kind %q isn't known", s.Copy.SourceKind)
	}
	cfg := storagecopy.Config{
		Copy: s.Copy, Location: s.Location, DataDir: s.DataDir, Bucket: b, Source: src,
		Log: m.log.Fork("copy " + s.Copy.ID), MaxParallel: s.MaxParallel,
	}
	if s.Copy.Backup != nil {
		cfg.Now = m.clock.Now // its waits are scheduled with the manager's clock
	}
	e, err := storagecopy.New(cfg)
	if err != nil {
		return nil, err
	}
	return copyEngine{e}, nil
}

// copyEngine is a storagecopy.Engine whose Run reports a held run, and a run outside the window, as no error:
// Status says what happened.
type copyEngine struct{ *storagecopy.Engine }

func (e copyEngine) Run(ctx context.Context) error {
	err := e.Engine.Run(ctx)
	if errors.Is(err, storagecopy.ErrHeld) || errors.Is(err, storagecopy.ErrOutsideWindow) {
		return nil
	}
	return err
}
