package agent

import (
	"os"
	"strings"
)

// Child-process locale policy (stage 3 i18n, config agentLocale). The
// decision logic is collected here; the execution sites (agent.go·
// capture.go·preverify.go) only use ChildEnv.

// forcedLocaleEnv is the current default behavior — the locale environment
// forced onto child processes.
var forcedLocaleEnv = []string{"LANG=ko_KR.UTF-8", "LC_ALL=ko_KR.UTF-8"}

// childLocale is the locale environment applied to child processes
// (default = the forced value). main sets the ChildLocaleEnv result via
// SetChildLocale.
var childLocale = forcedLocaleEnv

// SetChildLocale sets the child-process locale environment. Empty values
// fall back to the forced value (pre-normalization setting, test safety
// net).
func SetChildLocale(entries []string) {
	if len(entries) == 0 {
		entries = forcedLocaleEnv
	}
	childLocale = append([]string(nil), entries...)
}

// ChildLocaleEnv decides the locale environment entries (key=value) for
// child processes from the locale policy and the user's original locale
// values. origLCAll·origLCMessages·origLANG are the original values main
// captured before forcing LANG.
//   - When policy is not "inherit" (default "force"), the forced values
//     LANG=ko_KR.UTF-8·LC_ALL=ko_KR.UTF-8 are used as-is (current
//     behavior).
//   - With inherit, the original values are passed through only when the
//     originally effective locale (the first non-empty of LC_ALL >
//     LC_MESSAGES > LANG) is a UTF-8 family locale (empty values are
//     skipped). Non-UTF-8 locales such as C·POSIX·empty fall back to the
//     forced values — ASCII locales break TUI and agent output.
func ChildLocaleEnv(policy, origLCAll, origLCMessages, origLANG string) []string {
	if strings.ToLower(strings.TrimSpace(policy)) != "inherit" {
		return forcedLocaleEnv
	}
	effective := origLCAll
	if strings.TrimSpace(effective) == "" {
		effective = origLCMessages
	}
	if strings.TrimSpace(effective) == "" {
		effective = origLANG
	}
	if !isUTF8Locale(effective) {
		return forcedLocaleEnv
	}
	var env []string
	for _, kv := range [][2]string{
		{"LC_ALL", origLCAll},
		{"LC_MESSAGES", origLCMessages},
		{"LANG", origLANG},
	} {
		if v := strings.TrimSpace(kv[1]); v != "" {
			env = append(env, kv[0]+"="+v)
		}
	}
	return env
}

// isUTF8Locale reports whether a locale value is a UTF-8 family locale
// ("ko_KR.UTF-8", "en_US.utf8" and the like — case-insensitive).
func isUTF8Locale(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return strings.Contains(v, "utf-8") || strings.Contains(v, "utf8")
}

// isLocaleEntry reports whether an environment entry (key=value) is one of
// the locale variables ChildLocaleEnv handles. These variables are
// stripped from the child environment and then re-set from childLocale
// (appending alone could not undo a forced LC_ALL).
func isLocaleEntry(kv string) bool {
	i := strings.IndexByte(kv, '=')
	if i < 0 {
		return false
	}
	switch kv[:i] {
	case "LANG", "LC_ALL", "LC_MESSAGES":
		return true
	}
	return false
}

// ChildEnv builds the whole child-process environment. It strips the
// locale entries (LANG·LC_ALL·LC_MESSAGES) from the current process
// environment, applies childLocale, then appends extra (spec.Env and the
// like). On duplicate keys the last entry wins (the exec rule).
func ChildEnv(extra []string) []string {
	base := os.Environ()
	env := make([]string, 0, len(base)+len(childLocale)+len(extra))
	for _, kv := range base {
		if !isLocaleEntry(kv) {
			env = append(env, kv)
		}
	}
	env = append(env, childLocale...)
	return append(env, extra...)
}
