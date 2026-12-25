package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/pohcee/procy-server/share/clientconfig"
)

// errNotAllowed is in every refusal of the [storage] settings.
var errNotAllowed = errors.New("not allowed by this device's configuration")

// rules are the [storage] restrictions, prepared once.
type rules struct {
	paths   []string // resolved local folders
	shares  [][]string
	buckets []string
	dataDir string // resolved; nothing may be inside it or contain it
	any     bool   // allowed_paths is empty
	// protected are [file-reception] protected: globs of folders that nothing may write into (Download and two-way
	// copies, cloud drives).
	protected []string
}

func newRules(c clientconfig.StorageConfig, dataDir string, protected []string) rules {
	r := rules{buckets: c.AllowedBuckets, any: len(c.AllowedPaths) == 0, dataDir: resolve(dataDir), protected: protected}
	for _, p := range c.AllowedPaths {
		if clientconfig.IsUNC(p) {
			r.shares = append(r.shares, uncParts(p))
			continue
		}
		if isLetter(p) {
			p += string(filepath.Separator)
		}
		r.paths = append(r.paths, resolve(p))
	}
	return r
}

// bucket checks a bucket name against allowed_buckets.
func (r rules) bucket(name string) error {
	if len(r.buckets) == 0 || slices.Contains(r.buckets, name) {
		return nil
	}
	return fmt.Errorf("%w: bucket %s isn't in allowed_buckets", errNotAllowed, name)
}

// folder checks a local folder (a copy's source, a cloud drive's mount folder or letter) against allowed_paths: it
// must be inside one of them once the part of it that exists is resolved (symlinks, . and ..; on Windows a junction
// or other mount point in it is refused). Nothing inside the client's data_dir, or containing it, is allowed: it
// holds the device's keys. write is for a folder that the client writes into: then it must not be a disk's root or
// be or contain a protected folder.
func (r rules) folder(p string, write bool) error {
	if isLetter(p) {
		p += string(filepath.Separator)
	} else if !filepath.IsAbs(p) {
		return fmt.Errorf("%q isn't an absolute path", p)
	}
	if err := noMountPoints(p); err != nil {
		return fmt.Errorf("%w: %v", errNotAllowed, err)
	}
	resolved := resolve(p)
	if r.dataDir != "" && (inside(r.dataDir, resolved) || inside(resolved, r.dataDir)) {
		return fmt.Errorf("%w: %s is or holds the Procy client's data folder", errNotAllowed, p)
	}
	if write {
		if err := r.writable(p, resolved); err != nil {
			return err
		}
	}
	if r.any {
		return nil
	}
	for _, a := range r.paths {
		if inside(a, resolved) {
			return nil
		}
	}
	return fmt.Errorf("%w: %s isn't in allowed_paths", errNotAllowed, p)
}

// writable refuses a folder to write into that is a disk's root, or is in, or holds, a protected folder.
func (r rules) writable(p, resolved string) error {
	if filepath.Dir(resolved) == resolved && !isLetter(strings.TrimSuffix(p, string(filepath.Separator))) {
		return fmt.Errorf("%w: %s is a disk's root", errNotAllowed, p)
	}
	for _, g := range r.protected {
		g = strings.TrimRight(g, `/\`)
		if g == "" {
			continue
		}
		for cur := resolved; ; cur = filepath.Dir(cur) {
			if ok, _ := filepath.Match(g, cur); ok || (runtime.GOOS == "windows" && strings.EqualFold(g, cur)) {
				return fmt.Errorf("%w: %s is in the protected folder %s ([file-reception] protected)", errNotAllowed, p, g)
			}
			if filepath.Dir(cur) == cur {
				break
			}
		}
		if !strings.ContainsAny(g, "*?[") && inside(resolved, g) {
			return fmt.Errorf("%w: %s holds the protected folder %s ([file-reception] protected)", errNotAllowed, p, g)
		}
	}
	return nil
}

// share checks a shared drive's folder, \\host\share\folder, against the \\host\share entries of allowed_paths
// (compared without case).
func (r rules) share(host, share, folder string) error {
	if r.any {
		return nil
	}
	want := uncParts(`\\` + host + `\` + share + `\` + folder)
	for _, a := range r.shares {
		if len(a) <= len(want) && slices.EqualFunc(a, want[:len(a)], strings.EqualFold) {
			return nil
		}
	}
	return fmt.Errorf(`%w: \\%s\%s isn't in allowed_paths`, errNotAllowed, host, share)
}

// uncParts are the parts of \\host\share\folder; "." parts are dropped and ".." takes one away, never above the share.
func uncParts(p string) []string {
	var out []string
	for part := range strings.FieldsFuncSeq(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		switch {
		case part == ".":
		case part == "..":
			if len(out) > 2 {
				out = out[:len(out)-1]
			}
		default:
			out = append(out, part)
		}
	}
	return out
}

// resolve is p cleaned, with the longest part of it that exists resolved by EvalSymlinks and the rest appended.
func resolve(p string) string {
	if p == "" {
		return ""
	}
	p = filepath.Clean(p)
	rest := ""
	for cur := p; ; {
		if res, err := filepath.EvalSymlinks(cur); err == nil {
			if rest == "" {
				return res
			}
			return filepath.Join(res, rest)
		} else if !errors.Is(err, os.ErrNotExist) && !isNotDir(err) {
			return p // can't tell: compared as written
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

func isNotDir(err error) bool {
	var pe *os.PathError
	return errors.As(err, &pe) && strings.Contains(strings.ToLower(pe.Err.Error()), "not a directory")
}

// inside reports whether p is base or in it; both are resolved. Windows compares without case.
func inside(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.VolumeName(base), filepath.VolumeName(p)) {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel))
}

// isLetter reports whether p is a Windows drive letter, "Z:".
func isLetter(p string) bool {
	return len(p) == 2 && p[1] == ':' && (p[0]|0x20) >= 'a' && (p[0]|0x20) <= 'z'
}
