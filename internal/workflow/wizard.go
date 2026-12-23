package workflow

import (
	"strconv"
	"strings"

	"github.com/selfesteem/dev-flow/internal/model"
)

// Wizard answer parsing — policy moved from mainmodel Update (Stage3).
// UI display (displayWizardPrompt) and key input remain in mainmodel.
// Legacy behavior (wording, branching, skip logic) is preserved as-is.

// commitSubjectMaxRunes is the maximum rune count of a commit title
// (ellipsis included).
const commitSubjectMaxRunes = 72

// ParseWizardAnswer validates and normalizes the per-step wizard input and
// returns the next step. answers is the accumulated answer map (mutated in
// place); a non-empty warning is shown in the UI.
func ParseWizardAnswer(step model.WizardStep, input string, answers map[string]string) (model.WizardStep, string) {
	value := strings.TrimSpace(input)

	switch step {
	case model.WizardStepMaxRetries:
		if value != "" {
			if n, err := strconv.Atoi(value); err != nil {
				answers["maxRetries"] = ""
				return model.WizardStepGitAutoCommit, "⚠️ 잘못된 입력입니다. 기본값 3을 사용합니다."
			} else if n < 1 {
				answers["maxRetries"] = ""
				return model.WizardStepGitAutoCommit, "⚠️  1 이상의 값을 입력하세요. 기본값 3을 사용합니다."
			} else {
				// Restore normalized base: store via strconv.Itoa ("007"→"7",
				// matching the summary display)
				answers["maxRetries"] = strconv.Itoa(n)
				return model.WizardStepGitAutoCommit, ""
			}
		}
		answers["maxRetries"] = "" // use the default of 3
		return model.WizardStepGitAutoCommit, ""

	case model.WizardStepGitAutoCommit:
		lower := strings.ToLower(value)
		if lower == "" || lower == "y" || lower == "yes" {
			answers["gitAutoCommit"] = "true"
			return model.WizardStepGitAutoPush, ""
		}
		answers["gitAutoCommit"] = "false"
		answers["gitAutoPush"] = "false" // no commit means no push either (skipped)
		return model.WizardStepIncludeGitContext, ""

	case model.WizardStepGitAutoPush:
		if answers["gitAutoCommit"] != "true" {
			answers["gitAutoPush"] = "false"
			return model.WizardStepIncludeGitContext, ""
		}
		lower := strings.ToLower(value)
		if lower == "" || lower == "n" || lower == "no" {
			answers["gitAutoPush"] = "false"
		} else {
			answers["gitAutoPush"] = "true"
		}
		return model.WizardStepIncludeGitContext, ""

	case model.WizardStepIncludeGitContext:
		lower := strings.ToLower(value)
		if lower == "" || lower == "n" || lower == "no" {
			answers["includeGitContext"] = "false"
		} else {
			answers["includeGitContext"] = "true"
		}
		return model.WizardStepConfirm, ""
	}

	return step, ""
}

// CommitMessage builds the commit message. When title (the plan JSON's
// title field) is non-empty, the subject is "feat: {title}" (truncated to
// commitSubjectMaxRunes runes + …) followed by a blank line and a
// "plan: {filename without .json}" body (P1-1 — Korean titles preserved,
// file traceability). An empty title keeps the legacy "feat: {filename}"
// format.
func CommitMessage(filename, title string) string {
	base := filename
	if idx := strings.LastIndex(filename, "/"); idx != -1 {
		base = filename[idx+1:]
	}
	plan := strings.TrimSuffix(base, ".json")
	title = strings.TrimSpace(title)
	if title == "" {
		return "feat: " + plan
	}
	if r := []rune(title); len(r) > commitSubjectMaxRunes {
		title = string(r[:commitSubjectMaxRunes-1]) + "…"
	}
	return "feat: " + title + "\n\nplan: " + plan
}

// DocsCommitMessage builds the PLAN-mode plan commit message —
// "docs: {filename without .md}".
func DocsCommitMessage(filename string) string {
	base := filename
	if idx := strings.LastIndex(filename, "/"); idx != -1 {
		base = filename[idx+1:]
	}
	return "docs: " + strings.TrimSuffix(base, ".md")
}
