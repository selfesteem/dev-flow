package workflow

// Agent prompt language selection (stage 3 i18n) — independent of the UI
// language (internal/i18n). The default is Korean, so every existing caller
// that never calls SetPromptLang (prompt snapshot tests included) keeps
// receiving the legacy Korean prompts.

// PromptLang is the language of the agent prompts (Architect·Planner·
// Builder·Verifier·Curator and derived strings).
type PromptLang string

const (
	// PromptKo is the Korean prompts (default) — every prompt stays
	// byte-identical to the legacy one.
	PromptKo PromptLang = "ko"
	// PromptEn is the English prompts. Data-contract tokens such as
	// VERIFICATION_PASSED, JSON keys, and slug rules stay fixed regardless
	// of language.
	PromptEn PromptLang = "en"
)

// promptLang is the process-global prompt language (default PromptKo).
var promptLang = PromptKo

// SetPromptLang sets the prompt language and returns the previous value
// (for test isolation — restore with defer). Empty or unknown values are
// ignored and the previous value is kept.
func SetPromptLang(l PromptLang) PromptLang {
	prev := promptLang
	switch l {
	case PromptKo, PromptEn:
		promptLang = l
	}
	return prev
}

// CurrentPromptLang returns the current prompt language.
func CurrentPromptLang() PromptLang { return promptLang }
