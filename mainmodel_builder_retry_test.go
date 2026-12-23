package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// Builder 진입 문구 — 첫 구현은 기존 문구 그대로, 검증/사전 검증 실패 뒤 재진입은
// 재시도 문구(이유·회차)로 구별한다(workflow.BuilderRetryContext 판정).

func seedBuilderModel(t *testing.T) MainModel {
	t.Helper()
	m := setupPipelineTest(t)
	m.wf.StartTask("원본 요구사항")
	m.wf.Requirement = "원본 요구사항"
	m.wf.Filename = "plans/AI_PLAN_TEST_TEMP.json"
	m.state.Requirement = "원본 요구사항"
	return m
}

// builderPhaseStart는 PhaseStartMsg(Builder)를 흘려 보내고 갱신된 모델을 돌려준다.
func builderPhaseStart(m MainModel) MainModel {
	out, _ := m.Update(model.PhaseStartMsg{Phase: model.StageBuilder})
	return out.(MainModel)
}

// (a) 첫 진입 — 로그 제목·첫 줄·하단 라벨이 기존 첫 구현 문구와 같다.
func TestBuilderPhaseStartFirstRunMessages(t *testing.T) {
	m := seedBuilderModel(t)
	m2 := builderPhaseStart(m)

	if got, want := m2.layout.LogPanel.Title(), "🛠️ Phase 2: Builder (OpenCode)"; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}
	if !logHas(m2, "🛠️ Phase 2: 코드 구현 시작...") {
		t.Errorf("첫 구현 시작 로그 없음: %v", m2.layout.LogPanel.Content())
	}
	if logHas(m2, "재시도") || logHas(m2, "🔁") {
		t.Errorf("첫 구현에 재시도 문구가 섞임: %v", m2.layout.LogPanel.Content())
	}
	if _, _, color := m2.builderStageMessages(); color != lipgloss.Color("51") {
		t.Errorf("첫 구현 제목 색 = %v, want 51", color)
	}

	m2.setBuilderStageLabel()
	if got := m2.layout.InputPanel.GetLabel(); !strings.Contains(got, "Phase 2: 코드 구현 중...") {
		t.Errorf("하단 라벨 = %q, want 첫 구현 진행 문구", got)
	}
}

// (b) 검증 실패 뒤 Builder 재진입 — 재시도 문구·회차(재시도 1/3)·검증 실패 이유.
func TestBuilderPhaseStartRetryAfterVerifierFailure(t *testing.T) {
	m := seedBuilderModel(t)
	m.state.Stage = model.StageVerifier
	m.wf.Stage = model.StageVerifier
	m.state.SpinnerActive = true
	m.state.VerifierOutput = []string{"이슈: X 미구현"}

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m2 := out.(MainModel)
	if cmd == nil {
		t.Fatal("재시도 PhaseStartMsg cmd 미반환")
	}
	if m2.state.Stage != model.StageBuilder || m2.wf.RetryCount != 1 {
		t.Fatalf("재진입 상태 오류: stage=%v retry=%d", m2.state.Stage, m2.wf.RetryCount)
	}
	if len(m2.wf.AttemptHistory) != 1 || m2.wf.AttemptHistory[0].Kind != workflow.AttemptKindVerify {
		t.Fatalf("AttemptHistory = %+v, want verify 1건", m2.wf.AttemptHistory)
	}

	// 파이프라인이 실제로 되돌려주는 PhaseStartMsg로 재진입 문구를 확인한다.
	ps, ok := cmd().(model.PhaseStartMsg)
	if !ok || ps.Phase != model.StageBuilder {
		t.Fatalf("cmd 결과 = %T, want PhaseStartMsg(builder)", cmd())
	}
	m3 := builderPhaseStart(m2)
	if got, want := m3.layout.LogPanel.Title(), "🔁 Phase 2: Builder 재시도 1/3 — 검증 실패 수정 (OpenCode)"; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}
	if !logHas(m3, "🔁 Phase 2: 검증 실패 수정 재구현 시작 (재시도 1/3)...") {
		t.Errorf("재시도 시작 로그 없음: %v", m3.layout.LogPanel.Content())
	}
	if logHas(m3, "🛠️ Phase 2: 코드 구현 시작") {
		t.Errorf("재진입에 첫 구현 시작 로그가 남음: %v", m3.layout.LogPanel.Content())
	}
	if _, _, color := m3.builderStageMessages(); color != lipgloss.Color("208") {
		t.Errorf("재시도 제목 색 = %v, want 208", color)
	}

	m3.setBuilderStageLabel()
	if got := m3.layout.InputPanel.GetLabel(); !strings.Contains(got, "Phase 2: 검증 실패 수정 중 (재시도 1/3)...") {
		t.Errorf("하단 라벨 = %q, want 재시도 진행 문구", got)
	}
}

