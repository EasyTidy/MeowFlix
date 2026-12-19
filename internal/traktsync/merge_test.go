package traktsync

import (
	"reflect"
	"testing"

	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func bPtr(v bool) *bool       { return &v }
func fPtr(v float64) *float64 { return &v }
func iPtr(v int) *int         { return &v }
func pb(field, op string, v float64) PushOp {
	return PushOp{Field: field, Op: op, Value: v}
}

const testEntity = "movie:1"

func ob(field, op string, value float64, at int64) scrape.OutboxEntry {
	return scrape.OutboxEntry{Entity: testEntity, Field: field, Op: op, Value: value, ChangedAt: at}
}

func checkPush(t *testing.T, got, want []PushOp) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("Push = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Push[%d] = %+v, want %+v (all: %+v)", i, got[i], want[i], got)
		}
	}
}

func checkDecision(t *testing.T, got, want Decision) {
	t.Helper()
	if !reflect.DeepEqual(got.Local, want.Local) {
		t.Fatalf("Local = %+v, want %+v", got.Local, want.Local)
	}
	checkPush(t, got.Push, want.Push)
	if !reflect.DeepEqual(got.Conflict, want.Conflict) {
		t.Fatalf("Conflict = %+v, want %+v", got.Conflict, want.Conflict)
	}
	wantConflicts := want.Conflicts
	if wantConflicts == nil && want.Conflict != nil {
		wantConflicts = []Conflict{*want.Conflict}
	}
	if !reflect.DeepEqual(got.Conflicts, wantConflicts) {
		t.Fatalf("Conflicts = %+v, want %+v", got.Conflicts, wantConflicts)
	}
	if got.Baseline != want.Baseline {
		t.Fatalf("Baseline = %+v, want %+v", got.Baseline, want.Baseline)
	}
}

func TestMergeOnlyOneSideChanges(t *testing.T) {
	def := DefaultSettings()
	tests := []struct {
		name   string
		entity string
		base   Baseline
		remote RemoteState
		outbox []scrape.OutboxEntry
		want   Decision
	}{
		{
			name:   "local watched set only pushes",
			entity: testEntity,
			base:   Baseline{},
			remote: RemoteState{},
			outbox: []scrape.OutboxEntry{ob("watched", "set", 1, 100)},
			want: Decision{
				Push:     []PushOp{pb("watched", "set", 1)},
				Baseline: Baseline{Watched: true, WatchedAt: 100},
			},
		},
		{
			name:   "local progress set only pushes",
			entity: testEntity,
			base:   Baseline{Progress: 10},
			remote: RemoteState{Progress: 10, ProgressAt: 50},
			outbox: []scrape.OutboxEntry{ob("progress", "set", 20, 100)},
			want: Decision{
				Push:     []PushOp{pb("progress", "set", 20)},
				Baseline: Baseline{Progress: 20},
			},
		},
		{
			name:   "local rating set only pushes",
			entity: testEntity,
			base:   Baseline{},
			remote: RemoteState{},
			outbox: []scrape.OutboxEntry{ob("rating", "set", 8, 100)},
			want: Decision{
				Push:     []PushOp{pb("rating", "set", 8)},
				Baseline: Baseline{Rating: 8},
			},
		},
		{
			name:   "remote watched only applies locally",
			entity: testEntity,
			base:   Baseline{},
			remote: RemoteState{Watched: true, WatchedAt: 200},
			want: Decision{
				Local:    LocalApply{Watched: bPtr(true), WatchedAt: 200},
				Baseline: Baseline{Watched: true, WatchedAt: 200},
			},
		},
		{
			name:   "remote progress only applies locally",
			entity: testEntity,
			base:   Baseline{},
			remote: RemoteState{Progress: 40, ProgressAt: 200},
			want: Decision{
				Local:    LocalApply{ProgressPercent: fPtr(40), ProgressAt: 200},
				Baseline: Baseline{Progress: 40},
			},
		},
		{
			name:   "remote rating only applies locally",
			entity: testEntity,
			base:   Baseline{},
			remote: RemoteState{Rating: 7, RatedAt: 200},
			want: Decision{
				Local:    LocalApply{Rating: iPtr(7), RatingAt: 200},
				Baseline: Baseline{Rating: 7},
			},
		},
		{
			name:   "remote progress clear applies locally",
			entity: testEntity,
			base:   Baseline{Progress: 40},
			remote: RemoteState{Progress: 0, ProgressAt: 300},
			want: Decision{
				Local:    LocalApply{ClearProgress: true, ProgressAt: 300},
				Baseline: Baseline{Progress: 0},
			},
		},
		{
			name:   "remote rating clear applies locally",
			entity: testEntity,
			base:   Baseline{Rating: 7},
			remote: RemoteState{Rating: 0, RatedAt: 300},
			want: Decision{
				Local:    LocalApply{Rating: iPtr(0), RatingAt: 300},
				Baseline: Baseline{Rating: 0},
			},
		},
		{
			name:   "remote watched clear applies locally",
			entity: testEntity,
			base:   Baseline{Watched: true, WatchedAt: 100},
			remote: RemoteState{Watched: false},
			want: Decision{
				Local:    LocalApply{Watched: bPtr(false)},
				Baseline: Baseline{Watched: false},
			},
		},
		{
			name:   "no changes mean no operations",
			entity: testEntity,
			base:   Baseline{Watched: true, WatchedAt: 100, Progress: 30, Rating: 8},
			remote: RemoteState{Watched: true, WatchedAt: 100, Progress: 30, ProgressAt: 90, Rating: 8, RatedAt: 80},
			want: Decision{
				Baseline: Baseline{Watched: true, WatchedAt: 100, Progress: 30, Rating: 8},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Merge(tt.entity, tt.base, tt.remote, tt.outbox, def)
			checkDecision(t, got, tt.want)
		})
	}
}

