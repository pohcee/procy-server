package agentaccess

import (
	"context"
	"errors"
	"strings"

	"github.com/pohcee/procy-server/server/library"
	"github.com/pohcee/procy-server/server/vault"
)

// CheckTool checks what Tool.Validate can't: that t's devices and agents exist in the organization, that its script
// (the pinned version) can run on each device with its parameters, and that its vault values exist and are long
// enough to keep out of results. It records each vault value's group, which every call then requires. user is the
// administrator publishing t, who must be able to read the vault values.
func (s *Service) CheckTool(ctx context.Context, t *Tool, user vault.UserDataProvider) error {
	if err := t.Validate(); err != nil {
		return err
	}
	agents, err := s.o.Store.Agents(ctx)
	if err != nil {
		return err
	}
	for _, id := range t.AgentIDs {
		found := false
		for _, a := range agents {
			found = found || a.ID == id
		}
		if !found {
			return invalid("there is no agent %q", id)
		}
	}
	kernels := map[string]bool{}
	for _, id := range t.ClientIDs {
		c, err := s.o.Devices.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if c == nil {
			return invalid("there is no device %q", id)
		}
		kernels[strings.ToLower(c.GetOSKernel())] = true
	}
	switch t.Kind {
	case KindScript:
		return s.checkScript(ctx, t.Script, kernels)
	case KindHTTP:
		return s.checkSecrets(ctx, t.HTTP, user)
	}
	return nil
}

func (s *Service) checkScript(ctx context.Context, spec *ScriptSpec, kernels map[string]bool) error {
	if s.o.Library == nil {
		return invalid("scripts can't be published on this server")
	}
	entry, err := s.o.Library.Get(ctx, spec.EntryID, false)
	if err != nil || entry == nil || entry.DeletedAt != nil {
		return invalid("there is no library entry %q", spec.EntryID)
	}
	if spec.Version <= 0 {
		spec.Version = entry.ActiveVersion
	}
	v, err := s.o.Library.Version(ctx, spec.EntryID, spec.Version)
	if err != nil || v == nil || v.Content == nil {
		return invalid("the library entry has no version %d", spec.Version)
	}
	impls := v.Content.Implementations
	if entry.BuiltinKey != nil {
		impls = library.ExpandImplementations(impls, s.o.LibraryVars())
	}
	for k := range kernels {
		impl, ok := impls[k]
		if !ok {
			return invalid("version %d of the script has nothing for %s devices", spec.Version, k)
		}
		if impl.EffectiveKind() != library.KindScript && len(spec.Params) > 0 {
			return invalid("the %s version is a command, which can't take parameters", k)
		}
		if err := CheckScript(ShellOf(k, impl.Interpreter, impl.Code), impl.Code, spec.Params); err != nil {
			return invalid("%s: %s", k, err.Error())
		}
	}
	return nil
}

func (s *Service) checkSecrets(ctx context.Context, spec *HTTPSpec, user vault.UserDataProvider) error {
	for i := range spec.SecretHeaders {
		sh := &spec.SecretHeaders[i]
		if s.o.Vault == nil {
			return invalid("the vault isn't available on this server")
		}
		v, found, err := s.o.Vault.GetOne(ctx, sh.VaultID, user)
		if err != nil || !found {
			if err != nil && !errors.Is(err, context.Canceled) {
				s.o.Log.Debugf("vault value %d: %v", sh.VaultID, err)
			}
			return invalid("the vault value for header %s can't be read: the vault must be unlocked, and the value yours to read", sh.Name)
		}
		if len(v.Value) < MinSecretLength || strings.ContainsAny(v.Value, "\r\n\x00") {
			return invalid("the vault value for header %s must be at least %d characters, on one line", sh.Name, MinSecretLength)
		}
		sh.RequiredGroup = v.RequiredGroup
	}
	return nil
}
