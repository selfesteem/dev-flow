package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode/utf8"
)

// Stage4 explicit retry policy (brief 3.6). Replaces the three hardcoded
// retry paths with a policy object.

// FailureKind is the failure kind.
type FailureKind int

const (
	FailureNone FailureKind = iota
	FailureVerificationFailed
	FailureProcessCrash
	// FailureTimeout is a per-stage execution timeout (P2-2): an execution
	// the user force-killed or that hit the time limit, where retrying the
	// same stage is valid.
	FailureTimeout
	FailureUserCancel
	FailureConfigError
	// FailureUsageLimit is exceeding an agent usage/request limit
	// (usage_limit.go). No automatic retry; the session is preserved so the
	// same stage can be re-run later.
	FailureUsageLimit
	// FailurePreVerify is a local pre-verification gate failure (P2-1).
	// The Builder is retried immediately without going through the Verifier
	// LLM.
	FailurePreVerify
)

// RetryPolicy is the retry policy. The zero value is corrected by
// Engine.EffectivePolicy to behavior-compatible defaults.
type RetryPolicy struct {
	MaxAttemptsPerStep        int
	IdenticalFailureThreshold int
}

// DefaultRetryPolicy is the default policy, equivalent to the legacy
// MaxRetries.
func DefaultRetryPolicy(maxRetries int) RetryPolicy {
	return RetryPolicy{
		MaxAttemptsPerStep:        maxRetries,
		IdenticalFailureThreshold: 2,
	}
}

// AllowRetry reports whether the failure kind is retryable.
// UserCancel/ConfigError are not — retrying is pointless or against the
// user's intent.
func (p RetryPolicy) AllowRetry(kind FailureKind) bool {
	switch kind {
	case FailureUserCancel, FailureConfigError, FailureUsageLimit:
		return false
	}
	return true
}

// configErrorMarkers identify configuration errors (spawn/command build
// failures) in errLog.
var configErrorMarkers = []string{
	"failed to start command",
	"failed to build command",
	"failed to start PTY",
	"executable file not found",
}

// Classify classifies failure information into a kind. Timeout/UserCancel
// are not auto-detected from output text — execution timeouts and stall
// force-kills are flagged explicitly by mainmodel and then ruled on via
// OnTimeout (P2-2).
func Classify(kind StepKind, exitCode int, passed bool, errLog string) FailureKind {
	if exitCode == 0 {
		if passed {
			return FailureNone
		}
		return FailureVerificationFailed
	}
	if _, ok := DetectUsageLimit(strings.Split(errLog, "\n")); ok {
		return FailureUsageLimit
	}
	for _, m := range configErrorMarkers {
		if strings.Contains(errLog, m) {
			return FailureConfigError
		}
	}
	return FailureProcessCrash
}

// EffectivePolicy returns the zero-corrected policy — an Engine without a
// Policy uses the legacy MaxRetries (behavior compatible) and a threshold
// of 2.
func (e *Engine) EffectivePolicy() RetryPolicy {
	p := e.Policy
	if p.MaxAttemptsPerStep <= 0 {
		p.MaxAttemptsPerStep = e.MaxRetries
	}
	if p.IdenticalFailureThreshold <= 0 {
		p.IdenticalFailureThreshold = 2
	}
	return p
}

// failureFingerprintTail is the number of trailing lines folded into the
// fingerprint hash.
const failureFingerprintTail = 10

// FailureFingerprint hashes the error summary (last N lines, whitespace
// normalized). Used as the fingerprint for repeated-failure detection.
func FailureFingerprint(lines []string) string {
	kept := make([]string, 0, failureFingerprintTail)
	for i := len(lines) - 1; i >= 0 && len(kept) < failureFingerprintTail; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		kept = append([]string{line}, kept...)
	}
	sum := sha256.Sum256([]byte(strings.Join(kept, "\n")))
	return hex.EncodeToString(sum[:8])
}

// RecordFailure tracks consecutive failure fingerprints. A different
// fingerprint resets the consecutive count. Reaching the threshold is the
// "basis" for early abort, not an automatic abort.
func (e *Engine) RecordFailure(fingerprint string) {
	if fingerprint == e.lastFailureFP {
		e.identicalFailures++
		return
	}
	e.lastFailureFP = fingerprint
	e.identicalFailures = 1
}

// IdenticalFailureCount is the current number of consecutive identical
// failures.
func (e *Engine) IdenticalFailureCount() int { return e.identicalFailures }

// EarlyAbortAdvised reports whether the IdenticalFailureThreshold was
// reached (early-abort basis).
func (e *Engine) EarlyAbortAdvised() bool {
	return e.identicalFailures >= e.EffectivePolicy().IdenticalFailureThreshold
}

// StepAttemptsExceeded reports whether the per-step attempt count reached
// MaxAttemptsPerStep. The global retry budget (MaxRetries) takes precedence
// (behavior compatible); this verdict only supplies per-step evidence (not
// an automatic block — same principle as EarlyAbortAdvised).
func (e *Engine) StepAttemptsExceeded(kind StepKind) bool {
	s, ok := e.StepByKind(kind)
	if !ok {
		return false
	}
	return s.Attempts >= e.EffectivePolicy().MaxAttemptsPerStep
}

// truncatedFeedbackMarker is appended when a feedback body is cut at the
// length cap. The full original is preserved in the execution log
// (LastLogPath — the "실행 로그:" line right after the header).
const truncatedFeedbackMarker = "…[피드백 길이 상한 초과 — 원본 전문은 실행 로그 참조]"

// retryFeedback builds the feedback string. When an execution log path
// exists it is attached right after the header (the full-history reference
// path — risk mitigation for behavior_change_2). Without a path the legacy
// format is kept as-is (Stage3 snapshot preserved). The body gets the
// MaxFeedbackBytes cap applied (0/negative = unlimited — legacy behavior).
func (e *Engine) retryFeedback(header string, body string) string {
	fb := header
	if e.LastLogPath != "" {
		fb += execLogLabel() + e.LastLogPath + "\n"
	}
	return fb + e.truncateFeedback(body, e.MaxFeedbackBytes)
}

// truncateFeedback keeps the head of body (the issues·fix_requests of a
// structured verdict come first) when it exceeds limit, cuts at a valid
// UTF-8 boundary, and appends the marker. limit <= 0 or body within the
// cap is returned unchanged.
func (e *Engine) truncateFeedback(body string, limit int) string {
	if limit <= 0 || len(body) <= limit {
		return body
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(body[cut]) {
		cut--
	}
	return body[:cut] + truncatedFeedbackMarkerText()
}

// rebuildRequirement is the heart of behavior_change_2: rebuild instead of
// accumulate — Requirement = BaseRequirement + [이전 시도 요약] + latest
// feedback. The summary section is "" when there is no history, so the
// first retry matches the legacy behavior. BaseRequirement is auto-seeded
// from the current Requirement on the first retry (including the session
// resume path).
func (e *Engine) rebuildRequirement(feedback string) {
	if e.BaseRequirement == "" {
		e.BaseRequirement = e.Requirement
	}
	e.Requirement = e.BaseRequirement + e.attemptSummarySection() + feedback
}
