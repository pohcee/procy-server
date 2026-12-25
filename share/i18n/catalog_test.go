package i18n

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const importPath = "github.com/pohcee/procy-server/share/i18n"

// use is a call of Sprintf, T, N or Key with a literal text, found in the sources.
type use struct {
	fn         string // Sprintf, T, N, Key
	key        string // the format (N: the other form)
	one        string // N: the one form
	where      string
	formatting bool // the text is formatted (Sprintf, N)
}

// literal returns the string a literal (or a sum of literals) is.
func literal(e ast.Expr) (string, bool) {
	switch v := e.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(v.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		a, ok := literal(v.X)
		if !ok {
			return "", false
		}
		b, ok := literal(v.Y)
		return a + b, ok
	case *ast.ParenExpr:
		return literal(v.X)
	}
	return "", false
}

// sourceUses parses the Go sources of the module (not tests) for the uses of the catalogs.
func sourceUses(t *testing.T) []use {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(root, "go.mod"))
	require.NoError(t, err)
	var uses []use
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "testdata", "third_party", "node_modules", ".git":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		name := ""
		for _, imp := range f.Imports {
			if v, _ := strconv.Unquote(imp.Path.Value); v == importPath {
				name = "i18n"
				if imp.Name != nil {
					name = imp.Name.Name
				}
			}
		}
		if name == "" {
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); !ok || x.Name != name {
				return true
			}
			where := fset.Position(call.Pos()).String()
			rel, _ := filepath.Rel(root, where)
			if rel != "" {
				where = rel
			}
			switch sel.Sel.Name {
			case "Sprintf", "T":
				if len(call.Args) < 2 {
					return true
				}
				if s, ok := literal(call.Args[1]); ok {
					uses = append(uses, use{fn: sel.Sel.Name, key: s, where: where, formatting: sel.Sel.Name == "Sprintf"})
				}
			case "N":
				if len(call.Args) < 3 {
					return true
				}
				one, ok1 := literal(call.Args[1])
				other, ok2 := literal(call.Args[2])
				if ok1 && ok2 {
					uses = append(uses, use{fn: "N", key: other, one: one, where: where, formatting: true})
				}
			case "Key":
				if len(call.Args) == 1 {
					if s, ok := literal(call.Args[0]); ok {
						uses = append(uses, use{fn: "Key", key: s, where: where})
					}
				}
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)
	return uses
}

// verbs returns the verbs of a format by the argument each formats (0-based): flags, width and precision with the
// verb ("s", ".0f"). An argument formatted twice with different verbs, or a lone % at the end, is an error.
func verbs(f string) (map[int]string, error) {
	out := map[int]string{}
	arg := 0
	for i := 0; i < len(f); i++ {
		if f[i] != '%' {
			continue
		}
		i++
		if i >= len(f) {
			return nil, errors.New("a % at the end")
		}
		if f[i] == '%' {
			continue
		}
		spec := ""
		for i < len(f) && strings.IndexByte("+-# 0", f[i]) >= 0 {
			spec += string(f[i])
			i++
		}
		if i < len(f) && f[i] == '[' {
			j := strings.IndexByte(f[i:], ']')
			if j < 0 {
				return nil, errors.New("an index without ]")
			}
			n, err := strconv.Atoi(f[i+1 : i+j])
			if err != nil || n < 1 {
				return nil, fmt.Errorf("a bad index %q", f[i:i+j+1])
			}
			arg = n - 1
			i += j + 1
		}
		for i < len(f) && (f[i] >= '0' && f[i] <= '9' || f[i] == '.') {
			spec += string(f[i])
			i++
		}
		if i >= len(f) {
			return nil, errors.New("a verb missing at the end")
		}
		if f[i] == '*' || f[i] == '[' {
			return nil, errors.New("* widths and indexes after flags aren't supported here")
		}
		spec += string(f[i])
		if prev, ok := out[arg]; ok && prev != spec {
			return nil, fmt.Errorf("argument %d formatted as %%%s and %%%s", arg+1, prev, spec)
		}
		out[arg] = spec
		arg++
	}
	return out, nil
}

