package instance

import (
	"crypto/sha256"
	"encoding/hex"
)

// WindowJobName is the named Windows job shared by the daemon and the
// process that opens the settings window. The daemon owns the job and puts
// the window into it so Quit kills the window too.
func WindowJobName(cfgPath string) string {
	h := sha256.Sum256([]byte(cfgPath))
	return `Local\MeowFlixWindow-` + hex.EncodeToString(h[:8])
}
