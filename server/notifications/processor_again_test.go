package notifications_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/notifications"
	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/refs"
	"github.com/pohcee/procy-server/share/tenant"
)

// notNow is a failure that may be tried again pause later, tries times in all.
type notNow struct {
	pause time.Duration
	tries int
}

func (notNow) Error() string { return "not now" }
func (e notNow) NextTry(tried int) (time.Duration, bool) {
	return e.pause, tried < e.tries
}

// failingConsumer fails with the next of errs of each notification (by subject), then succeeds.
type failingConsumer struct {
	mu    sync.Mutex
	errs  map[string][]error
	calls []string
}

func (c *failingConsumer) Target() notifications.Target { return notifications.TargetMail }

func (c *failingConsumer) Process(_ context.Context, d notifications.NotificationDetails) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := d.Data.Subject
	c.calls = append(c.calls, s)
	if len(c.errs[s]) == 0 {
		return "", nil
	}
	err := c.errs[s][0]
	c.errs[s] = c.errs[s][1:]
	return "", err
}

func (c *failingConsumer) got() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.calls...)
}

func startProcessor(t *testing.T, c notifications.Consumer) (*tenantStore, notifications.Processor, func(subject string) string) {
	t.Helper()
	store := &tenantStore{stream: make(chan notifications.NotificationDetails, 10), saved: make(chan savedState, 10)}
	p := notifications.NewProcessor(logger.NewLogger("notifications", logger.NewLogOutput(""), logger.LogLevelInfo), store, c)
	return store, p, func(subject string) string {
		id, err := notifications.NewDispatcher(store).Dispatch(tenant.WithID(context.Background(), "a"), refs.GenerateIdentifiable("Problem"),
			notifications.NotificationData{Target: "smtp", Subject: subject, ContentType: notifications.ContentTypeTextPlain})
		require.NoError(t, err)
		return id.ID()
	}
}

func nextSaved(t *testing.T, s *tenantStore) savedState {
	t.Helper()
	select {
	case got := <-s.saved:
		require.NoError(t, got.err)
		assert.Equal(t, tenant.ID("a"), got.tenant)
		return got
	case <-time.After(5 * time.Second):
		t.Fatal("no outcome was saved")
	}
	return savedState{}
}

// A notification that certainly had no effect is tried again without holding up the others, and its outcome is saved once.
func TestProcessorTriesAgain(t *testing.T) {
	again := notNow{pause: 100 * time.Millisecond, tries: 3}
	c := &failingConsumer{errs: map[string][]error{"first": {again, again}}}
	store, p, send := startProcessor(t, c)
	first, second := send("first"), send("second")

	got := nextSaved(t, store)
	assert.Equal(t, second, got.id, "the second didn't wait for the first")
	got = nextSaved(t, store)
	assert.Equal(t, first, got.id)
	assert.Equal(t, notifications.ProcessingStateDone, got.state)
	assert.Equal(t, []string{"first", "second", "first", "first"}, c.got())
	require.NoError(t, p.Close())
	assert.Empty(t, store.saved)
}

func TestProcessorGivesUp(t *testing.T) {
	again := notNow{pause: time.Millisecond, tries: 3}
	c := &failingConsumer{errs: map[string][]error{"x": {again, again, again, again}}}
	store, p, send := startProcessor(t, c)
	send("x")
	assert.Equal(t, notifications.ProcessingStateError, nextSaved(t, store).state)
	assert.Len(t, c.got(), 3)
	require.NoError(t, p.Close())
}

// Any other failure leaves it open whether the notification was delivered: it is never tried again.
func TestProcessorNeverRepeatsAnAmbiguousFailure(t *testing.T) {
	c := &failingConsumer{errs: map[string][]error{"x": {notNow{pause: time.Millisecond, tries: 9}, errors.New("timeout sending mail")}}}
	store, p, send := startProcessor(t, c)
	send("x")
	assert.Equal(t, notifications.ProcessingStateError, nextSaved(t, store).state)
	time.Sleep(50 * time.Millisecond)
	assert.Len(t, c.got(), 2)
	require.NoError(t, p.Close())
}

// A server that stops saves the failure of what still waited for another try.
func TestProcessorSavesWaitingWhenItStops(t *testing.T) {
	c := &failingConsumer{errs: map[string][]error{"x": {notNow{pause: time.Hour, tries: 3}}}}
	store, p, send := startProcessor(t, c)
	id := send("x")
	assert.Eventually(t, func() bool { return len(c.got()) == 1 }, 5*time.Second, time.Millisecond)
	require.NoError(t, p.Close())
	got := nextSaved(t, store)
	assert.Equal(t, id, got.id)
	assert.Equal(t, notifications.ProcessingStateError, got.state)
}
