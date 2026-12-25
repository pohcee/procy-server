//go:build windows

package source

import "syscall"

// hide sets the hidden attribute, so Explorer doesn't show a download that is under way.
func hide(path string) { setHidden(path, true) }

// unhide clears it again when the download is in place.
func unhide(path string) { setHidden(path, false) }

func setHidden(path string, on bool) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	attrs, err := syscall.GetFileAttributes(p)
	if err != nil {
		return
	}
	if on {
		attrs |= syscall.FILE_ATTRIBUTE_HIDDEN
	} else {
		attrs &^= syscall.FILE_ATTRIBUTE_HIDDEN
	}
	_ = syscall.SetFileAttributes(p, attrs)
}
