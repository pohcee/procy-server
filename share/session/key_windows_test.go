// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"path/filepath"
	"regexp"
	"slices"
	"syscall"
	"testing"
	"unsafe"
)

var (
	procGetNamedSecurityInfoW                               = advapi32.NewProc("GetNamedSecurityInfoW")
	procConvertSecurityDescriptorToStringSecurityDescriptor = advapi32.NewProc("ConvertSecurityDescriptorToStringSecurityDescriptorW")
)

// fileDACL is the DACL of path in SDDL.
func fileDACL(t *testing.T, path string) string {
	t.Helper()
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	const seFileObject, daclSecurityInformation = 1, 4
	var sd uintptr
	r, _, _ := procGetNamedSecurityInfoW.Call(uintptr(unsafe.Pointer(p)), seFileObject, daclSecurityInformation,
		0, 0, 0, 0, uintptr(unsafe.Pointer(&sd)))
	if r != 0 {
		t.Fatalf("GetNamedSecurityInfo: %v", syscall.Errno(r))
	}
	defer syscall.LocalFree(syscall.Handle(sd)) //nolint:errcheck
	var s *uint16
	ok, _, e := procConvertSecurityDescriptorToStringSecurityDescriptor.Call(sd, 1, daclSecurityInformation,
		uintptr(unsafe.Pointer(&s)), 0)
	if ok == 0 {
		t.Fatalf("ConvertSecurityDescriptorToStringSecurityDescriptor: %v", e)
	}
	defer syscall.LocalFree(syscall.Handle(unsafe.Pointer(s))) //nolint:errcheck
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(s), 2*n)) != 0 {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(s, n))
}

func TestKeyWindowsACL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device.key")
	if _, err := LoadOrCreateKey(path); err != nil {
		t.Fatal(err)
	}
	user, err := currentUserSID()
	if err != nil {
		t.Fatal(err)
	}
	dacl := fileDACL(t, path)
	if !regexp.MustCompile(`^D:P[A-Z]*\(`).MatchString(dacl) {
		t.Errorf("DACL isn't protected from inheritance: %s", dacl)
	}
	var sids []string
	for _, ace := range regexp.MustCompile(`\(([^)]*)\)`).FindAllStringSubmatch(dacl, -1) {
		f := regexp.MustCompile(`;`).Split(ace[1], -1)
		if len(f) < 6 || f[0] != "A" {
			t.Errorf("ACE %s", ace[0])
			continue
		}
		sids = append(sids, f[5])
	}
	for _, sid := range sids {
		if !slices.Contains([]string{"SY", "BA", "S-1-5-18", "S-1-5-32-544", user}, sid) {
			t.Errorf("DACL %s gives access to %s", dacl, sid)
		}
	}
	if !slices.Contains(sids, "SY") || !slices.Contains(sids, "BA") {
		t.Errorf("DACL %s lacks SYSTEM or Administrators", dacl)
	}
}
