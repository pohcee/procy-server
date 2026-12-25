//go:build windows

package source

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// regularReparse reports whether path is a reparse point that is a file with contents, not a link: a placeholder of
// OneDrive and other cloud files (Cloud Files API), a file tiered away by Azure File Sync or another HSM, a
// deduplicated, single-instance or compressed (WOF) file. Go reports these as irregular. Reading one brings its
// contents back, which is what a copy wants.
func regularReparse(path string) bool {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h) //nolint:errcheck // read only
	var info struct{ FileAttributes, ReparseTag uint32 }
	if err := windows.GetFileInformationByHandleEx(h, windows.FileAttributeTagInfo, (*byte)(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info))); err != nil {
		return false
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return false
	}
	switch tag := info.ReparseTag; {
	case tag&0xFFFF0FFF == 0x9000001A: // IO_REPARSE_TAG_CLOUD and CLOUD_1..F
		return true
	case tag == 0xC0000004, tag == 0x80000006, tag == 0x80000013, tag == 0x80000007, tag == 0x80000017:
		return true // HSM, HSM2, DEDUP, SIS, WOF
	}
	return false
}
