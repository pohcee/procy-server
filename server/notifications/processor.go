package notifications

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/pohcee/procy-server/share/logger"
	"github.com/pohcee/procy-server/share/tenant"
)

type Processor interface {
	Close() error
}

type Consumer interface {
	Process(ctx context.Context, details NotificationDetails) (string, error)
	Target() Target
}

// MaxProcessingTime is how long one try of a notification may take.
const MaxProcessingTime = time.Second * 10

// maxWaiting is how many notifications of a target may wait for another try; beyond it a failure is final.
const maxWaiting = 1000

// tryAgainError is implemented by the errors of a Consumer whose notification certainly had no effect and may be
// processed again: NextTry returns the pause before that, and false when tried tries are enough.
type tryAgainError interface {
	error
	NextTry(tried int) (time.Duration, bool)
}

// waitingNotification failed tried times and is processed again at due.
type waitingNotification struct {
	details NotificationDetails
	tried   int
	due     time.Time
	out     string
	err     error
}

type Target string

const TargetMail Target = "smtp"
const TargetScript Target = "script"

var AllTargets = []Target{TargetMail, TargetScript}

func (t Target) Valid() bool {
	for _, target := range AllTargets {
		if t == target {
			return true
		}
	}
	return false
}

type Store interface {
	Create(ctx context.Context, details NotificationDetails) error
	SetDone(ctx context.Context, details NotificationDetails, out string) error
	SetError(ctx context.Context, details NotificationDetails, out, err string) error
	NotificationStream(target Target) chan NotificationDetails
	Close() error
}

type processor struct {
	store       Store
	done        context.CancelFunc
	waitForDead context.Context
	timeToDie   context.Context
	killMe      context.CancelFunc
	consumers   []Consumer
	logger      *logger.Logger
}

func (p *processor) start() {
	w := sync.WaitGroup{}
	w.Add(len(p.consumers))
	for _, c := range p.consumers {
		go func(consumer Consumer) {
			p.startConsumer(consumer)
			w.Done()
		}(c)
	}
	w.Wait()
	p.done()
}

func (p *processor) startConsumer(consumer Consumer) {
	updates := p.store.NotificationStream(consumer.Target())
	// the notifications waiting for another try don't hold up the others; their outcome is saved once it is final
	var waiting []waitingNotification
	for {
		n := waitingNotification{}
		due, stop := firstDue(waiting)
		select {
		case <-p.timeToDie.Done():
			stop()
			p.giveUp(waiting)
			return
		case notification, ok := <-updates:
			stop()
			if !ok {
				p.giveUp(waiting)
				return
			}
			n.details = notification
		case <-due:
			n, waiting = takeFirst(waiting)
		}
		if again, ok := p.process(consumer, n, len(waiting) < maxWaiting); ok {
			waiting = append(waiting, again)
		}
	}
}

// process makes one try of n. It saves the outcome, unless n may be tried again (and mayWait): then it returns n as it
// has to wait.
func (p *processor) process(consumer Consumer, n waitingNotification, mayWait bool) (waitingNotification, bool) {
	notification := n.details
	// the notification was created on another goroutine: it carries the tenant it belongs to
	tenantCtx := tenant.WithID(context.Background(), notification.Tenant)
	ctx, cancelFn := context.WithTimeout(tenantCtx, MaxProcessingTime)
	p.logger.Infof("notification %v(%v)  started processing", notification.Target, notification.ID)
	out, err := consumer.Process(ctx, notification)
	cancelFn()
	n.tried++

	if err == nil {
		p.logger.Infof("notification %v(%v) done", notification.Target, notification.ID)
		if err := p.store.SetDone(tenantCtx, notification, out); err != nil {
			p.logger.Errorf("failed updating state: %v", err)
		}
		return n, false
	}
	var again tryAgainError
	if mayWait && errors.As(err, &again) {
		if pause, ok := again.NextTry(n.tried); ok {
			p.logger.Infof("notification %v(%v) failed, trying again in %s: %v", notification.Target, notification.ID, pause.Round(time.Second), err)
			n.due, n.out, n.err = time.Now().Add(pause), out, err
			return n, true
		}
	}
	p.logger.Infof("notification %v(%v) error", notification.Target, notification.ID)
	if err := p.store.SetError(tenantCtx, notification, out, err.Error()); err != nil {
		p.logger.Errorf("failed updating state: %v", err)
	}
	return n, false
}

// giveUp saves the last failure of the notifications that waited for another try when the processor stopped.
func (p *processor) giveUp(waiting []waitingNotification) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, n := range waiting {
		if err := p.store.SetError(tenant.WithID(ctx, n.details.Tenant), n.details, n.out, n.err.Error()); err != nil {
			p.logger.Errorf("failed updating state: %v", err)
		}
	}
}

// firstDue returns a channel that fires when the first of waiting is due (never without any) and a function that stops it.
func firstDue(waiting []waitingNotification) (<-chan time.Time, func()) {
	if len(waiting) == 0 {
		return nil, func() {}
	}
	t := time.NewTimer(time.Until(waiting[first(waiting)].due))
	return t.C, func() { t.Stop() }
}

func takeFirst(waiting []waitingNotification) (waitingNotification, []waitingNotification) {
	i := first(waiting)
	n := waiting[i]
	return n, append(waiting[:i], waiting[i+1:]...)
}

// first returns the index of the one of waiting that is due first.
func first(waiting []waitingNotification) int {
	i := 0
	for j := range waiting {
		if waiting[j].due.Before(waiting[i].due) {
			i = j
		}
	}
	return i
}

func (p *processor) Close() error {
	p.killMe()
	<-p.waitForDead.Done()
	return nil
}

func NewProcessor(logger *logger.Logger, store Store, consumers ...Consumer) Processor {
	ctx := context.Background()
	waitForDead, cancel := context.WithCancel(ctx)
	timeToDie, killMe := context.WithCancel(ctx)

	p := &processor{
		logger:      logger,
		consumers:   consumers,
		store:       store,
		waitForDead: waitForDead,
		done:        cancel,
		timeToDie:   timeToDie,
		killMe:      killMe,
	}
	go p.start()
	return p
}
