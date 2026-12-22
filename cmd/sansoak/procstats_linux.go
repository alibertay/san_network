//go:build linux

package main

import (
	"os"
	"strconv"
	"strings"
)

func readProcessStats(pid int) (float64, int64) {
	statData, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, 0
	}
	text := string(statData)
	closeParen := strings.LastIndex(text, ")")
	if closeParen < 0 || closeParen+2 >= len(text) {
		return 0, 0
	}
	fields := strings.Fields(text[closeParen+2:])
	if len(fields) < 13 {
		return 0, 0
	}
	utime, _ := strconv.ParseInt(fields[11], 10, 64)
	stime, _ := strconv.ParseInt(fields[12], 10, 64)
	cpuSeconds := float64(utime+stime) / 100.0

	var rssBytes int64
	if statm, readErr := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/statm"); readErr == nil {
		statmFields := strings.Fields(string(statm))
		if len(statmFields) >= 2 {
			pages, _ := strconv.ParseInt(statmFields[1], 10, 64)
			rssBytes = pages * int64(os.Getpagesize())
		}
	}
	return cpuSeconds, rssBytes
}
