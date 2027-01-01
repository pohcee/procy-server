package direct

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Program is the file that tells the program on the device, and whoever brings offers, what they need to know.
type Program struct {
	V int `json:"v"`
	// Device is this device's ID, as in tokens.
	Device string `json:"device"`
	// Target is where the browsers' streams go. A program that finds another address than its own there gets none.
	Target string `json:"target"`
	// Fingerprint is that of the device's key. The program tells it to the application's server.
	Fingerprint string `json:"fingerprint"`
	// Secret is Config.Secret.
	Secret string `json:"secret"`
	// API is the address of Service.API, "http://127.0.0.1:7650".
	API string `json:"api"`
}

// noGroup, in place of a group's name, keeps a file to this user and administrators.
const noGroup = "-"

// WriteProgram writes the file for the group. With "" it is the folder's, if that is another than this program's own and
// not one that everybody is in. It keeps the secret that is in the file already, and makes
// one for a new file. An unreadable file is an error: a new secret would lock out a program that knows the old one.
func WriteProgram(path, group string, p Program) (Program, error) {
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return p, err
	}
	if err == nil {
		var was Program
		if err = json.Unmarshal(old, &was); err != nil || len(was.Secret) < MinSecret {
			return p, fmt.Errorf("%s is damaged: remove it for a new one", path)
		}
		p.Secret = was.Secret
	} else {
		b := make([]byte, 32)
		_, _ = rand.Read(b) // never fails
		p.Secret = hex.EncodeToString(b)
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return p, err
	}
	b = append(b, '\n')
	// always written anew, for the group may have changed; a reader sees the old file or the new one
	err = writePrivate(path, group, b)
	if errors.As(err, new(*os.LinkError)) && bytes.Equal(b, old) {
		err = nil // Windows doesn't replace a file while somebody reads it
	}
	return p, err
}

// ShareProgram writes the file anew if another group may read it than should, and leaves it alone otherwise.
func ShareProgram(path, group string, p Program) error {
	if sharedWith(path, group) {
		return nil
	}
	_, err := WriteProgram(path, group, p)
	return err
}

// writePrivate makes or replaces a file that only this user, administrators and the group can read (createPrivate).
func writePrivate(path, group string, b []byte) error {
	name := filepath.Join(filepath.Dir(path), ".new-"+newID())
	f, err := createPrivate(name, group)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(name) }()
	_, err = f.Write(b)
	if serr := f.Sync(); err == nil {
		err = serr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	return err
}
