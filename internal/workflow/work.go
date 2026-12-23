package workflow

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/selfesteem/dev-flow/internal/i18n"
)

// WorkStatus is the status of a work unit (an implementation unit split
// into stages).
type WorkStatus string

const (
	WorkPlanned   WorkStatus = "planned"   // plan approved only
	WorkActive    WorkStatus = "active"    // implementation in progress
	WorkDone      WorkStatus = "done"      // last stage passed
	WorkAbandoned WorkStatus = "abandoned" // terminated by the user
)

// StageStatus is the status of a work stage.
type StageStatus string

const (
	StagePending StageStatus = "pending"
	StageDone    StageStatus = "done"
	StageSkipped StageStatus = "skipped" // stage finished outside the tool (manual completion)
)

// WorkStage is one stage of a work unit.
type WorkStage struct {
	Index       int         `json:"index"`
	Title       string      `json:"title"`
	Summary     string      `json:"summary"`
	Status      StageStatus `json:"status"`
	Plan        string      `json:"plan,omitempty"`
	Result      string      `json:"result,omitempty"`
	CompletedAt string      `json:"completedAt,omitempty"`
}

// Work is the work.json model of a work folder.
type Work struct {
	Version     int    `json:"version"`
	ID          string `json:"id"`
	Title       string `json:"title"`
	CreatedAt   string `json:"createdAt"`
	Origin      string `json:"origin"` // build | plan | attach
	Requirement string `json:"requirement"`
	SourcePlan  string `json:"sourcePlan,omitempty"`
	// SourcePlanOrigin is the original path of an attached plan (grounds
	// PLAN.md being a copy).
	SourcePlanOrigin string      `json:"sourcePlanOrigin,omitempty"`
	Status           WorkStatus  `json:"status"`
	Stages           []WorkStage `json:"stages"`
	// InterruptedAt is the time (RFC3339) the work was aborted while waiting
	// on a stage-1 retry — recorded for audit only; the resumable-work
	// verdict (agent.ResumableTempWork) works without this field (legacy
	// compatibility).
	InterruptedAt string `json:"interruptedAt,omitempty"`
}

// WorkRef is the current work reference held by the session and Engine.
type WorkRef struct {
	Dir              string `json:"dir"`
	Stage            int    `json:"stage"`
	StageRequirement string `json:"stageRequirement,omitempty"`
	Extra            string `json:"extra,omitempty"`
}

// maxStageSummaryRunes is the per-stage cap for the previous-stage
// summaries embedded in the Architect prompt.
const maxStageSummaryRunes = 1500

// stripFence unwraps markdown code fences around a body (a small duplicate
// to avoid depending on the agent package).
func stripFence(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	if nl := strings.Index(s, "\n"); nl >= 0 {
		s = s[nl+1:]
	} else {
		return ""
	}
	s = strings.TrimSpace(s)
	return strings.TrimSpace(strings.TrimSuffix(s, "```"))
}

// ParseNextStages loosely interprets next_stages from the plan body.
// Returned Index values start at 2 and are consecutive; items without a
// title are dropped with a warning. A JSON parse failure yields one
// warning and nil.
func ParseNextStages(planJSON string) (stages []WorkStage, warnings []string) {
	var doc struct {
		NextStages []json.RawMessage `json:"next_stages"`
	}
	if err := json.Unmarshal([]byte(stripFence(planJSON)), &doc); err != nil {
		return nil, []string{i18n.T("work.parseWarnJsonFail", err.Error())}
	}
	idx := 2
	for i, raw := range doc.NextStages {
		title, summary := parseStageItem(raw)
		if title == "" {
			warnings = append(warnings, i18n.T("work.parseWarnNoTitle", i))
			continue
		}
		stages = append(stages, WorkStage{Index: idx, Title: title, Summary: summary, Status: StagePending})
		idx++
	}
	return stages, warnings
}

func parseStageItem(raw json.RawMessage) (title, summary string) {
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return strings.TrimSpace(str), ""
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return "", ""
	}
	str0 := func(key string) string {
		var s string
		if v, ok := obj[key]; ok && json.Unmarshal(v, &s) == nil {
			return strings.TrimSpace(s)
		}
		return ""
	}
	for _, k := range []string{"title", "name", "stage"} {
		if title = str0(k); title != "" {
			break
		}
	}
	if title == "" {
		return "", ""
	}
	for _, k := range []string{"summary", "description"} {
		if summary = str0(k); summary != "" {
			return title, summary
		}
	}
	var tasks []json.RawMessage
	if v, ok := obj["tasks"]; ok && json.Unmarshal(v, &tasks) == nil {
		var parts []string
		for _, t := range tasks {
			if tt, _ := parseStageItem(t); tt != "" {
				parts = append(parts, tt)
			}
		}
		summary = strings.Join(parts, ", ")
	}
	return title, summary
}