// (c) 사전 검증 실패 뒤 재진입 — 로컬 검증 실패 이유가 문구에 나온다.
func TestBuilderPhaseStartRetryAfterPreVerifyFailure(t *testing.T) {
	m, _ := seedPreVerifyBuilder(t, `sh -c "echo broken; exit 2"`)
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "opencode"})
	m2 := out.(MainModel)
	msg, ok := cmd().(model.PreVerifyDoneMsg)
	if !ok {
		t.Fatalf("cmd 결과 = %T, want PreVerifyDoneMsg", cmd())
	}
	if msg.Result.Passed() {
		t.Fatal("실패 명령이 통과로 판정됨")
	}

	out, cmd = m2.Update(msg)
	m3 := out.(MainModel)
	ps, ok := cmd().(model.PhaseStartMsg)
	if !ok || ps.Phase != model.StageBuilder {
		t.Fatalf("cmd 결과 = %T, want PhaseStartMsg(builder)", cmd())
	}
	if len(m3.wf.AttemptHistory) != 1 || m3.wf.AttemptHistory[0].Kind != workflow.AttemptKindPreVerify {
		t.Fatalf("AttemptHistory = %+v, want preverify 1건", m3.wf.AttemptHistory)
	}

	m4 := builderPhaseStart(m3)
	if got, want := m4.layout.LogPanel.Title(), "🔁 Phase 2: Builder 재시도 1/3 — 로컬 검증 실패 수정 (OpenCode)"; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}
	if !logHas(m4, "🔁 Phase 2: 로컬 검증 실패 수정 재구현 시작 (재시도 1/3)...") {
		t.Errorf("재시도 시작 로그 없음: %v", m4.layout.LogPanel.Content())
	}

	m4.setBuilderStageLabel()
	if got := m4.layout.InputPanel.GetLabel(); !strings.Contains(got, "Phase 2: 로컬 검증 실패 수정 중 (재시도 1/3)...") {
		t.Errorf("하단 라벨 = %q, want 재시도 진행 문구", got)
	}
}

// 예산 소진 뒤 [다시 시도]로 재진입(RetryCount > MaxRetries) — 상한 없는 추가 재시도 문구.
func TestBuilderPhaseStartExtraRetryAfterBudgetExtension(t *testing.T) {
	m := seedBuilderModel(t)
	m.wf.AttemptHistory = []workflow.AttemptSummary{{Attempt: 4, Kind: workflow.AttemptKindVerify, Issues: []string{"x"}}}
	m.wf.RetryCount = 4
	m.wf.MaxRetries = 3

	m2 := builderPhaseStart(m)
	if got, want := m2.layout.LogPanel.Title(), "🔁 Phase 2: Builder 추가 재시도 4 — 검증 실패 수정 (OpenCode)"; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}
	if !logHas(m2, "🔁 Phase 2: 검증 실패 수정 재구현 시작 (추가 재시도 4)...") {
		t.Errorf("추가 재시도 시작 로그 없음: %v", m2.layout.LogPanel.Content())
	}
	if logHas(m2, "재시도 4/3") {
		t.Errorf("상한 없는 재진입에 N/M 회차가 노출됨: %v", m2.layout.LogPanel.Content())
	}
	if _, _, color := m2.builderStageMessages(); color != lipgloss.Color("208") {
		t.Errorf("추가 재시도 제목 색 = %v, want 208", color)
	}

	m2.setBuilderStageLabel()
	if got := m2.layout.InputPanel.GetLabel(); !strings.Contains(got, "Phase 2: 검증 실패 수정 중 (추가 재시도 4)...") {
		t.Errorf("하단 라벨 = %q, want 추가 재시도 진행 문구", got)
	}
}

// (d) 새 작업(resetWorkflow) 뒤 — 다시 첫 구현 문구가 나온다.
func TestBuilderPhaseStartFirstRunAgainAfterResetWorkflow(t *testing.T) {
	m := seedBuilderModel(t)
	m.wf.AttemptHistory = []workflow.AttemptSummary{{Attempt: 1, Kind: workflow.AttemptKindVerify, Issues: []string{"x"}}}
	m.wf.RetryCount = 1

	retryModel := builderPhaseStart(m)
	if got := retryModel.layout.LogPanel.Title(); !strings.Contains(got, "재시도 1/3") {
		t.Fatalf("전제 오류: 재시도 문구가 나오지 않음 %q", got)
	}

	m2 := builderPhaseStart(m)
	m2.resetWorkflow()
	m2.layout.LogPanel.Clear() // 실제 흐름과 동일 — 새 작업은 Architect 진입 시 로그를 비운다
	m3 := builderPhaseStart(m2)
	if got, want := m3.layout.LogPanel.Title(), "🛠️ Phase 2: Builder (OpenCode)"; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}
	if !logHas(m3, "🛠️ Phase 2: 코드 구현 시작...") || logHas(m3, "재시도") {
		t.Errorf("새 작업 뒤 문구 오류: %v", m3.layout.LogPanel.Content())
	}
}

// 영문 카탈로그 — 재시도 문구가 en으로 나온다(언어는 테스트 후 복원).
func TestBuilderPhaseStartRetryMessagesEnglish(t *testing.T) {
	// 언어는 프로세스 전역 상태 — 테스트 후 한국어(기본)로 복원한다.
	i18n.SetLang(i18n.LangEn)
	defer i18n.SetLang(i18n.LangKo)

	m := seedBuilderModel(t)
	m.wf.AttemptHistory = []workflow.AttemptSummary{{Attempt: 2, Kind: workflow.AttemptKindVerify, Issues: []string{"x"}}}
	m.wf.RetryCount = 2
	m.wf.MaxRetries = 3

	m2 := builderPhaseStart(m)
	if got, want := m2.layout.LogPanel.Title(), "🔁 Phase 2: Builder retry 2/3 — Fixing verification failure (OpenCode)"; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}
	if !logHas(m2, "🔁 Phase 2: Fixing verification failure rebuild started (retry 2/3)...") {
		t.Errorf("en 시작 로그 없음: %v", m2.layout.LogPanel.Content())
	}
}
