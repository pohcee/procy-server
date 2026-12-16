package chserver

import (
	"context"
	"errors"
	"net"
	"net/http"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/contain"
	"github.com/pohcee/procy-server/server/drives"
	"github.com/pohcee/procy-server/server/drives/smb"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/server/sessionfiles"
)

// driveOpeners returns how drives reach files; nothing if they are turned off.
func (al *APIListener) driveOpeners() remotesession.DriveOpeners {
	if al.config.Drives.Disabled {
		return remotesession.DriveOpeners{}
	}
	return remotesession.DriveOpeners{OpenSFTP: openSFTPDrive, OpenSMB: openSMBDrive}
}

func openSFTPDrive(ctx context.Context, client *ssh.Client, root string, crashed func(*contain.Panic)) (drives.Storage, error) {
	st, err := sessionfiles.New(ctx, client, func() {}, crashed).Storage(ctx, root)
	if err != nil {
		return nil, explainSFTPDrive(err)
	}
	return st, nil
}

func explainSFTPDrive(err error) error {
	var known *sessionfiles.Error
	if !errors.As(err, &known) {
		return err
	}
	switch {
	case known.Code == sessionfiles.CodeNoSFTP:
		return err // remotesession explains it
	case known.Status == http.StatusNotFound:
		return &remotesession.Error{Code: remotesession.CodePathNotFound, Message: "There is no such folder on the device."}
	case known.Status == http.StatusForbidden:
		return &remotesession.Error{Code: remotesession.CodePathNotFound, Message: "This account may not open the folder."}
	case known.Status == http.StatusBadRequest:
		return &remotesession.Error{Code: remotesession.CodePathNotFound, Message: known.Message}
	}
	return &remotesession.Error{Code: remotesession.CodeTargetUnreachable, Message: known.Message}
}

func openSMBDrive(ctx context.Context, conn net.Conn, host string, o remotesession.DriveOptions, si remotesession.SignIn) (drives.Storage, error) {
	st, err := smb.Dial(ctx, conn, host, o.Share, o.Path, smb.Login{Username: si.Username, Password: si.Password})
	if err != nil {
		return nil, explainSMBDrive(err)
	}
	return st, nil
}

func explainSMBDrive(err error) error {
	var known *smb.Error
	if !errors.As(err, &known) {
		return err
	}
	code := ""
	switch known.Kind {
	case smb.ErrShareNotFound:
		code = remotesession.CodeShareNotFound
	case smb.ErrPathNotFound:
		code = remotesession.CodePathNotFound
	case smb.ErrInsecure:
		code = remotesession.CodeInsecureServer
	case smb.ErrWrongPassword:
		return &remotesession.Refused{} // the sign-in form says that itself
	default: // another account may be let in
		return &remotesession.Refused{Said: known.Message}
	}
	return &remotesession.Error{Code: code, Message: known.Message}
}
