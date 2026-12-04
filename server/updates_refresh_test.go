package chserver

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/pohcee/procy-server/server/library"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
)

func TestRefreshUpdatesAfterOSUpdates(t *testing.T) {
	key := func(k string) *string { return &k }
	entries := map[string]*library.Entry{
		"ou":  {ID: "ou", BuiltinKey: key("os-updates")},
		"rs":  {ID: "rs", BuiltinKey: key("restart")},
		"usr": {ID: "usr"},
	}
	getEntry := func(_ context.Context, id string, includeDeleted bool) (*library.Entry, error) {
		assert.True(t, includeDeleted, "a deleted entry's run still counts")
		if e, ok := entries[id]; ok {
			return e, nil
		}
		return nil, errors.New("not found")
	}
	log := logger.NewLogger("test", logger.LogOutput{File: os.Stdout}, logger.LogLevelDebug)

	for name, tc := range map[string]struct {
		job  *models.Job
		want []string
	}{
		"os updates":         {job: &models.Job{ClientID: "c1", LibraryEntryID: "ou"}, want: []string{"c1"}},
		"other built-in":     {job: &models.Job{ClientID: "c1", LibraryEntryID: "rs"}},
		"user entry":         {job: &models.Job{ClientID: "c1", LibraryEntryID: "usr"}},
		"not a library run":  {job: &models.Job{ClientID: "c1"}},
		"entry lookup fails": {job: &models.Job{ClientID: "c1", LibraryEntryID: "gone"}},
		"no job":             {},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			refresh := func(_ context.Context, clientID string) error {
				got = append(got, clientID)
				return nil
			}
			refreshUpdatesAfterOSUpdates(context.Background(), tc.job, getEntry, refresh, log)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("refresh error is only logged", func(_ *testing.T) {
		job := &models.Job{ClientID: "c1", LibraryEntryID: "ou"}
		refreshUpdatesAfterOSUpdates(context.Background(), job, getEntry, func(context.Context, string) error {
			return errors.New("client disconnected")
		}, log)
	})
}
