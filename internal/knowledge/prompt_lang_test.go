package knowledge

import (
	"strings"
	"testing"
	"unicode"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// withPromptLang은 테스트 동안 프롬프트 언어를 바꾸고 끝나면 원복한다.
func withPromptLang(t *testing.T, l workflow.PromptLang) {
	t.Helper()
	prev := workflow.SetPromptLang(l)
	t.Cleanup(func() { workflow.SetPromptLang(prev) })
}

// hasHangul은 문자열에 한글 문자(음절·자모)가 하나라도 있으면 true다.
func hasHangul(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Hangul, r) {
			return true
		}
	}
	return false
}

// TestCuratorPromptEnglish는 en 모드 Curator 프롬프트에 한글이 없고 JSON 계약
// (curatorContract)·kind 값(rule·build_fix)·project_fix 키가 유지되는지 검사한다.
func TestCuratorPromptEnglish(t *testing.T) {
	withPromptLang(t, workflow.PromptEn)
	in := CuratorInput{
		Requirement: "Build the login flow",
		PlanTitle:   "Login flow",
		PlanSummary: "Adds session login",
		Stack:       []string{"go", "sqlite"},
		Attempts:    2,
		Failures:    []string{"test failed: X", "build failed: Y"},
		Final: agent.Verdict{
			Passed:      false,
			Issues:      []string{"issue A"},
			FixRequests: []string{"fix B"},
			Evidence:    "evidence C",
		},
	}
	p := CuratorPrompt(in)
	if hasHangul(p) {
		t.Errorf("CuratorPrompt(en)에 한글:\n%s", p)
	}
	for _, tok := range []string{
		"Build the login flow", "Login flow", "Adds session login", "go, sqlite",
		"test failed: X", "issue A", "fix B", "evidence C",
		`"candidates"`, `"rule"`, `"build_fix"`, `"project_fix"`, `"title"`, `"tags"`, `"evidence"`,
		"symptom → cause → fix",
	} {
		if !strings.Contains(p, tok) {
			t.Errorf("CuratorPrompt(en)에 %q 없음", tok)
		}
	}
}

// TestFormatSectionEnglish는 en 모드 지식 섹션 머리·종류 라벨이 영문인지 검사한다.
func TestFormatSectionEnglish(t *testing.T) {
	withPromptLang(t, workflow.PromptEn)
	items := []Item{
		item("1", "project", "plan", "A", "body one", 0.9),
		item("2", "global", "build_fix", "B", "body two", 0.8),
	}
	s, inc := FormatSection(items, 100000)
	if len(inc) != 2 {
		t.Fatalf("included = %d, want 2", len(inc))
	}
	if hasHangul(s) {
		t.Errorf("FormatSection(en)에 한글:\n%s", s)
	}
	for _, want := range []string{"[Reference: past knowledge", "(project plan)", "(common build fix)"} {
		if !strings.Contains(s, want) {
			t.Errorf("FormatSection(en)에 %q 없음:\n%s", want, s)
		}
	}
}

// TestIngestTitleKeyLanguageIndependent는 지식 적재 제목·중복 판별 키가
// 프롬프트 언어(en)와 무관하게 ko 형식으로 고정되는지 검사한다.
func TestIngestTitleKeyLanguageIndependent(t *testing.T) {
	want := "T — 2단계: 둘째"
	if got := workStageTitle("T", 2, "둘째", "플랜"); got != want {
		t.Fatalf("workStageTitle(ko) = %q, want %q", got, want)
	}
	withPromptLang(t, workflow.PromptEn)
	if got := workStageTitle("T", 2, "둘째", "플랜"); got != want {
		t.Errorf("workStageTitle(en 모드) = %q — 적재 키는 언어 고정이어야 함", got)
	}
}