// FixStages fixes the stage list only when Stages is empty. Otherwise a
// no-op.
func (w *Work) FixStages(first WorkStage, next []WorkStage) {
	if len(w.Stages) > 0 {
		return
	}
	w.Stages = append([]WorkStage{first}, next...)
}

// CompleteStage marks stage k done and updates the work status. When no
// stage matches k (including an empty stage list), nothing changes.
func (w *Work) CompleteStage(k int, plan, result string, at time.Time) {
	found := false
	for i := range w.Stages {
		if w.Stages[i].Index == k {
			s := &w.Stages[i]
			s.Status = StageDone
			s.Plan = plan
			s.Result = result
			s.CompletedAt = at.Format(time.RFC3339)
			found = true
		}
	}
	if !found {
		return
	}
	if _, ok := w.NextPendingStage(); ok {
		w.Status = WorkActive
	} else {
		w.Status = WorkDone
	}
}

// CompleteManually marks the remaining pending stages skipped when the work
// was finished externally, and returns a new completed Work (pure function
// — the original is untouched). Skipped stages record the manual completion
// time (now) as completedAt (the same format as CompleteStage). Already
// completed stages are kept, and a planned work with an empty stage list
// can also be completed.
func (w Work) CompleteManually(now time.Time) Work {
	out := w
	out.Stages = append([]WorkStage(nil), w.Stages...)
	at := now.Format(time.RFC3339)
	for i := range out.Stages {
		if out.Stages[i].Status == StagePending {
			out.Stages[i].Status = StageSkipped
			out.Stages[i].CompletedAt = at
		}
	}
	out.Status = WorkDone
	return out
}

// NextPendingStage returns the first pending stage.
// done·skipped stages are passed over (an unknown status is not selected
// either — only pending is).
func (w Work) NextPendingStage() (WorkStage, bool) {
	for _, s := range w.Stages {
		if s.Status == StagePending {
			return s, true
		}
	}
	return WorkStage{}, false
}

// Skipped is the number of skipped stages (for the manual-completion
// mark).
func (w Work) Skipped() int {
	n := 0
	for _, s := range w.Stages {
		if s.Status == StageSkipped {
			n++
		}
	}
	return n
}

// Progress is the completed stage count and the total stage count.
func (w Work) Progress() (done, total int) {
	for _, s := range w.Stages {
		if s.Status == StageDone {
			done++
		}
	}
	return done, len(w.Stages)
}

// StageRequirement is the base Requirement wording for a stage (follows
// the prompt language).
func StageRequirement(w Work, s WorkStage) string {
	if CurrentPromptLang() == PromptEn {
		return stageRequirementEn(w, s)
	}
	return fmt.Sprintf("%s — %d단계: %s", w.Title, s.Index, s.Title)
}

// StageRequirementKo is the variant that fixes the ko format
// ("{title} — K단계: {stage}") regardless of language. Knowledge-ingest
// titles and dedup keys (internal/knowledge/ingest.go) must match keys of
// existing stored entries, so the ko format is used even when the prompt
// language is en.
func StageRequirementKo(w Work, s WorkStage) string {
	return fmt.Sprintf("%s — %d단계: %s", w.Title, s.Index, s.Title)
}

func truncateSummary(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

// ArchitectWorkSection is the in-progress work section appended to the
// stage-k Architect prompt. prevSummaries maps completed stage numbers to
// summaries, truncated to 1,500 characters per stage.
func ArchitectWorkSection(w Work, k int, prevSummaries map[int]string) string {
	if CurrentPromptLang() == PromptEn {
		return architectWorkSectionEn(w, k, prevSummaries)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[진행 중 업무 — 전체 %d단계 중 %d단계를 구현하라. 단계 목록은 고정이며 다시 나누지 마라]\n", len(w.Stages), k)
	fmt.Fprintf(&b, "원래 요구사항: %s\n", w.Requirement)
	b.WriteString("단계 목록:\n")
	for _, s := range w.Stages {
		mark := "(이후)"
		switch {
		case s.Status == StageDone:
			mark = "(완료)"
		case s.Index == k:
			mark = "(이번)"
		}
		fmt.Fprintf(&b, "  %d. %s %s", s.Index, mark, s.Title)
		if s.Summary != "" {
			fmt.Fprintf(&b, " — %s", s.Summary)
		}
		b.WriteString("\n")
	}
	var prev strings.Builder
	for _, s := range w.Stages {
		if s.Index >= k {
			break
		}
		if sum := strings.TrimSpace(prevSummaries[s.Index]); sum != "" {
			fmt.Fprintf(&prev, "  - %d단계: %s\n", s.Index, truncateSummary(sum, maxStageSummaryRunes))
		}
	}
	if prev.Len() > 0 {
		b.WriteString("이전 단계 결과:\n")
		b.WriteString(prev.String())
	}
	return b.String()
}
