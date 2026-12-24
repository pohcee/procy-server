//go:build !race

package canvas

// raced is true with the race detector, under which encoding a frame of 1920x1080 takes seconds: the tests that
// measure time or memory skip themselves then (the workflow test_nix.yml runs them without it).
const raced = false
