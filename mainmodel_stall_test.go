package main

import (
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// P2-2 무응답(Stall) 감지·사용자 선택·단계 제한시간 배선 테스트.

func seedStallTest(t *testing.T) (MainModel, *fakeEventSink) {
	t.Helper()
	m := setupPipelineTest(t)
	m.wf.StartTask("원본 요구사항")
	m.wf.Requirement = "원본 요구사항"
	m.wf.BaseRequirement = "원본 요구사항"
	m.wf.Stage = model.StageBuilder
	m.state.Stage = model.StageBuilder
	m.state.SpinnerActive = true
	m.currentAgentName = "opencode"
	m.progress.Start(time.Now().Add(-time.Hour)) // 오래 전 시작 — 감지 조건 즉시 충족
	fake := &fakeEventSink{}
	m.events = fake
	return m, fake
}

// 미설정(StallSeconds=0)이면 heartbeat만 남고 버튼·kill·이벤트가 없다.
func TestStallDisabledKeepsHeartbeatOnly(t *testing.T) {
	m, fake := seedStallTest(t)

	out, _ := m.Update(model.SpinnerTickMsg{})
	m2 := out.(MainModel)

	if m2.stallActive || m2.timedOutStage != "" || m2.layout.InputPanel.ButtonsVisible() {
		t.Errorf("비활성 설정인데 선택 UI/kill 상태가 켜짐: stall=%v timeout=%q buttons=%v",
			m2.stallActive, m2.timedOutStage, m2.layout.InputPanel.ButtonsVisible())
	}
	if fake.has(events.EventStallDetected) || fake.has(events.EventStageTimeout) {
		t.Error("비활성 설정인데 stall/timeout 이벤트 발행")
	}
	if !logHas(m2, "⏳ 진행 중") {
		t.Errorf("기존 heartbeat 로그 없음: %v", m2.layout.LogPanel.Content())
	}
}

// 임계값 도달 → 버튼 표시,但没有 프로세스 종료(여기서는 flag로 확인).
func TestStallDetectionShowsButtonsWithoutKill(t *testing.T) {
	m, fake := seedStallTest(t)
	m.cfg.Timeouts.StallSeconds = 5

	out, _ := m.Update(model.SpinnerTickMsg{})
	m2 := out.(MainModel)

	if !m2.stallActive || m2.stallStage != "builder" || m2.timedOutStage != "" {
		t.Fatalf("Stall 상태 오류: active=%v stage=%q timeout=%q", m2.stallActive, m2.stallStage, m2.timedOutStage)
	}
	if !m2.layout.InputPanel.ButtonsVisible() {
		t.Error("Stall 버튼이 표시되지 않음")
	}
	if !fake.has(events.EventStallDetected) {
		t.Error("stall_detected 이벤트 미발행")
	}
	if !logHas(m2, "⚠️ 무응답 5초") || !logHas(m2, "프로세스는 계속 실행 중입니다") {
		t.Errorf("Stall 안내 로그 없음: %v", m2.layout.LogPanel.Content())
	}
	// 도움말에도 버튼 의미가 노출된다.
	found := false
	for _, h := range m2.helpEntries() {
		if strings.Contains(h.Key, "강제 종료 후 재시도") {
			found = true
		}
	}
	if !found {
		t.Error("도움말에 Stall 버튼 안내 없음")
	}
}

// [계속 대기]는 상태만 닫고 무응답 기준 시각을 갱신한다 — kill 표시는 없다.
func TestStallWaitResetsWithoutKill(t *testing.T) {
	m, _ := seedStallTest(t)
	m.cfg.Timeouts.StallSeconds = 5
	out, _ := m.Update(model.SpinnerTickMsg{})
	m = out.(MainModel)

	m.handleButtonAction(layout.ButtonStallWait)
	if m.stallActive || m.stallStage != "" || m.timedOutStage != "" || m.layout.InputPanel.ButtonsVisible() {
		t.Fatalf("계속 대기 후 상태 오류: active=%v stage=%q timeout=%q buttons=%v",
			m.stallActive, m.stallStage, m.timedOutStage, m.layout.InputPanel.ButtonsVisible())
	}
	// 기준 시각이 갱신됐으므로 즉시 재알림하지 않고, 5초 지나면 다시 감지한다.
	out, _ = m.Update(model.SpinnerTickMsg{})
	m2 := out.(MainModel)
	if m2.stallActive {
		t.Error("계속 대기 직후에 재알림됨")
	}
	m2.progress.LastOutputAt = time.Now().Add(-6 * time.Second)
	out, _ = m2.Update(model.SpinnerTickMsg{})
	m3 := out.(MainModel)
	if !m3.stallActive {
		t.Error("갱신 기준에서 5초 경과 후 재알림 실패")
	}
}

// [강제 종료 후 재시도] → timeout 표시 → Builder 재시도(Verifier로 가지 않음).
func TestStallKillRetriesSameStep(t *testing.T) {
	m, fake := seedStallTest(t)
	m.cfg.Timeouts.StallSeconds = 5
	out, _ := m.Update(model.SpinnerTickMsg{})
	m = out.(MainModel)

	m.handleButtonAction(layout.ButtonStallKill)
	if m.timedOutStage != "builder" || m.stallActive {
		t.Fatalf("강제 종료 표시 오류: timeout=%q stall=%v", m.timedOutStage, m.stallActive)
	}
	if !fake.has(events.EventStageTimeout) {
		t.Error("stage_timeout 이벤트 미발행")
	}

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: -1, Agent: "opencode", ErrorLog: "signal: terminated"})
	m2 := out.(MainModel)
	if cmd == nil {
		t.Fatal("재시도 cmd가 반환되지 않음")
	}
	ps, ok := cmd().(model.PhaseStartMsg)
	if !ok || ps.Phase != model.StageBuilder {
		t.Errorf("cmd 결과 = %T %+v, want PhaseStart(builder)", cmd(), cmd())
	}
	if m2.wf.RetryCount != 1 || m2.timedOutStage != "" {
		t.Errorf("재시도 상태 오류: retry=%d timeout=%q", m2.wf.RetryCount, m2.timedOutStage)
	}
	if !strings.Contains(m2.wf.Requirement, "[실행 시간 초과 — builder") {
		t.Errorf("시간 초과 피드백 없음: %q", m2.wf.Requirement)
	}
	if _, ok := m2.wf.StepByKind(workflow.StepVerifier); ok {
		t.Error("Verifier 단계 기록이 생김")
	}
}

