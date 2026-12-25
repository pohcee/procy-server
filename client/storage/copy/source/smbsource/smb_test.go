package smbsource

import (
	"context"
	"errors"
	"net"
	"testing"

	"github.com/cloudsoda/go-smb2/smbtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pohcee/procy-server/client/storage/copy/source"
	"github.com/pohcee/procy-server/share/storage"
)

func TestCleanRoot(t *testing.T) {
	for in, want := range map[string]string{
		"":              "",
		"/":             "",
		`a\b`:           `a\b`,
		"/a//b/":        `a\b`,
		`\Backup\2026`:  `Backup\2026`,
		"with space/x":  `with space\x`,
		"ünïcode/日本語":   `ünïcode\日本語`,
		"a/./b":         "!",
		"a/../b":        "!",
		"..":            "!",
		"a:b":           "!",
		"a*":            "!",
		"a?":            "!",
		`a"b`:           "!",
		"a<b>":          "!",
		"a|b":           "!",
		"a\x00b":        "!",
		"line\nbreak/x": "!",
	} {
		got, err := cleanRoot(in)
		if want == "!" {
			assert.ErrorIs(t, err, ErrBadPath, "%q", in)
			continue
		}
		require.NoError(t, err, "%q", in)
		assert.Equal(t, want, got, "%q", in)
	}
}

func TestSplitUser(t *testing.T) {
	for in, want := range map[string][2]string{
		"user":            {"user", ""},
		`NAS\user`:        {"user", "NAS"},
		`.\user`:          {"user", ""},
		"user@corp.local": {"user@corp.local", ""},
		`a\b\c`:           {`b\c`, "a"},
	} {
		user, domain := splitUser(in)
		assert.Equal(t, want, [2]string{user, domain}, in)
	}
}

func TestServerName(t *testing.T) {
	for in, want := range map[string]string{
		"nas":            "nas",
		"192.168.1.5":    "192.168.1.5",
		"[fe80::1%eth0]": "fe80--1seth0.ipv6-literal.net",
		"::1":            "--1.ipv6-literal.net",
		"":               "localhost",
		`evil\name`:      "localhost",
		"nas.corp.local": "nas.corp.local",
	} {
		assert.Equal(t, want, serverName(in), in)
	}
}

func TestPath(t *testing.T) {
	s := &smbFS{root: `Backup\2026`}
	for in, want := range map[string]string{
		"":         `Backup\2026`,
		"a":        `Backup\2026\a`,
		"a/b.txt":  `Backup\2026\a\b.txt`,
		"a/../b":   "!",
		"./a":      "!",
		"a//b":     "!",
		"a/":       "!",
		`a\b`:      "!",
		"a:stream": "!",
	} {
		got, err := s.path(in)
		if want == "!" {
			assert.Error(t, err, "%q", in)
			continue
		}
		require.NoError(t, err, "%q", in)
		assert.Equal(t, want, got, "%q", in)
	}
	got, err := (&smbFS{}).path("a/b")
	require.NoError(t, err)
	assert.Equal(t, `a\b`, got)
}

// folder answers for a share whose root is a folder with these entries; more answers first, if it wants to.
func folder(entries []smbtest.Listed, more func(smbtest.Request) []byte) func(smbtest.Request) []byte {
	listed := false
	return func(r smbtest.Request) []byte {
		if more != nil {
			if b := more(r); b != nil {
				return b
			}
		}
		switch r.Command {
		case smbtest.Create:
			if r.Name() == "" {
				return smbtest.Opened(smbtest.AttributeDirectory, 0)
			}
			return smbtest.Opened(0, 5)
		case smbtest.Close:
			return smbtest.Closed()
		case smbtest.QueryDirectory:
			if listed {
				return smbtest.Refuse(0x80000006) // no more files
			}
			listed = true
			return smbtest.List(entries...)
		}
		return nil
	}
}

func fakeOpen(t *testing.T, server *smbtest.Server, sh storage.Share, password, path string, create bool) (source.FS, error) {
	t.Helper()
	if server.Handle == nil {
		server.Handle = folder(nil, nil)
	}
	dial := func(context.Context, string, string) (net.Conn, error) { return server.Dial(t), nil }
	fsys, err := Opener(dial, sh, password, path)(t.Context(), create)
	if err == nil {
		t.Cleanup(func() { _ = fsys.Close() })
	}
	return fsys, err
}

