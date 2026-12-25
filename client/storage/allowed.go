package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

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
	// system are the built-in write-protected folders (systemProtected), resolved: no write may be one of them, be in
	// one, or hold one.
	system []string
	// configFile is the client's configuration file, resolved ("" unknown): no copy may read a folder that holds it,
	// and its folder is write-protected.
	configFile string
	// noReceive is [file-reception] enabled = false: nothing from a bucket is written on the device.
	noReceive bool
	// checks bounds the file system checks of folder (shared by the copies of rules).
	checks *folderChecks
}

// folderCheckTimeout is how long a check of a folder may take: a disk or share that doesn't answer must not hold up
// a put_storage (the item is taken, marked, and checked again before each run or start).
var folderCheckTimeout = 5 * time.Second

// errSlowCheck: the file system didn't answer within folderCheckTimeout.
var errSlowCheck = errors.New("can't check the folder (the disk or share doesn't answer)")

// folderChecks runs folder checks with a time limit, one at a time per folder: a check that hangs is waited for
// again rather than started again, so hung checks don't pile up.
type folderChecks struct {
	mu      sync.Mutex
	running map[string]*folderCheck
	hook    func(p string) // tests: called at the start of each check
}

type folderCheck struct {
	done chan struct{}
	err  error
}

func (fc *folderChecks) do(key string, f func() error) error {
	fc.mu.Lock()
	c, ok := fc.running[key]
	if !ok {
		c = &folderCheck{done: make(chan struct{})}
		fc.running[key] = c
		go func() {
			c.err = f()
			fc.mu.Lock()
			delete(fc.running, key)
			fc.mu.Unlock()
			close(c.done)
		}()
	}
	fc.mu.Unlock()
	t := time.NewTimer(folderCheckTimeout)
	defer t.Stop()
	select {
	case <-c.done:
		return c.err
	case <-t.C:
		return errSlowCheck
	}
}

func newRules(c clientconfig.StorageConfig, dataDir string, protected []string) rules {
	r := rules{buckets: c.AllowedBuckets, any: len(c.AllowedPaths) == 0, dataDir: resolve(dataDir), protected: protected,
		checks: &folderChecks{running: map[string]*folderCheck{}}}
	exe, _ := os.Executable()
	for _, p := range systemProtected(runtime.GOOS, os.Getenv, exe) {
		r.system = append(r.system, resolve(p))
	}
	if r.dataDir != "" {
		r.system = append(r.system, r.dataDir)
	}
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

// withConfigFile adds the client's configuration file: a copy may not read a folder that holds it, and no write may
// go into its folder (or a folder that holds it).
func (r rules) withConfigFile(path string) rules {
	if path == "" {
		return r
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	r.configFile = resolve(path)
	r.system = append(slices.Clone(r.system), filepath.Dir(r.configFile))
	return r
}

// systemProtected are the folders that storage never writes into, whatever [file-reception] protected says: the
// system's own and the client's. exe is the client's program (its folder is protected on Windows).
func systemProtected(goos string, getenv func(string) string, exe string) []string {
	if goos != "windows" {
		return []string{"/etc", "/boot", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/usr", "/root", "/var/spool/cron",
			"/var/lib/rport"}
	}
	var out []string
	for _, v := range []string{"SystemRoot", "ProgramFiles", "ProgramFiles(x86)"} {
		if p := getenv(v); p != "" {
			out = append(out, p)
		}
	}
	if p := getenv("ProgramData"); p != "" {
		out = append(out, p+`\Microsoft\Windows\Start Menu`)
	}
	if exe != "" {
		dir := exe[:max(strings.LastIndexAny(exe, `\/`), 0)]
		if strings.HasSuffix(dir, ":") {
			dir += `\` // C:\rport.exe: the drive's root, not its current folder
		}
		out = append(out, dir)
	}
	return out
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
// be or contain a protected folder. A check that takes longer than folderCheckTimeout gives errSlowCheck.
func (r rules) folder(p string, write bool) error {
	if r.checks == nil {
		return r.folderNow(p, write)
	}
	return r.checks.do(fmt.Sprintf("%t %s", write, p), func() error {
		if r.checks.hook != nil {
			r.checks.hook(p)
		}
		return r.folderNow(p, write)
	})
}

func (r rules) folderNow(p string, write bool) error {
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
	if r.configFile != "" && inside(resolved, r.configFile) {
		return fmt.Errorf("%w: %s holds the Procy client's configuration file", errNotAllowed, p)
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
	for _, s := range r.system {
		if s != "" && (inside(s, resolved) || inside(resolved, s)) {
			return fmt.Errorf("%w: %s is, is in, or holds the system folder %s, which Procy never writes into", errNotAllowed, p, s)
		}
	}
	for _, g := range r.protected {
		g = resolveGlob(strings.TrimRight(g, `/\`))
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

// resolveGlob is resolve for a [file-reception] protected entry: the folders before its first wildcard are resolved,
// as the folders it is compared with are (on Windows a short name such as RUNNER~1 becomes the long one).
func resolveGlob(g string) string {
	if g == "" {
		return ""
	}
	if !strings.ContainsAny(g, "*?[") {
		return resolve(g)
	}
	dir, rest := filepath.Clean(g), ""
	for strings.ContainsAny(dir, "*?[") {
		parent := filepath.Dir(dir)
		if parent == dir {
			return g
		}
		rest = filepath.Join(filepath.Base(dir), rest)
		dir = parent
	}
	return filepath.Join(resolve(dir), rest)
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
