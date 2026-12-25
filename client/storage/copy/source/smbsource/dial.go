// Package smbsource is the folder of a copy in an SMB share on the device's network (a NAS, a Windows computer). The
// device signs in with a saved account. Everything is signed, and encrypted if the server can (SMB 3); guests are refused.
//
// The sign-in mirrors server/drives/smb/dial.go. That package isn't imported, so that the client doesn't carry server
// code; the small helpers below are copied from it.
package smbsource

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"

	smb2 "github.com/cloudsoda/go-smb2"

	"github.com/pohcee/procy-server/client/storage/copy/source"
	"github.com/pohcee/procy-server/share/storage"
)

// What an *Error is about. errors.Is finds it.
var (
	ErrWrongPassword = errors.New("wrong username or password")
	// ErrSignIn is a refusal that another password wouldn't change: an account that is locked or may not do this.
	ErrSignIn        = errors.New("sign-in refused")
	ErrShareNotFound = errors.New("share not found")
	// ErrDenied: the sign-in was right, but the account may not use this share or folder.
	ErrDenied = errors.New("access denied")
	// ErrInsecure: the server, or somebody in the middle, doesn't sign, or has taken us for a guest.
	ErrInsecure = errors.New("insecure server")
	// ErrBadPath: the folder isn't a path in a share, or is a file.
	ErrBadPath = errors.New("bad path")
)

// Error is why opening the share failed, if the person can do something about it. Message is shown to them.
type Error struct {
	Kind    error
	Message string
}

func (e *Error) Error() string { return e.Kind.Error() + ": " + e.Message }
func (e *Error) Unwrap() error { return e.Kind }

// Opener returns a source.Opener that dials the share each run. dial reaches the device's network. sh.Host "" is the
// device itself, sh.Port 0 is 445. path is a folder in the share ("" for all of it), slash or backslash separated. A
// missing folder gives source.ErrRootMissing, or is made when the Opener is called with create.
func Opener(dial func(ctx context.Context, network, addr string) (net.Conn, error), sh storage.Share, password, path string) source.Opener {
	return func(ctx context.Context, create bool) (source.FS, error) {
		if sh.Username == "" {
			return nil, &Error{ErrWrongPassword, "A username is needed."} // without one, this would be an anonymous sign-in
		}
		if sh.Share == "" || strings.ContainsAny(sh.Share, `\/`) {
			return nil, &Error{ErrShareNotFound, "This isn't the name of a share."}
		}
		root, err := cleanRoot(path)
		if err != nil {
			return nil, err
		}
		host, port := sh.Host, sh.Port
		if host == "" {
			host = "127.0.0.1"
		}
		if port == 0 {
			port = 445
		}
		conn, err := dial(ctx, "tcp", net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port)))
		if err != nil {
			return nil, fmt.Errorf("connecting to %s: %w", host, err)
		}
		user, domain := splitUser(sh.Username)
		if sh.Domain != "" {
			domain = sh.Domain
		}
		return open(ctx, conn, signIn{host: host, share: sh.Share, root: root, user: user, domain: domain,
			password: password, create: create})
	}
}

type signIn struct {
	host, share, root, user, domain, password string
	create                                    bool
}

// open signs in on conn and opens the folder. It owns conn, and closes it if it fails. ctx is only for open.
func open(ctx context.Context, conn net.Conn, in signIn) (source.FS, error) {
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	var s *smbFS
	var err error
	func() {
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("the SMB client failed: %v", p)
			}
		}()
		s, err = in.do(ctx, conn)
	}()
	if !stop() && err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return s, nil
}

func (in signIn) do(ctx context.Context, conn net.Conn) (*smbFS, error) {
	dialer := &smb2.Dialer{
		Negotiator: smb2.Negotiator{RequireMessageSigning: true},
		// The name is signed with the password, so servers that check it can't be shown a sign-in meant for another one.
		Initiator: &smb2.NTLMInitiator{User: in.user, Domain: in.domain, Password: in.password,
			TargetSPN: "cifs/" + serverName(in.host)},
	}
	// Not with ctx, see third_party/go-smb2/PROCY.md. When ctx ends, open closes the connection.
	session, err := dialer.DialConn(context.WithoutCancel(ctx), conn, serverName(in.host))
	if err != nil {
		return nil, explainSignIn(err)
	}
	mounted, err := session.Mount(in.share)
	if err != nil {
		return nil, explainMount(err, in.share)
	}
	if !mounted.IsDisk() {
		return nil, &Error{ErrShareNotFound, "This share has no files. It is a printer, or for the server's own use."}
	}
	s := &smbFS{conn: conn, session: session, share: mounted, root: in.root, slots: make(chan struct{}, maxRequests)}
	if in.create && in.root != "" {
		if err := mounted.MkdirAll(in.root, 0o777); errors.Is(err, os.ErrPermission) {
			return nil, denied(in.share)
		} // other errors show in Stat
	}
	fi, err := mounted.Stat(in.root)
	switch {
	case err == nil && fi.IsDir():
		return s, nil
	case err == nil:
		return nil, &Error{ErrBadPath, "This path is a file, not a folder."}
	case errors.Is(err, os.ErrPermission):
		return nil, denied(in.share)
	case errors.Is(err, fs.ErrNotExist), hasStatus(err, statusNotADirectory):
		return nil, fmt.Errorf(`\\%s\%s\%s: %w`, serverName(in.host), in.share, in.root, source.ErrRootMissing)
	case hasStatus(err, statusNameInvalid, statusPathSyntaxBad, statusPathNotCovered):
		return nil, &Error{ErrBadPath, "There is no such folder in this share."}
	}
	return nil, fmt.Errorf("opening the share: %w", err)
}

