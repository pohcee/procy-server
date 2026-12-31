package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/direct/introduce"
)

// ErrDirectUnsupported is a device whose client didn't say on its connection that it takes direct connections
// (clientdata.Client.DirectConnection): nothing was sent.
var ErrDirectUnsupported = errors.New("the device doesn't take direct connections")

// DirectOffer sends direct_offer to a client connected here and returns its answer. Neither goes to the log: they have
// a token and people's addresses.
func (d *Local) DirectOffer(ctx context.Context, clientID string, offer introduce.OfferRequest) (*introduce.Answer, error) {
	client, _, err := d.client(ctx, clientID)
	if err != nil {
		return nil, err
	}
	conn, ok := client.DirectConnection()
	if !ok {
		return nil, ErrDirectUnsupported
	}
	// the SSH request takes no context: see PutStorage
	type result struct {
		answer *introduce.Answer
		err    error
	}
	done := make(chan result, 1)
	go func() {
		a, err := directOffer(conn, offer)
		done <- result{a, err}
	}()
	select {
	case r := <-done:
		return r.answer, r.err
	case <-ctx.Done():
		return nil, fmt.Errorf("the device didn't answer: %w", ctx.Err())
	}
}

func directOffer(conn ssh.Conn, offer introduce.OfferRequest) (*introduce.Answer, error) {
	b, err := json.Marshal(offer)
	if err != nil {
		return nil, err
	}
	if len(b) > introduce.MaxRequest {
		return nil, comm.NewClientError(errors.New("the offers are too large"))
	}
	ok, reply, err := conn.SendRequest(introduce.RequestType, true, b)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	var a introduce.Answer
	if !ok || json.Unmarshal(reply, &a) != nil || a.Status < 200 || a.Status > 599 || len(a.Body) == 0 {
		return nil, comm.NewClientError(errors.New("the device's answer can't be used"))
	}
	return &a, nil
}
