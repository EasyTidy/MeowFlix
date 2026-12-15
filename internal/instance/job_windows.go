//go:build windows

package instance

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	instKernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	procOpenJobObjectW           = instKernel32.NewProc("OpenJobObjectW")
	procAssignProcessToJobObject = instKernel32.NewProc("AssignProcessToJobObject")
	procJobOpenProcess           = instKernel32.NewProc("OpenProcess")
)

const (
	jobObjectAssignProcess = 0x0001
	jobObjectTerminate     = 0x0008
	jobProcessSetQuota     = 0x0100
	jobProcessTerminate    = 0x0001
)

// assignToWindowJob puts pid into the daemon's named kill-on-close job.
func assignToWindowJob(pid int, name string) {
	if pid <= 0 {
		return
	}
	np, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return
	}
	h, _, _ := procOpenJobObjectW.Call(jobObjectAssignProcess|jobObjectTerminate, uintptr(unsafe.Pointer(np)))
	if h == 0 {
		return
	}
	defer windows.CloseHandle(windows.Handle(h))
	ph, _, _ := procJobOpenProcess.Call(jobProcessSetQuota|jobProcessTerminate, 0, uintptr(pid))
	if ph == 0 {
		return
	}
	_, _, _ = procAssignProcessToJobObject.Call(h, ph)
	_ = windows.CloseHandle(windows.Handle(ph))
}