func TestMergeProgressFarthestBothOrders(t *testing.T) {
	const t1, t2 = int64(100), int64(200)
	base := Baseline{Progress: 0}
	local5AtT1 := []scrape.OutboxEntry{ob("progress", "set", 5, t1)}
	local5AtT2 := []scrape.OutboxEntry{ob("progress", "set", 5, t2)}
	remote10AtT2 := RemoteState{Progress: 10, ProgressAt: t2}
	remote10AtT1 := RemoteState{Progress: 10, ProgressAt: t1}

	tests := []struct {
		name      string
		remote    RemoteState
		outbox    []scrape.OutboxEntry
		policy    ProgressPolicy
		wantLocal LocalApply
		wantPush  []PushOp
		wantConf  *Conflict
		wantBase  float64
	}{
		{
			name:      "A farthest local 5 old vs remote 10 new applies remote",
			remote:    remote10AtT2,
			outbox:    local5AtT1,
			policy:    ProgressFarthest,
			wantLocal: LocalApply{ProgressPercent: fPtr(10), ProgressAt: t2},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "5", RemoteValue: "10",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:farthest",
			},
			wantBase: 10,
		},
		{
			name:      "B farthest local 5 new vs remote 10 old still applies remote",
			remote:    remote10AtT1,
			outbox:    local5AtT2,
			policy:    ProgressFarthest,
			wantLocal: LocalApply{ProgressPercent: fPtr(10), ProgressAt: t1},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "5", RemoteValue: "10",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:farthest",
			},
			wantBase: 10,
		},
		{
			name:      "A latest local older loses to remote",
			remote:    remote10AtT2,
			outbox:    local5AtT1,
			policy:    ProgressLatest,
			wantLocal: LocalApply{ProgressPercent: fPtr(10), ProgressAt: t2},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "5", RemoteValue: "10",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:latest",
			},
			wantBase: 10,
		},
		{
			name:     "B latest local newer pushes 5",
			remote:   remote10AtT1,
			outbox:   local5AtT2,
			policy:   ProgressLatest,
			wantPush: []PushOp{pb("progress", "set", 5)},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "5", RemoteValue: "10",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:latest",
			},
			wantBase: 5,
		},
		{
			name:     "A local policy pushes local 5",
			remote:   remote10AtT2,
			outbox:   local5AtT1,
			policy:   ProgressLocal,
			wantPush: []PushOp{pb("progress", "set", 5)},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "5", RemoteValue: "10",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:local",
			},
			wantBase: 5,
		},
		{
			name:      "B remote policy applies remote 10",
			remote:    remote10AtT1,
			outbox:    local5AtT2,
			policy:    ProgressRemote,
			wantLocal: LocalApply{ProgressPercent: fPtr(10), ProgressAt: t1},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "5", RemoteValue: "10",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:remote",
			},
			wantBase: 10,
		},
		{
			name:   "A ask suspends field",
			remote: remote10AtT2,
			outbox: local5AtT1,
			policy: ProgressAsk,
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "5", RemoteValue: "10",
				LocalAt: t1, RemoteAt: t2, Resolution: "pending",
			},
			wantBase: 0,
		},
		{
			name:      "tie percent remote newer wins farthest",
			remote:    RemoteState{Progress: 10, ProgressAt: t2},
			outbox:    []scrape.OutboxEntry{ob("progress", "set", 10, t1)},
			policy:    ProgressFarthest,
			wantLocal: LocalApply{ProgressPercent: fPtr(10), ProgressAt: t2},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "10", RemoteValue: "10",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:farthest",
			},
			wantBase: 10,
		},
		{
			name:     "tie percent local newer wins farthest",
			remote:   RemoteState{Progress: 10, ProgressAt: t1},
			outbox:   []scrape.OutboxEntry{ob("progress", "set", 10, t2)},
			policy:   ProgressFarthest,
			wantPush: []PushOp{pb("progress", "set", 10)},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "10", RemoteValue: "10",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:farthest",
			},
			wantBase: 10,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := DefaultSettings()
			s.Progress = tt.policy
			got := Merge(testEntity, base, tt.remote, tt.outbox, s)
			want := Decision{
				Local:    tt.wantLocal,
				Push:     tt.wantPush,
				Conflict: tt.wantConf,
				Baseline: Baseline{Progress: tt.wantBase},
			}
			checkDecision(t, got, want)
		})
	}
}

