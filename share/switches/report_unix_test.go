// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

//go:build unix

package switches

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestReadReportOwner(t *testing.T) {
	p := writeReport(t, fullJSON)
	for mode, ok := range map[os.FileMode]bool{0o644: true, 0o600: true, 0o664: false, 0o646: false} {
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadReport(p, ""); ok && err != nil || !ok && !errors.Is(err, ErrUnknown) {
			t.Errorf("mode %o: error %v", mode, err)
		}
	}

	link := ReportPath(t.TempDir())
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(p, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadReport(link, ""); !errors.Is(err, ErrUnknown) {
		t.Errorf("a symlink: error %v, want ErrUnknown", err)
	}
	if f, err := openNoFollow(link); err == nil {
		_ = f.Close()
		t.Error("openNoFollow followed a symlink")
	}

	pipe := ReportPath(t.TempDir())
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadReport(pipe, ""); !errors.Is(err, ErrUnknown) {
		t.Errorf("a pipe: error %v, want ErrUnknown", err)
	}
}

// ownedAs with other owners, which a test can't make without root.
func TestOwnedAs(t *testing.T) {
	stat := func(uid uint32, mode fs.FileMode) os.FileInfo {
		return info{mode: mode, sys: &syscall.Stat_t{Uid: uid}}
	}
	for _, c := range []struct {
		file, dir os.FileInfo
		want      bool
	}{
		{stat(998, 0o644), stat(998, 0o755), true},
		{stat(0, 0o644), stat(998, 0o755), true},
		{stat(1000, 0o644), stat(998, 0o755), false},
		{stat(1000, 0o644), stat(0, 0o777), false},
		{stat(998, 0o666), stat(998, 0o755), false},
		{info{mode: 0o644}, stat(998, 0o755), false},
	} {
		if got := ownedAs(c.file, c.dir); got != c.want {
			t.Errorf("ownedAs(%+v, %+v) = %v", c.file, c.dir, got)
		}
	}
}

func TestReadReportClosedFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o000); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadReport(ReportPath(dir), ""); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("error %v, want fs.ErrPermission", err)
	}
}

type info struct {
	os.FileInfo
	mode fs.FileMode
	sys  any
}

func (i info) Mode() fs.FileMode { return i.mode }
func (i info) Sys() any          { return i.sys }
