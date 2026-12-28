package netcards

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// speeds returns the link speed in Mbit/s of each card (by index) whose driver reports one.
func speeds() map[int]int {
	out := map[int]int{}
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, i := range ifaces {
		b, err := os.ReadFile(filepath.Join("/sys/class/net", i.Name, "speed"))
		if err != nil {
			continue // down, or a virtual card
		}
		if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && n > 0 && n <= 1_000_000 {
			out[i.Index] = n
		}
	}
	return out
}