func TestMergeSubOnePercentProgress(t *testing.T) {
	tests := []struct {
		name       string
		base       Baseline
		remote     RemoteState
		outbox     scrape.OutboxEntry
		policy     ProgressPolicy
		allowReset bool
		want       Decision
	}{
		{
			name:   "sub-1% local progress with no remote progress is not pushed",
			outbox: ob("progress", "set", 0.5, 100),
			want:   Decision{Baseline: Baseline{Progress: 0}},
		},
		{
			name:   "sub-1% local progress clears a higher remote playback",
			base:   Baseline{Progress: 40},
			remote: RemoteState{Progress: 40, ProgressAt: 50},
			outbox: ob("progress", "set", 0.5, 100),
			want: Decision{
				Push:     []PushOp{pb("progress", "clear", 0)},
				Baseline: Baseline{Progress: 0},
			},
		},
		{
			name:       "sub-1% reset with allow reset clears remote playback",
			base:       Baseline{Progress: 40},
			remote:     RemoteState{Progress: 40, ProgressAt: 50},
			outbox:     ob("progress", "reset_progress", 0.5, 100),
			allowReset: true,
			want: Decision{
				Push:     []PushOp{pb("progress", "clear", 0)},
				Baseline: Baseline{Progress: 0},
			},
		},
		{
			name:   "1% local progress is pushed normally",
			outbox: ob("progress", "set", 1, 100),
			want: Decision{
				Push:     []PushOp{pb("progress", "set", 1)},
				Baseline: Baseline{Progress: 1},
			},
		},
		{
			name:   "local policy choosing sub-1% clears higher remote progress",
			base:   Baseline{Progress: 10},
			remote: RemoteState{Progress: 40, ProgressAt: 200},
			outbox: ob("progress", "set", 0.5, 300),
			policy: ProgressLocal,
			want: Decision{
				Push: []PushOp{pb("progress", "clear", 0)},
				Conflict: &Conflict{
					Entity: testEntity, Field: "progress",
					LocalValue: "0.5", RemoteValue: "40",
					LocalAt: 300, RemoteAt: 200, Resolution: "auto:local",
				},
				Baseline: Baseline{Progress: 0},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := DefaultSettings()
			if tt.policy != "" {
				s.Progress = tt.policy
			}
			s.AllowReset = tt.allowReset
			got := Merge(testEntity, tt.base, tt.remote, []scrape.OutboxEntry{tt.outbox}, s)
			checkDecision(t, got, tt.want)
		})
	}
}

func TestMergeProgressRoundingTolerance(t *testing.T) {
	const t1, t2 = int64(100), int64(200)
	const localPct = 1.1004766654295788
	const remotePct = 1.10048

	t.Run("both sides changed within rounding adopts remote without conflict", func(t *testing.T) {
		got := Merge(testEntity, Baseline{}, RemoteState{Progress: remotePct, ProgressAt: t2},
			[]scrape.OutboxEntry{ob("progress", "set", localPct, t1)}, DefaultSettings())
		want := Decision{
			Local:    LocalApply{ProgressPercent: fPtr(remotePct), ProgressAt: t2},
			Baseline: Baseline{Progress: remotePct},
		}
		checkDecision(t, got, want)
	})

	t.Run("local change within rounding of baseline settles without writing", func(t *testing.T) {
		got := Merge(testEntity, Baseline{Progress: remotePct},
			RemoteState{Progress: remotePct, ProgressAt: t2},
			[]scrape.OutboxEntry{ob("progress", "set", localPct, t1)}, DefaultSettings())
		want := Decision{Baseline: Baseline{Progress: remotePct}}
		checkDecision(t, got, want)
	})

	t.Run("remote rounding change within tolerance is not applied", func(t *testing.T) {
		got := Merge(testEntity, Baseline{Progress: localPct},
			RemoteState{Progress: remotePct, ProgressAt: t2}, nil, DefaultSettings())
		want := Decision{Baseline: Baseline{Progress: localPct}}
		checkDecision(t, got, want)
	})
}

