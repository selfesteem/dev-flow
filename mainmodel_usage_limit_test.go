package main

import (
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
)

// 사용량 한도 초과 — 예산 미소진·세션 보존·같은 단계 재실행 테스트.

const usageMsg = "Claude AI usage limit reached|1731300000"

func seedStage(t *testing.T, stage model.Stage) MainModel {
	t.Helper()
	m := setupPipelineTest(t)
	m.state.Stage = stage
	m.wf.Stage = stage
	m.state.Requirement = "원본"
	m.wf.Requirement = "원본"
	m.state.Filename = "plan.json"
	m.wf.Filename = "plan.json"
	m.wf.RetryCount = 1
	return m
}

// waitPending은 비동기 세션 저장이 pendingDecision을 기록할 때까지 기다린다.
func waitPending(t *testing.T) config.SessionState {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if s, f, err := config.LoadState(); err == nil && f && s.PendingDecision != "" {
			return s
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("세션에 pendingDecision이 저장되지 않음")
	return config.SessionState{}
}

func assertUsagePaused(t *testing.T, m MainModel, cmd interface{}, wantStage string) {
	t.Helper()
	if cmd != nil {
		t.Error("일시 정지 시 Phase 전환 cmd가 반환되면 안 됨(자동 재시도 금지)")
	}
	if m.wf.PendingDecision != "usage:"+wantStage {
		t.Errorf("PendingDecision = %q, want usage:%s", m.wf.PendingDecision, wantStage)
	}
	if m.wf.RetryCount != 1 {
		t.Errorf("RetryCount = %d, want 1 (예산 미소진)", m.wf.RetryCount)
	}
	if m.wf.Requirement != "원본" {
		t.Errorf("Requirement 변경됨(피드백 누적 금지): %q", m.wf.Requirement)
	}
	if !m.layout.InputPanel.ButtonsVisible() {
		t.Error("[다시 시도]/[중단] 버튼이 표시되지 않음")
	}
	s := waitPending(t)
	if s.PendingDecision != "usage:"+wantStage || string(s.Stage) != wantStage {
		t.Errorf("세션 저장 = stage %q pending %q, want %s", s.Stage, s.PendingDecision, wantStage)
	}
	if s.Requirement != "원본" {
		t.Errorf("세션 Requirement = %q", s.Requirement)
	}
}

func TestVerifierCrashUsageLimitPauses(t *testing.T) {
	m := seedStage(t, model.StageVerifier)
	fake := &fakeEventSink{}
	m.events = fake
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "verifier", ErrorLog: usageMsg})
	m2 := out.(MainModel)
	if cmd != nil {
		t.Fatal("cmd != nil")
	}
	assertUsagePaused(t, m2, nil, "verifier")
	if !fake.has(events.EventStepFailed) {
		t.Error("step_failed 이벤트 미발행")
	}
}

// claude --print가 exit 0으로 한도 메시지만 출력한 경우(판정 없음).
func TestVerifierExitZeroUsageLimitPauses(t *testing.T) {
	m := seedStage(t, model.StageVerifier)
	out, _ := m.Update(model.AgentOutputMsg{Agent: "verifier", Line: usageMsg})
	m = out.(MainModel)
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	if cmd != nil {
		t.Fatal("cmd != nil")
	}
	assertUsagePaused(t, out.(MainModel), nil, "verifier")
}

// Builder 출력(PTY 경로는 ErrorLog가 비어 있음)의 꼬리에서 감지.
func TestBuilderUsageLimitFromOutputPauses(t *testing.T) {
	m := seedStage(t, model.StageBuilder)
	out, _ := m.Update(model.AgentOutputMsg{Agent: "opencode", Line: "Error: 429 Too Many Requests"})
	m = out.(MainModel)
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "opencode"})
	if cmd != nil {
		t.Fatal("cmd != nil")
	}
	assertUsagePaused(t, out.(MainModel), nil, "builder")
}

// Architect는 `| tee` 때문에 exit 0 — 기획서 파일에 한도 메시지만 남는다.
func TestArchitectUsageLimitInPlanPauses(t *testing.T) {
	m := seedStage(t, model.StageArchitect)
	writeFile(t, "plan.json", usageMsg+"\n")
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "claude"})
	if cmd != nil {
		t.Fatal("cmd != nil")
	}
	assertUsagePaused(t, out.(MainModel), nil, "architect")
}

// 일반 크래시는 기존 재시도 경로를 유지한다(회귀 방지).
func TestVerifierPlainCrashStillRetries(t *testing.T) {
	m := seedStage(t, model.StageVerifier)
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "verifier", ErrorLog: "panic: boom"})
	m2 := out.(MainModel)
	if cmd == nil || m2.wf.RetryCount != 2 || m2.wf.PendingDecision != "" {
		t.Errorf("일반 크래시 재시도 경로 회귀: cmd=%v retry=%d pending=%q", cmd != nil, m2.wf.RetryCount, m2.wf.PendingDecision)
	}
}

// [다시 시도]: 예산 연장 없이 실패했던 같은 단계(verifier)를 재실행한다.
func TestUsageRetryRerunsSameStageWithoutBudgetChange(t *testing.T) {
	m := seedStage(t, model.StageVerifier)
	m.wf.PendingDecision = "usage:verifier"
	m.layout.InputPanel.ShowRetryButtons()
	before := m.wf.MaxRetries

	out, cmd := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonRetry})
	m2 := out.(MainModel)
	if cmd == nil {
		t.Fatal("재실행 cmd가 반환되어야 함")
	}
	if msg, ok := cmd().(model.PhaseStartMsg); !ok || msg.Phase != model.StageVerifier {
		t.Errorf("재실행 단계 = %#v, want VERIFIER", cmd())
	}
	if m2.wf.MaxRetries != before {
		t.Errorf("MaxRetries = %d, want %d (연장 없음)", m2.wf.MaxRetries, before)
	}
	if m2.wf.PendingDecision != "" {
		t.Errorf("PendingDecision 미해제: %q", m2.wf.PendingDecision)
	}
}

// 재시작: usage 대기 세션은 선택 UI로 복구된다.
func TestUsagePendingRestoredOnRestart(t *testing.T) {
	setupPipelineTest(t) // cwd 격리만 재사용
	m := NewMainModel(config.DefaultConfig(), config.SessionState{
		Stage:           "builder",
		Requirement:     "R",
		Filename:        "F",
		PendingDecision: "usage:builder",
	})
	if m.wf.PendingDecision != "usage:builder" {
		t.Errorf("복구된 PendingDecision = %q", m.wf.PendingDecision)
	}
	if !m.layout.InputPanel.ButtonsVisible() {
		t.Error("복구 시 선택 버튼이 표시되지 않음")
	}
}

// JSON 판정이 있는 실제 검증 실패는 본문에 한도 문구가 있어도 기존 재시도 경로다(오탐 방지).
func TestVerifierJSONFailureMentioningRateLimitRetries(t *testing.T) {
	m := seedStage(t, model.StageVerifier)
	out, _ := m.Update(model.AgentOutputMsg{Agent: "verifier", Line: `{"passed": false, "issues": ["rate limit exceeded 처리 누락"], "fix_requests": ["429 처리"], "evidence": []}`})
	m = out.(MainModel)
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m2 := out.(MainModel)
	if cmd == nil || m2.wf.PendingDecision != "" || m2.wf.RetryCount != 2 {
		t.Errorf("JSON 실패 판정이 일시 정지로 오인됨: cmd=%v pending=%q retry=%d", cmd != nil, m2.wf.PendingDecision, m2.wf.RetryCount)
	}
}
