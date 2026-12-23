package workflow

import (
	"fmt"
	"strings"
)

// Retry attempt history summary — rebuilding (rebuildRequirement) keeps only
// the latest feedback, so issues raised in earlier attempts are preserved
// one line each and fed back in as the [이전 시도 요약] section. This reduces
// oscillation where a problem fixed in one attempt breaks again in the
// next. Verdict issues are truncated by rule, without any LLM call.

// AttemptSummary is the summary of one failed attempt (round-trips through
// the session).
type AttemptSummary struct {
	Attempt int      `json:"attempt"`
	Kind    string   `json:"kind"`
	Issues  []string `json:"issues,omitempty"`
}

// Attempt kinds — values fixed (session serialization).
const (
	AttemptKindVerify    = "verify"    // Verifier verdict failure
	AttemptKindCrash     = "crash"     // Builder/Verifier execution error
	AttemptKindPreVerify = "preverify" // local pre-verify failure (P2-1)
	AttemptKindTimeout   = "timeout"   // stage timeout or user force-kill (P2-2)
)

const (
	maxAttemptHistory    = 5
	maxAttemptIssues     = 3
	maxAttemptIssueRunes = 150

	attemptSummaryHeader = "\n\n[이전 시도 요약 — 아래 문제는 이전 시도에서 지적된 것이다. 이미 해결한 문제가 다시 깨지지 않게 하라]:\n"
)

// pendingVerdictIssues holds structured verdict items used for exactly one
// On* call. It is a pointer to distinguish nil (not set) from an empty
// list (set but no items).
type pendingVerdictIssues struct {
	issues      []string
	fixRequests []string
}

// NoteVerdictIssues passes the JSON verdict issues to use for the next
// failure record. When not called, the last non-empty line of the failure
// output becomes the summary.
func (e *Engine) NoteVerdictIssues(issues, fixRequests []string) {
	e.pendingIssues = &pendingVerdictIssues{issues: issues, fixRequests: fixRequests}
}

// recordAttempt appends this failure to the history (keeping the most
// recent maxAttemptHistory entries). It must be called after the rebuild so
// the summary excludes the latest attempt.
func (e *Engine) recordAttempt(kind, output string) {
	var items []string
	if p := e.pendingIssues; p != nil {
		switch {
		case len(p.issues) > 0:
			items = p.issues
		case len(p.fixRequests) > 0:
			items = p.fixRequests[:1]
		default:
			items = []string{noStructuredIssuesText()}
		}
	} else {
		items = []string{lastNonEmptyLine(output)}
	}
	e.pendingIssues = nil

	if len(items) > maxAttemptIssues {
		items = items[:maxAttemptIssues]
	}
	issues := make([]string, 0, len(items))
	for _, it := range items {
		issues = append(issues, truncateRunes(strings.TrimSpace(it), maxAttemptIssueRunes))
	}
	e.AttemptHistory = append(e.AttemptHistory, AttemptSummary{Attempt: e.RetryCount, Kind: kind, Issues: issues})
	if n := len(e.AttemptHistory); n > maxAttemptHistory {
		e.AttemptHistory = append([]AttemptSummary(nil), e.AttemptHistory[n-maxAttemptHistory:]...)
	}
}

// BuilderRetryInfo is the ruling result needed for the Builder entry
// wording (first implementation / retry).
type BuilderRetryInfo struct {
	Retry   bool   // false = first implementation
	Kind    string // retry reason — the last failure kind (AttemptKind* value)
	Attempt int    // retry number (Engine.RetryCount)
	Max     int    // retry cap (Engine.MaxRetries)
	Extra   bool   // RetryCount > MaxRetries — re-entry via [다시 시도] after budget exhaustion (uncapped extra retries)
}

// BuilderRetryContext rules whether this Builder entry is a first
// implementation or a retry re-entry. A pure display function with no I/O
// or state changes (its input is only Engine state).
//   - An empty AttemptHistory means a first implementation (new work, or
//     nil after resetWorkflow).
//   - Otherwise the last failure's Kind is the retry reason (number =
//     RetryCount, cap = MaxRetries).
//   - Fallback-agent re-runs within the same stage add no history, so the
//     display stays unchanged.
func (e *Engine) BuilderRetryContext() BuilderRetryInfo {
	if len(e.AttemptHistory) == 0 {
		return BuilderRetryInfo{}
	}
	return BuilderRetryInfo{
		Retry:   true,
		Kind:    e.AttemptHistory[len(e.AttemptHistory)-1].Kind,
		Attempt: e.RetryCount,
		Max:     e.MaxRetries,
		Extra:   e.RetryCount > e.MaxRetries,
	}
}

// attemptSummarySection renders the history as a prompt section. Empty
// history yields "" (the prompt stays in its original shape).
func (e *Engine) attemptSummarySection() string {
	if len(e.AttemptHistory) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(attemptSummaryHeaderText())
	for _, a := range e.AttemptHistory {
		fmt.Fprintf(&b, attemptLineFormat(), a.Attempt, attemptKindLabelText(a.Kind), strings.Join(a.Issues, " / "))
	}
	return b.String()
}

func attemptKindLabel(kind string) string {
	switch kind {
	case AttemptKindCrash:
		return "실행 오류"
	case AttemptKindPreVerify:
		return "로컬 검증 실패"
	case AttemptKindTimeout:
		return "실행 시간 초과"
	}
	return "검증 실패"
}

func lastNonEmptyLine(s string) string {
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return emptyAttemptLineText()
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