func TestMergeProgressResetAllowed(t *testing.T) {
	const t1, t2 = int64(100), int64(200)
	base := Baseline{Progress: 0}
	remote := RemoteState{Progress: 60, ProgressAt: t2}

	tests := []struct {
		name       string
		outbox     *scrape.OutboxEntry
		remote     RemoteState
		base       Baseline
		policy     ProgressPolicy
		allowReset bool
		wantLocal  LocalApply
		wantPush   []PushOp
		wantConf   *Conflict
		wantBase   float64
	}{
		{
			name:       "reset allowed overrides higher remote",
			outbox:     &scrape.OutboxEntry{Entity: testEntity, Field: "progress", Op: "reset_progress", Value: 5, ChangedAt: t1},
			remote:     remote,
			base:       base,
			policy:     ProgressFarthest,
			allowReset: true,
			wantPush:   []PushOp{pb("progress", "reset_progress", 5)},
			wantBase:   5,
		},
		{
			name:       "reset disallowed falls back to farthest and remote wins even when local is newer",
			outbox:     &scrape.OutboxEntry{Entity: testEntity, Field: "progress", Op: "reset_progress", Value: 5, ChangedAt: t2},
			remote:     RemoteState{Progress: 60, ProgressAt: t1},
			base:       base,
			policy:     ProgressFarthest,
			allowReset: false,
			wantLocal:  LocalApply{ProgressPercent: fPtr(60), ProgressAt: t1},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "5", RemoteValue: "60",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:farthest",
			},
			wantBase: 60,
		},
		{
			name:       "reset allowed on unchanged remote still pushes reset",
			outbox:     &scrape.OutboxEntry{Entity: testEntity, Field: "progress", Op: "reset_progress", Value: 5, ChangedAt: t2},
			remote:     RemoteState{Progress: 60, ProgressAt: t1},
			base:       Baseline{Progress: 60},
			policy:     ProgressFarthest,
			allowReset: true,
			wantPush:   []PushOp{pb("progress", "reset_progress", 5)},
			wantBase:   5,
		},
		{
			name:       "reset disallowed follows latest when local newer",
			outbox:     &scrape.OutboxEntry{Entity: testEntity, Field: "progress", Op: "reset_progress", Value: 5, ChangedAt: t2},
			remote:     RemoteState{Progress: 60, ProgressAt: t1},
			base:       base,
			policy:     ProgressLatest,
			allowReset: false,
			wantPush:   []PushOp{pb("progress", "set", 5)},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "5", RemoteValue: "60",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:latest",
			},
			wantBase: 5,
		},
		{
			name:       "reset disallowed single side farthest remote wins",
			outbox:     &scrape.OutboxEntry{Entity: testEntity, Field: "progress", Op: "reset_progress", Value: 5, ChangedAt: t2},
			remote:     RemoteState{Progress: 60, ProgressAt: t1},
			base:       Baseline{Progress: 60},
			policy:     ProgressFarthest,
			allowReset: false,
			wantLocal:  LocalApply{ProgressPercent: fPtr(60), ProgressAt: t1},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "5", RemoteValue: "60",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:farthest",
			},
			wantBase: 60,
		},
		{
			name:       "reset disallowed single side farthest equal percent local wins",
			outbox:     &scrape.OutboxEntry{Entity: testEntity, Field: "progress", Op: "reset_progress", Value: 60, ChangedAt: t2},
			remote:     RemoteState{Progress: 60, ProgressAt: t1},
			base:       base,
			policy:     ProgressFarthest,
			allowReset: false,
			wantPush:   []PushOp{pb("progress", "set", 60)},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "60", RemoteValue: "60",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:farthest",
			},
			wantBase: 60,
		},
		{
			name:       "reset disallowed single side local policy pushes set",
			outbox:     &scrape.OutboxEntry{Entity: testEntity, Field: "progress", Op: "reset_progress", Value: 5, ChangedAt: t2},
			remote:     RemoteState{Progress: 60, ProgressAt: t1},
			base:       Baseline{Progress: 60},
			policy:     ProgressLocal,
			allowReset: false,
			wantPush:   []PushOp{pb("progress", "set", 5)},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "5", RemoteValue: "60",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:local",
			},
			wantBase: 5,
		},
		{
			name:       "reset disallowed single side ask suspends",
			outbox:     &scrape.OutboxEntry{Entity: testEntity, Field: "progress", Op: "reset_progress", Value: 5, ChangedAt: t2},
			remote:     RemoteState{Progress: 60, ProgressAt: t1},
			base:       Baseline{Progress: 60},
			policy:     ProgressAsk,
			allowReset: false,
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "5", RemoteValue: "60",
				LocalAt: t2, RemoteAt: t1, Resolution: "pending",
			},
			wantBase: 60,
		},
		{
			name:       "reset disallowed single side higher local still pushes set",
			outbox:     &scrape.OutboxEntry{Entity: testEntity, Field: "progress", Op: "reset_progress", Value: 80, ChangedAt: t2},
			remote:     RemoteState{Progress: 60, ProgressAt: t1},
			base:       Baseline{Progress: 60},
			policy:     ProgressFarthest,
			allowReset: false,
			wantPush:   []PushOp{pb("progress", "set", 80)},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "80", RemoteValue: "60",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:farthest",
			},
			wantBase: 80,
		},
		{
			name:       "reset disallowed ask suspends",
			outbox:     &scrape.OutboxEntry{Entity: testEntity, Field: "progress", Op: "reset_progress", Value: 5, ChangedAt: t1},
			remote:     remote,
			base:       base,
			policy:     ProgressAsk,
			allowReset: false,
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "5", RemoteValue: "60",
				LocalAt: t1, RemoteAt: t2, Resolution: "pending",
			},
			wantBase: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := DefaultSettings()
			s.Progress = tt.policy
			s.AllowReset = tt.allowReset
			var outbox []scrape.OutboxEntry
			if tt.outbox != nil {
				outbox = []scrape.OutboxEntry{*tt.outbox}
			}
			got := Merge(testEntity, tt.base, tt.remote, outbox, s)
			want := Decision{
				Local:    tt.wantLocal,
				Push:     tt.wantPush,
				Conflict: tt.wantConf,
				Baseline: Baseline{Progress: tt.wantBase},
			}
			checkDecision(t, got, want)
		})
	}
}

