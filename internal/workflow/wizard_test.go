package workflow

import (
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/model"
)

// 위자드 답변 파싱 — mainmodel Update에서 이동한 정책(기존 동작 문자열 고정).
func TestParseWizardAnswerMaxRetries(t *testing.T) {
	answers := map[string]string{}

	next, warning := ParseWizardAnswer(model.WizardStepMaxRetries, "5", answers)
	if next != model.WizardStepGitAutoCommit || warning != "" || answers["maxRetries"] != "5" {
		t.Errorf("유효 입력: next=%v warning=%q answers=%v", next, warning, answers)
	}

	// 무효 숫자 → 기본값 3 사용 경고(기존 문구)
	answers2 := map[string]string{}
	next2, warning2 := ParseWizardAnswer(model.WizardStepMaxRetries, "abc", answers2)
	if next2 != model.WizardStepGitAutoCommit || answers2["maxRetries"] != "" {
		t.Errorf("무효 입력: next=%v answers=%v", next2, answers2)
	}
	if warning2 != "⚠️ 잘못된 입력입니다. 기본값 3을 사용합니다." {
		t.Errorf("무효 입력 경고 = %q", warning2)
	}

	// 1 미만 → 기본값 3 사용 경고(기존 문구 — 접두 공백 포함)
	answers3 := map[string]string{}
	_, warning3 := ParseWizardAnswer(model.WizardStepMaxRetries, "0", answers3)
	if warning3 != "⚠️  1 이상의 값을 입력하세요. 기본값 3을 사용합니다." {
		t.Errorf("1 미만 경고 = %q", warning3)
	}

	// 빈 입력 = 기본값 사용(경고 없음)
	answers4 := map[string]string{}
	_, warning4 := ParseWizardAnswer(model.WizardStepMaxRetries, "", answers4)
	if warning4 != "" || answers4["maxRetries"] != "" {
		t.Errorf("빈 입력: warning=%q answers=%v", warning4, answers4)
	}
}

func TestParseWizardAnswerYesNo(t *testing.T) {
	// 빈 입력 = 기본값 y
	a := map[string]string{}
	next, _ := ParseWizardAnswer(model.WizardStepGitAutoCommit, "", a)
	if next != model.WizardStepGitAutoPush || a["gitAutoCommit"] != "true" {
		t.Errorf("빈 입력 커밋: next=%v answers=%v", next, a)
	}

	// n → 커밋 false + push 질문 스킵(기존 동작) + include로 진행
	a2 := map[string]string{}
	next2, _ := ParseWizardAnswer(model.WizardStepGitAutoCommit, "n", a2)
	if next2 != model.WizardStepIncludeGitContext {
		t.Errorf("n 입력 시 스킵 동작: next=%v", next2)
	}
	if a2["gitAutoCommit"] != "false" || a2["gitAutoPush"] != "false" {
		t.Errorf("n 입력 답변: %v", a2)
	}

	// y → push 질문으로
	a3 := map[string]string{}
	next3, _ := ParseWizardAnswer(model.WizardStepGitAutoCommit, "yes", a3)
	if next3 != model.WizardStepGitAutoPush || a3["gitAutoCommit"] != "true" {
		t.Errorf("yes 입력: next=%v answers=%v", next3, a3)
	}

	// push: 빈 입력 = 기본값 n
	a4 := map[string]string{"gitAutoCommit": "true"}
	next4, _ := ParseWizardAnswer(model.WizardStepGitAutoPush, "", a4)
	if next4 != model.WizardStepIncludeGitContext || a4["gitAutoPush"] != "false" {
		t.Errorf("push 빈 입력: next=%v answers=%v", next4, a4)
	}

	// include: y
	a5 := map[string]string{}
	next5, _ := ParseWizardAnswer(model.WizardStepIncludeGitContext, "y", a5)
	if next5 != model.WizardStepConfirm || a5["includeGitContext"] != "true" {
		t.Errorf("include y: next=%v answers=%v", next5, a5)
	}
}

// 커밋 메시지 형식 고정: "feat: {기획서 파일명에서 .json 제거}"(title 없음 — 기존 형식).
func TestCommitMessageFormat(t *testing.T) {
	got := CommitMessage("plans/AI_PLAN_20261106_abc1234_TEMP.json", "")
	want := "feat: AI_PLAN_20261106_abc1234_TEMP"
	if got != want {
		t.Errorf("CommitMessage = %q, want %q", got, want)
	}
}

// P1-1: title이 있으면 "feat: {title}" 제목 + "plan: {파일명}" 본문(한글 제목 보존).
func TestCommitMessageWithTitle(t *testing.T) {
	got := CommitMessage(".dev-flow/plans/AI_PLAN_20261123_x.json", "한글 제목")
	want := "feat: 한글 제목\n\nplan: AI_PLAN_20261123_x"
	if got != want {
		t.Errorf("CommitMessage = %q, want %q", got, want)
	}
}

// P1-1: 100자 title은 72 rune 이내로 잘린다(말줄임표 포함).
func TestCommitMessageTruncatesLongTitle(t *testing.T) {
	long := strings.Repeat("한", 100)
	got := CommitMessage("plans/A.json", long)
	lines := strings.SplitN(got, "\n", 2)
	subject := lines[0]
	if !strings.HasPrefix(subject, "feat: ") {
		t.Fatalf("제목 형식 오류: %q", subject)
	}
	titlePart := strings.TrimPrefix(subject, "feat: ")
	if n := len([]rune(titlePart)); n > commitSubjectMaxRunes {
		t.Errorf("제목 rune 수 = %d, want <= %d: %q", n, commitSubjectMaxRunes, titlePart)
	}
	if !strings.HasSuffix(titlePart, "…") {
		t.Errorf("절단된 제목에는 말줄임표가 붙어야 함: %q", titlePart)
	}
	if want := "\n\nplan: A"; strings.HasSuffix(got, want) != true {
		t.Errorf("본문 누락: %q", got)
	}
}

// M4 회귀: 유효 숫자 입력은 base와 동일하게 Itoa로 정규화된다("007"→"7").
func TestParseWizardAnswerNormalizesNumber(t *testing.T) {
	answers := map[string]string{}
	ParseWizardAnswer(model.WizardStepMaxRetries, "007", answers)
	if answers["maxRetries"] != "7" {
		t.Errorf("정규화 손실: %q, want \"7\"", answers["maxRetries"])
	}
}
