//go:build !linux && !windows

package netcards

func speeds() map[int]int { return nil }
