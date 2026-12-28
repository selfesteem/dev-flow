package workflow

import (
	"fmt"
	"strings"
)

// English prompt set — the agent prompt wording used when promptLanguage is
// en. Deliberately separated from the UI i18n catalog (internal/i18n): the
// strings below are prompts sent to agents (a data contract), not on-screen
// user wording. Data contracts stay fixed regardless of language:
// VERIFICATION_PASSED, JSON keys (title/slug/summary/tasks/next_stages,
// passed/issues/fix_requests/evidence), the '# Title' first line and the
// '<!-- slug: …>' comment format. The stage notation uses 'Stage K of N'
// in en and '전체 N단계 중 K단계' in ko, and ParseStageMarker recognizes
// both (stage_marker.go). The ko branches are byte-identical to the legacy
// literals (prompt snapshot preserved).

// architectPromptEn is the English counterpart of ArchitectPrompt.
func architectPromptEn(requirement string) string {
	return fmt.Sprintf(
		"You are a principal architect. Produce the plan as JSON. Output pure JSON only, without markdown code fences.\n[Requirement]: %s\nThe JSON must contain title (required), slug, summary, and a tasks array. slug is a 3-5 word summary of lowercase English letters, digits, and underscores, used in file names (e.g. php83_qa_recheck).\n"+architectStageScopeRuleEn,
		requirement,
	)
}

// architectStageScopeRuleEn is the English counterpart of
// architectStageScopeRule ('Stage K of N' notation).
const architectStageScopeRuleEn = "[Scope]: Keep one implementation pass within 3-4 tasks and roughly 1,000 lines of code changes. For work with few code changes, such as research, audits, or documentation, size a stage by reading volume instead of lines: at most about 30 items to read and judge directly and about 200,000 characters of material per stage (files processed in bulk by a script, where only the result is read, do not count). Put classifying targets, judging candidates, re-checking existing items, and finalizing the document in separate stages; if that takes more than 8 stages, cover the highest-priority targets first and state the omitted scope in the summary. If the requirement or the attached plan is larger, split it into independent stages that each build and pass tests on their own; if the requirement does not specify which stage to implement, put only the first stage in tasks. List the remaining stages in the next_stages array (a title and a summary of the included work per stage) and state 'Stage K of N' at the end of the summary. next_stages is out of scope for this implementation and verification. Omit next_stages when the scope is small."

// builderPromptEn is the English counterpart of BuilderPrompt.
func builderPromptEn(requirement string) string {
	return fmt.Sprintf("You are the builder. Read the attached JSON plan file and implement it in source code. Locate code with grep/glob first and read only the line ranges you need; avoid reading whole files, repeatedly re-reading the same file, or dumping large files wholesale. The whole conversation so far is sent again on every call, so keep output small. For a large document, list its headings first and read only the sections you need; use a script to cross-check or count many items and print only the mismatches; save long results to a temporary file outside the repository and print only the count and a sample. Batch independent lookups into one call. In research or audit work, write each verdict and its evidence (file:line) into the output document as soon as you reach it, so the work can continue even after the conversation is summarized. Confirm only compile and test errors by building and running the existing tests; do not call code-review or verification subagents (oracle, council, requesting-code-review, etc.). Independent verification is performed separately in the next phase. Do research, search, and document-writing work yourself, one step at a time, instead of splitting it across subagents, and do not load skills that spawn subagents (deep-research, dispatching-parallel-agents, subagent-driven-development, etc.). Limit web research to what the plan's acceptance criteria need, and write findings into the output document as you confirm them. If the output document already exists, continue from it. The plan's next_stages is out of scope for this pass, so do not implement it.\n[Requirement/feedback]: %s", requirement)
}

// builderPlanFileHintEn is the English counterpart of BuilderPlanFileHint.
func builderPlanFileHintEn(path string) string {
	return "\nPlan file: " + path + " — read it first and implement it as written"
}

// builderTakeoverNoteEn is the English counterpart of BuilderTakeoverNote.
func builderTakeoverNoteEn() string {
	return "\n[Taking over]: Another agent was implementing this work and stopped at a usage limit. The working tree may already contain its changes, so check the current state first and implement what is left. Do not revert the changes or start over."
}

