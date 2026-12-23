package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// Stage5 T3 — 출력 계약 배선: Architect 스키마 검증 + 원문 보존,
// Verifier JSON 판정 우선.

const validPlan = `{"title": "테스트 기획", "summary": "요약", "tasks": [{"id": "T1"}]}`

// writeValidPlanFile은 Stage5 검증 게이트 통과용 기획서 파일을 기록한다
// (architect 완료 경로 테스트의 공통 전제).
func writeValidPlanFile(t *testing.T, filename string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte(validPlan), 0o644); err != nil {
		t.Fatal(err)
	}
}

func seedArchitectReady(t *testing.T, planContent string) MainModel {
	t.Helper()
	m := setupPipelineTest(t)
	m.state.Stage = model.StageArchitect
	m.wf.Stage = model.StageArchitect
	m.wf.Requirement = "원본 요구사항"
	m.wf.Filename = "plans/AI_PLAN_TEST_TEMP.json"
	m.state.Filename = m.wf.Filename
	if err := os.MkdirAll("plans", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.wf.Filename, []byte(planContent), 0o644); err != nil {
		t.Fatal(err)
	}
	return m
}

// 유효한 기획서 → 미리보기 + HITL 진행(기존 흐름 유지).
func TestArchitectValidPlanGoesHITL(t *testing.T) {
	m := seedArchitectReady(t, validPlan)
	m.wf.BeginStep(workflow.StepArchitect) // PhaseStart와 동일한 단계 시드

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "claude"})
	_ = out
	if cmd == nil {
		t.Fatal("HITL 진행 cmd가 반환되어야 함")
	}
	if _, ok := cmd().(model.PhaseStartMsg); !ok {
		t.Fatalf("cmd 실행 결과 타입 = %T", cmd())
	}
	if _, err := os.Stat(m.wf.Filename + ".raw.txt"); err == nil {
		t.Error("유효한 기횅서인데 원문 보존 파일이 생성됨")
	}
	if s, ok := m.wf.StepByKind(workflow.StepArchitect); !ok || s.Status != workflow.StepPassed {
		t.Errorf("architect 단계 상태 = %+v ok=%v, want PASSED", s, ok)
	}
}

// 무효한 기획서 → 원문 .raw.txt 보존 + Architect 재시도(스키마 오류 피드백).
func TestArchitectInvalidPlanRetriesAndPreservesRaw(t *testing.T) {
	m := seedArchitectReady(t, "이것은 JSON이 아닌 기획 텍스트")
	fake := &fakeEventSink{}
	m.events = fake

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "claude"})
	_ = out

	if cmd == nil {
		t.Fatal("재시도 cmd가 반환되어야 함")
	}
	if ps, ok := cmd().(model.PhaseStartMsg); !ok || ps.Phase != model.StageArchitect {
		t.Fatalf("재시도 대상 불일치: %v", cmd())
	}

	raw, err := os.ReadFile(m.wf.Filename + ".raw.txt")
	if err != nil {
		t.Fatal("원문 보존 파일 미생성 (파싱 실패 시 원문 보존 제약 위반)")
	}
	if string(raw) != "이것은 JSON이 아닌 기획 텍스트" {
		t.Errorf("보존된 원문 불일치: %q", raw)
	}
	if !strings.Contains(m.wf.Requirement, "[기획서 스키마 오류 - 재시도 1/3]") {
		t.Errorf("스키마 오류 피드백 누락: %q", m.wf.Requirement)
	}
	if !strings.Contains(m.wf.Requirement, "원본 요구사항") {
		t.Errorf("기준 요구사항 유지 안 됨: %q", m.wf.Requirement)
	}
	if !fake.has(events.EventStepFailed) || !fake.has(events.EventRetryScheduled) {
		t.Errorf("step_failed/retry_scheduled 미발행: %v", fake.evs)
	}
}

// 무효한 기획서 반복(예산 소진) → 중단 대신 HITL 진입([기획수정] 안내).
func TestArchitectPlanInvalidExhaustedGoesHITL(t *testing.T) {
	m := seedArchitectReady(t, "{broken json")
	m.wf.RetryCount = 3 // MaxRetries=3 도달

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "claude"})
	_ = out

	if cmd == nil {
		t.Fatal("HITL 안내 cmd가 반환되어야 함")
	}
	if ps, ok := cmd().(model.PhaseStartMsg); !ok || ps.Phase != model.StageHITL {
		t.Fatalf("소진 후 진로 불일치: %v (want HITL)", cmd())
	}
	if _, err := os.Stat(m.wf.Filename + ".raw.txt"); err != nil {
		t.Error("소진 경로에서도 원문이 보존되어야 함")
	}
}

// Verifier JSON 판정 우선: passed=false JSON + 본문 VERIFICATION_PASSED 언급 → 실패,
// 피드백은 구조화 항목(Issues/FixRequests)을 포함한다.
func TestVerifierVerdictJSONPriority(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageVerifier
	m.wf.Stage = model.StageVerifier
	m.wf.Requirement = "원본"
	m.state.VerifierOutput = []string{
		"검토 중 VERIFICATION_PASSED 문구가 언급되었다.",
		`{"passed": false, "issues": ["테스트 미작성"], "fix_requests": ["테스트 추가"], "evidence": "go test 실패"}`,
	}

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	_ = out

	if cmd == nil {
		t.Fatal("JSON 실패 판정 시 Builder 재시도 cmd가 반환되어야 함")
	}
	if ps, ok := cmd().(model.PhaseStartMsg); !ok || ps.Phase != model.StageBuilder {
		t.Fatalf("재시도 대상 불일치: %v", cmd())
	}
	if !strings.Contains(m.wf.Requirement, "테스트 미작성") {
		t.Errorf("구조화 이슈가 피드백에 없음: %q", m.wf.Requirement)
	}
	if !strings.Contains(m.wf.Requirement, "테스트 추가") {
		t.Errorf("수정 요청이 피드백에 없음: %q", m.wf.Requirement)
	}
	if !strings.Contains(m.wf.Requirement, "[검증 버그 리포트 - 재시도 1/3]") {
		t.Errorf("기존 피드백 헤더 유지 안 됨: %q", m.wf.Requirement)
	}
}

