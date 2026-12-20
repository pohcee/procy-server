// Copyright 2026 Procy authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
	"unsafe"
)

// keyModeOK: Windows file modes don't tell who can read a file (its ACL does), so any is used.
func keyModeOK(fs.FileMode) bool { return true }

var (
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	procConvertStringSecurityDescriptorToSecurityDescriptorW = advapi32.NewProc(
		"ConvertStringSecurityDescriptorToSecurityDescriptorW")
)

func currentUserSID() (string, error) {
	tok, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return "", err
	}
	defer tok.Close() //nolint:errcheck
	u, err := tok.GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String()
}

// keySecurityAttributes allow only SYSTEM, Administrators and the user who creates the key, and inherit nothing.
func keySecurityAttributes() (*syscall.SecurityAttributes, func(), error) {
	user, err := currentUserSID()
	if err != nil {
		return nil, nil, err
	}
	sddl, err := syscall.UTF16PtrFromString("D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;" + user + ")")
	if err != nil {
		return nil, nil, err
	}
	var sd uintptr
	r, _, e := procConvertStringSecurityDescriptorToSecurityDescriptorW.Call(
		uintptr(unsafe.Pointer(sddl)), 1, uintptr(unsafe.Pointer(&sd)), 0)
	if r == 0 {
		return nil, nil, e
	}
	sa := &syscall.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	return sa, func() { syscall.LocalFree(syscall.Handle(sd)) }, nil //nolint:errcheck
}

// writeNewKeyFile writes b to path, readable only by SYSTEM, Administrators and the current user, through a
// temporary file in the same folder, and never replaces a file that exists (errKeyExists).
func writeNewKeyFile(path string, b []byte) error {
	sa, free, err := keySecurityAttributes()
	if err != nil {
		return err
	}
	defer free()
	tmp := tempKeyPath(path)
	tmp16, err := syscall.UTF16PtrFromString(tmp)
	if err != nil {
		return err
	}
	h, err := syscall.CreateFile(tmp16, syscall.GENERIC_WRITE, 0, sa, syscall.CREATE_NEW,
		syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(h), tmp)
	defer os.Remove(tmp) //nolint:errcheck // gone after the move; a leftover is removed here
	if _, err := f.Write(b); err != nil {
		f.Close() //nolint:errcheck
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close() //nolint:errcheck
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	path16, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	// MoveFile, unlike os.Rename, never replaces a file; the file keeps its security descriptor.
	err = syscall.MoveFile(tmp16, path16)
	if errors.Is(err, syscall.ERROR_ALREADY_EXISTS) || errors.Is(err, syscall.ERROR_FILE_EXISTS) {
		return errKeyExists
	}
	return err
}
