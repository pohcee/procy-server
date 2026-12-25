package dispatch

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/server/clients"
	"github.com/pohcee/procy-server/share/storage"
	"github.com/pohcee/procy-server/share/test"
)

const storageKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

func TestLocalPutStorage(t *testing.T) {
	put := StoragePut{Put: storage.Put{Copies: []storage.Copy{{ID: "copy-1"}}, Sealed: []byte("sealed")}, SecretsKey: storageKey}

	// a client that said it takes cloud storage gets put_storage, and its answer comes back
	conn := &recordingConn{ConnMock: test.NewConnMock(), reply: []byte(`{"items":[{"id":"copy-1","ok":false,"refused":"config"}]}`)}
	cl := clients.New(t).ID("c1").Logger(testLog).Connection(conn).Build()
	cl.StorageVersion, cl.SecretsKey = storage.Version, storageKey
	d, _ := newLocal(t, cl)
	reply, err := d.PutStorage(defaultCtx(), "c1", put)
	require.NoError(t, err)
	assert.Equal(t, []storage.ItemAccept{{ID: "copy-1", Refused: "config"}}, reply.Items)
	assert.Equal(t, []string{storage.PutStorageRequest}, conn.types)
	var sent storage.Put
	require.NoError(t, json.Unmarshal(conn.payload, &sent))
	assert.Equal(t, put.Put, sent)

	// a client that said another key gets nothing: the secrets weren't sealed to it
	other := put
	other.SecretsKey = "AQECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	_, err = d.PutStorage(defaultCtx(), "c1", other)
	assert.ErrorIs(t, err, ErrSecretsKeyChanged)
	assert.Len(t, conn.types, 1)
}

// An old client (no StorageVersion, or no secrets key) never gets put_storage: it would log an unknown request.
func TestLocalPutStorageOldClient(t *testing.T) {
	for name, set := range map[string]func(v *int, k *string){
		"old client":  func(*int, *string) {},
		"no key":      func(v *int, _ *string) { *v = 1 },
		"invalid key": func(v *int, k *string) { *v, *k = 1, "short" },
	} {
		t.Run(name, func(t *testing.T) {
			conn := &recordingConn{ConnMock: test.NewConnMock(), reply: []byte(`{}`)}
			cl := clients.New(t).ID("c1").Logger(testLog).Connection(conn).Build()
			set(&cl.StorageVersion, &cl.SecretsKey)
			d, _ := newLocal(t, cl)
			_, err := d.PutStorage(defaultCtx(), "c1", StoragePut{Put: storage.Put{}})
			assert.ErrorIs(t, err, ErrStorageUnsupported)
			assert.Empty(t, conn.types, "nothing sent")
		})
	}
	d, _ := newLocal(t)
	_, err := d.PutStorage(defaultCtx(), "nobody", StoragePut{})
	assert.ErrorIs(t, err, ErrClientNotConnected)
}

// A client that doesn't answer put_storage doesn't hold the caller past its context.
func TestLocalPutStorageNoAnswer(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	conn := &recordingConn{ConnMock: test.NewConnMock(), reply: []byte(`{}`), onSend: func() { <-block }}
	cl := clients.New(t).ID("c1").Logger(testLog).Connection(conn).Build()
	cl.StorageVersion, cl.SecretsKey = storage.Version, storageKey
	d, _ := newLocal(t, cl)
	ctx, cancel := context.WithTimeout(defaultCtx(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := d.PutStorage(ctx, "c1", StoragePut{SecretsKey: storageKey})
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 2*time.Second)
}
