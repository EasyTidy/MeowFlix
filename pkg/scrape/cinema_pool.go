package scrape

import (
	"math/rand"
	"time"
)

// PreRollOptions configures pre-roll clip selection for cinema mode.
type PreRollOptions struct {
	// Sources holds config source names ("trailers", "featurettes", "extras");
	// singular names are accepted too.
	Sources        map[string]bool
	CurrentItemID  int64
	ExcludeCurrent bool
	MaxClipMinutes int
	Unlocked       bool
	IncludeAdult   bool
	RecentIDs      []int64 // oldest first
	Count          int
	Rand           *rand.Rand
}

func preRollSourceAllowed(sources map[string]bool, kind string) bool {
	switch kind {
	case "trailer":
		return sources["trailers"] || sources["trailer"]
	case "featurette":
		return sources["featurettes"] || sources["featurette"]
	case "extra":
		return sources["extras"] || sources["extra"]
	}
	return false
}

// SelectPreRollClips filters the clip pool for cinema mode and returns up to
// opts.Count clips in random order. RecentIDs are skipped when enough fresh
// clips exist; when the pool is too small the oldest recents are added back.
func SelectPreRollClips(clips []CinemaClip, opts PreRollOptions) []CinemaClip {
	if opts.Count <= 0 {
		return nil
	}
	recentSet := make(map[int64]bool, len(opts.RecentIDs))
	for _, id := range opts.RecentIDs {
		recentSet[id] = true
	}
	base := make([]CinemaClip, 0, len(clips))
	for _, c := range clips {
		if !preRollSourceAllowed(opts.Sources, c.ClipKind) {
			continue
		}
		if opts.MaxClipMinutes > 0 && c.DurationSeconds > opts.MaxClipMinutes*60 {
			continue
		}
		if c.Private && !opts.Unlocked {
			continue
		}
		if c.Adult && !opts.IncludeAdult {
			continue
		}
		if opts.ExcludeCurrent && opts.CurrentItemID != 0 &&
			c.ItemID == opts.CurrentItemID && c.ClipKind != "trailer" {
			continue
		}
		base = append(base, c)
	}
	rng := opts.Rand
	if rng == nil {
		rng = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	fresh := make([]CinemaClip, 0, len(base))
	for _, c := range base {
		if !recentSet[c.ID] {
			fresh = append(fresh, c)
		}
	}

	var chosen []CinemaClip
	if len(fresh) >= opts.Count {
		rng.Shuffle(len(fresh), func(i, j int) { fresh[i], fresh[j] = fresh[j], fresh[i] })
		chosen = append(chosen, fresh[:opts.Count]...)
	} else {
		chosen = append(chosen, fresh...)
		byID := make(map[int64]CinemaClip, len(base))
		for _, c := range base {
			if _, ok := byID[c.ID]; !ok {
				byID[c.ID] = c
			}
		}
		picked := make(map[int64]bool, len(chosen))
		for _, c := range chosen {
			picked[c.ID] = true
		}
		for _, id := range opts.RecentIDs {
			if len(chosen) >= opts.Count {
				break
			}
			if picked[id] {
				continue
			}
			if c, ok := byID[id]; ok {
				chosen = append(chosen, c)
				picked[id] = true
			}
		}
		rng.Shuffle(len(chosen), func(i, j int) { chosen[i], chosen[j] = chosen[j], chosen[i] })
	}
	return chosen
}
