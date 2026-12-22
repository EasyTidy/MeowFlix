package daemon

import "encoding/binary"

const (
	wtsInfoExLevel1     = 1 // WTSINFOEX_LEVEL1_W
	wtsActive           = 0 // WTS_CONNECTSTATE_CLASS.WTSActive
	wtsSessionStateLock = 0 // WTS_SESSIONSTATE_LOCK (Windows 8+; reversed on Win7)
)

// parseSessionLocked interprets the leading WTSINFOEXW structure returned by
// WTSQuerySessionInformation(WTSInfoEx, WTS_CURRENT_SESSION):
//
//	offset  0: LONG Level
//	offset  4: 4 bytes padding (the union is 8-byte aligned for LARGE_INTEGER)
//	offset  8: ULONG SessionId
//	offset 12: WTS_CONNECTSTATE_CLASS SessionState
//	offset 16: LONG SessionFlags (WTSINFOEX_LEVEL1_W)
//
// A session is locked when it is not WTSActive (fast user switch, RDP
// disconnect, idle/reset) or, while active, when SessionFlags is
// WTS_SESSIONSTATE_LOCK (0). Windows 7 / Server 2008 R2 used the reversed
// enum values (0 = unlocked, 1 = locked there); this parser targets the
// Windows 8+ / Windows 10 / 11 semantics only.
func parseSessionLocked(data []byte) bool {
	if len(data) < 20 {
		return false
	}
	if int32(binary.LittleEndian.Uint32(data[0:4])) != wtsInfoExLevel1 {
		return false
	}
	state := binary.LittleEndian.Uint32(data[12:16])
	if state != wtsActive {
		return true
	}
	flags := int32(binary.LittleEndian.Uint32(data[16:20]))
	return flags == wtsSessionStateLock
}
