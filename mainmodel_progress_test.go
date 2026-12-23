package main

import (
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/model"
)

// 진행 상태 표시 — 장시간 무출력 단계에서 화면이 비어 보이지 않도록
// heartbeat 라인과 라벨 상태(경과·마지막 출력)를 제공한다.

func countHeartbeats(lines []string) int {
	n := 0
	for _, l := range lines {
		if strings.Contains(l, "진행 중 —") || strings.Contains(l, "결과 수신 대기 중") {
			n++
		}
	}
	return n
}

func seedRunningPhase(t *testing.T, startedAgo time.Duration) MainModel {
	t.Helper()
	m := setupPipelineTest(t)
	m.state.Stage = model.StageArchitect
	m.state.SpinnerActive = true
	m.progress.Start(time.Now().Add(-startedAgo))
	return m
}

func TestHeartbeatAppendedAfterSilence(t *testing.T) {
	m := seedRunningPhase(t, model.HeartbeatInterval+time.Second)

	out, _ := m.Update(model.SpinnerTickMsg{})
	m = out.(MainModel)
	if got := countHeartbeats(m.layout.LogPanel.Content()); got != 1 {
		t.Fatalf("heartbeat 수 = %d, want 1; lines=%v", got, m.layout.LogPanel.Content())
	}

	// 바로 다음 틱에는 중복 기록하지 않는다.
	out, _ = m.Update(model.SpinnerTickMsg{})
	m = out.(MainModel)
	if got := countHeartbeats(m.layout.LogPanel.Content()); got != 1 {
		t.Fatalf("연속 틱 heartbeat 수 = %d, want 1", got)
	}
}

func TestNoHeartbeatBeforeInterval(t *testing.T) {
	m := seedRunningPhase(t, 5*time.Second)
	out, _ := m.Update(model.SpinnerTickMsg{})
	m = out.(MainModel)
	if got := countHeartbeats(m.layout.LogPanel.Content()); got != 0 {
		t.Fatalf("간격 전 heartbeat 수 = %d, want 0", got)
	}
}

func TestOutputResetsSilenceTimer(t *testing.T) {
	m := seedRunningPhase(t, model.HeartbeatInterval+time.Second)
	out, _ := m.Update(model.AgentOutputMsg{Line: "작업 로그", Agent: "claude"})
	m = out.(MainModel)
	out, _ = m.Update(model.SpinnerTickMsg{})
	m = out.(MainModel)
	if got := countHeartbeats(m.layout.LogPanel.Content()); got != 0 {
		t.Fatalf("최근 출력 후 heartbeat 수 = %d, want 0", got)
	}
	if s := m.progressSuffix(time.Now()); !strings.Contains(s, "마지막 출력") {
		t.Fatalf("라벨 상태에 마지막 출력 시간이 없음: %q", s)
	}
}

func TestNoHeartbeatWhenIdle(t *testing.T) {
	m := setupPipelineTest(t) // Idle, 추적 없음
	out, _ := m.Update(model.SpinnerTickMsg{})
	m = out.(MainModel)
	if got := countHeartbeats(m.layout.LogPanel.Content()); got != 0 {
		t.Fatalf("Idle heartbeat 수 = %d, want 0", got)
	}
	if s := m.progressSuffix(time.Now()); s != "" {
		t.Fatalf("Idle 라벨 상태 = %q, want empty", s)
	}
}

func TestAgentDoneStopsProgress(t *testing.T) {
	m := seedRunningPhase(t, time.Minute)
	m.state.Stage = model.StageBuilder
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "opencode"})
	m = out.(MainModel)
	if m.progress.Active() {
		t.Fatal("AgentDone 후 진행 추적이 종료되어야 함")
	}
}

func TestPhaseStartBeginsProgress(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.Requirement = "요구사항"
	m.state.Filename = "plans/AI_PLAN_TEST_TEMP.json"
	m.wf.Filename = m.state.Filename
	out, _ := m.Update(model.PhaseStartMsg{Phase: model.StageArchitect}) // cmd는 실행하지 않음
	m = out.(MainModel)
	if !m.progress.Active() {
		t.Fatal("Phase 시작 시 진행 추적이 시작되어야 함")
	}
	if s := m.progressSuffix(time.Now()); !strings.Contains(s, "경과") || !strings.Contains(s, "출력 없음") {
		t.Fatalf("라벨 상태 = %q", s)
	}
}
