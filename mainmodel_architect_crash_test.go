package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
)

// Architect/Planner 비정상 종료(exit≠0) — 멈추지 않고 [다시 시도]/[중단] 선택을 제공한다.

func assertCrashPaused(t *testing.T, m MainModel, cmd tea.Cmd) config.SessionState {
	t.Helper()
	if cmd != nil {
		t.Error("비정상 종료 시 자동 재시도 cmd가 반환되면 안 됨")
	}
	if m.wf.PendingDecision != "crash:architect" {
		t.Errorf("PendingDecision = %q, want crash:architect", m.wf.PendingDecision)
	}
	if m.wf.RetryCount != 1 || m.wf.Requirement != "원본" && m.wf.Requirement != planReq {
		t.Errorf("예산/요구사항 변경됨: retry=%d req=%q", m.wf.RetryCount, m.wf.Requirement)
	}
	if !m.layout.InputPanel.ButtonsVisible() {
		t.Error("[다시 시도]/[중단] 버튼이 표시되지 않음")
	}
	if !logHas(m, "비정상 종료") {
		t.Errorf("로그에 비정상 종료 안내 없음: %v", m.layout.LogPanel.Content())
	}
	s := waitPending(t)
	if s.PendingDecision != "crash:architect" || string(s.Stage) != "architect" {
		t.Errorf("세션 = stage %q pending %q", s.Stage, s.PendingDecision)
	}
	return s
}

func TestArchitectCrashPausesWithChoice(t *testing.T) {
	m := seedStage(t, model.StageArchitect)
	fake := &fakeEventSink{}
	m.events = fake
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 3, Agent: "claude", ErrorLog: "architect: simulated crash"})
	m2 := out.(MainModel)
	assertCrashPaused(t, m2, cmd)
	if !logHas(m2, "architect: simulated crash") {
		t.Error("에러 내용이 로그 패널에 표시되지 않음")
	}
	if !fake.has(events.EventStepFailed) {
		t.Error("step_failed 이벤트 미발행")
	}
}

func TestPlannerCrashPausesWithChoice(t *testing.T) {
	m := seedPlanStage(t, model.StageArchitect, "")
	m.wf.RetryCount = 1
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "planner", ErrorLog: "boom"})
	m2 := out.(MainModel)
	s := assertCrashPaused(t, m2, cmd)
	if s.Mode != "plan" {
		t.Errorf("세션 mode = %q, want plan", s.Mode)
	}
	if !logHas(m2, "기획서 작성") {
		t.Errorf("PLAN 단계명 '기획서 작성' 없음: %v", m2.layout.LogPanel.Content())
	}
}

// 명령 미설치(스폰 실패)는 재시도가 무의미하므로 이유를 보여주고 즉시 중단한다.
func TestArchitectSpawnFailureAbortsWithReason(t *testing.T) {
	m := seedStage(t, model.StageArchitect)
	errLog := `failed to start command: exec: "no-such-claude": executable file not found in $PATH`
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: -1, Agent: "claude", ErrorLog: errLog})
	m2 := out.(MainModel)
	if cmd != nil {
		t.Error("cmd != nil")
	}
	if m2.state.Stage != model.StageIdle || m2.wf.PendingDecision != "" {
		t.Errorf("stage=%v pending=%q, want IDLE/없음", m2.state.Stage, m2.wf.PendingDecision)
	}
	if !logHas(m2, "executable file not found") {
		t.Errorf("스폰 실패 원인이 로그에 없음: %v", m2.layout.LogPanel.Content())
	}
	if !logHas(m2, "파이프라인을 중단합니다") {
		t.Error("중단 안내 없음")
	}
}

// [다시 시도]: 예산 연장 없이 Architect를 재실행한다.
func TestCrashRetryRerunsArchitectWithoutBudgetChange(t *testing.T) {
	m := seedStage(t, model.StageArchitect)
	m.wf.PendingDecision = "crash:architect"
	m.layout.InputPanel.ShowRetryButtons()
	before := m.wf.MaxRetries

	out, cmd := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonRetry})
	m2 := out.(MainModel)
	if cmd == nil {
		t.Fatal("재실행 cmd가 반환되어야 함")
	}
	if msg, ok := cmd().(model.PhaseStartMsg); !ok || msg.Phase != model.StageArchitect {
		t.Errorf("재실행 단계 = %#v, want ARCHITECT", cmd())
	}
	if m2.wf.MaxRetries != before {
		t.Errorf("MaxRetries = %d, want %d (연장 없음)", m2.wf.MaxRetries, before)
	}
	if m2.wf.PendingDecision != "" {
		t.Errorf("PendingDecision 미해제: %q", m2.wf.PendingDecision)
	}
}

func TestCrashPendingRestoredOnRestart(t *testing.T) {
	setupPipelineTest(t)
	m := NewMainModel(config.DefaultConfig(), config.SessionState{
		Stage:           "architect",
		Requirement:     "R",
		Filename:        "F",
		PendingDecision: "crash:architect",
	})
	if !m.layout.InputPanel.ButtonsVisible() {
		t.Error("복구 시 선택 버튼이 표시되지 않음")
	}
	found := false
	for _, l := range m.layout.LogPanel.Content() {
		if strings.Contains(l, "비정상 종료") {
			found = true
		}
	}
	if !found {
		t.Errorf("복구 안내에 비정상 종료 문구 없음: %v", m.layout.LogPanel.Content())
	}
}
