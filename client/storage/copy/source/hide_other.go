//go:build !windows

package source

// hide does nothing: a name that starts with a dot is hidden already.
func hide(string) {}

// unhide does nothing either.
func unhide(string) {}