// 구형 문자열 방식(VERIFICATION_PASSED만)도 통과 처리(폴백 호환 제약).
func TestVerifierLegacyStringStillPasses(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageVerifier
	m.wf.Stage = model.StageVerifier
	m.wf.Requirement = "원본"
	m.state.VerifierOutput = []string{"검증 결과 이상 없음", "VERIFICATION_PASSED"}

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	_ = out

	if cmd == nil {
		t.Fatal("폴백 통과 시 커밋 리뷰 cmd가 반환되어야 함 (구형 CLI 호환)")
	}
	if m.wf.RetryCount != 0 {
		t.Errorf("통과했는데 RetryCount = %d", m.wf.RetryCount)
	}
}

// 원문 보존 파일 경로 규약 — plans/{동일이름}.raw.txt.
func TestRawPreservationPathConvention(t *testing.T) {
	m := seedArchitectReady(t, "nope")
	m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "claude"})

	want := filepath.Join("plans", "AI_PLAN_TEST_TEMP.json.raw.txt")
	if _, err := os.Stat(want); err != nil {
		t.Errorf("보존 경로 규약 불일치: %v (want %s)", err, want)
	}
}

// Verifier 구조화 피드백이 Builder 프롬프트에 실제로 전달되는지(리뷰 I1 —
// wf.Requirement 저장만으로 끝나면 피드백 루프가 닫히지 않는다).
func TestVerifierFeedbackReachesBuilderPrompt(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageVerifier
	m.wf.Stage = model.StageVerifier
	m.wf.Requirement = "원본"
	m.state.VerifierOutput = []string{
		`{"passed": false, "issues": ["테스트 미작성"], "fix_requests": ["테스트 추가"], "evidence": "go test 실패"}`,
	}

	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m2 := out.(MainModel)

	prompt := m2.builderPrompt()
	for _, want := range []string{"테스트 미작성", "테스트 추가", "go test 실패"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("Builder 프롬프트에 %q 누락: %q", want, prompt)
		}
	}
	if !strings.Contains(prompt, "JSON 기획 파일") {
		t.Errorf("기존 기획 파일 지시가 사라짐: %q", prompt)
	}
}

// 예산 소진 후 HITL 진입 시 [실행/승인]이 아닌 [기획수정]에 포커스(리뷰 I3).
func TestPlanInvalidExhaustionFocusesModify(t *testing.T) {
	m := seedArchitectReady(t, "{broken json")
	m.wf.RetryCount = 3

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "claude"})
	ps, ok := cmd().(model.PhaseStartMsg)
	if !ok || ps.Phase != model.StageHITL {
		t.Fatalf("HITL 전이 없음: %v", cmd())
	}
	if !ps.PlanInvalid {
		t.Fatal("PhaseStartMsg에 PlanInvalid 플래그 없음")
	}

	out2, _ := out.(MainModel).Update(ps)
	m3 := out2.(MainModel)
	if got := m3.layout.InputPanel.FocusedButton(); got != layout.ButtonModify {
		t.Errorf("포커스된 버튼 = %v, want ButtonModify", got)
	}
	for _, l := range m3.layout.LogPanel.Content() {
		if strings.Contains(l, "스키마 검증을 통과하지 못했습니다") {
			return
		}
	}
	t.Errorf("무효 기획서 HITL 안내 문구 없음: %v", m3.layout.LogPanel.Content())
}

// 원문 보존 쓰기 실패가 조용히 무시되지 않는다(리뷰 I5) — 대상 경로를
// 디렉터리로 만들어 쓰기 실패를 결정론적으로 유도.
func TestRawPreservationFailureSurfaced(t *testing.T) {
	m := seedArchitectReady(t, "{broken json")
	if err := os.MkdirAll(m.wf.Filename+".raw.txt", 0o755); err != nil {
		t.Fatal(err)
	}

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "claude"})
	if cmd == nil {
		t.Fatal("보존 실패와 무관하게 재시도는 계속되어야 함")
	}

	m2 := out.(MainModel)
	surfaced := false
	for _, l := range m2.layout.LogPanel.Content() {
		if strings.Contains(l, "원문 보존 실패") {
			surfaced = true
		}
	}
	if !surfaced {
		t.Errorf("보존 실패가 로그에 표시되지 않음: %v", m2.layout.LogPanel.Content())
	}
}

// T5 확장 로드맵 문서 존재·5개 영역 기술 검증(리뷰 커버리지 노트 —
// 수동 검증 항목 4 중 자동화 가능한 부분).
func TestFutureExtensionsDocCoversFiveAreas(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoDir, "docs/future-extensions.md"))
	if err != nil {
		t.Fatalf("docs/future-extensions.md 없음: %v", err)
	}
	content := string(data)
	for _, area := range []string{"PostgreSQL", "Redis", "MCP", "Memory", "Agent Mesh"} {
		if !strings.Contains(content, area) {
			t.Errorf("확장 로드맵에 %s 영역 누락", area)
		}
	}
}
