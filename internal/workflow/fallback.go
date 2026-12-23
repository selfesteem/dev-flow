package workflow

// Fallback-agent switching state.
//
// Each role (architect/planner/builder/verifier) keeps two candidate
// indices (0 = the original configuration, k = fallbacks[k-1]):
//   - Sticky: the position switched to because of a usage limit (429) —
//     kept until the work unit ends, persisted in the session
//   - Current: the position used for this stage's execution — realigned
//     to Sticky whenever a stage starts
//
// Server congestion (503) moves only Current, so the next stage tries
// again from the Sticky position (usually the original configuration).
// This keeps transient congestion from hardening the whole work unit onto
// a fallback model.

// TakeoverIndex marks a role handed to the Planner's agent by the user's choice
// (the takeover button of a usage-limit pause). It is not a position in
// fallbacks, so editing that list never changes what it means.
const TakeoverIndex = -1

// FallbackReason is the switch reason (the "reason" value of the event
// payload).
type FallbackReason string

const (
	FallbackUsage    FallbackReason = "usage"
	FallbackCapacity FallbackReason = "capacity"
)

// AgentFallback is the per-role fallback switching state. Usable directly
// in its zero value.
type AgentFallback struct {
	Sticky  map[string]int
	Current map[string]int
}

// Index is the candidate index for this execution of the role.
func (f *AgentFallback) Index(role string) int {
	return f.Current[role]
}

// BeginStage realigns Current to Sticky when a new stage starts.
func (f *AgentFallback) BeginStage(role string) {
	f.set(&f.Current, role, f.Sticky[role])
}

// Advance moves to the next candidate. count is the number of candidates
// including the original configuration (config.AgentConfig.CandidateCount).
// When no candidate is left, the state is unchanged and ok=false is
// returned. On a usage limit, Sticky moves to the same position too.
func (f *AgentFallback) Advance(role string, reason FallbackReason, count int) (int, bool) {
	if f.Current[role] == TakeoverIndex {
		return 0, false // chosen after the candidates were used up
	}
	next := f.Current[role] + 1
	if next >= count {
		return 0, false
	}
	f.set(&f.Current, role, next)
	if reason == FallbackUsage {
		f.set(&f.Sticky, role, next)
	}
	return next, true
}

// TakeOver hands the role to the Planner's agent until the work unit ends.
func (f *AgentFallback) TakeOver(role string) {
	f.set(&f.Current, role, TakeoverIndex)
	f.set(&f.Sticky, role, TakeoverIndex)
}

// ResetRole returns the role to the original configuration.
func (f *AgentFallback) ResetRole(role string) {
	delete(f.Sticky, role)
	delete(f.Current, role)
}

// Reset returns every role to the original configuration (work unit end).
func (f *AgentFallback) Reset() {
	f.Sticky = nil
	f.Current = nil
}

// Snapshot is the Sticky copy for session persistence. It contains only
// non-zero values and is nil when empty (paired with omitempty so session
// files that never used fallbacks stay unchanged).
func (f AgentFallback) Snapshot() map[string]int {
	var out map[string]int
	for role, i := range f.Sticky {
		if i == 0 {
			continue
		}
		if out == nil {
			out = map[string]int{}
		}
		out[role] = i
	}
	return out
}

// RestoreAgentFallback restores the Sticky positions saved in the session.
// counts holds the per-role candidate counts of the current configuration;
// out-of-range indices (configuration changed) are dropped. TakeoverIndex does
// not depend on the counts and is kept.
func RestoreAgentFallback(saved map[string]int, counts map[string]int) AgentFallback {
	var f AgentFallback
	for role, i := range saved {
		if i != TakeoverIndex && (i <= 0 || i >= counts[role]) {
			continue
		}
		f.set(&f.Sticky, role, i)
		f.set(&f.Current, role, i)
	}
	return f
}

func (f *AgentFallback) set(m *map[string]int, role string, v int) {
	if v == 0 {
		delete(*m, role)
		return
	}
	if *m == nil {
		*m = map[string]int{}
	}
	(*m)[role] = v
}
