//go:build !windows

package source

// regularReparse is for Windows only.
func regularReparse(string) bool { return false }
