// Package model defines the state types shared by the TUI: the Stage enum,
// execution progress tracking, and tea.Msg message types.
package model

type Stage int

const (
	StageConfigWizard Stage = iota
	StageIdle
	StageArchitect
	StageHITL
	StageBuilder
	StageVerifier
	StageConfirmCommit
	StageConfirmPush
)

func (s Stage) String() string {
	switch s {
	case StageConfigWizard:
		return "CONFIG_WIZARD"
	case StageIdle:
		return "IDLE"
	case StageArchitect:
		return "ARCHITECT"
	case StageHITL:
		return "HITL_APPROVAL"
	case StageBuilder:
		return "BUILDER"
	case StageVerifier:
		return "VERIFIER"
	case StageConfirmCommit:
		return "CONFIRM_COMMIT"
	case StageConfirmPush:
		return "CONFIRM_PUSH"
	default:
		return "UNKNOWN"
	}
}

type WizardStep int

const (
	WizardStepMaxRetries WizardStep = iota
	WizardStepGitAutoCommit
	WizardStepGitAutoPush
	WizardStepIncludeGitContext
	WizardStepConfirm
)

func (ws WizardStep) String() string {
	switch ws {
	case WizardStepMaxRetries:
		return "MAX_RETRIES"
	case WizardStepGitAutoCommit:
		return "GIT_AUTO_COMMIT"
	case WizardStepGitAutoPush:
		return "GIT_AUTO_PUSH"
	case WizardStepIncludeGitContext:
		return "INCLUDE_GIT_CONTEXT"
	case WizardStepConfirm:
		return "CONFIRM"
	default:
		return "UNKNOWN"
	}
}

type ModelState struct {
	Stage          Stage
	Requirement    string
	Filename       string
	RetryCount     int
	SessionID      string
	LogLines       []LogLine
	ClaudeOutput   []string
	OpenCodeOutput []string
	VerifierOutput []string
	TextInput      string
	Quitting       bool
	SpinnerActive  bool
	SpinnerType    int
	WizardStep     WizardStep
	WizardAnswers  map[string]string
}

type LogLine struct {
	Message string
	Color   string
}
