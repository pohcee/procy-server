package smb

import (
	"errors"
	"os"
	"slices"

	smb2 "github.com/cloudsoda/go-smb2"

	"github.com/pohcee/procy-server/server/drives"
)

// Statuses of MS-ERREF. The library turns the most common ones into those of os.
const (
	statusNameInvalid        = 0xC0000033
	statusPathSyntaxBad      = 0xC000003B
	statusSharingViolation   = 0xC0000043
	statusFileLockConflict   = 0xC0000054
	statusQuotaExceeded      = 0xC0000044
	statusDeletePending      = 0xC0000056
	statusDiskFull           = 0xC000007F
	statusNotSupported       = 0xC00000BB
	statusNotImplemented     = 0xC0000002
	statusInvalidRequest     = 0xC0000010
	statusMediaWriteProtect  = 0xC00000A2
	statusFileIsADirectory   = 0xC00000BA
	statusNetworkNameDeleted = 0xC00000C9
	statusBadDeviceType      = 0xC00000CB
	statusBadNetworkName     = 0xC00000CC
	statusNotSameDevice      = 0xC00000D4
	statusDirectoryNotEmpty  = 0xC0000101
	statusNotADirectory      = 0xC0000103
	statusNameTooLong        = 0xC0000106
	statusUserSessionDeleted = 0xC0000203
	statusPathNotCovered     = 0xC0000257 // a link to another server (DFS)
	statusReparseNotHandled  = 0xC0000279
	statusReparseNotResolved = 0xC0000280
	statusSessionExpired     = 0xC000035C
	statusSymlinkNotFollowed = 0x8000002D // STATUS_STOPPED_ON_SYMLINK
)

func hasStatus(err error, codes ...uint32) bool {
	var status *smb2.ResponseError
	return errors.As(err, &status) && slices.Contains(codes, status.Code)
}

var (
	errNotFound   = &drives.Error{Code: drives.CodeNotFound, Message: "There is no such file or folder."}
	errDenied     = &drives.Error{Code: drives.CodeDenied, Message: "This account doesn't have the permission for this on the server, or the file is open in another program."}
	errReadOnly   = &drives.Error{Code: drives.CodeReadOnly, Message: "The file is marked as read-only on the server."}
	errShareRO    = &drives.Error{Code: drives.CodeReadOnly, Message: "This share can't be written to."}
	errInUse      = &drives.Error{Code: drives.CodeInUse, Message: "The file is open in another program, which keeps others out."}
	errNoSpace    = &drives.Error{Code: drives.CodeNoSpace, Message: "There is not enough space on the server, or the account's quota is used up."}
	errBadName    = &drives.Error{Code: drives.CodeBadName, Message: `The server can't have this name. A name may not have any of \ : * ? " < > |, or end with a dot or a space.`}
	errIsDir      = &drives.Error{Code: drives.CodeIsDir, Message: "This is a folder, not a file."}
	errNotDir     = &drives.Error{Code: drives.CodeNotDir, Message: "This is a file, not a folder."}
	errNotEmpty   = &drives.Error{Code: drives.CodeNotEmpty, Message: "The folder isn't empty."}
	errExists     = &drives.Error{Code: drives.CodeExists, Message: "There is already something with this name."}
	errChanged    = &drives.Error{Code: drives.CodeChanged, Message: "The file was changed on the server."}
	errElsewhere  = &drives.Error{Code: drives.CodeUnsupported, Message: "This is a link to somewhere else, which can't be followed here."}
	errTooMany    = &drives.Error{Code: drives.CodeUnsupported, Message: "This folder has too many entries."}
	errIncomplete = &drives.Error{Code: drives.CodeIncomplete, Message: "The file on the server is incomplete, because writing it has failed. Save it again."}
	errEnded      = &drives.Error{Code: drives.CodeFailed, Message: "The connection to the server has ended."}
)

// explain turns an error of the library into one to show, if there is something to say about it. An answer that says that
// there is no session any more ends the connection, as it is of no use then.
func (s *Storage) explain(err error) error {
	var crash *drives.CrashError
	if err == nil || errors.As(err, &crash) {
		return err
	}
	select {
	case <-s.Done():
		return errEnded
	default:
	}
	var known *drives.Error
	var ended *smb2.TransportError
	var status *smb2.ResponseError
	switch {
	case errors.As(err, &known):
		return err
	case errors.As(err, &ended): // just before Done tells
		return errEnded
	case errors.Is(err, os.ErrNotExist):
		return errNotFound
	case errors.Is(err, os.ErrExist):
		return errExists
	case errors.Is(err, os.ErrPermission):
		return errDenied
	case !errors.As(err, &status):
		return err
	}
	switch status.Code {
	case statusSharingViolation, statusFileLockConflict, statusDeletePending:
		return errInUse
	case statusDiskFull, statusQuotaExceeded:
		return errNoSpace
	case statusNameInvalid, statusPathSyntaxBad, statusNameTooLong:
		return errBadName
	case statusFileIsADirectory:
		return errIsDir
	case statusNotADirectory:
		return errNotDir
	case statusDirectoryNotEmpty:
		return errNotEmpty
	case statusMediaWriteProtect:
		return errShareRO
	case statusPathNotCovered, statusReparseNotHandled, statusReparseNotResolved, statusSymlinkNotFollowed, statusNotSameDevice:
		return errElsewhere
	case statusNetworkNameDeleted, statusUserSessionDeleted, statusSessionExpired:
		_ = s.Close()
		return errEnded
	}
	return err
}