// builderResumeNoteEn is the English counterpart of BuilderResumeNote.
func builderResumeNoteEn() string {
	return "\n[Continuing]: An earlier run of this implementation stopped midway. The working tree may already contain its changes, so check the current state first and implement what is left. Do not revert the changes or start over."
}

// verifierPromptEn is the English counterpart of VerifierPrompt (the
// verdict contract is identical).
func verifierPromptEn(filename string) string {
	return fmt.Sprintf(
		"You are a QA verification engineer. Review the code implemented against the plan (%s).\n1. Confirm that every requirement in the plan is implemented (next_stages entries are out of scope for this pass, so exclude them from verification)\n2. Review code quality and check for errors\n3. Run the tests if there are any\n4. Describe any problems found in detail. If there are none, output 'VERIFICATION_PASSED' on the last line.\n5. If possible, output the JSON object {\"passed\": bool, \"issues\": [], \"fix_requests\": [], \"evidence\": \"\"} at the end. Use the VERIFICATION_PASSED string verdict only when you cannot output JSON.",
		filename,
	)
}

// plannerPromptEn is the English counterpart of PlannerPrompt (the
// '# Title' first line and slug comment contract preserved).
func plannerPromptEn(requirement string) string {
	return fmt.Sprintf(
		"You are a principal architect. Output only a Markdown plan for the requirement below. Do not modify code or files, and output just the plan body without explanations or code-block wrapping.\nThe first line is the title in `# Title` form, and the line right after it is a slug comment in `<!-- slug: 3-5 words of lowercase_english_digits_underscores -->` form (e.g. <!-- slug: login_flow_design -->).\nRecommended sections: Background, Goals/Non-goals, Design, Task breakdown, Risks, Open questions.\n[Requirement]: %s",
		requirement,
	)
}

// architectAttachmentSuffixEn is the English counterpart of the attached-
// plan section header that ArchitectPromptWithAttachment appends.
func architectAttachmentSuffixEn(name string) string {
	return "\n\n[Attached plan — " + name + " — turn this plan into the implementation tasks (tasks)]\n"
}

// attachmentRequirementEn is the English counterpart of
// AttachmentRequirement.
func attachmentRequirementEn(name string) string {
	return "Implement the attached plan (" + name + ")"
}

// stageRequirementEn is the English counterpart of StageRequirement.
func stageRequirementEn(w Work, s WorkStage) string {
	return fmt.Sprintf("%s — Stage %d: %s", w.Title, s.Index, s.Title)
}

// architectWorkSectionEn is the English counterpart of
// ArchitectWorkSection.
func architectWorkSectionEn(w Work, k int, prevSummaries map[int]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[Work in progress — implement stage %d of %d. The stage list is fixed; do not re-split it]\n", k, len(w.Stages))
	fmt.Fprintf(&b, "Original requirement: %s\n", w.Requirement)
	b.WriteString("Stage list:\n")
	for _, s := range w.Stages {
		mark := "(later)"
		switch {
		case s.Status == StageDone:
			mark = "(done)"
		case s.Index == k:
			mark = "(this one)"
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
			fmt.Fprintf(&prev, "  - Stage %d: %s\n", s.Index, truncateSummary(sum, maxStageSummaryRunes))
		}
	}
	if prev.Len() > 0 {
		b.WriteString("Previous stage results:\n")
		b.WriteString(prev.String())
	}
	return b.String()
}

// ExtraInstructionPrefix is the prefix appended to the Requirement for
// additional user instructions. mainmodel_work.go uses it when assembling
// the Requirement.
func ExtraInstructionPrefix() string {
	if CurrentPromptLang() == PromptEn {
		return "\n[Additional instructions]: "
	}
	return "\n[추가 지시]: "
}

// Retry feedback headers and label helpers — collected here in one place so
// the call sites in workflow.go·retry.go·attempt_history.go follow the
// prompt language. The ko values are byte-identical to the legacy literals
// (snapshot preserved).

func planSchemaErrRetryHeader(retryCount, maxRetries int) string {
	if CurrentPromptLang() == PromptEn {
		return fmt.Sprintf("\n\n[Plan schema error - retry %d/%d]:\n", retryCount, maxRetries)
	}
	return fmt.Sprintf("\n\n[기획서 스키마 오류 - 재시도 %d/%d]:\n", retryCount, maxRetries)
}

