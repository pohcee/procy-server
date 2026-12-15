package chserver

import (
	"context"
	"errors"

	"golang.org/x/crypto/ssh"

	"github.com/pohcee/procy-server/server/api/users"
	"github.com/pohcee/procy-server/server/auditlog"
	"github.com/pohcee/procy-server/server/credentials"
	"github.com/pohcee/procy-server/server/operator"
	"github.com/pohcee/procy-server/server/remotesession"
	"github.com/pohcee/procy-server/server/sshkeys"
	"github.com/pohcee/procy-server/server/vault"
)

// maxOwnKeys is how many personal keys a terminal tries on its own: it must leave an attempt for something else.
const maxOwnKeys = 2

// MayUseKeys implements remotesession.Backend.
func (b *remoteSessionBackend) MayUseKeys() bool {
	return b.signedIn && b.al.sshKeys != nil && b.owner.Tenant != operator.SystemTenant
}

func errNoSSHKey() *remotesession.Error {
	return &remotesession.Error{Code: remotesession.CodeCredentialNotFound, Message: "The SSH key doesn't exist anymore."}
}

// ownKey returns a personal key of the user as it is stored now.
func (b *remoteSessionBackend) ownKey(ctx context.Context, u *users.User, id int64) (*remotesession.Key, error) {
	if !b.MayUseKeys() {
		return nil, &remotesession.Error{Code: remotesession.CodeBadRequest,
			Message: "Only a person who is signed in can use their SSH keys, not an API token or a script."}
	}
	if err := b.al.sshKeys.CheckPassword(ctx, u); err != nil {
		return nil, err
	}
	k, err := b.al.sshKeys.Get(ctx, u.Username, id)
	if errors.Is(err, sshkeys.ErrNotFound) {
		return nil, errNoSSHKey()
	}
	if err != nil {
		return nil, err
	}
	return terminalKey(k)
}

func terminalKey(k *sshkeys.Key) (*remotesession.Key, error) {
	public, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k.PublicKey))
	if err != nil {
		return nil, err
	}
	return &remotesession.Key{ID: k.ID, Name: k.Name, Login: k.Login, Public: public, HasPassphrase: k.HasPassphrase}, nil
}

// Key implements remotesession.Backend.
func (b *remoteSessionBackend) Key(ctx context.Context, id int64) (*remotesession.Key, error) {
	ctx, u, err := b.user(ctx)
	if err != nil {
		return nil, err
	}
	return b.ownKey(ctx, u, id)
}

// LoadKey implements remotesession.Backend.
func (b *remoteSessionBackend) LoadKey(ctx context.Context, id int64) ([]byte, error) {
	if !b.MayUseKeys() {
		return nil, errNoSSHKey()
	}
	private, err := b.al.sshKeys.PrivateKey(ctx, b.owner.Username, id)
	switch {
	case err == nil:
		return private, nil
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case errors.Is(err, sshkeys.ErrNotFound):
		return nil, errKeyRemoved()
	case errors.Is(err, vault.ErrLocked):
		return nil, &remotesession.KeyError{Message: "the vault is locked. Ask an administrator to unlock it."}
	}
	b.al.Errorf("SSH key %d of %q can't be read: %v", id, b.owner.Username, err)
	return nil, &remotesession.KeyError{Message: "it can't be read."}
}

func errKeyRemoved() error { return &remotesession.KeyError{Message: "it was removed."} }

// UseKey implements remotesession.Backend.
func (b *remoteSessionBackend) UseKey(ctx context.Context, clientID string, t remotesession.Target, username string, key remotesession.Key) error {
	if !b.MayUseKeys() {
		return errNoSSHKey()
	}
	b.al.apiSessions.Forget(b.owner.Tenant, b.session) // another node may have ended it
	if err := b.Authorize(ctx, clientID); err != nil {
		if errors.Is(err, remotesession.ErrCheckFailed) {
			return err
		}
		return &remotesession.Error{Code: remotesession.CodeBadRequest,
			Message: "You are signed out, or don't have access to the device anymore."}
	}
	ctx, u, err := b.user(ctx)
	if err != nil {
		return err
	}
	if err := b.al.sshKeys.Use(ctx, u, key.ID); errors.Is(err, sshkeys.ErrNotFound) {
		return errKeyRemoved()
	} else if err != nil {
		return err
	}
	b.auditKey(auditlog.ActionUse, clientID, t, username, key)
	return nil
}

func (b *remoteSessionBackend) auditKey(action, clientID string, t remotesession.Target, username string, key remotesession.Key) {
	b.audit(auditlog.ApplicationUserSSHKey, action, clientID).WithID(key.ID).WithRequest(sshKeyAudit{
		User: b.owner.Username, Name: key.Name, Fingerprint: ssh.FingerprintSHA256(key.Public),
		Host: t.Host, Port: t.Port, Username: username,
	}).Save()
}

