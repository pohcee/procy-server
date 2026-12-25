package chclient

import (
	"os"
	"path/filepath"
	"runtime"

	chshare "github.com/pohcee/procy-server/share"
	"github.com/pohcee/procy-server/share/clientconfig"
	"github.com/pohcee/procy-server/share/switches"
)

// Switches is what the device says about itself to every user of it: what it accepts and whether it can be managed.
// c is as it was read: ParseAndValidate rewrites the server's address.
func Switches(c *clientconfig.Config) switches.Report {
	return switches.NewReport(switches.Device{
		Paired:           switches.Paired(c.Client.Server, c.Client.Auth),
		ID:               c.Client.ID,
		Name:             c.Client.Name,
		Server:           c.Client.Server,
		TunnelAllowed:    c.Client.TunnelAllowed,
		Commands:         c.RemoteCommands.Enabled,
		Scripts:          c.RemoteScripts.Enabled,
		FileReception:    c.FileReceptionConfig.Enabled,
		Storage:          c.Storage.Enabled && c.Storage.Validate() == nil,
		AcceptFromServer: c.Connections.AcceptFromServer,
		AcceptPeople:     c.Connections.AcceptPeople,
	}, chshare.BuildVersion)
}

// WriteSwitches writes switches.json in data_dir, for procy status of a user who can't read rport.conf. Nothing
// depends on it: an error is only logged.
func (c *Client) WriteSwitches(r switches.Report) {
	path := switches.ReportPath(c.configHolder.Client.DataDir)
	if err := writeSwitches(path, r); err != nil {
		c.Errorf("Can't write %s: %v. procy status needs sudo to show this device's switches. Everything else works "+
			"as usual.", path, err)
	}
}

// writeSwitches replaces path with a new file, readable by everybody, in one step. Whatever was at path, such as a
// symlink, is replaced and never written through.
func writeSwitches(path string, r switches.Report) error {
	b, err := r.JSON()
	if err != nil {
		return err
	}
	// A new file of a random name
	f, err := os.CreateTemp(filepath.Dir(path), switches.ReportFile+".tmp-*")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil && runtime.GOOS != "windows" { // there the file has the folder's permissions
		err = f.Chmod(0o644)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}