func TestMergeProgressClear(t *testing.T) {
	const t1, t2 = int64(100), int64(200)
	clearEntry := []scrape.OutboxEntry{ob("progress", "clear", 0, t1)}

	tests := []struct {
		name       string
		base       Baseline
		remote     RemoteState
		outbox     []scrape.OutboxEntry
		allowReset bool
		wantLocal  LocalApply
		wantPush   []PushOp
		wantConf   *Conflict
		wantBase   float64
	}{
		{
			name:       "clear allowed clears local and pushes clear",
			base:       Baseline{Progress: 0},
			remote:     RemoteState{Progress: 60, ProgressAt: t2},
			outbox:     clearEntry,
			allowReset: true,
			wantLocal:  LocalApply{ClearProgress: true, ProgressAt: t1},
			wantPush:   []PushOp{pb("progress", "clear", 0)},
			wantBase:   0,
		},
		{
			name:       "clear allowed with unchanged remote still pushes clear",
			base:       Baseline{Progress: 60},
			remote:     RemoteState{Progress: 60, ProgressAt: t2},
			outbox:     []scrape.OutboxEntry{ob("progress", "clear", 0, t2)},
			allowReset: true,
			wantLocal:  LocalApply{ClearProgress: true, ProgressAt: t2},
			wantPush:   []PushOp{pb("progress", "clear", 0)},
			wantBase:   0,
		},
		{
			name:       "clear disallowed only clears local and records conflict",
			base:       Baseline{Progress: 0},
			remote:     RemoteState{Progress: 60, ProgressAt: t2},
			outbox:     clearEntry,
			allowReset: false,
			wantLocal:  LocalApply{ClearProgress: true, ProgressAt: t1},
			wantConf: &Conflict{
				Entity: testEntity, Field: "progress",
				LocalValue: "0", RemoteValue: "60",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:remote",
			},
			wantBase: 60,
		},
		{
			name:       "clear disallowed with remote already empty has no conflict",
			base:       Baseline{Progress: 0},
			remote:     RemoteState{Progress: 0},
			outbox:     clearEntry,
			allowReset: false,
			wantLocal:  LocalApply{ClearProgress: true, ProgressAt: t1},
			wantBase:   0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := DefaultSettings()
			s.AllowReset = tt.allowReset
			got := Merge(testEntity, tt.base, tt.remote, tt.outbox, s)
			want := Decision{
				Local:    tt.wantLocal,
				Push:     tt.wantPush,
				Conflict: tt.wantConf,
				Baseline: Baseline{Progress: tt.wantBase},
			}
			checkDecision(t, got, want)
		})
	}
}

