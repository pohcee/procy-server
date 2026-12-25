package dispatch

import (
	"context"
	"errors"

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
	reply := &storage.PutReply{}
	if err := comm.SendRequestAndGetResponse(conn, storage.PutStorageRequest, req.Put, reply, d.log); err != nil {
		return nil, err
	}
	return reply, nil
}
