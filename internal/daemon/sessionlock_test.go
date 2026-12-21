package daemon

import (
	"encoding/binary"
	"testing"
)

// wtsInfoEx builds a synthetic WTSINFOEXW buffer with the given Level,
// SessionState and SessionFlags at the documented offsets.
func wtsInfoEx(level int32, state uint32, flags int32, size int) []byte {
	b := make([]byte, size)
	if size >= 4 {
		binary.LittleEndian.PutUint32(b[0:4], uint32(level))
	}
	if size >= 16 {
		binary.LittleEndian.PutUint32(b[8:12], 77)     // SessionId
		binary.LittleEndian.PutUint32(b[12:16], state) // SessionState
	}
	if size >= 20 {
		binary.LittleEndian.PutUint32(b[16:20], uint32(flags)) // SessionFlags
	}
	return b
}

func TestParseSessionLocked(t *testing.T) {
	const (
		active       = uint32(0)
		disconnected = uint32(4)
		idle         = uint32(5)
		unlockFlag   = int32(1)
		lockFlag     = int32(0)
	)
	cases := []struct {
		name string
		data []byte
		want bool
	}{
		{"active unlocked", wtsInfoEx(1, active, unlockFlag, 64), false},
		{"active locked", wtsInfoEx(1, active, lockFlag, 64), true},
		{"active unknown flags", wtsInfoEx(1, active, 2, 64), false},
		{"disconnected", wtsInfoEx(1, disconnected, unlockFlag, 64), true},
		{"idle", wtsInfoEx(1, idle, unlockFlag, 64), true},
		{"wrong level", wtsInfoEx(2, active, lockFlag, 64), false},
		{"zero level defaults unlocked", wtsInfoEx(0, active, lockFlag, 64), false},
		{"exactly 20 bytes unlocked", wtsInfoEx(1, active, unlockFlag, 20), false},
		{"exactly 20 bytes locked", wtsInfoEx(1, active, lockFlag, 20), true},
		{"short buffer", wtsInfoEx(1, active, lockFlag, 19), false},
		{"nil buffer", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseSessionLocked(tc.data); got != tc.want {
				t.Fatalf("parseSessionLocked = %v, want %v (data=%x)", got, tc.want, tc.data)
			}
		})
	}
}