// sameVerbs checks that a translation formats the arguments of the English format as it does: every one, with the
// same verb, none more. A %q may be a %s, in the language's own quotes.
func sameVerbs(english, translation string) error {
	want, err := verbs(english)
	if err != nil {
		return fmt.Errorf("the English text: %w", err)
	}
	got, err := verbs(translation)
	if err != nil {
		return err
	}
	for arg, spec := range want {
		g, ok := got[arg]
		switch {
		case !ok:
			return fmt.Errorf("argument %d (%%%s) is missing", arg+1, spec)
		case g == spec:
		case strings.HasSuffix(spec, "q") && g == strings.TrimSuffix(spec, "q")+"s":
		default:
			return fmt.Errorf("argument %d is %%%s, not %%%s", arg+1, g, spec)
		}
	}
	for arg, spec := range got {
		if _, ok := want[arg]; !ok {
			return fmt.Errorf("argument %d (%%%s) isn't in the English text", arg+1, spec)
		}
	}
	return nil
}

// TestCatalogs checks every catalog against the sources: each text used has its translation, each translation is
// used, and the verbs of each translation are those of the English text.
func TestCatalogs(t *testing.T) {
	require.NoError(t, LoadError())
	uses := sourceUses(t)
	require.NotEmpty(t, uses)
	byKey := map[string]use{}
	for _, u := range uses {
		if prev, ok := byKey[u.key]; ok {
			if (prev.fn == "N") != (u.fn == "N") {
				t.Errorf("%s: %q is used as a count and as a text (%s)", u.where, u.key, prev.where)
			}
			if u.fn == "N" && prev.one != u.one {
				t.Errorf("%s: %q has two one forms (%s)", u.where, u.key, prev.where)
			}
			if !u.formatting {
				continue
			}
		}
		byKey[u.key] = u
		if u.fn == "N" {
			if err := sameVerbs(u.key, u.one); err != nil {
				t.Errorf("%s: the one form %q: %v", u.where, u.one, err)
			}
		}
		if u.formatting {
			if _, err := verbs(u.key); err != nil {
				t.Errorf("%s: %q: %v", u.where, u.key, err)
			}
		}
	}
	keys := make([]string, 0, len(byKey))
	for k := range byKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	loadOnce.Do(load)
	for _, l := range Languages[1:] {
		c, ok := catalogs[l]
		if !assert.True(t, ok, "locales/%s.json", l) {
			continue
		}
		for _, k := range keys {
			u := byKey[k]
			e, ok := c[k]
			if !ok {
				t.Errorf("%s: %s: no translation of %q", l, u.where, k)
				continue
			}
			if u.fn == "N" {
				if len(e.forms) == 0 {
					t.Errorf("%s: %q is a count: give its forms %v", l, k, PluralForms(l))
					continue
				}
				for _, form := range PluralForms(l) {
					f, ok := e.forms[form]
					if !ok {
						t.Errorf("%s: %q has no %s form", l, k, form)
						continue
					}
					if err := sameVerbs(k, f); err != nil {
						t.Errorf("%s: %q, form %s %q: %v", l, k, form, f, err)
					}
				}
				for form := range e.forms {
					if !strings.Contains(strings.Join(PluralForms(l), " "), form) {
						t.Errorf("%s: %q has a form %q the language doesn't use", l, k, form)
					}
				}
				continue
			}
			if e.text == "" {
				t.Errorf("%s: %q: the translation is empty or not a text", l, k)
				continue
			}
			if u.formatting {
				if err := sameVerbs(k, e.text); err != nil {
					t.Errorf("%s: %s: %q → %q: %v", l, u.where, k, e.text, err)
				}
			}
		}
		for k := range c {
			if _, ok := byKey[k]; !ok {
				t.Errorf("%s: %q is translated but not used", l, k)
			}
		}
	}
}
