package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/direct/introduce"
)

// ErrDirectUnsupported is a device whose client didn't say on its connection that it takes direct connections
// (clientdata.Client.DirectConnection): nothing was sent.
var ErrDirectUnsupported = errors.New("the device doesn't take direct connections")

// DirectOffer sends direct_offer to a client connected here and returns its answer. Neither goes to the log: they have
// a token and people's addresses.
func (d *Local) DirectOffer(ctx context.Context, clientID string, offer introduce.OfferRequest) (*introduce.Answer, error) {
	a, err := askDirect[introduce.Answer](ctx, d, clientID, introduce.RequestType, offer)
	if err == nil && (a.Status < 200 || a.Status > 599 || len(a.Body) == 0) {
		return nil, comm.NewClientError(errors.New("the device's answer can't be used"))
	}
	return a, err
}

// PutDirect sends put_direct to a client connected here and returns how its direct connections are then.
func (d *Local) PutDirect(ctx context.Context, clientID string, s introduce.Settings) (*introduce.State, error) {
	return askDirect[introduce.State](ctx, d, clientID, introduce.PutRequest, s)
}

// DirectCheck asks a client connected here how its direct connections are.
func (d *Local) DirectCheck(ctx context.Context, clientID string) (*introduce.State, error) {
	return askDirect[introduce.State](ctx, d, clientID, introduce.CheckRequest, struct{}{})
}

// askDirect sends a request about direct connections to a client connected here, if it takes them.
func askDirect[A any](ctx context.Context, d *Local, clientID, request string, payload any) (*A, error) {
	client, _, err := d.client(ctx, clientID)
	if err != nil {
		return nil, err
	}
	conn, ok := client.DirectConnection()
	if !ok {
		return nil, ErrDirectUnsupported
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if len(b) > introduce.MaxRequest {
		return nil, comm.NewClientError(errors.New("the request is too large"))
	}
	// the SSH request takes no context: see PutStorage
	type result struct {
		answer *A
		err    error
	}
	done := make(chan result, 1)
	go func() {
		ok, reply, err := conn.SendRequest(request, true, b)
		switch {
		case err != nil:
			// the connection broke, and the client isn't removed yet
			done <- result{nil, fmt.Errorf("%w: failed to send request: %w", ErrClientNotConnected, err)}
		case !ok:
			done <- result{nil, comm.NewClientError(errors.New("the device refused the request"))}
		default:
			a := new(A)
			if json.Unmarshal(reply, a) != nil {
				a, err = nil, comm.NewClientError(errors.New("the device's answer can't be used"))
			}
			done <- result{a, err}
		}
	}()
	select {
	case r := <-done:
		return r.answer, r.err
	case <-ctx.Done():
		return nil, fmt.Errorf("the device didn't answer: %w", ctx.Err())
	}
}
