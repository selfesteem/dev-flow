package workflow

// KnowledgeRef is a reference to one piece of past knowledge injected into
// this work unit.
type KnowledgeRef struct {
	ID     string   `json:"id"`
	Scope  string   `json:"scope"` // "project" | "global"
	Kind   string   `json:"kind"`
	Title  string   `json:"title"`
	Score  float64  `json:"score"`
	Stages []string `json:"stages"` // "architect" | "builder" | "verifier"
}

// KnowledgeState is the per-work-unit knowledge injection state (persisted
// in the session).
type KnowledgeState struct {
	Refs          []KnowledgeRef `json:"refs,omitempty"`
	Excluded      []string       `json:"excluded,omitempty"`
	SuspectMarked []string       `json:"suspectMarked,omitempty"`
	Failures      []string       `json:"failures,omitempty"`
	Disabled      bool           `json:"disabled,omitempty"`
}

const (
	maxFailures     = 3
	maxFailureRunes = 1500
)

// AddRefs appends references. A duplicate ID is merged by unioning Stages.
func (k *KnowledgeState) AddRefs(refs []KnowledgeRef) {
	for _, r := range refs {
		merged := false
		for i := range k.Refs {
			if k.Refs[i].ID != r.ID {
				continue
			}
			for _, st := range r.Stages {
				if !containsString(k.Refs[i].Stages, st) {
					k.Refs[i].Stages = append(k.Refs[i].Stages, st)
				}
			}
			merged = true
			break
		}
		if !merged {
			r.Stages = append([]string(nil), r.Stages...)
			k.Refs = append(k.Refs, r)
		}
	}
}

// ForStage returns the references to inject at the given stage. The
// architect stage ignores the exclusion list.
func (k KnowledgeState) ForStage(stage string) []KnowledgeRef {
	var out []KnowledgeRef
	for _, r := range k.Refs {
		if !containsString(r.Stages, stage) {
			continue
		}
		if stage != "architect" && containsString(k.Excluded, r.ID) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// ToggleExcluded flips the exclusion state and reports whether it is
// excluded after the toggle.
func (k *KnowledgeState) ToggleExcluded(id string) bool {
	for i, e := range k.Excluded {
		if e == id {
			k.Excluded = append(k.Excluded[:i:i], k.Excluded[i+1:]...)
			return false
		}
	}
	k.Excluded = append(k.Excluded, id)
	return true
}

// RecordFailure keeps up to 3 verification-failure feedbacks (oldest
// dropped), each capped at 1500 runes.
func (k *KnowledgeState) RecordFailure(feedback string) {
	if r := []rune(feedback); len(r) > maxFailureRunes {
		feedback = string(r[:maxFailureRunes])
	}
	k.Failures = append(k.Failures, feedback)
	if len(k.Failures) > maxFailures {
		k.Failures = append([]string(nil), k.Failures[len(k.Failures)-maxFailures:]...)
	}
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// ForPlanner returns the references to inject at the PLAN-mode planning
// stage: architect-targeted entries not on the exclusion list.
func (k KnowledgeState) ForPlanner() []KnowledgeRef {
	var out []KnowledgeRef
	for _, r := range k.Refs {
		if containsString(r.Stages, "architect") && !containsString(k.Excluded, r.ID) {
			out = append(out, r)
		}
	}
	return out
}
