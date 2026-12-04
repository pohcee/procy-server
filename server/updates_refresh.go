package chserver

import (
	"context"
	"time"

	"github.com/pohcee/procy-server/server/library"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
)

// builtinOSUpdates is the built-in library entry that installs OS updates.
const builtinOSUpdates = "os-updates"

// updatesRefreshTimeout bounds the lookup of the job's entry and the refresh request.
const updatesRefreshTimeout = 30 * time.Second

// refreshUpdatesAfterOSUpdates asks the job's client to report its OS updates status again when the job ran the
// built-in OS updates entry, so the device doesn't show the pending updates from before the run until the
// client's next periodic check (4h by default). A run that restarts the host is refreshed again when the client
// starts. getEntry and refresh are the library manager's Get and the dispatcher's RefreshUpdatesStatus.
func refreshUpdatesAfterOSUpdates(
	ctx context.Context,
	job *models.Job,
	getEntry func(ctx context.Context, id string, includeDeleted bool) (*library.Entry, error),
	refresh func(ctx context.Context, clientID string) error,
	log *logger.Logger,
) {
	if job == nil || job.LibraryEntryID == "" || job.ClientID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, updatesRefreshTimeout)
	defer cancel()
	e, err := getEntry(ctx, job.LibraryEntryID, true)
	if err != nil {
		log.Debugf("%s, OS updates status not refreshed, library entry lookup failed: %v", job.LogPrefix(), err)
		return
	}
	if e == nil || e.BuiltinKey == nil || *e.BuiltinKey != builtinOSUpdates {
		return
	}
	if err := refresh(ctx, job.ClientID); err != nil {
		log.Infof("%s, asking the client to refresh its OS updates status failed: %v", job.LogPrefix(), err)
		return
	}
	log.Debugf("%s, asked the client to refresh its OS updates status after OS updates", job.LogPrefix())
}
