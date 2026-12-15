package sshkeys

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

// Unlocking a key takes a lot of CPU, so imports wait for each other, but nobody else waits for them.
func TestImportsWaitForEachOther(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(key, "")
	require.NoError(t, err)
	in := Input{Name: "k", PrivateKey: string(pem.EncodeToMemory(block))}
	old := importing
	defer func() { importing = old }()
	synctest.Test(t, func(t *testing.T) {
		importing = make(chan struct{}, cap(old))
		for range cap(importing) {
			importing <- struct{}{}
		}
		_, err := Prepare(t.Context(), "jane", Input{Name: "k", Generate: true})
		require.NoError(t, err)

		ctx, cancel := context.WithCancel(t.Context())
		gone, waited := make(chan error, 1), make(chan error, 1)
		go func() { _, err := Prepare(ctx, "jane", in); gone <- err }()
		go func() { _, err := Prepare(t.Context(), "jane", in); waited <- err }()
		synctest.Wait()
		assert.Empty(t, gone)
		assert.Empty(t, waited)
		cancel()
		require.ErrorIs(t, <-gone, context.Canceled)
		<-importing
		require.NoError(t, <-waited)
		assert.Len(t, importing, cap(importing)-1, "its place is free again")
	})
}
