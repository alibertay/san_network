//go:build !linux && !windows

package main

func readProcessStats(pid int) (float64, int64) {
	return 0, 0
}