func TestMergeWatchedPolicies(t *testing.T) {
	const t0, t1, t2 = int64(100), int64(150), int64(200)

	tests := []struct {
		name      string
		base      Baseline
		remote    RemoteState
		outbox    []scrape.OutboxEntry
		policy    WatchedPolicy
		wantLocal LocalApply
		wantPush  []PushOp
		wantConf  *Conflict
		wantBase  Baseline
	}{
		{
			name:      "watched_wins keeps remote watched over local clear",
			base:      Baseline{Watched: true, WatchedAt: t0},
			remote:    RemoteState{Watched: true, WatchedAt: t2},
			outbox:    []scrape.OutboxEntry{ob("watched", "clear", 0, t1)},
			policy:    WatchedWins,
			wantLocal: LocalApply{Watched: bPtr(true), WatchedAt: t2},
			wantConf: &Conflict{
				Entity: testEntity, Field: "watched",
				LocalValue: "false", RemoteValue: "true",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:watched_wins",
			},
			wantBase: Baseline{Watched: true, WatchedAt: t2},
		},
		{
			name:     "watched_wins local set beats remote unwatch",
			base:     Baseline{Watched: true, WatchedAt: t0},
			remote:   RemoteState{Watched: false, WatchedAt: t2},
			outbox:   []scrape.OutboxEntry{ob("watched", "set", 1, t1)},
			policy:   WatchedWins,
			wantPush: []PushOp{pb("watched", "set", 1)},
			wantConf: &Conflict{
				Entity: testEntity, Field: "watched",
				LocalValue: "true", RemoteValue: "false",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:watched_wins",
			},
			wantBase: Baseline{Watched: true, WatchedAt: t1},
		},
		{
			name:     "latest local clear newer pushes remove",
			base:     Baseline{Watched: true, WatchedAt: t0},
			remote:   RemoteState{Watched: true, WatchedAt: t1},
			outbox:   []scrape.OutboxEntry{ob("watched", "clear", 0, t2)},
			policy:   WatchedLatest,
			wantPush: []PushOp{pb("watched", "clear", 0)},
			wantConf: &Conflict{
				Entity: testEntity, Field: "watched",
				LocalValue: "false", RemoteValue: "true",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:latest",
			},
			wantBase: Baseline{Watched: false},
		},
		{
			name:      "latest remote watched newer applies remote",
			base:      Baseline{Watched: true, WatchedAt: t0},
			remote:    RemoteState{Watched: true, WatchedAt: t2},
			outbox:    []scrape.OutboxEntry{ob("watched", "clear", 0, t1)},
			policy:    WatchedLatest,
			wantLocal: LocalApply{Watched: bPtr(true), WatchedAt: t2},
			wantConf: &Conflict{
				Entity: testEntity, Field: "watched",
				LocalValue: "false", RemoteValue: "true",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:latest",
			},
			wantBase: Baseline{Watched: true, WatchedAt: t2},
		},
		{
			name:     "local policy pushes local clear",
			base:     Baseline{Watched: true, WatchedAt: t0},
			remote:   RemoteState{Watched: true, WatchedAt: t2},
			outbox:   []scrape.OutboxEntry{ob("watched", "clear", 0, t1)},
			policy:   WatchedLocal,
			wantPush: []PushOp{pb("watched", "clear", 0)},
			wantConf: &Conflict{
				Entity: testEntity, Field: "watched",
				LocalValue: "false", RemoteValue: "true",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:local",
			},
			wantBase: Baseline{Watched: false},
		},
		{
			name:      "remote policy applies remote watched",
			base:      Baseline{Watched: true, WatchedAt: t0},
			remote:    RemoteState{Watched: true, WatchedAt: t2},
			outbox:    []scrape.OutboxEntry{ob("watched", "clear", 0, t1)},
			policy:    WatchedRemote,
			wantLocal: LocalApply{Watched: bPtr(true), WatchedAt: t2},
			wantConf: &Conflict{
				Entity: testEntity, Field: "watched",
				LocalValue: "false", RemoteValue: "true",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:remote",
			},
			wantBase: Baseline{Watched: true, WatchedAt: t2},
		},
		{
			name:   "ask suspends watched conflict",
			base:   Baseline{Watched: true, WatchedAt: t0},
			remote: RemoteState{Watched: true, WatchedAt: t2},
			outbox: []scrape.OutboxEntry{ob("watched", "clear", 0, t1)},
			policy: WatchedAsk,
			wantConf: &Conflict{
				Entity: testEntity, Field: "watched",
				LocalValue: "false", RemoteValue: "true",
				LocalAt: t1, RemoteAt: t2, Resolution: "pending",
			},
			wantBase: Baseline{Watched: true, WatchedAt: t0},
		},
		{
			name:     "single side local clear pushes remove",
			base:     Baseline{Watched: true, WatchedAt: t0},
			remote:   RemoteState{Watched: true, WatchedAt: t0},
			outbox:   []scrape.OutboxEntry{ob("watched", "clear", 0, t2)},
			policy:   WatchedWins,
			wantPush: []PushOp{pb("watched", "clear", 0)},
			wantBase: Baseline{Watched: false},
		},
		{
			name:      "single side remote watched applies local",
			base:      Baseline{},
			remote:    RemoteState{Watched: true, WatchedAt: t2},
			policy:    WatchedWins,
			wantLocal: LocalApply{Watched: bPtr(true), WatchedAt: t2},
			wantBase:  Baseline{Watched: true, WatchedAt: t2},
		},
		{
			name:   "watched_wins both watched keeps newer local timestamp without push",
			base:   Baseline{},
			remote: RemoteState{Watched: true, WatchedAt: t1},
			outbox: []scrape.OutboxEntry{ob("watched", "set", 1, t2)},
			policy: WatchedWins,
			wantConf: &Conflict{
				Entity: testEntity, Field: "watched",
				LocalValue: "true", RemoteValue: "true",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:watched_wins",
			},
			wantBase: Baseline{Watched: true, WatchedAt: t2},
		},
		{
			name:      "watched_wins both watched applies newer remote timestamp",
			base:      Baseline{},
			remote:    RemoteState{Watched: true, WatchedAt: t2},
			outbox:    []scrape.OutboxEntry{ob("watched", "set", 1, t1)},
			policy:    WatchedWins,
			wantLocal: LocalApply{Watched: bPtr(true), WatchedAt: t2},
			wantConf: &Conflict{
				Entity: testEntity, Field: "watched",
				LocalValue: "true", RemoteValue: "true",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:watched_wins",
			},
			wantBase: Baseline{Watched: true, WatchedAt: t2},
		},
		{
			name:   "watched_wins both unwatched agrees without operations",
			base:   Baseline{Watched: true, WatchedAt: t0},
			remote: RemoteState{Watched: false, WatchedAt: t2},
			outbox: []scrape.OutboxEntry{ob("watched", "clear", 0, t1)},
			policy: WatchedWins,
			wantConf: &Conflict{
				Entity: testEntity, Field: "watched",
				LocalValue: "false", RemoteValue: "false",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:watched_wins",
			},
			wantBase: Baseline{Watched: false},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := DefaultSettings()
			s.Watched = tt.policy
			got := Merge(testEntity, tt.base, tt.remote, tt.outbox, s)
			want := Decision{
				Local:    tt.wantLocal,
				Push:     tt.wantPush,
				Conflict: tt.wantConf,
				Baseline: tt.wantBase,
			}
			checkDecision(t, got, want)
		})
	}
}

