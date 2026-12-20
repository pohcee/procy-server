// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package session

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A key file others can read is refused, named with the fix, and left exactly as it is.
func TestKeyReadableByOthersIsRefused(t *testing.T) {
	for _, mode := range []os.FileMode{0o644, 0o640, 0o604} {
		path := filepath.Join(t.TempDir(), "device.key")
		if _, err := LoadOrCreateKey(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = LoadOrCreateKey(path)
		if err == nil {
			t.Fatalf("mode %o: the key was used", mode)
		}
		if !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "chmod 600") {
			t.Errorf("mode %o: the error doesn't name the file and the fix: %v", mode, err)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) || fi.Mode().Perm() != mode {
			t.Errorf("mode %o: the file was changed (now %o)", mode, fi.Mode().Perm())
		}
	}
}

// Only its owner reading it is fine.
func TestKeyOwnerOnlyIsUsed(t *testing.T) {
	for _, mode := range []os.FileMode{0o600, 0o400} {
		path := filepath.Join(t.TempDir(), "device.key")
		k, err := LoadOrCreateKey(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		again, err := LoadOrCreateKey(path)
		if err != nil {
			t.Fatalf("mode %o: %v", mode, err)
		}
		if again.Fingerprint() != k.Fingerprint() {
			t.Errorf("mode %o: another key", mode)
		}
	}
}
