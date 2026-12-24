//go:build !race

package canvas

const slower = 1

// raced is true with the race detector, under which encoding a frame of 1920x1080 takes seconds: tests of how
// desktops that share a core keep up measure nothing then.
const raced = false
