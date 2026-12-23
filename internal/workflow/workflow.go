// Package workflow holds the pure domain logic of the dev-flow pipeline.
// It has no file I/O, process execution, or TUI dependencies — only
// transition rules, retry policy, and feedback string generation
// (Stage3 responsibility split).
package workflow

import (
	"strings"

	"github.com/selfesteem/dev-flow/internal/git"
	"github.com/selfesteem/dev-flow/internal/model"
)

// Stage reuses model.Stage (avoids duplicating the schema).
type Stage = model.Stage

// Engine is the single source of truth for pipeline state. On* methods
// update Stage/RetryCount/Requirement and return a Decision — the UI layer
// (mainmodel) only publishes messages, logs, and notifications based on the
// Decision.
type Engine struct {
	Stage         Stage
	RetryCount    int
	MaxRetries    int
	Requirement   string
	Filename      string
	GitAutoCommit bool

	// Mode and Attached are per-work-unit state (BUILD/PLAN mode, attached
	// plan).
	Mode     Mode
	Attached *AttachedPlan
	// Fallback is the per-role fallback-agent switching state (per work
	// unit; only Sticky is persisted to the session).
	Fallback AgentFallback
	// Work is the reference to the in-progress work folder (doc 29). nil
	// means the legacy flat-plan flow.
	Work *WorkRef

	// Stage4 history model (Task/Step/Execution) — serialized as session v2.
	Tasks      []Task
	Steps      []Step
	Executions []Execution

	// Stage4 retry policy (retry.go) — the zero value is corrected by
	// EffectivePolicy.
	Policy RetryPolicy
	// BaseRequirement is the rebuild origin for feedback with no
	// accumulation (auto-seeded on the first retry).
	BaseRequirement string
	// LastLogPath is the log file path of the previous execution (set by
	// mainmodel when the execution finishes).
	LastLogPath string
	// MaxFeedbackBytes is the byte cap for retry feedback bodies (design
	// A2 of issue 27). 0/negative = unlimited — backward compatibility for
	// paths where the config is not injected (session recovery, embedder).
	MaxFeedbackBytes int
	// AttemptHistory holds summaries of failed attempts (latest 5, the
	// [이전 시도 요약] section of the retry prompt — attempt_history.go).
	// Round-trips through the session.
	AttemptHistory []AttemptSummary
	// pendingIssues is the JSON verdict issues to record with the next
	// failure (NoteVerdictIssues).
	pendingIssues *pendingVerdictIssues

	// Knowledge is the past-knowledge state injected into this work unit
	// (round-trips through the session).
	Knowledge KnowledgeState

	// Identical-failure fingerprint tracking (early-abort basis) — managed
	// by RecordFailure.
	lastFailureFP     string
	identicalFailures int

	// PendingDecision is the wait-for-user-choice state on retry budget
	// exhaustion. Format "retry:{stage}" (Pre-flight Ruling 4) — stored in
	// the session so the choice UI is restored after a restart.
	PendingDecision string

	// Checkpoint is the work checkpoint taken before the Builder starts
	// (P1-2). It grounds the [작업 롤백] offer on interruption and is
	// stored in the session so it stays valid after a restart.
	Checkpoint *git.Checkpoint
}

// Decision is the verdict of an On* method. mainmodel uses it only to
// publish PhaseStartMsg / show retry feedback / handle abort.
type Decision struct {
	Next     Stage
	Retry    bool
	Feedback string // rebuilt feedback string (for display)
	Abort    bool
	// PolicyRejected marks an abort caused by a retry-policy rejection
	// (UserCancel/ConfigError) — distinct from budget exhaustion, and the
	// UI offers no retry choice for it.
	PolicyRejected bool
}

// CanTransit is the allowed transition table (the real behavior baseline
// fixed in Stage1).
func CanTransit(from, to Stage) bool {
	switch from {
	case model.StageConfigWizard:
		return to == model.StageIdle
	case model.StageIdle:
		switch to {
		case model.StageArchitect, model.StageIdle, model.StageBuilder, model.StageHITL, model.StageVerifier:
			return true // Builder/HITL/Verifier resume the session (new execution)
		}
		return false
	case model.StageArchitect:
		return to == model.StageHITL
	case model.StageHITL:
		return to == model.StageBuilder || to == model.StageIdle
	case model.StageBuilder:
		return to == model.StageVerifier || to == model.StageArchitect // normal exit / crash retry
	case model.StageVerifier:
		switch to {
		case model.StageBuilder, model.StageConfirmCommit, model.StageIdle:
			return true
		}
		return false
	case model.StageConfirmCommit:
		return to == model.StageConfirmPush || to == model.StageIdle
	case model.StageConfirmPush:
		return to == model.StageIdle
	}
	return false
}

