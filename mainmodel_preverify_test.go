package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// P2-1 로컬 사전 검증 게이트 — Builder 완료 후 Verifier 대신 실행되는 흐름.
// tea.Cmd가 실제 sh 명령을 실행하므로 agent/workflow 단위와 함께 통합 경로를 검증한다.

func seedPreVerifyBuilder(t *testing.T, commands ...string) (MainModel, *fakeEventSink) {
	t.Helper()
	m := setupPipelineTest(t)
	m.cfg.PreVerify = config.PreVerifyConfig{
		Enabled:            true,
		StopOnFirstFailure: true,
		TimeoutSeconds:     10,
		MaxFeedbackBytes:   8000,
		Commands:           commands,
	}
	m.wf.StartTask("원본 요구사항")
	m.wf.Requirement = "원본 요구사항"
	m.wf.BaseRequirement = "원본 요구사항"
	m.wf.Stage = model.StageBuilder
	m.state.Stage = model.StageBuilder
	m.state.Requirement = "원본 요구사항"
	m.currentLogFile = filepath.Join(".dev-flow", "logs", "executions", "preverify-test.log")
	fake := &fakeEventSink{}
	m.events = fake
	return m, fake
}

// Builder 성공 → Verifier PhaseStart 대신 PreVerifyDoneMsg를 돌려준다.
func TestBuilderDoneStartsPreVerify(t *testing.T) {
	m, fake := seedPreVerifyBuilder(t, "true")

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "opencode"})
	m2 := out.(MainModel)
	if cmd == nil {
		t.Fatal("사전 검증 tea.Cmd가 반환되지 않음")
	}
	if !m2.preVerifying || m2.wf.Stage != model.StageBuilder || m2.state.Stage != model.StageBuilder {
		t.Errorf("하위 상태 오류: preVerifying=%v wf=%v state=%v", m2.preVerifying, m2.wf.Stage, m2.state.Stage)
	}
	if !logHas(m2, "🔎 로컬 사전 검증 (1/1): true") {
		t.Errorf("명령 시작 로그 없음: %v", m2.layout.LogPanel.Content())
	}
	if !fake.has(events.EventPreVerifyStarted) {
		t.Error("preverify_started 이벤트 미발행")
	}

	msg, ok := cmd().(model.PreVerifyDoneMsg)
	if !ok {
		t.Fatalf("cmd 결과 = %T, want PreVerifyDoneMsg", cmd())
	}
	if !msg.Result.Passed() {
		t.Errorf("결과 = %+v, want pass", msg.Result.Commands)
	}
}

// 전부 통과 → 기존 Verifier PhaseStart로 진입하고 원문이 실행 로그에 보존된다.
func TestPreVerifyPassedEntersVerifier(t *testing.T) {
	m, fake := seedPreVerifyBuilder(t, "true")
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "opencode"})
	m2 := out.(MainModel)
	msg := cmd().(model.PreVerifyDoneMsg)

	out, cmd = m2.Update(msg)
	m3 := out.(MainModel)
	if m3.preVerifying {
		t.Error("사전 검증 완료 후 preVerifying이 남아 있음")
	}
	if cmd == nil {
		t.Fatal("Verifier 전환 cmd가 반환되지 않음")
	}
	ps, ok := cmd().(model.PhaseStartMsg)
	if !ok || ps.Phase != model.StageVerifier {
		t.Errorf("cmd 결과 = %T %+v, want PhaseStart(verifier)", cmd(), cmd())
	}
	if m3.wf.RetryCount != 0 {
		t.Errorf("RetryCount = %d, want 0 (통과)", m3.wf.RetryCount)
	}
	if !fake.has(events.EventPreVerifyPassed) {
		t.Error("preverify_passed 이벤트 미발행")
	}
	content, err := os.ReadFile(m3.currentLogFile)
	if err != nil || !strings.Contains(string(content), "$ true") {
		t.Errorf("실행 로그에 원문 미보존: err=%v content=%q", err, content)
	}
}

