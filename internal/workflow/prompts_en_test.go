package workflow

import (
	"strings"
	"testing"
	"unicode"
)

// withPromptLang은 테스트 동안 프롬프트 언어를 바꾸고 끝나면 원복한다.
func withPromptLang(t *testing.T, l PromptLang) {
	t.Helper()
	prev := SetPromptLang(l)
	t.Cleanup(func() { SetPromptLang(prev) })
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

// attemptSummarySectionForTest는 이력이 있는 Engine의 [이전 시도 요약] 섹션을 만든다.
func attemptSummarySectionForTest() string {
	e := &Engine{AttemptHistory: []AttemptSummary{
		{Attempt: 1, Kind: AttemptKindVerify, Issues: []string{"issue one", "issue two"}},
		{Attempt: 2, Kind: AttemptKindCrash, Issues: []string{"crashed"}},
		{Attempt: 3, Kind: AttemptKindPreVerify, Issues: []string{"test failed"}},
		{Attempt: 4, Kind: AttemptKindTimeout, Issues: []string{"timed out"}},
	}}
	return e.attemptSummarySection()
}

// TestEnglishPromptsContainNoHangul은 en 모드의 모든 프롬프트·섹션·피드백
// 헬퍼 문자열에 한글이 없음을 검사한다.
func TestEnglishPromptsContainNoHangul(t *testing.T) {
	withPromptLang(t, PromptEn)

	w := Work{
		Title:       "Multi-stage feature",
		Requirement: "Build the feature",
		Stages: []WorkStage{
			{Index: 1, Title: "First stage", Status: StageDone, Summary: "First done"},
			{Index: 2, Title: "Second stage"},
		},
	}
	cases := map[string]string{
		"ArchitectPrompt":                ArchitectPrompt("Add a feature"),
		"ArchitectPromptWithAttachment":  ArchitectPromptWithAttachment("Add a feature", &AttachedPlan{Path: "/tmp/plan.md", Content: "plan body"}),
		"BuilderPrompt":                  BuilderPrompt("Add a feature"),
		"BuilderPlanFileHint":            BuilderPlanFileHint("/tmp/plan.json"),
		"VerifierPrompt":                 VerifierPrompt("/tmp/plan.json"),
		"PlannerPrompt":                  PlannerPrompt("Add a feature"),
		"AttachmentRequirement":          AttachmentRequirement("plan.md"),
		"StageRequirement":               StageRequirement(w, w.Stages[1]),
		"ArchitectWorkSection":           ArchitectWorkSection(w, 2, map[int]string{1: "first stage summary"}),
		"ExtraInstructionPrefix":         ExtraInstructionPrefix(),
		"attemptSummarySection":          attemptSummarySectionForTest(),
		"planSchemaErrRetryHeader":       planSchemaErrRetryHeader(1, 3),
		"verifyBugReportRetryHeader":     verifyBugReportRetryHeader(1, 3),
		"verifyFailureFeedbackHeader":    verifyFailureFeedbackHeader(),
		"verifyBugReportExhaustedHeader": verifyBugReportExhaustedHeader(3),
		"preVerifyFailFeedbackHeader":    preVerifyFailFeedbackHeader(),
		"timeoutFeedbackHeader":          timeoutFeedbackHeader("builder", 120),
		"buildErrLogFeedbackHeader":      buildErrLogFeedbackHeader(),
		"execLogLabel":                   execLogLabel(),
		"truncatedFeedbackMarkerText":    truncatedFeedbackMarkerText(),
		"noStructuredIssuesText":         noStructuredIssuesText(),
		"emptyAttemptLineText":           emptyAttemptLineText(),
	}
	for name, s := range cases {
		if hasHangul(s) {
			t.Errorf("%s에 en 모드인데 한글이 있음:\n%s", name, s)
		}
	}
}

// TestEnglishPromptContractTokens는 en 모드에서도 데이터 계약 토큰
// (VERIFICATION_PASSED·next_stages·slug·JSON 키)이 유지되는지 검사한다.
func TestEnglishPromptContractTokens(t *testing.T) {
	withPromptLang(t, PromptEn)

	arch := ArchitectPrompt("req")
	for _, tok := range []string{"title", "slug", "summary", "tasks", "next_stages", "Stage K of N", "reading volume", "about 30 items", "omitted scope"} {
		if !strings.Contains(arch, tok) {
			t.Errorf("ArchitectPrompt(en)에 계약 토큰 %q 없음", tok)
		}
	}
	if got := ArchitectPromptWithAttachment("req", &AttachedPlan{Path: "a.md", Content: "c"}); !strings.Contains(got, "[Attached plan") {
		t.Errorf("첨부 섹션 머리 없음:\n%s", got)
	}
	builder := BuilderPrompt("req")
	for _, tok := range []string{"next_stages", "[Requirement/feedback]", "do not load skills that spawn subagents", "deep-research", "continue from it", "print only the mismatches", "Batch independent lookups", "as soon as you reach it"} {
		if !strings.Contains(builder, tok) {
			t.Errorf("BuilderPrompt(en)에 %q 없음", tok)
		}
	}
	ver := VerifierPrompt("plan.json")
	for _, tok := range []string{"VERIFICATION_PASSED", `"passed"`, `"issues"`, `"fix_requests"`, `"evidence"`, "next_stages"} {
		if !strings.Contains(ver, tok) {
			t.Errorf("VerifierPrompt(en)에 계약 토큰 %q 없음", tok)
		}
	}
	planner := PlannerPrompt("req")
	for _, tok := range []string{"# Title", "<!-- slug:", "login_flow_design"} {
		if !strings.Contains(planner, tok) {
			t.Errorf("PlannerPrompt(en)에 계약 토큰 %q 없음", tok)
		}
	}
}

// TestStageRequirementKoLanguageFixed는 적재 키용 ko 고정 변형이 프롬프트
// 언어와 무관하게 같은 문자열을 돌려주는지 검사한다.
func TestStageRequirementKoLanguageFixed(t *testing.T) {
	w := Work{Title: "T"}
	s := WorkStage{Index: 2, Title: "둘째"}
	want := "T — 2단계: 둘째"

	if got := StageRequirementKo(w, s); got != want {
		t.Errorf("StageRequirementKo(ko) = %q, want %q", got, want)
	}
	withPromptLang(t, PromptEn)
	if got := StageRequirementKo(w, s); got != want {
		t.Errorf("StageRequirementKo(en 모드) = %q — 언어 고정이어야 함", got)
	}
	if got := StageRequirement(w, s); got != "T — Stage 2: 둘째" {
		t.Errorf("StageRequirement(en 모드) = %q", got)
	}
}

func TestExtraInstructionPrefix(t *testing.T) {
	if got := ExtraInstructionPrefix(); got != "\n[추가 지시]: " {
		t.Errorf("ko 접두사 = %q", got)
	}
	withPromptLang(t, PromptEn)
	if got := ExtraInstructionPrefix(); got != "\n[Additional instructions]: " {
		t.Errorf("en 접두사 = %q", got)
	}
}

// TestKoFeedbackHeadersUnchanged는 ko 기본값에서 헬퍼가 기존 리터럴과
// 바이트 단위로 같은지 고정한다(기존 스냅샷과 별도의 회귀 방지).
func TestKoFeedbackHeadersUnchanged(t *testing.T) {
	cases := map[string]string{
		planSchemaErrRetryHeader(1, 3):       "\n\n[기획서 스키마 오류 - 재시도 1/3]:\n",
		verifyBugReportRetryHeader(1, 3):     "\n\n[검증 버그 리포트 - 재시도 1/3]:\n",
		verifyFailureFeedbackHeader():        "\n\n[검증 실패 피드백]:\n",
		verifyBugReportExhaustedHeader(3):    "\n\n[검증 버그 리포트 - 시도 3, 재시도 예산 소진]:\n",
		preVerifyFailFeedbackHeader():        "\n\n[로컬 사전 검증 실패 피드백]:\n",
		timeoutFeedbackHeader("builder", 30): "\n\n[실행 시간 초과 — builder 30초]:\n",
		buildErrLogFeedbackHeader():          "\n\n[빌드 에러 로그 피드백]:\n",
		execLogLabel():                       "실행 로그: ",
		truncatedFeedbackMarkerText():        truncatedFeedbackMarker,
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("ko 헬퍼 값 불일치:\n got %q\nwant %q", got, want)
		}
	}
}

// TestEnglishAttemptFallbacks는 이력 기본값 문구도 en 모드를 따르는지 검사한다.
func TestEnglishAttemptFallbacks(t *testing.T) {
	withPromptLang(t, PromptEn)

	if got := lastNonEmptyLine("\n  \n"); got != "(empty)" {
		t.Errorf("빈 출력 기본값 = %q", got)
	}
	e := &Engine{}
	e.NoteVerdictIssues(nil, nil)
	e.recordAttempt(AttemptKindVerify, "output")
	sec := e.attemptSummarySection()
	if !strings.Contains(sec, "(no structured issues)") {
		t.Errorf("구조화 이슈 없음 기본값 없음:\n%s", sec)
	}
	if hasHangul(sec) {
		t.Errorf("이전 시도 요약(en)에 한글:\n%s", sec)
	}
}