// retryBudget consumes the retry budget and reports whether it remains.
// Legacy behavior: RetryCount++, retry while RetryCount <= MaxRetries.
func (e *Engine) retryBudget() (retry bool) {
	e.RetryCount++
	return e.RetryCount <= e.MaxRetries
}

// OnArchitectDone rules on an Architect exit. exit 0 → HITL. exit≠0 (crash)
// is handled by the caller via OnArchitectCrash, so no transition happens
// here.
func (e *Engine) OnArchitectDone(exitCode int) Decision {
	if exitCode == 0 {
		e.Stage = model.StageHITL
		return Decision{Next: model.StageHITL}
	}
	return Decision{Next: e.Stage}
}

// OnArchitectCrash rules on an abnormal Architect/Planner exit (exit≠0,
// excluding usage limits). A crash log cannot serve as plan-prompt feedback
// and the cause is usually environmental (auth, network, CLI install), so
// no automatic retry happens — budget/Requirement/Stage are left untouched
// and a wait-for-user-choice (crash:architect) is recorded. Configuration
// errors such as spawn failure (ConfigError) would fail the same way again,
// so they abort immediately (PolicyRejected).
func (e *Engine) OnArchitectCrash(errLog string) Decision {
	fk := Classify(StepArchitect, -1, false, errLog)
	if !e.EffectivePolicy().AllowRetry(fk) {
		return Decision{Next: e.Stage, Abort: true, PolicyRejected: true}
	}
	e.PendingDecision = PendingCrash + ":architect"
	return Decision{Next: e.Stage, Abort: true}
}

// OnArchitectPlanInvalid rules on Architect output that failed the minimal
// plan schema (Stage5). The failure kind counts as VerificationFailed
// semantics (retry allowed) and consumes the budget; on exhaustion it goes
// to HITL (manual-fix guidance) instead of aborting.
func (e *Engine) OnArchitectPlanInvalid(reason string) Decision {
	if retry := e.retryBudget(); retry {
		feedback := e.retryFeedback(planSchemaErrRetryHeader(e.RetryCount, e.MaxRetries), reason)
		e.rebuildRequirement(feedback)
		e.RecordFailure(FailureFingerprint(strings.Split(reason, "\n")))
		e.Stage = model.StageArchitect
		return Decision{Next: model.StageArchitect, Retry: true, Feedback: feedback}
	}
	// Budget exhausted — the caller already preserved the raw output; guide
	// the user to the manual-fix path.
	e.Stage = model.StageHITL
	return Decision{Next: model.StageHITL}
}

// OnVerifierDone rules on a Verifier exit.
//   - exit 0 + passed: GitAutoCommit=true → ConfirmCommit, false → Idle
//   - exit 0 + !passed: verification-failure retry (feedback
//     "[검증 버그 리포트]")
//   - exit≠0 (crash): Builder retry (feedback "[검증 실패 피드백]")
//   - budget exhausted: Abort
//
// output is the VerifierOutput combined string when exit==0, and the error
// log when exit≠0.
func (e *Engine) OnVerifierDone(exitCode int, passed bool, output string) Decision {
	if exitCode == 0 && passed {
		if e.GitAutoCommit {
			e.Stage = model.StageConfirmCommit
			return Decision{Next: model.StageConfirmCommit}
		}
		e.Stage = model.StageIdle
		return Decision{Next: model.StageIdle}
	}

	// Explicit retry policy (Stage4): policy-rejected kinds (UserCancel/
	// ConfigError) abort immediately regardless of the budget — no budget
	// is consumed.
	fk := Classify(StepVerifier, exitCode, passed, output)
	if !e.EffectivePolicy().AllowRetry(fk) {
		return Decision{Next: e.Stage, Abort: true, PolicyRejected: true}
	}

	kind := AttemptKindVerify
	if exitCode != 0 {
		kind = AttemptKindCrash
	}
	if retry := e.retryBudget(); retry {
		var header string
		if exitCode == 0 {
			// Verification failure → bug-fix loop (legacy format kept)
			header = verifyBugReportRetryHeader(e.RetryCount, e.MaxRetries)
		} else {
			// Crash → fix loop (legacy format kept)
			header = verifyFailureFeedbackHeader()
		}
		// behavior_change_2: rebuild instead of accumulating (latest result
		// only), with the execution log path attached.
		feedback := e.retryFeedback(header, output)
		e.rebuildRequirement(feedback)
		e.recordAttempt(kind, output) // after the rebuild — excludes the latest attempt from the summary
		e.RecordFailure(FailureFingerprint(strings.Split(output, "\n")))
		e.Stage = model.StageBuilder
		return Decision{Next: model.StageBuilder, Retry: true, Feedback: feedback}
	}

	// Budget exhaustion also rebuilds and records — right after [다시 시도]
	// the Builder receives this failure as feedback, and from the next retry
	// on it remains as a one-line summary.
	var header string
	if exitCode == 0 {
		header = verifyBugReportExhaustedHeader(e.RetryCount)
	} else {
		header = verifyFailureFeedbackHeader()
	}
	e.rebuildRequirement(e.retryFeedback(header, output))
	e.recordAttempt(kind, output)
	return Decision{Next: e.Stage, Abort: true}
}

