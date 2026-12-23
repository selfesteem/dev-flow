package agent

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Stage5 T2 — the Verifier's structured verdict (brief 3.8).
// The JSON verdict takes priority; the legacy VERIFICATION_PASSED string
// verdict stays as a backward-compatible fallback (constraint: older
// Claude CLI compatibility).

// Verdict discovery paths (FoundBy) — values fixed.
const (
	VerdictFoundJSON   = "json"            // a structured JSON verdict was found in the output
	VerdictFoundString = "string-fallback" // judged by the legacy string rule
)

// Verdict is the structured verdict result of Verifier output.
type Verdict struct {
	Passed      bool
	FoundBy     string
	Issues      []string
	FixRequests []string
	Evidence    string
}

// ParseVerdict obtains the verdict from Verifier output lines.
//  1. It scans the whole output from the end and, at each '{' position,
//     tries to parse a {passed, issues, fix_requests, evidence} JSON
//     object candidate (the last valid object wins). Objects prefixed by
//     text such as "판정: {..." are recognized too, not just
//     line-start ones (review I4).
//  2. A candidate without a passed field, or with one of the wrong type,
//     is skipped (ignore incomplete JSON).
//  3. On a successful JSON verdict, string misjudgment is ignored (the
//     JSON-priority constraint).
//  4. With no JSON candidate, it falls back to the legacy rule (a
//     VERIFICATION_PASSED substring on any line).
func ParseVerdict(outputLines []string) Verdict {
	s := strings.Join(outputLines, "\n")
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] != '{' {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(s[i:]))
		var obj map[string]interface{}
		if err := dec.Decode(&obj); err != nil {
			continue
		}
		passed, ok := obj["passed"].(bool)
		if !ok {
			continue // an incomplete verdict object — move on to the fallback
		}
		return Verdict{
			Passed:      passed,
			FoundBy:     VerdictFoundJSON,
			Issues:      stringSliceField(obj["issues"]),
			FixRequests: stringSliceField(obj["fix_requests"]),
			Evidence:    stringField(obj["evidence"]),
		}
	}

	// Legacy string-rule fallback — a substring hit means passed.
	for _, line := range outputLines {
		if strings.Contains(line, "VERIFICATION_PASSED") {
			return Verdict{Passed: true, FoundBy: VerdictFoundString}
		}
	}
	return Verdict{Passed: false, FoundBy: VerdictFoundString}
}

// FeedbackBody builds the structured body attached to the Builder retry
// prompt. With a JSON verdict these items are used instead of the whole
// output (plan verifier_flow).
func (v Verdict) FeedbackBody() string {
	var b strings.Builder
	if len(v.Issues) > 0 {
		b.WriteString("발견된 이슈:\n")
		for i, issue := range v.Issues {
			fmt.Fprintf(&b, "  %d. %s\n", i+1, issue)
		}
	}
	if len(v.FixRequests) > 0 {
		b.WriteString("수정 요청:\n")
		for i, req := range v.FixRequests {
			fmt.Fprintf(&b, "  %d. %s\n", i+1, req)
		}
	}
	if v.Evidence != "" {
		b.WriteString("근거: " + v.Evidence + "\n")
	}
	if b.Len() == 0 {
		return "(구조화된 이슈 항목이 없음 — 실행 로그 참조)"
	}
	return strings.TrimRight(b.String(), "\n")
}

// stringSliceField turns the issues/fix_requests array into a list of
// strings. Non-string items are not dropped — some models emit objects
// like {severity, file, line, title, detail}, and dropping them would
// empty the Builder feedback. Objects are summarized to one line by
// issueObjectText, other scalars are kept as JSON notation, and only
// null·empty objects are dropped.
func stringSliceField(v interface{}) []string {
	arr, ok := v.([]interface{})
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		switch x := item.(type) {
		case string:
			out = append(out, x)
		case nil:
		case map[string]interface{}:
			if s := issueObjectText(x); s != "" {
				out = append(out, s)
			}
		default:
			if b, err := json.Marshal(x); err == nil {
				out = append(out, string(b))
			}
		}
	}
	return out
}

// issueObjectText renders an issue object as the one-liner
// "[severity] file:line title — detail". When none of the known body keys
// (title·detail and the like) is present, it returns the whole object as
// JSON (keys sorted) so no information is lost. An empty object yields an
// empty string.
func issueObjectText(obj map[string]interface{}) string {
	if len(obj) == 0 {
		return ""
	}
	text := func(keys ...string) string {
		for _, k := range keys {
			switch x := obj[k].(type) {
			case string:
				if s := strings.TrimSpace(x); s != "" {
					return s
				}
			case float64:
				return strconv.FormatFloat(x, 'f', -1, 64)
			}
		}
		return ""
	}
	title := text("title", "summary", "issue", "message")
	detail := text("detail", "details", "description", "reason")
	if title == "" && detail == "" {
		b, err := json.Marshal(obj)
		if err != nil {
			return ""
		}
		return string(b)
	}

	var parts []string
	if sev := text("severity", "level", "priority"); sev != "" {
		parts = append(parts, "["+sev+"]")
	}
	if file := text("file", "path"); file != "" {
		if line := text("line", "lines"); line != "" {
			file += ":" + line
		}
		parts = append(parts, file)
	}
	switch {
	case title != "" && detail != "":
		parts = append(parts, title+" — "+detail)
	case title != "":
		parts = append(parts, title)
	default:
		parts = append(parts, detail)
	}
	return strings.Join(parts, " ")
}

func stringField(v interface{}) string {
	s, _ := v.(string)
	return s
}
