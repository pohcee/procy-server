package clients

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// portOpeners are the clienttunnel functions that make a tunnel listener.
var portOpeners = map[string]bool{
	"NewTunnel": true, "NewMeteredTunnel": true, "NewLimitedTunnel": true, "NewRecordedTunnel": true,
	"NewInternalTunnelProxy": true,
}

// TestOnlyStartTunnelOpensPorts: one place opens public ports, so that the public ports check in startTunnel sees
// every port. The tunnel constructors are called (outside their own chain in clienttunnel) only from
// startRegularTunnel and startTunnelWithProxy in client_service.go, and those only from startTunnel.
func TestOnlyStartTunnelOpensPorts(t *testing.T) {
	root, err := filepath.Abs("../..")
	require.NoError(t, err)
	fset := token.NewFileSet()

	type call struct{ file, fn, callee string }
	var calls []call
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", ".git", "testdata", "third_party":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		inTunnelPkg := f.Name.Name == "clienttunnel"
		for _, decl := range f.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				ce, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				name := ""
				switch fun := ce.Fun.(type) {
				case *ast.SelectorExpr:
					if x, ok := fun.X.(*ast.Ident); ok && x.Name == "clienttunnel" {
						name = fun.Sel.Name
					} else if fun.Sel.Name == "startRegularTunnel" || fun.Sel.Name == "startTunnelWithProxy" {
						name = fun.Sel.Name
					}
				case *ast.Ident:
					if inTunnelPkg {
						name = fun.Name
					}
				}
				if portOpeners[name] || name == "startRegularTunnel" || name == "startTunnelWithProxy" {
					calls = append(calls, call{rel, fd.Name.Name, name})
				}
				return true
			})
		}
		return nil
	})
	require.NoError(t, err)
	require.NotEmpty(t, calls, "the walk found the tunnel constructors")

	service := filepath.Join("server", "clients", "client_service.go")
	// the constructors' own chain: each calls the next
	chain := map[string]string{"NewTunnel": "NewMeteredTunnel", "NewMeteredTunnel": "NewLimitedTunnel", "NewLimitedTunnel": "NewRecordedTunnel"}
	for _, c := range calls {
		switch {
		case chain[c.fn] == c.callee && strings.HasPrefix(c.file, filepath.Join("server", "clients", "clienttunnel")):
		case portOpeners[c.callee]:
			assert.True(t, c.file == service && (c.fn == "startRegularTunnel" || c.fn == "startTunnelWithProxy"),
				"%s: %s calls clienttunnel.%s; public ports open only in ClientServiceProvider.startTunnel", c.file, c.fn, c.callee)
		default: // startRegularTunnel, startTunnelWithProxy
			assert.True(t, c.file == service && c.fn == "startTunnel",
				"%s: %s calls %s; only startTunnel may", c.file, c.fn, c.callee)
		}
	}
}