// 단계 제한시간 초과 → 확인 없이 timeout 표시 → 같은 단계 재시도.
func TestStageTimeoutAutoRetries(t *testing.T) {
	m, fake := seedStallTest(t)
	m.cfg.Timeouts.Stages = map[string]int{"builder": 1}

	out, _ := m.Update(model.SpinnerTickMsg{})
	m = out.(MainModel)
	if m.timedOutStage != "builder" || m.timedOutSeconds != 1 {
		t.Fatalf("제한시간 감지 실패: stage=%q seconds=%d", m.timedOutStage, m.timedOutSeconds)
	}
	if m.stallActive || m.layout.InputPanel.ButtonsVisible() {
		t.Error("자동 제한시간 초과에서 선택 버튼이 뜨면 안 됨")
	}
	if !fake.has(events.EventStageTimeout) {
		t.Error("stage_timeout 이벤트 미발행")
	}
	if !logHas(m, "실행 시간 초과(1초)") {
		t.Errorf("제한시간 로그 없음: %v", m.layout.LogPanel.Content())
	}

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: -1, Agent: "opencode", ErrorLog: "signal: terminated"})
	m2 := out.(MainModel)
	ps, ok := cmd().(model.PhaseStartMsg)
	if !ok || ps.Phase != model.StageBuilder {
		t.Fatalf("cmd 결과 = %T %+v, want PhaseStart(builder)", cmd(), cmd())
	}
	if m2.wf.RetryCount != 1 {
		t.Errorf("RetryCount = %d, want 1", m2.wf.RetryCount)
	}
}

// Architect 제한시간 초과는 crash:architect 대기 경로를 재사용한다(예산 미소진).
func TestArchitectTimeoutUsesCrashPath(t *testing.T) {
	m, _ := seedStallTest(t)
	m.cfg.Timeouts.Stages = map[string]int{"architect": 1}
	m.currentAgentName = "claude"
	m.wf.Stage = model.StageArchitect
	m.state.Stage = model.StageArchitect

	out, _ := m.Update(model.SpinnerTickMsg{})
	m = out.(MainModel)
	if m.timedOutStage != "architect" {
		t.Fatalf("제한시간 감지 실패: stage=%q", m.timedOutStage)
	}
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: -1, Agent: "claude", ErrorLog: "signal: terminated"})
	m2 := out.(MainModel)
	if cmd != nil {
		t.Errorf("대기 상태인데 cmd 반환: %T", cmd())
	}
	if m2.wf.PendingDecision != workflow.PendingCrash+":architect" || !m2.layout.InputPanel.ButtonsVisible() {
		t.Errorf("crash 대기 상태 오류: pending=%q buttons=%v", m2.wf.PendingDecision, m2.layout.InputPanel.ButtonsVisible())
	}
	if m2.wf.RetryCount != 0 {
		t.Errorf("RetryCount = %d, want 0 (architect crash 경로는 예산 미소진)", m2.wf.RetryCount)
	}
}
