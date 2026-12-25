package dispatch

import (
	"context"
	"errors"
	"fmt"

	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/storage"
)

// StoragePut is a put_storage for a device (share/storage): its whole cloud storage set, with the secrets sealed to
// SecretsKey.
type StoragePut struct {
	Put storage.Put `json:"put"`
	// SecretsKey is the device's key that Put.Sealed is sealed to (as stored); the device must still say it on its
	// live connection, else ErrSecretsKeyChanged and nothing is sent.
	SecretsKey string `json:"secrets_key"`
}

var (
	// ErrStorageUnsupported is a device whose client didn't say on its connection that it takes cloud storage
	// (clientdata.Client.StorageConnection): nothing was sent.
	ErrStorageUnsupported = errors.New("the device's client doesn't take cloud storage")
	// ErrSecretsKeyChanged is a device whose live connection says another secrets key than the one the secrets were
	// sealed to: nothing was sent; seal again to the key it says now.
	ErrSecretsKeyChanged = errors.New("the device's secrets key changed")
)

// PutStorage sends put_storage to a client connected here and returns its answer. Only to a client that said on its
// connection that it takes cloud storage; never to one before it.
func (d *Local) PutStorage(ctx context.Context, clientID string, req StoragePut) (*storage.PutReply, error) {
	client, _, err := d.client(ctx, clientID)
	if err != nil {
		return nil, err
	}
	conn, ok := client.StorageConnection()
	if !ok {
		return nil, ErrStorageUnsupported
	}
	if _, key := client.GetStorageCapability(); len(req.Put.Sealed) > 0 && key != req.SecretsKey {
		return nil, ErrSecretsKeyChanged
	}
	// the SSH request takes no context: a client that doesn't answer must not hold up the caller past ctx (the late
	// answer is dropped)
	type answer struct {
		reply *storage.PutReply
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		reply := &storage.PutReply{}
		err := comm.SendRequestAndGetResponse(conn, storage.PutStorageRequest, req.Put, reply, d.log)
		done <- answer{reply, err}
	}()
	select {
	case a := <-done:
		if a.err != nil {
			return nil, a.err
		}
		return a.reply, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("the device didn't answer put_storage: %w", ctx.Err())
	}
}
