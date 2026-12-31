package direct

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrBroadGroup is a group that takes in many or all accounts of a machine.
var ErrBroadGroup = errors.New("this group takes in too many accounts to share a secret with")

// ProgramFile is the name of the file for the program on the device.
const ProgramFile = "program.json"

// ProgramDir is where the client of a device keeps the files for direct connections: DefaultDir when it is there or can be
// made, and else a folder in dataDir. An installer can make DefaultDir beforehand, with the group of its program.
func ProgramDir(dataDir string) (string, error) {
	fi, err := os.Lstat(DefaultDir)
	if err == nil {
		if !fi.IsDir() {
			return "", fmt.Errorf("%s isn't a folder", DefaultDir)
		}
		// Whoever can write there could put their own file in place of ours.
		if err = checkDir(DefaultDir, fi); err != nil {
			return "", err
		}
		return DefaultDir, nil
	}
	if os.Mkdir(DefaultDir, 0o755) == nil { // #nosec G301 -- the files in it have their own rights
		return DefaultDir, nil
	}
	dir := filepath.Join(dataDir, "direct")
	return dir, os.MkdirAll(dir, 0o755) // #nosec G301 -- as above
}
