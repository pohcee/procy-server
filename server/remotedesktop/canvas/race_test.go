//go:build race

package canvas

// slower is how much slower drawing is with the race detector, for the bounds of tests that measure time.
const slower = 10

// raced is true with the race detector, under which encoding a frame of 1920x1080 takes seconds: tests of how
// desktops that share a core keep up measure nothing then.
const raced = true
