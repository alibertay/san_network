//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

type processMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

var (
	psapiDLL                    = windows.NewLazySystemDLL("psapi.dll")
	procGetProcessMemoryInfo    = psapiDLL.NewProc("GetProcessMemoryInfo")
	processQueryLimitedInfoFlag = uint32(0x1000)
)

func readProcessStats(pid int) (float64, int64) {
	handle, err := windows.OpenProcess(processQueryLimitedInfoFlag, false, uint32(pid))
	if err != nil {
		return 0, 0
	}
	defer windows.CloseHandle(handle)
	var creationTime, exitTime, kernelTime, userTime windows.Filetime
	if err := windows.GetProcessTimes(handle, &creationTime, &exitTime, &kernelTime, &userTime); err != nil {
		return 0, 0
	}
	cpuSeconds := float64(kernelTime.Nanoseconds()+userTime.Nanoseconds()) / 1e9

	var counters processMemoryCounters
	counters.CB = uint32(unsafe.Sizeof(counters))
	ok, _, _ := procGetProcessMemoryInfo.Call(
		uintptr(handle),
		uintptr(unsafe.Pointer(&counters)),
		uintptr(counters.CB),
	)
	if ok == 0 {
		return cpuSeconds, 0
	}
	return cpuSeconds, int64(counters.WorkingSetSize)
}
