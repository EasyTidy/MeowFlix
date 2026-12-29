package daemon

import (
	"errors"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

const onboardingKey = "ui.onboarding.cast.v1"

// An empty feed is not evidence of a new installation. Check the actual
// configuration, including disabled servers and libraries with no visible items.
func (d *Daemon) onboardingEligible(st *scrape.Store) bool {
	c := d.config()
	if d.opts.Headless || c == nil || c.Server.Address != "" || c.Server.Enabled || len(c.Scrape.Roots) > 0 {
		return false
	}
	servers, err := st.EmbyServers()
	if err != nil || len(servers) > 0 {
		return false
	}
	libs, err := st.Libraries()
	return err == nil && len(libs) == 0
}

// Onboarding reads the marker or records an explicit action. Multiple shells
// may close in different orders; a stale skip must never undo a verification.
func (d *Daemon) Onboarding(action string) (string, error) {
	d.onboardingMu.Lock()
	defer d.onboardingMu.Unlock()
	st := d.local.Load()
	if st == nil || d.opts.Headless {
		return "inactive", nil
	}
	kv, err := st.Settings()
	if err != nil {
		return "", err
	}
	state := kv[onboardingKey]
	if state == "" || (state == "pending" && !d.onboardingEligible(st)) {
		state = "inactive"
	}
	switch action {
	case "":
		return state, nil
	case "skipped", "local":
		if state != "pending" {
			return state, nil
		}
	case "configured", "verified":
		if state == "verified" {
			return state, nil
		}
	default:
		return "", errors.New("invalid onboarding action")
	}
	if state == action {
		return state, nil
	}
	return action, st.SetSettings(map[string]string{onboardingKey: action})
}
