package doors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"

	"golang.org/x/crypto/ssh"

	sharedoors "github.com/pohcee/procy-server/share/doors"
	"github.com/pohcee/procy-server/share/tenant"
)

// LocalOpener reaches exit clients connected to this server (all of them on one server; in a cluster, see NodeOpener). It opens a channel only to a
// live client that said on its connection that it takes doors; to any other it sends nothing.
type LocalOpener struct {
	Clients LiveClients
}

var _ ExitOpener = (*LocalOpener)(nil)

// OpenExit opens a ChannelExit channel with req to d's exit client.
func (o *LocalOpener) OpenExit(ctx context.Context, d Door, _ netip.Addr, req sharedoors.ExitOpen) (io.ReadWriteCloser, error) {
	if d.TenantID != "" {
		ctx = tenant.WithID(ctx, d.TenantID)
	}
	ctx, _ = tenantContext(ctx)
	exit, err := o.Clients.GetActiveByID(ctx, d.ExitClientID)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrExitOffline, err)
	}
	if exit == nil {
		return nil, ErrExitOffline
	}
	conn, ok := exit.DoorsConnection()
	if conn == nil {
		return nil, ErrExitOffline
	}
	if !ok {
		return nil, ErrExitOld
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	type opened struct {
		ch  ssh.Channel
		err error
	}
	done := make(chan opened, 1)
	go func() {
		ch, reqs, err := conn.OpenChannel(sharedoors.ChannelExit, data)
		if err == nil {
			go ssh.DiscardRequests(reqs)
		}
		done <- opened{ch, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			var refused *ssh.OpenChannelError
			if errors.As(r.err, &refused) {
				return nil, fmt.Errorf("%w: %s", ErrRefused, refused.Message)
			}
			return nil, fmt.Errorf("%w: %v", ErrExitOffline, r.err)
		}
		return r.ch, nil
	case <-ctx.Done():
		go func() { // the channel may still open: close it
			if r := <-done; r.err == nil {
				_ = r.ch.Close()
			}
		}()
		return nil, fmt.Errorf("%w: %v", ErrExitOffline, ctx.Err())
	}
}
