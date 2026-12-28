package dispatch

import (
	"context"
	"errors"
	"fmt"

	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/devicesettings"
)

// ErrSettingsUnsupported is a device whose client didn't say on its connection that it takes settings from the server
// (clientdata.Client.SettingsConnection): nothing was sent.
var ErrSettingsUnsupported = errors.New("the device's client doesn't take settings from the server")

// PutSettings sends put_settings to a client connected here and returns its answer. Only to a client that said on its
// connection that it takes settings; never to one before it.
func (d *Local) PutSettings(ctx context.Context, clientID string, put devicesettings.Put) (*devicesettings.Reply, error) {
	client, _, err := d.client(ctx, clientID)
	if err != nil {
		return nil, err
	}
	conn, ok := client.SettingsConnection()
	if !ok {
		return nil, ErrSettingsUnsupported
	}
	// the SSH request takes no context: see PutStorage
	type answer struct {
		reply *devicesettings.Reply
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		reply := &devicesettings.Reply{}
		err := comm.SendRequestAndGetResponse(conn, devicesettings.PutRequest, put, reply, d.log)
		done <- answer{reply, err}
	}()
	select {
	case a := <-done:
		if a.err != nil {
			return nil, a.err
		}
		return a.reply, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("the device didn't answer put_settings: %w", ctx.Err())
	}
}
