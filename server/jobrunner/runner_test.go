package jobrunner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	jobsmigration "github.com/pohcee/procy-server/db/migration/jobs"
	"github.com/pohcee/procy-server/db/sqlite"
	"github.com/pohcee/procy-server/server/api/jobs"
	"github.com/pohcee/procy-server/server/chconfig"
	"github.com/pohcee/procy-server/server/clients/clientdata"
	"github.com/pohcee/procy-server/server/clients/clienttunnel"
	"github.com/pohcee/procy-server/server/dispatch"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/models"
	"github.com/pohcee/procy-server/share/tenant"
)

var testLog = logger.NewLogger("jobrunner-test", logger.LogOutput{File: os.Stdout}, logger.LogLevelDebug)

// orderDispatcher records the clients it runs jobs on; c-down is not connected, c-lookup can't be looked up, c-unknown
// may have run the job, and c-refused refuses it.
type orderDispatcher struct {
	dispatch.Dispatcher // only RunJob is used
	mu                  sync.Mutex
	ids                 []string
}

func (d *orderDispatcher) RunJob(_ context.Context, clientID string, _ *models.Job) (*comm.RunCmdResponse, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ids = append(d.ids, clientID)
	switch clientID {
	case "c-down":
		return nil, dispatch.ErrClientNotConnected
	case "c-lookup":
		return nil, fmt.Errorf("%w: database down", dispatch.ErrLookupFailed)
	case "c-unknown":
		return nil, fmt.Errorf("%w: %w", dispatch.ErrOutcomeUnknown, dispatch.ErrClientNotConnected)
	case "c-refused":
		return nil, comm.NewClientError(errors.New("not allowed"))
	}
	return &comm.RunCmdResponse{Pid: 1, StartedAt: time.Now()}, nil
}

func (d *orderDispatcher) StartTunnels(context.Context, string, []*models.Remote) ([]*clienttunnel.Tunnel, error) {
	return nil, nil
}

type noTargets struct{}

func (noTargets) Ordered(context.Context, []string, []string) ([]*clientdata.Client, int, error) {
	return nil, 0, nil
}
func (noTargets) ByTag(context.Context, *models.JobClientTags) ([]*clientdata.Client, error) {
	return nil, nil
}

func TestNewRequiresDependencies(t *testing.T) {
	_, err := New(Options{})
	assert.ErrorContains(t, err, "Jobs is required")
}

// A runner built only from its options (no API, no client listener) runs a sequential
// multi-client job: each client in order, a client that is not connected (or can't be looked up)
// does not abort the run, one that refuses the job does, and every job is saved in the tenant of ctx.
func TestRunnerWithoutAPI(t *testing.T) {
	db, err := sqlite.New(":memory:", jobsmigration.FS, sqlite.DataSourceOptions{})
	require.NoError(t, err)
	jp := jobs.NewSqliteProvider(db, testLog)
	t.Cleanup(func() { _ = jp.Close() })

	d := &orderDispatcher{}
	done := make(chan struct{}, 1)
	n := 0
	r, err := New(Options{
		Jobs:       jp,
		Dispatcher: d,
		Targets:    noTargets{},
		Config:     &chconfig.Config{Server: chconfig.ServerConfig{RunRemoteCmdTimeoutSec: 60}},
		Done:       NewDoneChannels(),
		Logger:     testLog,
		NewJobID: func() (string, error) {
			n++
			return "jid-" + strconv.Itoa(n), nil
		},
		OnRunDone:        func() { done <- struct{}{} },
		NoSequentialWait: true,
	})
	require.NoError(t, err)

	ids := []string{"c1", "c-down", "c-lookup", "c-unknown", "c2", "c-refused", "c3"}
	var cls []*clientdata.Client
	for _, id := range ids {
		cls = append(cls, &clientdata.Client{ID: id})
	}
	abort := true
	ctx := tenant.WithID(context.Background(), "a")
	mj, err := r.StartMultiClientJob(ctx, &jobs.MultiJobRequest{
		ClientIDs:      ids,
		Command:        "date",
		AbortOnError:   &abort,
		Username:       "tester",
		OrderedClients: cls,
	})
	require.NoError(t, err)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("run did not finish")
	}

	assert.Equal(t, ids[:6], d.ids, "the run goes on after a client that isn't reached, and ends at the one that refuses the job")
	got, err := jp.GetMultiJob(ctx, mj.JID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Len(t, got.Jobs, 6, "the failed job of a multi-job is saved too")
	assert.Equal(t, 60, got.TimeoutSec, "the configured default timeout")
	other, err := jp.GetMultiJob(tenant.WithID(context.Background(), tenant.Default), mj.JID)
	require.NoError(t, err)
	assert.Nil(t, other)
}
