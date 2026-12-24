//go:build race

package canvas

// slower is how much slower drawing is with the race detector, for the bounds of tests that measure time.
const slower = 10
