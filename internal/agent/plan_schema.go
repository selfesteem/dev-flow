package agent

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Stage5 T1 — minimal schema validation of the Architect plan (brief 3.8).
// Hand-rolled with the standard library (encoding/json), no external
// schema library. Contract: (1) the top level is a JSON object, (2) title
// is a non-empty string, (3) at least one of tasks/implementation_steps is
// an array with one or more elements.

// ValidatePlan validates the Architect output (the TEMP file contents).
// Code-fence wrapping is leniently removed; on failure the error says
// which check failed. Preserving the raw text is the caller's job (this
// function only reads).
func ValidatePlan(content string) error {
	trimmed := stripMarkdownCodeBlock(strings.TrimSpace(content))

	var plan map[string]interface{}
	if err := json.Unmarshal([]byte(trimmed), &plan); err != nil {
		return fmt.Errorf("JSON 파싱 실패 (순수 JSON 또는 코드펜스 래핑 필요): %v", err)
	}

	title, ok := plan["title"].(string)
	if !ok || strings.TrimSpace(title) == "" {
		return fmt.Errorf("필수 필드 검증 실패: title이 비어 있거나 문자열이 아님")
	}

	for _, key := range []string{"tasks", "implementation_steps"} {
		if arr, ok := plan[key].([]interface{}); ok && len(arr) > 0 {
			return nil
		}
	}
	return fmt.Errorf("필수 필드 검증 실패: tasks/implementation_steps 중 하나에 1개 이상 항목 필요")
}

// PlanPreview extracts title and summary for the HITL screen. The
// validation rules (title and so on) could be relaxed, but the same
// parsing is used here.
func PlanPreview(content string) (title, summary string, err error) {
	trimmed := stripMarkdownCodeBlock(strings.TrimSpace(content))

	var plan map[string]interface{}
	if err := json.Unmarshal([]byte(trimmed), &plan); err != nil {
		return "", "", fmt.Errorf("JSON 파싱 실패: %v", err)
	}
	title, _ = plan["title"].(string)
	summary, _ = plan["summary"].(string)
	return title, summary, nil
}
