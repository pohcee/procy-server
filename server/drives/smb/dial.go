// Package smb lets a drive use a share of a Windows computer or a NAS. The connection to it goes through a device, which
// could be hijacked. So everything is signed, and encrypted if the server can, and what a server says is checked.
package smb

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	smb2 "github.com/cloudsoda/go-smb2"

	"github.com/pohcee/procy-server/server/contain"
	"github.com/pohcee/procy-server/server/drives"
)

// What Dial's *Error is about. errors.Is finds it.
var (
	ErrWrongPassword = errors.New("wrong username or password")
	// ErrSignIn is a refusal that another password wouldn't change: an account that is locked or may not do this.
	ErrSignIn        = errors.New("sign-in refused")
	ErrShareNotFound = errors.New("share not found")
	ErrPathNotFound  = errors.New("path not found")
	// ErrDenied: the sign-in was right, but the account may not use this share or path.
	ErrDenied = errors.New("access denied")
	// ErrInsecure: the server, or somebody in the middle, doesn't sign, or has taken us for a guest.
	ErrInsecure = errors.New("insecure server")
)

// Error is why Dial failed, if the person can do something about it. Message is shown to them.
type Error struct {
	Kind    error
	Message string
}

func (e *Error) Error() string { return e.Kind.Error() + ": " + e.Message }
func (e *Error) Unwrap() error { return e.Kind }

// Login is an account. Its Username may have a domain: DOMAIN\user or user@domain.
type Login struct{ Username, Password string }

const (
	maxRequests  = 64
	aliveEvery   = 2 * time.Minute
	aliveTimeout = time.Minute
)

// Dial signs in to the SMB server at the other end of conn and opens its share. host is the name or address of the
// server, as the server itself knows it at best. root is a folder in the share, or "" for all of it. The Storage owns
// conn, and Dial closes it if it fails. ctx is only for Dial.
func Dial(ctx context.Context, conn net.Conn, host, share, root string, login Login) (*Storage, error) {
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	var s *Storage
	var err error
	if p := contain.Do(func() { s, err = dial(ctx, conn, host, share, root, login) }); p != nil {
		err = &drives.CrashError{Panic: p}
	}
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
	go s.keepAlive()
	return s, nil
}

func dial(ctx context.Context, conn net.Conn, host, share, root string, login Login) (*Storage, error) {
	if login.Username == "" {
		return nil, &Error{ErrWrongPassword, "A username is needed."} // without one, this would be an anonymous sign-in
	}
	if share == "" || strings.ContainsAny(share, `\/`) {
		return nil, &Error{ErrShareNotFound, "This isn't the name of a share."}
	}
	root, err := cleanRoot(root)
	if err != nil {
		return nil, err
	}
	user, domain := splitUser(login.Username)
	dialer := &smb2.Dialer{
		Negotiator: smb2.Negotiator{RequireMessageSigning: true},
		Initiator:  &smb2.NTLMInitiator{User: user, Domain: domain, Password: login.Password},
	}
	// Not with ctx, see PROCY.md of the library. When ctx ends, the connection is closed.
	session, err := dialer.DialConn(context.WithoutCancel(ctx), conn, serverName(host))
	if err != nil {
		return nil, explainSignIn(err)
	}
	mounted, err := session.Mount(share)
	if err != nil {
		return nil, explainMount(err, share)
	}
	if !mounted.IsDisk() {
		return nil, &Error{ErrShareNotFound, "This share has no files. It is a printer, or for the server's own use."}
	}
	s := &Storage{conn: conn, session: session, share: mounted, root: root, slots: make(chan struct{}, maxRequests)}
	fi, err := mounted.Stat(root)
	switch {
	case err == nil && fi.IsDir():
		return s, nil
	case err == nil:
		return nil, &Error{ErrPathNotFound, "This path is a file, not a folder."}
	case errors.Is(err, os.ErrPermission):
		return nil, denied(share)
	case errors.Is(err, os.ErrNotExist), hasStatus(err, statusNotADirectory, statusNameInvalid, statusPathSyntaxBad, statusPathNotCovered):
		return nil, &Error{ErrPathNotFound, "There is no such folder in this share."}
	}
	return nil, fmt.Errorf("opening the share: %w", err)
}

// cleanRoot returns the path as servers want it.
func cleanRoot(root string) (string, error) {
	var parts []string
	for part := range strings.SplitSeq(strings.ReplaceAll(root, `\`, "/"), "/") {
		switch {
		case part == "":
		case part == "." || part == ".." || !validName(part):
			return "", &Error{ErrPathNotFound, "This isn't a path in a share."}
		default:
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, `\`), nil
}

// splitUser splits a username as Windows does. user@domain stays whole: the server looks for its domain itself.
func splitUser(name string) (user, domain string) {
	if domain, user, ok := strings.Cut(name, `\`); ok {
		if domain == "." { // "this computer", but the server is another one
			domain = ""
		}
		return user, domain
	}
	return name, ""
}

// serverName returns host as it can be in \\server\share.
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

func denied(share string) error {
	message := "This account may not use this share."
	if strings.HasSuffix(share, "$") {
		message = "This account may not use this share. By default, Windows doesn't let local administrators use " +
			"administrative shares like C$ over the network, except for the built-in account Administrator. " +
			"Use that one or an administrator of the domain, or share the folder."
	}
	return &Error{ErrDenied, message}
}

func explainMount(err error, share string) error {
	switch {
	case errors.Is(err, smb2.ErrInsecure):
		return insecure()
	case errors.Is(err, os.ErrPermission):
		return denied(share)
	case errors.Is(err, os.ErrNotExist), hasStatus(err, statusBadNetworkName, statusBadDeviceType):
		return &Error{ErrShareNotFound, "The server has no share with this name."}
	}
	return fmt.Errorf("opening the share: %w", err)
}

func insecure() error {
	return &Error{ErrInsecure, "The server lets this account in only as a guest, or doesn't sign its answers. Then anybody " +
		"on the way to it could read and change files."}
}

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

// keepAlive asks the server something now and then. Windows ends sessions that do nothing for 15 minutes, and a
// connection that has died otherwise wouldn't be noticed until somebody needs it.
func (s *Storage) keepAlive() {
	every := time.NewTicker(aliveEvery)
	defer every.Stop()
	for {
		select {
		case <-s.Done():
			return
		case <-every.C:
			s.ping(aliveTimeout)
		}
	}
}

func (s *Storage) ping(timeout time.Duration) {
	end := time.AfterFunc(timeout, func() { _ = s.Close() })
	defer end.Stop()
	if p := contain.Do(func() { _, _ = s.share.Stat(s.root) }); p != nil {
		_ = s.Close()
	}
}