func verifyBugReportRetryHeader(retryCount, maxRetries int) string {
	if CurrentPromptLang() == PromptEn {
		return fmt.Sprintf("\n\n[Verification bug report - retry %d/%d]:\n", retryCount, maxRetries)
	}
	return fmt.Sprintf("\n\n[검증 버그 리포트 - 재시도 %d/%d]:\n", retryCount, maxRetries)
}

func verifyFailureFeedbackHeader() string {
	if CurrentPromptLang() == PromptEn {
		return "\n\n[Verification failure feedback]:\n"
	}
	return "\n\n[검증 실패 피드백]:\n"
}

func verifyBugReportExhaustedHeader(attempt int) string {
	if CurrentPromptLang() == PromptEn {
		return fmt.Sprintf("\n\n[Verification bug report - attempt %d, retry budget exhausted]:\n", attempt)
	}
	return fmt.Sprintf("\n\n[검증 버그 리포트 - 시도 %d, 재시도 예산 소진]:\n", attempt)
}

func preVerifyFailFeedbackHeader() string {
	if CurrentPromptLang() == PromptEn {
		return "\n\n[Local pre-verify failure feedback]:\n"
	}
	return "\n\n[로컬 사전 검증 실패 피드백]:\n"
}

func timeoutFeedbackHeader(stage string, seconds int) string {
	if CurrentPromptLang() == PromptEn {
		return fmt.Sprintf("\n\n[Execution timed out — %s %ds]:\n", stage, seconds)
	}
	return fmt.Sprintf("\n\n[실행 시간 초과 — %s %d초]:\n", stage, seconds)
}

func buildErrLogFeedbackHeader() string {
	if CurrentPromptLang() == PromptEn {
		return "\n\n[Build error log feedback]:\n"
	}
	return "\n\n[빌드 에러 로그 피드백]:\n"
}

// execLogLabel is the execution-log path label in retry feedback.
func execLogLabel() string {
	if CurrentPromptLang() == PromptEn {
		return "Execution log: "
	}
	return "실행 로그: "
}

// truncatedFeedbackMarkerText is the end marker appended when a feedback
// body is cut at the length cap.
func truncatedFeedbackMarkerText() string {
	if CurrentPromptLang() == PromptEn {
		return "…[feedback size limit exceeded — the full text is in the execution log]"
	}
	return truncatedFeedbackMarker
}

// attemptSummaryHeaderEn is the English counterpart of
// attemptSummaryHeader.
const attemptSummaryHeaderEn = "\n\n[Previous attempt summary — the issues below were raised in earlier attempts. Do not let problems you already fixed break again]:\n"

// attemptSummaryHeaderText is the header string of the [이전 시도 요약]
// section.
func attemptSummaryHeaderText() string {
	if CurrentPromptLang() == PromptEn {
		return attemptSummaryHeaderEn
	}
	return attemptSummaryHeader
}

// attemptLineFormat is the one-line format of a history entry.
func attemptLineFormat() string {
	if CurrentPromptLang() == PromptEn {
		return "- attempt %d (%s): %s\n"
	}
	return "- 시도 %d (%s): %s\n"
}

// attemptKindLabelText is the display label of an attempt kind. The Kind
// value itself is a session-serialization contract, fixed regardless of
// language; only the display changes.
func attemptKindLabelText(kind string) string {
	if CurrentPromptLang() == PromptEn {
		switch kind {
		case AttemptKindCrash:
			return "execution error"
		case AttemptKindPreVerify:
			return "local pre-verify failure"
		case AttemptKindTimeout:
			return "timed out"
		}
		return "verification failure"
	}
	return attemptKindLabel(kind)
}

// noStructuredIssuesText is the default entry used when a JSON verdict has
// neither issues nor fix requests (it goes into the prompt).
func noStructuredIssuesText() string {
	if CurrentPromptLang() == PromptEn {
		return "(no structured issues)"
	}
	return "(구조화 이슈 없음)"
}

// emptyAttemptLineText is the fallback when a failure output has no
// non-empty line.
func emptyAttemptLineText() string {
	if CurrentPromptLang() == PromptEn {
		return "(empty)"
	}
	return "(내용 없음)"
}
