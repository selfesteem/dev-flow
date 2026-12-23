package workflow

import "strings"

// Usage (usage/rate limit) exceeded handling.
//
// A usage limit is an external quota problem, not a code or plan defect, so
// retrying immediately would just repeat the same error. Therefore the
// retry budget is not consumed, no feedback is appended to the Requirement,
// and the failed "stage" is preserved in the session as the re-run target
// so work resumes (same run or next run) once the quota recovers.

// usageLimitTail is the number of tail lines inspected. Only the last N
// lines are checked to reduce false positives from "rate limit" strings
// inside agent output bodies (code and the like).
const usageLimitTail = 20

// usageLimitMarkers are the detection phrases, compared in lowercase
// (shared by Claude/OpenCode/provider APIs).
var usageLimitMarkers = []string{
	"usage limit",    // "Claude AI usage limit reached|<epoch>"
	"limit reached",  // "5-hour limit reached ∙ resets 3pm"
	"hit your limit", // "You've hit your limit · resets ..."
	// claude 2.1.x embeds the limit kind ("You've hit your
	// session/weekly/monthly spend limit", "You've reached your Fable
	// limit", "You've hit your team's shared budget"). claude uses this
	// phrasing only for limit notices, so match on the prefix.
	"you've hit your",
	"you've reached your",
	"rate_limit_error",    // Anthropic API error type
	"rate limit exceeded", //
	"rate limit reached",  //
	"too many requests",   // HTTP 429
	"insufficient_quota",  // OpenAI family
	"exceeded your current quota",
	"quota exceeded",
	"resource_exhausted", // Gemini family (status string)
	// Space-separated phrasing from Gemini/Google API notices — a distinct
	// form from the underscore status.
	"resource has been exhausted",
}

// containsBare429 reports whether "429" appears delimited by non-alphanumeric
// boundaries (e.g. "API Error: 429", "(429)"). Plain numbers and identifiers
// such as "1429", "4291", "L429" are excluded to avoid false positives.
// Covers HTTP 429 notices that come as a bare number with no other marker
// phrase.
func containsBare429(s string) bool {
	for i := 0; i+3 <= len(s); i++ {
		if s[i:i+3] != "429" {
			continue
		}
		if i > 0 && isAlnumByte(s[i-1]) {
			continue
		}
		if i+3 < len(s) && isAlnumByte(s[i+3]) {
			continue
		}
		return true
	}
	return false
}

func isAlnumByte(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// DetectUsageLimit scans the output tail for a usage-limit phrase and
// returns the matching line.
func DetectUsageLimit(lines []string) (string, bool) {
	return detectUsageLimit(lines, true)
}

// DetectUsageLimitPhrase is like DetectUsageLimit but does not match a
// contextless bare "429". Used for the fallback-agent switching verdict
// that swaps agents without user confirmation — prevents a wrong switch
// (which would stick until the end of the work) triggered by test output
// like "expected 429".
func DetectUsageLimitPhrase(lines []string) (string, bool) {
	return detectUsageLimit(lines, false)
}

func detectUsageLimit(lines []string, bare429 bool) (string, bool) {
	start := len(lines) - usageLimitTail
	if start < 0 {
		start = 0
	}
	for i := len(lines) - 1; i >= start; i-- {
		// Treat the curly apostrophe (’) as the straight one ("You’ve hit
		// your ...").
		lower := strings.ReplaceAll(strings.ToLower(lines[i]), "’", "'")
		for _, m := range usageLimitMarkers {
			if strings.Contains(lower, m) {
				return strings.TrimSpace(lines[i]), true
			}
		}
		if bare429 && containsBare429(lines[i]) {
			return strings.TrimSpace(lines[i]), true
		}
	}
	return "", false
}

// PendingDecision prefixes. The format is "{kind}:{stage}".
const (
	PendingRetry      = "retry" // retry budget exhausted — [다시 시도] extends the budget
	PendingUsageLimit = "usage" // usage limit — [다시 시도] re-runs the same stage without a budget change
	PendingCrash      = "crash" // Architect/Planner abnormal exit — [다시 시도] re-runs the same stage without a budget change
	// PendingRollback waits for the [작업 롤백]/[변경 유지] choice after a
	// work abort (P1-2). It has no stage, so it is not in the
	// "{kind}:{stage}" format; it is stored in the session so the choice
	// UI is restored after a restart.
	PendingRollback = "rollback"
)

// ParsePendingDecision splits a PendingDecision string into (kind, stage).
// Unknown formats return ("", "").
func ParsePendingDecision(s string) (kind string, stage string) {
	if s == PendingRollback {
		return PendingRollback, ""
	}
	k, st, ok := strings.Cut(s, ":")
	if !ok || st == "" {
		return "", ""
	}
	switch k {
	case PendingRetry, PendingUsageLimit, PendingCrash:
		return k, st
	}
	return "", ""
}

// OnUsageLimit rules on a stage execution that failed due to a usage limit.
// Budget, Requirement, and Stage are left unchanged; only the re-run
// pending state is recorded.
func (e *Engine) OnUsageLimit(stage string) {
	e.PendingDecision = PendingUsageLimit + ":" + stage
}

// capacityMarkers are server-congestion (temporary capacity shortage)
// phrases, compared in lowercase. A bare "503"/"http 503" is common in web
// project verification and test logs and risks false positives, so only
// phrases that appear in provider error phrasing are used.
var capacityMarkers = []string{
	"no capacity available",  // agy: "No capacity available for model … on the server"
	"unavailable (code 503)", // agy/gRPC status string
	"overloaded_error",       // Anthropic API congestion error type
}

// DetectCapacityError scans the output tail (usageLimitTail lines) for a
// server-congestion phrase and returns the matching line. When both a usage
// limit and congestion are present, the caller prioritizes the limit.
func DetectCapacityError(lines []string) (string, bool) {
	start := len(lines) - usageLimitTail
	if start < 0 {
		start = 0
	}
	for i := len(lines) - 1; i >= start; i-- {
		lower := strings.ToLower(lines[i])
		for _, m := range capacityMarkers {
			if strings.Contains(lower, m) {
				return strings.TrimSpace(lines[i]), true
			}
		}
	}
	return "", false
}
