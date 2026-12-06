//go:build windows

package daemon

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32                     = windows.NewLazySystemDLL("kernel32.dll")
	procCreateJobObjectW         = kernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = kernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = kernel32.NewProc("AssignProcessToJobObject")
	procOpenProcess              = kernel32.NewProc("OpenProcess")
)

const (
	jobObjectExtendedLimitInformation = 9
	jobObjectLimitKillOnJobClose      = 0x2000
	processTerminate                  = 0x0001
	processSetQuota                   = 0x0100
)

type jobBasicLimit struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobExtendedLimit struct {
	BasicLimitInformation jobBasicLimit
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

// killJob owns a Windows job object whose processes die when the daemon
// closes the handle (including a crash).
type killJob struct{ h windows.Handle }

func newKillJob(name string) *killJob {
	var namep *uint16
	if name != "" {
		namep, _ = windows.UTF16PtrFromString(name)
	}
	h, _, _ := procCreateJobObjectW.Call(0, uintptr(unsafe.Pointer(namep)))
	if h == 0 {
		return nil
	}
	var info jobExtendedLimit
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	_, _, _ = procSetInformationJobObject.Call(
		h, jobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	return &killJob{h: windows.Handle(h)}
}

func (j *killJob) assign(pid int) {
	if j == nil || j.h == 0 || pid <= 0 {
		return
	}
	ph, _, _ := procOpenProcess.Call(processSetQuota|processTerminate, 0, uintptr(pid))
	if ph == 0 {
		return
	}
	_, _, _ = procAssignProcessToJobObject.Call(uintptr(j.h), ph)
	_ = windows.CloseHandle(windows.Handle(ph))
}

func (j *killJob) close() {
	if j == nil || j.h == 0 {
		return
	}
	_ = windows.CloseHandle(j.h)
	j.h = 0
}