// OnPreVerifyFailed rules on a local pre-verification failure (P2-1).
// output is the failure body the caller composed (failed command, exit
// code, output tail). It retries the Builder immediately without the
// Verifier LLM; budget and history handling follow OnVerifierDone.
func (e *Engine) OnPreVerifyFailed(output string) Decision {
	fk := FailurePreVerify
	if !e.EffectivePolicy().AllowRetry(fk) {
		return Decision{Next: e.Stage, Abort: true, PolicyRejected: true}
	}

	if retry := e.retryBudget(); retry {
		feedback := e.retryFeedback(preVerifyFailFeedbackHeader(), output)
		e.rebuildRequirement(feedback)
		e.recordAttempt(AttemptKindPreVerify, output)
		e.RecordFailure(FailureFingerprint(strings.Split(output, "\n")))
		e.Stage = model.StageBuilder
		return Decision{Next: model.StageBuilder, Retry: true, Feedback: feedback}
	}

	// Budget exhausted — rebuild and record, then the existing
	// [다시 시도]/[중단] UI.
	e.rebuildRequirement(e.retryFeedback(preVerifyFailFeedbackHeader(), output))
	e.recordAttempt(AttemptKindPreVerify, output)
	return Decision{Next: e.Stage, Abort: true}
}

// OnTimeout rules on per-stage execution timeout and user-forced
// termination (P2-2). Architect/Planner reuses the legacy crash path
// (crash:architect) and waits for a choice without consuming the budget;
// Builder/Verifier consume the shared budget as FailureTimeout and retry
// the same stage (re-verification starts from the Builder).
func (e *Engine) OnTimeout(stage string, seconds int, output string) Decision {
	if !e.EffectivePolicy().AllowRetry(FailureTimeout) {
		return Decision{Next: e.Stage, Abort: true, PolicyRejected: true}
	}
	if stage == "architect" || stage == "planner" {
		e.PendingDecision = PendingCrash + ":architect"
		return Decision{Next: e.Stage, Abort: true}
	}

	header := timeoutFeedbackHeader(stage, seconds)
	if retry := e.retryBudget(); retry {
		feedback := e.retryFeedback(header, output)
		e.rebuildRequirement(feedback)
		e.recordAttempt(AttemptKindTimeout, output)
		e.RecordFailure(FailureFingerprint(strings.Split(output, "\n")))
		e.Stage = model.StageBuilder
		return Decision{Next: model.StageBuilder, Retry: true, Feedback: feedback}
	}

	e.rebuildRequirement(e.retryFeedback(header, output))
	e.recordAttempt(AttemptKindTimeout, output)
	return Decision{Next: e.Stage, Abort: true}
}

// OnBuilderCrash rules on a Builder crash (Stage4 behavior_change_1,
// conditionalized).
//   - Plan exists (planExists, passed by the caller) + HITL approval
//     recorded (Engine Steps) → retry the Builder only — a plan that
//     passed verification is valid, so replanning is unnecessary.
//   - Not satisfied → legacy path (retry the Architect).
//   - Policy-rejected kinds (ConfigError such as spawn failure) →
//     immediate Abort (no budget consumed).
//   - Feedback "[빌드 에러 로그 피드백]", legacy format kept + rebuild with
//     the latest result only.
func (e *Engine) OnBuilderCrash(errLog string, planExists bool) Decision {
	fk := Classify(StepBuilder, -1, false, errLog)
	if !e.EffectivePolicy().AllowRetry(fk) {
		return Decision{Next: e.Stage, Abort: true, PolicyRejected: true}
	}

	target := model.StageArchitect
	if planExists {
		if s, ok := e.StepByKind(StepHITL); ok && s.Approved {
			target = model.StageBuilder
		}
	}

	if retry := e.retryBudget(); retry {
		feedback := e.retryFeedback(buildErrLogFeedbackHeader(), errLog)
		e.rebuildRequirement(feedback)
		e.recordAttempt(AttemptKindCrash, errLog)
		e.RecordFailure(FailureFingerprint(strings.Split(errLog, "\n")))
		e.Stage = target
		return Decision{Next: target, Retry: true, Feedback: feedback}
	}
	e.rebuildRequirement(e.retryFeedback(buildErrLogFeedbackHeader(), errLog)) // prepared for [다시 시도]
	e.recordAttempt(AttemptKindCrash, errLog)
	return Decision{Next: e.Stage, Abort: true}
}
