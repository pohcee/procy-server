package chclient

import (
	"encoding/json"
	"fmt"
	"os"

	"golang.org/x/crypto/ssh"

	clientstorage "github.com/pohcee/procy-server/client/storage"
	"github.com/pohcee/procy-server/share/comm"
	"github.com/pohcee/procy-server/share/storage"
)

// setupStorage prepares cloud storage ([storage]): the secrets key, made on the first start, and the manager. A
// mistake turns storage off and is logged; the client runs on.
func (c *Client) setupStorage() {
	cfg := c.configHolder.Storage
	if cfg.Error != "" {
		c.Errorf("Cloud storage is off: the [storage] settings can't be used: %s. Everything else works as usual. "+
			"Correct them and restart rport.", cfg.Error)
		return
	}
	if !cfg.Enabled {
		return
	}
	k, err := LoadSecretsKey(c.configHolder.Client.DataDir)
	if err != nil {
		c.Errorf("Cloud storage is off: the secrets key can't be used: %v. rport never replaces the key by itself; to "+
			"make a new one, move the file away and restart rport.", err)
		return
	}
	c.secretsKey = k
	c.storage = clientstorage.NewManager(clientstorage.Options{
		Config:    cfg,
		DataDir:   c.configHolder.Client.DataDir,
		Key:       k,
		Logger:    c.Logger.Fork("storage"),
		Proxy:     c.configHolder.Client.ProxyURL,
		Protected: c.configHolder.FileReceptionConfig.Protected,
		// [file-reception] enabled = false: nothing from a bucket is written on the device
		NoFileReception: !c.configHolder.FileReceptionConfig.Enabled,
		ConfigFile:      c.configHolder.ConfigFile,
	})
}

// LoadSecretsKey is clientstorage.LoadOrCreateKey, with a key that root made given to the data folder's owner.
func LoadSecretsKey(dataDir string) (*clientstorage.SecretsKey, error) {
	k, err := clientstorage.LoadOrCreateKey(dataDir)
	if err != nil {
		return nil, err
	}
	if dirInfo, err := os.Stat(dataDir); err == nil {
		keepKeyOwner(clientstorage.KeyPath(dataDir), dirInfo)
	}
	return k, nil
}

// storageVersion is what the client says at connect: storage.VersionBackup (it understands Location.Full and
// Copy.Backup) and the secrets key with storage on, else 0 and "". Servers compare it with >=, so older ones see a
// client that knows what they know.
func (c *Client) storageVersion() (int, string) {
	if c.storage == nil || c.secretsKey == nil {
		return 0, ""
	}
	return storage.VersionBackup, c.secretsKey.Public()
}

// nextPutSeq numbers a put_storage in the order it came (0 with storage off: nothing is applied then).
func (c *Client) nextPutSeq() uint64 {
	if c.storage == nil {
		return 0
	}
	return c.storage.NextPutSeq()
}

// handlePutStorage answers a put_storage; it runs in its own goroutine (ssh.Request.Reply may be called from any).
func (c *Client) handlePutStorage(r *ssh.Request, conn ssh.Conn, seq uint64) {
	resp, err := c.putStorage(r.Payload, conn, seq)
	if err != nil {
		c.Errorf("Failed to handle %q request: %v", r.Type, err)
		comm.ReplyError(c.Logger, r, err)
		return
	}
	comm.ReplySuccessJSON(c.Logger, r, resp)
}

// putStorage is a put_storage request: the whole desired set. With storage off, every item is refused.
func (c *Client) putStorage(payload []byte, conn ssh.Conn, seq uint64) (*storage.PutReply, error) {
	var put storage.Put
	if err := json.Unmarshal(payload, &put); err != nil {
		return nil, fmt.Errorf("can't read the cloud storage settings: %w", err)
	}
	if c.storage == nil {
		reply := &storage.PutReply{}
		msg := "cloud storage is off in this device's configuration ([storage] enabled = false, or [remote-commands] " +
			"enabled = false without [storage] enabled = true)"
		if c.configHolder.Storage.Error != "" {
			msg = "the [storage] settings of this device can't be used: " + c.configHolder.Storage.Error
		}
		for _, cp := range put.Copies {
			reply.Items = append(reply.Items, storage.ItemAccept{ID: cp.ID, Refused: clientstorage.RefusedDisabled, Message: msg})
		}
		for _, d := range put.Drives {
			reply.Items = append(reply.Items, storage.ItemAccept{ID: d.ID, Refused: clientstorage.RefusedDisabled, Message: msg})
		}
		return reply, nil
	}
	reply := c.storage.PutSeq(seq, conn, put)
	return &reply, nil
}

func (c *Client) closeStorage() {
	if c.storage != nil {
		c.storageClose.Do(c.storage.Close)
	}
}
