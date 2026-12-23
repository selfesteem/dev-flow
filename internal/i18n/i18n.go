// Package i18n provides the UI message catalog and language selection for
// dev-flow.
//
// The catalog lives in messages_ko.go (the reference catalog) and
// messages_en.go. Strings that are part of a data contract — event names,
// JSON keys, session pendingDecision values, log categories and agent prompts
// — are intentionally not translated here.
package i18n

import (
	"fmt"
	"strings"
)

// Lang is a UI language.
type Lang string

const (
	// LangKo is Korean.
	LangKo Lang = "ko"
	// LangEn is English.
	LangEn Lang = "en"
)

// current is the process-wide UI language. The default is Korean so that
// callers that never call SetLang (and the existing tests) keep receiving the
// original Korean strings.
var current = LangKo

// SetLang sets the process-wide UI language. Empty or unknown values are
// ignored, keeping the current language.
func SetLang(l Lang) {
	switch l {
	case LangKo, LangEn:
		current = l
	}
}

// Current returns the process-wide UI language.
func Current() Lang { return current }

// T returns the message for key in the current language. When args are given
// the message is formatted with fmt.Sprintf. A key missing from the English
// catalog falls back to Korean, and a key missing from both falls back to the
// key itself.
func T(key string, args ...any) string {
	msg := message(key)
	if len(args) == 0 {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}

func message(key string) string {
	if current == LangEn {
		if v, ok := messagesEn[key]; ok {
			return v
		}
	}
	if v, ok := messagesKo[key]; ok {
		return v
	}
	return key
}

// Resolve decides the UI language from the config value and the environment.
//
// Precedence: an explicit config "ko"/"en" wins, then DEV_FLOW_LANG, then
// LC_ALL, LC_MESSAGES and LANG. A value starting with "ko" selects Korean; any
// other non-empty value selects English. With no value at all English is used
// (the public default).
func Resolve(configValue string, env func(string) string) Lang {
	switch strings.ToLower(strings.TrimSpace(configValue)) {
	case string(LangKo):
		return LangKo
	case string(LangEn):
		return LangEn
	}
	for _, name := range []string{"DEV_FLOW_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.TrimSpace(env(name))
		if v == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(v), string(LangKo)) {
			return LangKo
		}
		return LangEn
	}
	return LangEn
}