// validName reports whether a part of a path can be sent to a server. From server/drives/smb/storage.go.
func validName(name string) bool {
	return !strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || strings.ContainsRune(`\/:*?"<>|`, r) })
}

// cleanRoot returns the path as servers want it. From server/drives/smb/dial.go.
func cleanRoot(root string) (string, error) {
	var parts []string
	for part := range strings.SplitSeq(strings.ReplaceAll(root, `\`, "/"), "/") {
		switch {
		case part == "":
		case part == "." || part == ".." || !validName(part):
			return "", &Error{ErrBadPath, "This isn't a path in a share."}
		default:
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, `\`), nil
}

// splitUser splits a username as Windows does. user@domain stays whole: the server looks for its domain itself.
// From server/drives/smb/dial.go.
func splitUser(name string) (user, domain string) {
	if domain, user, ok := strings.Cut(name, `\`); ok {
		if domain == "." { // "this computer", but the server is another one
			domain = ""
		}
		return user, domain
	}
	return name, ""
}

// serverName returns host as it can be in \\server\share. From server/drives/smb/dial.go.
func serverName(host string) string {
	host = strings.Trim(host, "[]")
	if strings.Contains(host, ":") {
		return strings.NewReplacer(":", "-", "%", "s").Replace(host) + ".ipv6-literal.net"
	}
	if host == "" || strings.ContainsAny(host, `\/`) {
		return "localhost"
	}
	return host
}

// Statuses of MS-ERREF. The library turns the most common ones into those of os.
const (
	statusNameInvalid    = 0xC0000033
	statusPathSyntaxBad  = 0xC000003B
	statusBadDeviceType  = 0xC00000CB
	statusBadNetworkName = 0xC00000CC
	statusNotADirectory  = 0xC0000103
	statusPathNotCovered = 0xC0000257 // a link to another server (DFS)
)

func hasStatus(err error, codes ...uint32) bool {
	var status *smb2.ResponseError
	return errors.As(err, &status) && slices.Contains(codes, status.Code)
}

func denied(share string) error {
	message := "This account may not use this share."
	if strings.HasSuffix(share, "$") {
		message += " By default, Windows doesn't let local administrators use administrative shares like C$ over the " +
			"network, except for the built-in account Administrator."
	}
	return &Error{ErrDenied, message}
}

func explainMount(err error, share string) error {
	switch {
	case errors.Is(err, smb2.ErrInsecure):
		return insecure()
	case errors.Is(err, os.ErrPermission):
		return denied(share)
	case errors.Is(err, fs.ErrNotExist), hasStatus(err, statusBadNetworkName, statusBadDeviceType):
		return &Error{ErrShareNotFound, "The server has no share with this name."}
	}
	return fmt.Errorf("opening the share: %w", err)
}

func insecure() error {
	return &Error{ErrInsecure, "The server lets this account in only as a guest, or doesn't sign its answers. Then anybody " +
		"on the way to it could read and change files."}
}

// explainSignIn is a compact version of the one in server/drives/smb/dial.go.
func explainSignIn(err error) error {
	var status *smb2.ResponseError
	switch {
	case errors.Is(err, smb2.ErrInsecure):
		return insecure()
	case errors.Is(err, os.ErrPermission):
		return &Error{ErrSignIn, "The server doesn't let this account in."}
	case !errors.As(err, &status):
		return fmt.Errorf("signing in: %w", err)
	}
	switch status.Code {
	case 0xC000006D, 0xC000006A, 0xC0000064: // STATUS_LOGON_FAILURE, WRONG_PASSWORD, NO_SUCH_USER
		return &Error{ErrWrongPassword, "Wrong username or password."}
	}
	message, ok := map[uint32]string{
		0xC0000234: "The account is locked, usually after too many wrong passwords.",
		0xC0000072: "The account is disabled.",
		0xC0000193: "The account has expired.",
		0xC0000071: "The password has expired. Change it on the server first.",
		0xC0000224: "The password must be changed on the server first.",
		0xC000006E: "The server doesn't let this account in over the network. Windows does this if it has no password.",
		0xC000006F: "The account may not sign in at this time of day.",
		0xC0000070: "The account may not sign in from this computer.",
		0xC000015B: "The account doesn't have the right to sign in to this server over the network.",
		0xC000005E: "The server can't reach its domain to check the password.",
		0xC00000BB: "The server speaks no version of SMB that can be used here (2.0.2 to 3.1.1).",
		0xC0000418: "The server doesn't accept passwords in this way (NTLM is blocked).",
	}[status.Code]
	if !ok {
		message = fmt.Sprintf("The server refuses the sign-in (0x%08X).", status.Code)
	}
	return &Error{ErrSignIn, message}
}