func TestMergeKeepsWatchedAndNewerRewatchProgress(t *testing.T) {
	tests := []struct {
		name   string
		base   Baseline
		remote RemoteState
		outbox []scrape.OutboxEntry
		want   Decision
	}{
		{
			name:   "newer local rewatch progress keeps watched and pushes progress",
			base:   Baseline{Watched: true, WatchedAt: 100},
			remote: RemoteState{Watched: true, WatchedAt: 150},
			outbox: []scrape.OutboxEntry{ob("progress", "set", 10, 200)},
			want: Decision{
				Local:    LocalApply{Watched: bPtr(true), WatchedAt: 150},
				Push:     []PushOp{pb("progress", "set", 10)},
				Baseline: Baseline{Watched: true, WatchedAt: 150, Progress: 10},
			},
		},
		{
			name:   "watched and progress coexist when watched is unchanged",
			base:   Baseline{Watched: true, WatchedAt: 100, Progress: 0},
			remote: RemoteState{Watched: true, WatchedAt: 100, Progress: 0},
			outbox: []scrape.OutboxEntry{ob("progress", "set", 10, 150)},
			want: Decision{
				Push:     []PushOp{pb("progress", "set", 10)},
				Baseline: Baseline{Watched: true, WatchedAt: 100, Progress: 10},
			},
		},
		{
			name:   "local watched event at or after progress time clears progress",
			base:   Baseline{Progress: 10},
			remote: RemoteState{Progress: 10, ProgressAt: 100},
			outbox: []scrape.OutboxEntry{ob("watched", "set", 1, 200)},
			want: Decision{
				Local:    LocalApply{ClearProgress: true, ProgressAt: 200},
				Push:     []PushOp{pb("watched", "set", 1), pb("progress", "clear", 0)},
				Baseline: Baseline{Watched: true, WatchedAt: 200, Progress: 0},
			},
		},
		{
			name:   "local watched and newer local progress keep progress",
			base:   Baseline{},
			remote: RemoteState{},
			outbox: []scrape.OutboxEntry{
				ob("watched", "set", 1, 100),
				ob("progress", "set", 10, 150),
			},
			want: Decision{
				Push:     []PushOp{pb("watched", "set", 1), pb("progress", "set", 10)},
				Baseline: Baseline{Watched: true, WatchedAt: 100, Progress: 10},
			},
		},
		{
			name:   "local watched event drops older local progress push and clears remote",
			base:   Baseline{Progress: 50},
			remote: RemoteState{Progress: 50, ProgressAt: 50},
			outbox: []scrape.OutboxEntry{
				ob("watched", "set", 1, 100),
				ob("progress", "set", 60, 60),
			},
			want: Decision{
				Local:    LocalApply{ClearProgress: true, ProgressAt: 100},
				Push:     []PushOp{pb("watched", "set", 1), pb("progress", "clear", 0)},
				Baseline: Baseline{Watched: true, WatchedAt: 100, Progress: 0},
			},
		},
		{
			name:   "remote watched event clears older local progress",
			base:   Baseline{},
			remote: RemoteState{Watched: true, WatchedAt: 200},
			outbox: []scrape.OutboxEntry{ob("progress", "set", 10, 100)},
			want: Decision{
				Local:    LocalApply{Watched: bPtr(true), WatchedAt: 200, ClearProgress: true, ProgressAt: 200},
				Baseline: Baseline{Watched: true, WatchedAt: 200},
			},
		},
		{
			name:   "remote watched event clears remote progress too",
			base:   Baseline{Progress: 10},
			remote: RemoteState{Watched: true, WatchedAt: 200, Progress: 10, ProgressAt: 100},
			outbox: nil,
			want: Decision{
				Local:    LocalApply{Watched: bPtr(true), WatchedAt: 200, ClearProgress: true, ProgressAt: 200},
				Push:     []PushOp{pb("progress", "clear", 0)},
				Baseline: Baseline{Watched: true, WatchedAt: 200},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Merge(testEntity, tt.base, tt.remote, tt.outbox, DefaultSettings())
			checkDecision(t, got, tt.want)
		})
	}
}

