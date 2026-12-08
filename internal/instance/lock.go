package instance

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
)

// lockName derives a stable per-config name for the OS-level instance lock.
func lockName(cfgPath string) string {
	if abs, err := filepath.Abs(cfgPath); err == nil {
		cfgPath = abs
	}
	h := sha256.Sum256([]byte(cfgPath))
	return hex.EncodeToString(h[:12])
}
