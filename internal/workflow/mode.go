package workflow

import (
	"path/filepath"
	"strings"
)

// Mode is the execution mode of a work unit.
type Mode string

const (
	ModeBuild Mode = "build"
	ModePlan  Mode = "plan"
)

// ParseMode returns ModePlan when the whitespace-trimmed value is "plan",
// and ModeBuild for everything else.
func ParseMode(s string) Mode {
	if strings.TrimSpace(s) == string(ModePlan) {
		return ModePlan
	}
	return ModeBuild
}

// AttachedPlan is a plan (Markdown) attached as the implementation target
// in BUILD mode.
type AttachedPlan struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Name is the file name of the attached plan. An empty string when nil.
func (a *AttachedPlan) Name() string {
	if a == nil {
		return ""
	}
	return filepath.Base(a.Path)
}

// AttachmentRequirement builds the requirement wording for implementing the
// attached plan.
func AttachmentRequirement(name string) string {
	if CurrentPromptLang() == PromptEn {
		return attachmentRequirementEn(name)
	}
	return "첨부 기획서(" + name + ")를 구현하라"
}