// KeyAdded implements remotesession.Backend.
func (b *remoteSessionBackend) KeyAdded(s remotesession.Info, key remotesession.Key, added bool) {
	if added {
		b.auditKey(auditlog.ActionAuthorize, s.ClientID, s.Target, s.Username, key)
	}
}

// Remember implements remotesession.Backend. A username that was refused is forgotten, so that the next attempt uses
// the device's.
func (b *remoteSessionBackend) Remember(ctx context.Context, clientID string, t remotesession.Target, username string, works bool) {
	if !b.MayUseKeys() {
		return
	}
	at := sshkeys.Target{ClientID: clientID, Host: t.Host, Port: t.Port}
	last, err := b.al.sshKeys.LastLogin(ctx, b.owner.Username, at)
	switch {
	case err != nil:
	case works && last != username:
		err = b.al.sshKeys.SetLastLogin(ctx, b.owner.Username, at, username)
	case !works && last == username:
		err = b.al.sshKeys.SetLastLogin(ctx, b.owner.Username, at, "")
	}
	if err != nil && ctx.Err() == nil {
		b.al.Errorf("client %q: remember the SSH username of %q: %v", clientID, b.owner.Username, err)
	}
}

// keyLogin is who a personal key signs in as if the person doesn't say: the key's own username, the one that the person
// last used there, the one of the device's credentials, or "" if none is known.
func (b *remoteSessionBackend) keyLogin(ctx context.Context, k *remotesession.Key, clientID string, t remotesession.Target, saved string) (string, error) {
	if k.Login != "" {
		return k.Login, nil
	}
	last, err := b.al.sshKeys.LastLogin(ctx, b.owner.Username, sshkeys.Target{ClientID: clientID, Host: t.Host, Port: t.Port})
	if err != nil || last != "" {
		return last, err
	}
	return saved, nil
}

// firstCommand returns what to run for username: the choice belongs to the saved credential, however one signs in.
func firstCommand(saved []credentials.Credential, username string) string {
	for _, c := range saved {
		if c.Username == username {
			return c.Settings.FirstCommand
		}
	}
	return ""
}

// planKey signs in with one personal key.
func (b *remoteSessionBackend) planKey(ctx context.Context, p *remotesession.Plan, o remotesession.Open, u *users.User) error {
	k, err := b.ownKey(ctx, u, o.KeyID)
	if err != nil {
		return err
	}
	list, err := b.al.credentials.List(ctx, o.ClientID, u)
	if err != nil {
		return err
	}
	target, saved := savedFor(list, o)
	username := o.Username
	if username == "" {
		suggested := ""
		if len(saved) > 0 {
			suggested = saved[0].Username
		} else if target == targetOf("", 0) {
			// a locked vault is told of when the key is read
			if suggested, _, _, err = b.al.credentials.Legacy(ctx, o.ClientID, u, false); err != nil && !errors.Is(err, vault.ErrLocked) {
				return err
			}
		}
		if username, err = b.keyLogin(ctx, k, o.ClientID, target, suggested); err != nil {
			return err
		}
	}
	p.Target, p.Explicit = target, true
	p.SignIns = []remotesession.SignIn{{Key: k, Username: username, FirstCommand: firstCommand(saved, username)}}
	return nil
}

// addOwnKeys puts the user's personal keys before the saved sign-ins of p. saved are the credentials for its target.
func (b *remoteSessionBackend) addOwnKeys(ctx context.Context, p *remotesession.Plan, clientID string, saved []credentials.Credential, u *users.User) error {
	if !b.MayUseKeys() {
		return nil
	}
	if err := b.al.sshKeys.CheckPassword(ctx, u); err != nil {
		return err
	}
	keys, err := b.al.sshKeys.List(ctx, u.Username) // the default first
	if err != nil || len(keys) == 0 {
		return err
	}
	if b.al.sshKeys.Locked(ctx) {
		p.AskReason, p.CanSave = remotesession.AskVaultLocked, false
		return nil
	}
	suggested := ""
	if len(saved) > 0 {
		suggested = saved[0].Username
	} else if len(p.SignIns) > 0 {
		suggested = p.SignIns[0].Username // the old entries
	}
	var own []remotesession.SignIn
	for _, stored := range keys[:min(len(keys), maxOwnKeys)] {
		k, err := terminalKey(&stored)
		if err != nil {
			b.al.Errorf("SSH key %d of %q can't be read: %v", stored.ID, u.Username, err)
			continue
		}
		username, err := b.keyLogin(ctx, k, clientID, p.Target, suggested)
		if err != nil {
			return err
		}
		own = append(own, remotesession.SignIn{Key: k, Username: username, FirstCommand: firstCommand(saved, username)})
	}
	p.SignIns = append(own, p.SignIns...)
	return nil
}
