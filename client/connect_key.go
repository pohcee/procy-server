package chclient

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pohcee/procy-server/share/session"
)

// DeviceKeyFile is the name of the device's key in data_dir. It is the device's identity for people's connections
// (connections step 1); a person's key is another file, on the person's computer, and never this one.
const DeviceKeyFile = "device.key"

// DeviceKeyPath is the device key's path in dataDir.
func DeviceKeyPath(dataDir string) string {
	return filepath.Join(dataDir, DeviceKeyFile)
}

// LoadDeviceKey reads the device key in dataDir and makes it if there is none. dataDir must exist (the client
// prepares it before; this never makes it with other owners or modes). A damaged or unreadable key is an error and
// is never replaced.
func LoadDeviceKey(dataDir string) (session.Key, error) {
	if dataDir == "" {
		return session.Key{}, errors.New("no data_dir is set")
	}
	dirInfo, err := os.Stat(dataDir)
	if err != nil {
		return session.Key{}, fmt.Errorf("the data folder for %s: %w", DeviceKeyPath(dataDir), err)
	}
	path := DeviceKeyPath(dataDir)
	k, err := session.LoadOrCreateKey(path)
	if err != nil {
		return session.Key{}, err
	}
	keepKeyOwner(path, dirInfo)
	return k, nil
}

// loadDeviceKey is LoadDeviceKey for the client at its start: an error is logged, and the client goes on without a
// key, saying ConnectVersion 0.
func (c *Client) loadDeviceKey() {
	k, err := LoadDeviceKey(c.configHolder.Client.DataDir)
	if err != nil {
		c.Errorf("People can't connect to this device through Procy, because its key can't be used: %v. "+
			"rport never replaces the key by itself; to make a new one, move the file away and restart rport.", err)
		return
	}
	c.deviceKey = k
	c.Infof("Device key %s", k.Fingerprint())
}

// connectVersion is what the client says at connect: session.Version and the fingerprint with a key, else 0 and "".
func (c *Client) connectVersion() (int, string) {
	if fp := c.deviceKey.Fingerprint(); fp != "" {
		return session.Version, fp
	}
	return 0, ""
}
