package traktsync

import (
	"math"
	"strconv"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

const progressEpsilon = 1e-9

// progressTolerance is the difference (in percentage points) below which two
// progress values are treated as the same position. Trakt and players round
// percentages differently (e.g. local 1.1004767% vs Trakt 1.10048%); without a
// small tolerance those float tails would create bogus conflicts and echo
// remote updates on every round. 0.005% is under half of a displayed hundredth
// of a percent.
const progressTolerance = 0.005

// minTraktProgress is the lowest playback progress Trakt accepts for
// /scrobble/pause. Lower positive values are rejected with HTTP 422
// {"error":"progress_too_low"}. The engine treats sub-1% local progress as no
// Trakt progress: it skips the write when Trakt has no progress, or clears
// Trakt's playback entry when a higher remote position must not survive.
const minTraktProgress = 1.0

// traktProgressTarget maps a percentage the engine wants to publish to what
// Trakt can store. clear is true when the value is below Trakt's minimum and
// should be treated as no remote progress (0).
func traktProgressTarget(v float64) (target float64, clear bool) {
	v = clampPercent(v)
	if v < minTraktProgress {
		return 0, true
	}
	return v, false
}

// Merge is the pure per-entity merge of baseline, remote snapshot, pending
// local outbox entries and the user's conflict policies (design §6.1–6.4).
//
// Local changes are determined solely by the presence of an outbox entry for
// watched/progress/rating; remote changes are determined by comparing the
// remote snapshot with the baseline. Watched and progress are independent
// fields that may both be true; a resolved watched=true event clears progress
// when its timestamp is not older than the effective progress timestamp.
//
// A field that is suspended by the "ask" policy produces a Conflict with
// Resolution "pending" and no Local/Push operations for that field. Because
// Decision carries a single Conflict, a pending conflict takes precedence;
// otherwise the first auto-resolved conflict in watched, progress, rating
// order is reported.
func Merge(entity string, base Baseline, remote RemoteState, outbox []scrape.OutboxEntry, s Settings) Decision {
	s = normalizeSyncPolicies(s)
	entries := outboxByField(entity, outbox)

	watchedEntry, hasWatched := entries["watched"]
	progressEntry, hasProgress := entries["progress"]
	ratingEntry, hasRating := entries["rating"]

	w := mergeWatchedField(entity, base, remote, watchedEntry, hasWatched, s.Watched)
	p := mergeProgressField(entity, base, remote, progressEntry, hasProgress, s)
	r := mergeRatingField(entity, base, remote, ratingEntry, hasRating, s.Rating)

	// Watched and progress are independent, but a watched=true event at or
	// after the effective progress time clears progress locally and remotely
	// (design §4.1.1 / §6.2). Newer progress (a rewatch) after the watched
	// event is preserved so watched and progress may both be true.
	if w.event && !p.pending && p.finalPct > 0 && w.eventAt >= p.finalTime {
		p.local.ClearProgress = true
		p.local.ProgressPercent = nil
		p.local.ProgressAt = w.eventAt
		p.push = nil
		if clampPercent(remote.Progress) > 0 {
			p.push = &PushOp{Field: "progress", Op: "clear", Value: 0}
		}
		p.baseProgress = 0
	}

	dec := Decision{}
	dec.Local = LocalApply{
		Watched:          w.local.Watched,
		WatchedAt:        w.local.WatchedAt,
		ClearProgress:    p.local.ClearProgress,
		ProgressPercent:  p.local.ProgressPercent,
		ProgressAt:       p.local.ProgressAt,
		Rating:           r.local.Rating,
		RatingAt:         r.local.RatingAt,
		LocalOnlyWatched: nil,
	}
	if w.push != nil {
		dec.Push = append(dec.Push, *w.push)
	}
	if p.push != nil {
		dec.Push = append(dec.Push, *p.push)
	}
	if r.push != nil {
		dec.Push = append(dec.Push, *r.push)
	}
	dec.Conflict = pickConflict(w.conflict, p.conflict, r.conflict)
	var conflicts []Conflict
	for _, c := range []*Conflict{w.conflict, p.conflict, r.conflict} {
		if c != nil {
			conflicts = append(conflicts, *c)
		}
	}
	if len(conflicts) > 0 {
		dec.Conflicts = conflicts
	}
	dec.Baseline = Baseline{
		Watched:   w.baseWatched,
		WatchedAt: w.baseWatchedAt,
		Progress:  p.baseProgress,
		Rating:    r.baseRating,
	}
	return dec
}

func pickConflict(conflicts ...*Conflict) *Conflict {
	for _, c := range conflicts {
		if c != nil && c.Resolution == "pending" {
			return c
		}
	}
	for _, c := range conflicts {
		if c != nil {
			return c
		}
	}
	return nil
}

func normalizeSyncPolicies(s Settings) Settings {
	if !validProgressPolicy(s.Progress) {
		s.Progress = ProgressFarthest
	}
	if !validWatchedPolicy(s.Watched) {
		s.Watched = WatchedWins
	}
	if !validRatingPolicy(s.Rating) {
		s.Rating = RatingLatest
	}
	return s
}

// outboxByField returns at most one entry per sync field for entity. Entries
// belonging to a different entity are ignored; entries with an empty Entity
// are accepted because the caller already scoped the slice to the entity.
func outboxByField(entity string, outbox []scrape.OutboxEntry) map[string]scrape.OutboxEntry {
	out := make(map[string]scrape.OutboxEntry, 3)
	for _, e := range outbox {
		if e.Entity != "" && e.Entity != entity {
			continue
		}
		switch e.Field {
		case "watched", "progress", "rating":
		default:
			continue
		}
		prev, exists := out[e.Field]
		if !exists || e.ChangedAt >= prev.ChangedAt {
			out[e.Field] = e
		}
	}
	return out
}

func clampPercent(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func clampRating(v int) int {
	if v < 0 {
		return 0
	}
	if v > 10 {
		return 10
	}
	return v
}

func ratingFromFloat(v float64) int {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return clampRating(int(math.Round(v)))
}

func formatPercent(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func formatBool(v bool) string {
	return strconv.FormatBool(v)
}

func formatRating(v int) string {
	return strconv.Itoa(v)
}

func boolPtr(v bool) *bool { return &v }

type watchedResult struct {
	local         LocalApply
	push          *PushOp
	conflict      *Conflict
	baseWatched   bool
	baseWatchedAt int64
	// event is true when a resolved watched=true event occurred; eventAt is
	// its timestamp. It is used to clear progress that is no newer than it.
	event   bool
	eventAt int64
}

func mergeWatchedField(entity string, base Baseline, remote RemoteState, e scrape.OutboxEntry, hasLocal bool, policy WatchedPolicy) watchedResult {
	res := watchedResult{baseWatched: base.Watched, baseWatchedAt: base.WatchedAt}

	remoteChanged := remote.Watched != base.Watched ||
		(remote.Watched && base.Watched && base.WatchedAt > 0 && remote.WatchedAt > base.WatchedAt)

	var localVal bool
	if hasLocal {
		switch e.Op {
		case "clear":
			localVal = false
		case "set":
			localVal = true
		default:
			localVal = e.Value != 0
		}
	}

	pushLocal := func(v bool) {
		if v {
			res.push = &PushOp{Field: "watched", Op: "set", Value: 1}
		} else {
			res.push = &PushOp{Field: "watched", Op: "clear", Value: 0}
		}
	}
	applyLocalOutcome := func(v bool, at int64) {
		res.baseWatched = v
		if v {
			res.baseWatchedAt = at
			res.event = true
			res.eventAt = at
		} else {
			res.baseWatchedAt = 0
		}
	}
	applyRemote := func() {
		if remote.Watched {
			res.local.Watched = boolPtr(true)
			res.local.WatchedAt = remote.WatchedAt
			res.baseWatched = true
			res.baseWatchedAt = remote.WatchedAt
			res.event = true
			res.eventAt = remote.WatchedAt
		} else {
			res.local.Watched = boolPtr(false)
			res.local.WatchedAt = 0
			res.baseWatched = false
			res.baseWatchedAt = 0
		}
	}

	switch {
	case hasLocal && !remoteChanged:
		pushLocal(localVal)
		applyLocalOutcome(localVal, e.ChangedAt)
		return res
	case !hasLocal && !remoteChanged:
		return res
	case !hasLocal && remoteChanged:
		applyRemote()
		return res
	}

	// Both sides changed.
	conflict := &Conflict{
		Entity:      entity,
		Field:       "watched",
		LocalValue:  formatBool(localVal),
		RemoteValue: formatBool(remote.Watched),
		LocalAt:     e.ChangedAt,
		RemoteAt:    remote.WatchedAt,
	}
	if policy == WatchedAsk {
		conflict.Resolution = "pending"
		res.conflict = conflict
		return res
	}

	resolution := "auto:" + string(policy)
	conflict.Resolution = resolution
	res.conflict = conflict

	var winnerLocal bool
	switch policy {
	case WatchedWins:
		if localVal == remote.Watched {
			// Both sides agree on the watched flag. Track the newer watched
			// event time; no push is needed because Trakt already agrees.
			if localVal {
				at := e.ChangedAt
				if remote.WatchedAt > at {
					at = remote.WatchedAt
					res.local.Watched = boolPtr(true)
					res.local.WatchedAt = remote.WatchedAt
				}
				res.baseWatched = true
				res.baseWatchedAt = at
				res.event = true
				res.eventAt = at
			} else {
				res.baseWatched = false
				res.baseWatchedAt = 0
			}
			return res
		}
		winnerLocal = localVal // watched=true wins over false
	case WatchedLatest:
		winnerLocal = e.ChangedAt >= remote.WatchedAt
	case WatchedLocal:
		winnerLocal = true
	case WatchedRemote:
		winnerLocal = false
	}

	if winnerLocal {
		pushLocal(localVal)
		applyLocalOutcome(localVal, e.ChangedAt)
	} else {
		applyRemote()
	}
	return res
}

type progressResult struct {
	local        LocalApply
	push         *PushOp
	conflict     *Conflict
	baseProgress float64
	// finalPct and finalTime describe the effective progress after merging;
	// they drive the watched-event interaction in Merge.
	finalPct  float64
	finalTime int64
	pending   bool
}

func mergeProgressField(entity string, base Baseline, remote RemoteState, e scrape.OutboxEntry, hasLocal bool, s Settings) progressResult {
	res := progressResult{baseProgress: base.Progress, finalPct: base.Progress}

	var localPct float64
	localAt := int64(0)
	isClear := false
	isReset := false
	if hasLocal {
		localAt = e.ChangedAt
		switch e.Op {
		case "clear":
			isClear = true
			localPct = 0
		case "reset_progress":
			isReset = true
			localPct = clampPercent(e.Value)
		default:
			localPct = clampPercent(e.Value)
		}
	}

	remotePct := clampPercent(remote.Progress)
	remoteChanged := math.Abs(remotePct-base.Progress) > progressTolerance

	applyRemote := func() {
		if remotePct <= 0 {
			res.local.ClearProgress = true
			res.local.ProgressAt = remote.ProgressAt
			res.baseProgress = 0
			res.finalPct = 0
			res.finalTime = 0
			return
		}
		pct := remotePct
		res.local.ProgressPercent = &pct
		res.local.ProgressAt = remote.ProgressAt
		res.baseProgress = remotePct
		res.finalPct = remotePct
		res.finalTime = remote.ProgressAt
	}
	pushProgress := func(op string, value float64) {
		if op != "clear" {
			target, clear := traktProgressTarget(value)
			if clear {
				// Sub-1% progress cannot be stored by Trakt. If Trakt already
				// has none, just settle at zero; otherwise remove its playback
				// entry so the stale higher position does not linger.
				res.baseProgress = 0
				if remotePct > progressEpsilon {
					res.push = &PushOp{Field: "progress", Op: "clear", Value: 0}
				} else {
					res.push = nil
				}
				return
			}
			res.push = &PushOp{Field: "progress", Op: op, Value: target}
			res.baseProgress = target
			return
		}
		res.push = &PushOp{Field: "progress", Op: "clear", Value: 0}
		res.baseProgress = 0
	}
	// resolveConflict arbitrates a local progress change against the current
	// remote progress per the progress policy. Local wins always pushes Op
	// "set": reset_progress is only pushed by the AllowReset=true override.
	resolveConflict := func(tieLocalOnEqual bool) {
		conflict := &Conflict{
			Entity:      entity,
			Field:       "progress",
			LocalValue:  formatPercent(localPct),
			RemoteValue: formatPercent(remotePct),
			LocalAt:     localAt,
			RemoteAt:    remote.ProgressAt,
		}
		if s.Progress == ProgressAsk {
			conflict.Resolution = "pending"
			res.conflict = conflict
			res.pending = true
			res.baseProgress = base.Progress
			res.finalPct = base.Progress
			res.finalTime = 0
			return
		}
		var winnerLocal bool
		switch s.Progress {
		case ProgressFarthest:
			switch {
			case localPct > remotePct+progressTolerance:
				winnerLocal = true
			case remotePct > localPct+progressTolerance:
				winnerLocal = false
			default:
				if tieLocalOnEqual {
					winnerLocal = true
				} else {
					winnerLocal = localAt >= remote.ProgressAt
				}
			}
		case ProgressLatest:
			winnerLocal = localAt >= remote.ProgressAt
		case ProgressLocal:
			winnerLocal = true
		case ProgressRemote:
			winnerLocal = false
		}
		conflict.Resolution = "auto:" + string(s.Progress)
		res.conflict = conflict
		if winnerLocal {
			pushProgress("set", localPct)
			res.finalPct = localPct
			res.finalTime = localAt
		} else {
			applyRemote()
		}
	}

	if hasLocal && !isClear && isReset && !s.AllowReset {
		// With reset disabled, reset_progress is a normal local change that
		// intends to lower the remote progress. Arbitrate it against the
		// current remote progress even when remote == baseline (the normal
		// changed/unchanged classification would skip the conflict), and
		// never push Op reset_progress. Per ruling, farthest treats equal
		// percentages as a local win here.
		resolveConflict(true)
		return res
	}

	switch {
	case hasLocal && isClear:
		// Explicit "clear progress / remove from continue watching".
		res.local.ClearProgress = true
		res.local.ProgressAt = localAt
		res.finalPct = 0
		res.finalTime = 0
		if s.AllowReset {
			pushProgress("clear", 0)
			return res
		}
		if remotePct > 0 {
			// Clear locally only; Trakt keeps its progress. Record the
			// divergence and keep the remote value as baseline so the next
			// round does not re-apply it over the local clear.
			res.baseProgress = remotePct
			res.conflict = &Conflict{
				Entity:      entity,
				Field:       "progress",
				LocalValue:  "0",
				RemoteValue: formatPercent(remotePct),
				LocalAt:     localAt,
				RemoteAt:    remote.ProgressAt,
				Resolution:  "auto:remote",
			}
			return res
		}
		res.baseProgress = 0
		return res

	case hasLocal && !remoteChanged:
		if !isReset {
			if d := math.Abs(localPct - base.Progress); d > progressEpsilon && d <= progressTolerance {
				// The local value is the same position within rounding; settle
				// the outbox without sending a redundant write.
				res.baseProgress = base.Progress
				return res
			}
		}
		op := "set"
		if isReset {
			op = "reset_progress" // isReset here implies AllowReset is true
		}
		pushProgress(op, localPct)
		res.finalPct = localPct
		res.finalTime = localAt
		return res

	case !hasLocal && remoteChanged:
		applyRemote()
		return res

	case !hasLocal && !remoteChanged:
		if base.Progress > 0 {
			res.finalTime = remote.ProgressAt
		}
		return res
	}

	// Both sides changed; local entry is a set or reset_progress.
	if d := math.Abs(localPct - remotePct); d > progressEpsilon && d <= progressTolerance {
		// Both sides point at the same position within rounding: adopt the
		// remote value silently instead of recording a meaningless conflict.
		applyRemote()
		return res
	}
	if isReset && s.AllowReset {
		// Explicit "play from start" may lower the remote progress; this is
		// a user override rather than a policy conflict.
		pushProgress("reset_progress", localPct)
		res.finalPct = localPct
		res.finalTime = localAt
		return res
	}
	resolveConflict(false)
	return res
}

type ratingResult struct {
	local      LocalApply
	push       *PushOp
	conflict   *Conflict
	baseRating int
}

func mergeRatingField(entity string, base Baseline, remote RemoteState, e scrape.OutboxEntry, hasLocal bool, policy RatingPolicy) ratingResult {
	res := ratingResult{baseRating: base.Rating}

	localRating := 0
	localClear := false
	localAt := int64(0)
	if hasLocal {
		localAt = e.ChangedAt
		if e.Op == "clear" {
			localClear = true
		} else {
			localRating = ratingFromFloat(e.Value)
			localClear = localRating == 0
		}
	}

	remoteRating := clampRating(remote.Rating)
	remoteChanged := remoteRating != base.Rating

	pushLocal := func() {
		if localClear || localRating == 0 {
			res.push = &PushOp{Field: "rating", Op: "clear", Value: 0}
		} else {
			res.push = &PushOp{Field: "rating", Op: "set", Value: float64(localRating)}
		}
	}
	applyRemote := func() {
		r := remoteRating
		res.local.Rating = &r
		res.local.RatingAt = remote.RatedAt
		res.baseRating = remoteRating
	}

	switch {
	case hasLocal && !remoteChanged:
		pushLocal()
		res.baseRating = localRating
		return res
	case !hasLocal && !remoteChanged:
		return res
	case !hasLocal && remoteChanged:
		applyRemote()
		return res
	}

	conflict := &Conflict{
		Entity:      entity,
		Field:       "rating",
		LocalValue:  formatRating(localRating),
		RemoteValue: formatRating(remoteRating),
		LocalAt:     localAt,
		RemoteAt:    remote.RatedAt,
	}
	if policy == RatingAsk {
		conflict.Resolution = "pending"
		res.conflict = conflict
		res.baseRating = base.Rating
		return res
	}

	var winnerLocal bool
	switch policy {
	case RatingLatest:
		winnerLocal = localAt >= remote.RatedAt
	case RatingLocal:
		winnerLocal = true
	case RatingRemote:
		winnerLocal = false
	}
	conflict.Resolution = "auto:" + string(policy)
	res.conflict = conflict

	if winnerLocal {
		pushLocal()
		res.baseRating = localRating
	} else {
		applyRemote()
	}
	return res
}