// 실패 → Verifier를 호출하지 않고 Builder를 재시도한다(피드백·이력 포함).
func TestPreVerifyFailureRetriesBuilderWithoutVerifier(t *testing.T) {
	m, fake := seedPreVerifyBuilder(t, `sh -c "echo broken; exit 2"`)
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "opencode"})
	m2 := out.(MainModel)
	msg := cmd().(model.PreVerifyDoneMsg)
	if msg.Result.Passed() {
		t.Fatal("실패 명령이 통과로 판정됨")
	}

	out, cmd = m2.Update(msg)
	m3 := out.(MainModel)
	ps, ok := cmd().(model.PhaseStartMsg)
	if !ok || ps.Phase != model.StageBuilder {
		t.Fatalf("cmd 결과 = %T %+v, want PhaseStart(builder)", cmd(), cmd())
	}
	if m3.wf.RetryCount != 1 || m3.state.RetryCount != 1 {
		t.Errorf("RetryCount(wf/state) = %d/%d, want 1/1", m3.wf.RetryCount, m3.state.RetryCount)
	}
	if !strings.Contains(m3.wf.Requirement, "[로컬 사전 검증 실패 피드백]") || !strings.Contains(m3.wf.Requirement, "broken") {
		t.Errorf("피드백 누락: %q", m3.wf.Requirement)
	}
	if _, ok := m3.wf.StepByKind(workflow.StepVerifier); ok {
		t.Error("Verifier 단계 기록이 생김(호출되면 안 됨)")
	}
	if len(m3.wf.AttemptHistory) != 1 || m3.wf.AttemptHistory[0].Kind != workflow.AttemptKindPreVerify {
		t.Errorf("AttemptHistory = %+v, want preverify 1건", m3.wf.AttemptHistory)
	}
	if !fake.has(events.EventPreVerifyFailed) || !fake.has(events.EventRetryScheduled) {
		t.Error("preverify_failed / retry_scheduled 이벤트 미발행")
	}
	if !logHas(m3, "로컬 사전 검증 실패! Builder 재시도") {
		t.Errorf("재시도 안내 로그 없음: %v", m3.layout.LogPanel.Content())
	}
}

// 예산 소진 → 기존 [다시 시도]/[중단] 선택 대기로 간다.
func TestPreVerifyExhaustedWaitsForDecision(t *testing.T) {
	m, _ := seedPreVerifyBuilder(t, `sh -c "echo broken; exit 2"`)
	m.wf.RetryCount = 3 // MaxRetries=3(기본) 도달
	m.state.RetryCount = 3
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "opencode"})
	m2 := out.(MainModel)
	msg := cmd().(model.PreVerifyDoneMsg)

	out, cmd = m2.Update(msg)
	m3 := out.(MainModel)
	if cmd != nil {
		t.Errorf("대기 상태인데 Phase 전환 cmd가 반환됨: %T", cmd())
	}
	if m3.wf.PendingDecision != "retry:builder" || !m3.layout.InputPanel.ButtonsVisible() {
		t.Errorf("선택 대기 상태 오류: pending=%q buttons=%v", m3.wf.PendingDecision, m3.layout.InputPanel.ButtonsVisible())
	}
}

// preVerify 미설정(Enabled=false) → 기존과 같이 Builder 직후 Verifier로 진입한다.
func TestBuilderDoneWithoutPreVerifyKeepsExistingPath(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.StartTask("원본 요구사항")
	m.wf.Stage = model.StageBuilder
	m.state.Stage = model.StageBuilder

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "opencode"})
	m2 := out.(MainModel)
	if m2.preVerifying {
		t.Error("비활성 설정인데 사전 검증이 시작됨")
	}
	ps, ok := cmd().(model.PhaseStartMsg)
	if !ok || ps.Phase != model.StageVerifier {
		t.Errorf("cmd 결과 = %T %+v, want PhaseStart(verifier)", cmd(), cmd())
	}
}
