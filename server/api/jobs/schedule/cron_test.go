package schedule

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/share/tenant"
)

func TestCronCallbackInheritsBaseContext(t *testing.T) {
	c := newCron(tenant.WithID(context.Background(), tenant.Default))
	got := make(chan tenant.ID, 1)
	require.NoError(t, c.Add(ctxFor(tenant.Default), "s1", "@every 1s", func(ctx context.Context, _ string) {
		id, _ := tenant.FromContext(ctx)
		select {
		case got <- id:
		default:
		}
	}))
	defer c.Remove(ctxFor(tenant.Default), "s1")
	select {
	case id := <-got:
		assert.Equal(t, tenant.Default, id)
	case <-time.After(3 * time.Second):
		t.Fatal("cron callback did not run")
	}
}

// The schedule manager must refuse to start without a tenant: otherwise every scheduled run that
// targets client groups would fail silently with "no tenant in context".
func TestNewRequiresTenant(t *testing.T) {
	_, err := New(context.Background(), nil, nil, nil, 30)
	assert.ErrorIs(t, err, tenant.ErrMissing)
}

func TestManagerStopStopsSchedules(t *testing.T) {
	m := &Manager{cron: newCron(tenant.WithID(context.Background(), tenant.Default))}
	ran := make(chan struct{}, 10)
	require.NoError(t, m.cron.Add(ctxFor(tenant.Default), "s1", "@every 1s", func(context.Context, string) { ran <- struct{}{} }))

	m.Stop()

	select {
	case <-ran:
		t.Fatal("a schedule ran after Stop")
	case <-time.After(1500 * time.Millisecond):
	}
}

// A schedule with a time zone fires at its local time across a daylight saving change, and every node claims the same
// fire time.
func TestCronTimeZone(t *testing.T) {
	c := newCron(tenant.WithID(context.Background(), tenant.Default))
	defer c.Stop()
	const spec = "CRON_TZ=America/Chicago 30 4 * * 2,4,6"
	require.NoError(t, c.Validate(spec))
	sch, err := c.cronParser.Parse(spec)
	require.NoError(t, err)

	// US daylight saving starts Sunday 2027-03-14: Saturday 4:30 CST is 10:30 UTC, Tuesday 4:30 CDT 09:30 UTC
	sat := time.Date(2027, 3, 13, 10, 30, 0, 0, time.UTC)
	next := sch.Next(sat.Add(-time.Hour))
	assert.Equal(t, sat, next.UTC())
	next = sch.Next(next)
	assert.Equal(t, time.Date(2027, 3, 16, 9, 30, 0, 0, time.UTC), next.UTC())
	// and back in November (Sunday 2027-11-07)
	assert.Equal(t, time.Date(2027, 11, 9, 10, 30, 0, 0, time.UTC),
		sch.Next(time.Date(2027, 11, 6, 12, 0, 0, 0, time.UTC)).UTC())

	// the fire time is the same instant whenever in its minute a node starts it, in any zone of the machine
	fire := fireTime(sch, time.Date(2027, 3, 16, 9, 30, 2, 0, time.UTC))
	assert.True(t, fire.Equal(time.Date(2027, 3, 16, 9, 30, 0, 0, time.UTC)), fire)
	assert.True(t, fireTime(sch, time.Date(2027, 3, 16, 10, 30, 40, 0, time.FixedZone("x", 3600))).Equal(fire))

	for _, bad := range []string{"CRON_TZ=America/Chicag 30 4 * * *", "TZ=Mars/Base 0 0 * * *", "CRON_TZ= 0 0 * * *"} {
		err := c.Validate(bad)
		require.Error(t, err, bad)
	}
	assert.Contains(t, c.Validate("CRON_TZ=America/Chicag 30 4 * * *").Error(), "unknown time zone")
	require.NoError(t, c.Validate("TZ=Europe/Berlin @daily"))
}
