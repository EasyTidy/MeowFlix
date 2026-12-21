//go:build windows

package daemon

import (
	"encoding/binary"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	wtsapi32                        = windows.NewLazySystemDLL("wtsapi32.dll")
	procWTSQuerySessionInformationW = wtsapi32.NewProc("WTSQuerySessionInformationW")
	procWTSFreeMemory               = wtsapi32.NewProc("WTSFreeMemory")
)

const (
	wtsCurrentServerHandle = 0
	wtsCurrentSession      = 0xFFFFFFFF
	wtsInfoExClass         = 25 // WTS_INFO_CLASS.WTSInfoEx
	wtsActive              = 0  // WTS_CONNECTSTATE_CLASS.WTSActive
	wtsSessionStateLock    = 0  // WTS_INFOEX_SESSIONSTATE.WTS_SESSIONSTATE_LOCK
)

// platformSessionLocked reports whether this process's interactive desktop
// session is locked or disconnected (fast user switch / RDP disconnect) by
// querying WTSInfoEx. The daemon has no window/message loop, so it polls this
// instead of registering WTSRegisterSessionNotification. Errors are treated as
// "not locked" (no evidence the user left).
func platformSessionLocked() bool {
	var buf uintptr
	var n uint32
	r, _, _ := procWTSQuerySessionInformationW.Call(
		wtsCurrentServerHandle, wtsCurrentSession, wtsInfoExClass,
		uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&n)),
	)
	if r == 0 || buf == 0 {
		return false
	}
	defer procWTSFreeMemory.Call(buf)
	if n < 20 {
		return false
	}
	// WTSINFOEXW layout: LONG Level (4 bytes + 4 padding), ULONG SessionId,
	// WTS_CONNECTSTATE_CLASS SessionState, LONG SessionFlags.
	data := unsafe.Slice((*byte)(unsafe.Pointer(buf)), int(n))
	if int32(binary.LittleEndian.Uint32(data[0:4])) != 1 {
		return false
	}
	state := binary.LittleEndian.Uint32(data[12:16])
	if state != wtsActive {
		return true
	}
	flags := int32(binary.LittleEndian.Uint32(data[16:20]))
	return flags == wtsSessionStateLock
}
