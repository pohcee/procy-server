package sessionfiles

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/pkg/sftp"
)

// Codes of Error that the web UI acts on.
const (
	// CodeExists: there is a file with this name, which may be replaced if the person wants it.
	CodeExists = "ERR_CODE_FILE_EXISTS"
	// CodeNoSFTP: the device's SSH server has no file transfer.
	CodeNoSFTP = "ERR_CODE_NO_SFTP"
	// CodeIncomplete: an upload that failed has left half a file in place of the old one.
	CodeIncomplete = "ERR_CODE_FILE_INCOMPLETE"
)

// Error is a failure to show to the person. It never holds text from the device.
type Error struct {
	Status  int // HTTP
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

func badRequest(message string) *Error { return &Error{http.StatusBadRequest, "", message} }

var (
	errNotFound = &Error{http.StatusNotFound, "", "There is no such file or folder."}
	errDenied   = &Error{http.StatusForbidden, "", "The account of this terminal doesn't have the permission for this on the device."}
	errNoSFTP   = &Error{http.StatusNotImplemented, CodeNoSFTP,
		"The SSH server of this device doesn't offer file transfer (SFTP)."}
	errBusy        = &Error{http.StatusTooManyRequests, "", "Too many file transfers at once. Wait until one is done."}
	errDiskFull    = &Error{http.StatusInsufficientStorage, "", "There is not enough space on the device."}
	errNotRestored = &Error{http.StatusConflict, "", "The file could not be replaced. The old and the new one are still next to it: " +
		"hidden files that end in .old and .part."}
	errTimeout   = &Error{http.StatusGatewayTimeout, "", "The device did not answer in time."}
	errBroken    = &Error{http.StatusBadGateway, "", "The file connection to the device broke. Try again."}
	errBadAnswer = &Error{http.StatusBadGateway, "", "The device sent an answer that can't be understood."}
	errTooMany   = &Error{http.StatusRequestEntityTooLarge, "",
		"This folder has too many entries to show. Type the path of a folder in it instead."}
	errFailed   = &Error{http.StatusConflict, "", "The device could not do this."}
	errExists   = &Error{http.StatusConflict, CodeExists, "There is already a file with this name."}
	errIsFolder = &Error{http.StatusConflict, "", "There is already a folder with this name."}
	errTaken    = &Error{http.StatusConflict, "", "There is already something with this name."}
	errNotFile  = &Error{http.StatusBadRequest, "", "This is not a regular file."}
	errIsFile   = &Error{http.StatusBadRequest, "", "This is a file, not a folder."}
	errNotEmpty = &Error{http.StatusConflict, "", "The folder could not be deleted. Only empty folders can be."}
	errExpired  = &Error{http.StatusNotFound, "", "This transfer has expired. Start it again."}
	errStopped  = &Error{http.StatusBadRequest, "", "The transfer was stopped before its end."}
	errChanged  = &Error{http.StatusConflict, "", "The file changed while it was read. Try again."}
	errEnded    = &Error{http.StatusConflict, "", "The terminal session has ended."}
)

// explain turns an error of the sftp package into one to show.
func explain(err error) error {
	var known *Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &known):
		return err
	case errors.Is(err, os.ErrNotExist):
		return errNotFound
	case errors.Is(err, os.ErrPermission):
		return errDenied
	case errors.Is(err, context.DeadlineExceeded):
		return errTimeout
	case errors.Is(err, context.Canceled):
		return errStopped
	case isStatus(err):
		return errFailed
	}
	return errBroken
}

// isStatus is true if the device answered that it can't or won't.
func isStatus(err error) bool {
	var s *sftp.StatusError
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) || errors.Is(err, io.EOF) ||
		errors.As(err, &s) && !errors.Is(err, sftp.ErrSSHFxConnectionLost)
}
