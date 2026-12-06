//go:build !windows

package daemon

// killJob is a no-op outside Windows (the native window is Windows-only).
type killJob struct{}

func newKillJob(string) *killJob { return nil }
func (j *killJob) assign(int)    {}
func (j *killJob) close()        {}