var user = storage.Share{Host: "nas", Share: "data", Username: "user"}

func TestSignInFake(t *testing.T) {
	for name, c := range map[string]struct {
		server   *smbtest.Server
		sh       storage.Share
		password string
		want     error
	}{
		"good":           {&smbtest.Server{}, user, "password", nil},
		"domain field":   {&smbtest.Server{}, storage.Share{Share: "data", Username: "user", Domain: "NAS"}, "password", nil},
		"wrong password": {&smbtest.Server{}, user, "wrong", ErrWrongPassword},
		"no username":    {&smbtest.Server{}, storage.Share{Share: "data"}, "", ErrWrongPassword},
		"locked":         {&smbtest.Server{SignInStatus: 0xC0000234}, user, "password", ErrSignIn},
		"guest":          {&smbtest.Server{LastFlags: smbtest.FlagGuest}, user, "password", ErrInsecure},
		"nobody":         {&smbtest.Server{LastFlags: smbtest.FlagNull}, user, "password", ErrInsecure},
		"not signed":     {&smbtest.Server{NoSession: true}, user, "password", ErrInsecure},
		"no share":       {&smbtest.Server{TreeStatus: smbtest.StatusBadNetworkName}, user, "password", ErrShareNotFound},
		"printer":        {&smbtest.Server{ShareType: 3}, user, "password", ErrShareNotFound},
		"share path":     {&smbtest.Server{}, storage.Share{Share: `data\x`, Username: "user"}, "password", ErrShareNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := fakeOpen(t, c.server, c.sh, c.password, "", false)
			if c.want == nil {
				require.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, c.want)
			var e *Error
			if assert.ErrorAs(t, err, &e) {
				assert.NotEmpty(t, e.Message)
			}
		})
	}
}

func TestRootMissingFake(t *testing.T) {
	server := &smbtest.Server{Handle: folder(nil, func(r smbtest.Request) []byte {
		if r.Command == smbtest.Create && r.Name() == `gone\away` {
			return smbtest.Refuse(0xC000003A) // STATUS_OBJECT_PATH_NOT_FOUND
		}
		return nil
	})}
	_, err := fakeOpen(t, server, user, "password", "/gone/away", false)
	assert.ErrorIs(t, err, source.ErrRootMissing)
	_, err = fakeOpen(t, &smbtest.Server{}, user, "password", "a/../b", false)
	assert.ErrorIs(t, err, ErrBadPath)
}

func TestReadDirFake(t *testing.T) {
	const fifoTag = 0x80000024 // IO_REPARSE_TAG_LX_FIFO
	server := &smbtest.Server{Handle: folder([]smbtest.Listed{
		{Name: "file"},
		{Name: "dir", Attributes: smbtest.AttributeDirectory},
		{Name: "link", Attributes: smbtest.AttributeReparsePoint, Tag: smbtest.TagSymlink},
		{Name: "junction", Attributes: smbtest.AttributeDirectory | smbtest.AttributeReparsePoint, Tag: 0xA0000003},
		{Name: "dfs", Attributes: smbtest.AttributeDirectory | smbtest.AttributeReparsePoint, Tag: 0x8000000A},
		{Name: "fifo", Attributes: smbtest.AttributeReparsePoint, Tag: fifoTag},
		{Name: "."}, {Name: ".."}, {Name: `bad\name`},
	}, nil)}
	fsys, err := fakeOpen(t, server, user, "password", "", false)
	require.NoError(t, err)
	assert.True(t, fsys.WindowsNames())
	entries, err := fsys.ReadDir(t.Context(), "")
	require.NoError(t, err)
	kinds := map[string]source.Kind{}
	for _, e := range entries {
		kinds[e.Name] = e.Kind
	}
	assert.Equal(t, map[string]source.Kind{
		"file": source.File, "dir": source.Dir, "link": source.Link, "junction": source.Link, "dfs": source.Link,
		"fifo": source.Other,
	}, kinds)
}

func TestCanceled(t *testing.T) {
	fsys, err := fakeOpen(t, &smbtest.Server{}, user, "password", "", false)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = fsys.Stat(ctx, "x")
	assert.True(t, errors.Is(err, context.Canceled), "%v", err)
}