func TestMergeRatingPolicies(t *testing.T) {
	const t1, t2 = int64(100), int64(200)

	tests := []struct {
		name      string
		base      Baseline
		remote    RemoteState
		outbox    []scrape.OutboxEntry
		policy    RatingPolicy
		wantLocal LocalApply
		wantPush  []PushOp
		wantConf  *Conflict
		wantBase  int
	}{
		{
			name:      "latest remote newer applies remote",
			base:      Baseline{},
			remote:    RemoteState{Rating: 6, RatedAt: t2},
			outbox:    []scrape.OutboxEntry{ob("rating", "set", 8, t1)},
			policy:    RatingLatest,
			wantLocal: LocalApply{Rating: iPtr(6), RatingAt: t2},
			wantConf: &Conflict{
				Entity: testEntity, Field: "rating",
				LocalValue: "8", RemoteValue: "6",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:latest",
			},
			wantBase: 6,
		},
		{
			name:     "latest local newer pushes local",
			base:     Baseline{},
			remote:   RemoteState{Rating: 6, RatedAt: t1},
			outbox:   []scrape.OutboxEntry{ob("rating", "set", 8, t2)},
			policy:   RatingLatest,
			wantPush: []PushOp{pb("rating", "set", 8)},
			wantConf: &Conflict{
				Entity: testEntity, Field: "rating",
				LocalValue: "8", RemoteValue: "6",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:latest",
			},
			wantBase: 8,
		},
		{
			name:     "local policy pushes local",
			base:     Baseline{},
			remote:   RemoteState{Rating: 6, RatedAt: t2},
			outbox:   []scrape.OutboxEntry{ob("rating", "set", 8, t1)},
			policy:   RatingLocal,
			wantPush: []PushOp{pb("rating", "set", 8)},
			wantConf: &Conflict{
				Entity: testEntity, Field: "rating",
				LocalValue: "8", RemoteValue: "6",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:local",
			},
			wantBase: 8,
		},
		{
			name:      "remote policy applies remote",
			base:      Baseline{},
			remote:    RemoteState{Rating: 6, RatedAt: t1},
			outbox:    []scrape.OutboxEntry{ob("rating", "set", 8, t2)},
			policy:    RatingRemote,
			wantLocal: LocalApply{Rating: iPtr(6), RatingAt: t1},
			wantConf: &Conflict{
				Entity: testEntity, Field: "rating",
				LocalValue: "8", RemoteValue: "6",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:remote",
			},
			wantBase: 6,
		},
		{
			name:   "ask suspends rating conflict",
			base:   Baseline{},
			remote: RemoteState{Rating: 6, RatedAt: t1},
			outbox: []scrape.OutboxEntry{ob("rating", "set", 8, t2)},
			policy: RatingAsk,
			wantConf: &Conflict{
				Entity: testEntity, Field: "rating",
				LocalValue: "8", RemoteValue: "6",
				LocalAt: t2, RemoteAt: t1, Resolution: "pending",
			},
			wantBase: 0,
		},
		{
			name:     "latest local cancel newer pushes clear",
			base:     Baseline{Rating: 8},
			remote:   RemoteState{Rating: 6, RatedAt: t1},
			outbox:   []scrape.OutboxEntry{ob("rating", "clear", 0, t2)},
			policy:   RatingLatest,
			wantPush: []PushOp{pb("rating", "clear", 0)},
			wantConf: &Conflict{
				Entity: testEntity, Field: "rating",
				LocalValue: "0", RemoteValue: "6",
				LocalAt: t2, RemoteAt: t1, Resolution: "auto:latest",
			},
			wantBase: 0,
		},
		{
			name:      "latest remote rating newer beats local cancel",
			base:      Baseline{Rating: 8},
			remote:    RemoteState{Rating: 6, RatedAt: t2},
			outbox:    []scrape.OutboxEntry{ob("rating", "clear", 0, t1)},
			policy:    RatingLatest,
			wantLocal: LocalApply{Rating: iPtr(6), RatingAt: t2},
			wantConf: &Conflict{
				Entity: testEntity, Field: "rating",
				LocalValue: "0", RemoteValue: "6",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:latest",
			},
			wantBase: 6,
		},
		{
			name:      "latest remote cancel newer clears local rating",
			base:      Baseline{Rating: 8},
			remote:    RemoteState{Rating: 0, RatedAt: t2},
			outbox:    []scrape.OutboxEntry{ob("rating", "set", 7, t1)},
			policy:    RatingLatest,
			wantLocal: LocalApply{Rating: iPtr(0), RatingAt: t2},
			wantConf: &Conflict{
				Entity: testEntity, Field: "rating",
				LocalValue: "7", RemoteValue: "0",
				LocalAt: t1, RemoteAt: t2, Resolution: "auto:latest",
			},
			wantBase: 0,
		},
		{
			name:     "local-only rating clear pushes clear",
			base:     Baseline{Rating: 6},
			remote:   RemoteState{Rating: 6, RatedAt: t1},
			outbox:   []scrape.OutboxEntry{ob("rating", "clear", 0, t2)},
			policy:   RatingLatest,
			wantPush: []PushOp{pb("rating", "clear", 0)},
			wantBase: 0,
		},
		{
			name:      "remote-only rating clear applies locally",
			base:      Baseline{Rating: 6},
			remote:    RemoteState{Rating: 0, RatedAt: t2},
			policy:    RatingLatest,
			wantLocal: LocalApply{Rating: iPtr(0), RatingAt: t2},
			wantBase:  0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := DefaultSettings()
			s.Rating = tt.policy
			got := Merge(testEntity, tt.base, tt.remote, tt.outbox, s)
			want := Decision{
				Local:    tt.wantLocal,
				Push:     tt.wantPush,
				Conflict: tt.wantConf,
				Baseline: Baseline{Rating: tt.wantBase},
			}
			checkDecision(t, got, want)
		})
	}
}

func TestMergeIgnoresOtherEntityOutbox(t *testing.T) {
	outbox := []scrape.OutboxEntry{
		{Entity: "movie:2", Field: "watched", Op: "set", Value: 1, ChangedAt: 100},
	}
	got := Merge(testEntity, Baseline{}, RemoteState{}, outbox, DefaultSettings())
	want := Decision{Baseline: Baseline{}}
	checkDecision(t, got, want)
}

func TestMergeConflictsListsEveryField(t *testing.T) {
	s := DefaultSettings()
	s.Progress = ProgressAsk
	s.Rating = RatingAsk
	outbox := []scrape.OutboxEntry{
		{Entity: testEntity, Field: "progress", Op: "set", Value: 20, ChangedAt: 100},
		{Entity: testEntity, Field: "rating", Op: "set", Value: 8, ChangedAt: 110},
	}
	remote := RemoteState{Progress: 40, ProgressAt: 200, Rating: 9, RatedAt: 210}
	dec := Merge(testEntity, Baseline{}, remote, outbox, s)
	if dec.Conflict == nil || dec.Conflict.Field != "progress" || dec.Conflict.Resolution != "pending" {
		t.Fatalf("Conflict = %+v, want pending progress", dec.Conflict)
	}
	if len(dec.Conflicts) != 2 {
		t.Fatalf("Conflicts = %+v, want 2", dec.Conflicts)
	}
	if dec.Conflicts[0].Field != "progress" || dec.Conflicts[0].Resolution != "pending" ||
		dec.Conflicts[1].Field != "rating" || dec.Conflicts[1].Resolution != "pending" {
		t.Fatalf("Conflicts = %+v, want pending progress then pending rating", dec.Conflicts)
	}
	if len(dec.Push) != 0 {
		t.Fatalf("Push = %+v, want none", dec.Push)
	}
	if dec.Local != (LocalApply{}) {
		t.Fatalf("Local = %+v, want zero", dec.Local)
	}
	if dec.Baseline != (Baseline{}) {
		t.Fatalf("Baseline = %+v, want zero", dec.Baseline)
	}
}
