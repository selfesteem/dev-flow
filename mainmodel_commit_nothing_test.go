package main

// 커밋 대상 0건(CommitNothingMsg — skip_empty_commit_review) 회귀 테스트.
// Builder나 사용자가 이미 커밋해 커밋할 변경이 없으면 검토 화면을 띄우지 않고:
//   - 앞선 커밋이 있으면 기존 push 정책(자동 push 또는 [Push to remote] 확인)을 따르고,
//   - 확인에 실패하면(AheadErr) 경고만 남기고,
//   - 그 외에는 커밋 생략과 같은 마무리(Idle 복귀·남은 업무 단계 버튼·PLAN 완료 버튼)로 간다.
// 메시지를 Update에 직접 주입해 파이프라인이 멈추지 않고 마무리되는지를 검증한다.

import (
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
)

// BUILD/Ahead=0 — 커밋 검토 화면 없이 바로 Idle로 끝난다(단계 이벤트·cmd 없음).
func TestCommitNothingFinishesWithoutReview(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.StartTask("로그인 기능")
	m.state.Stage, m.wf.Stage = model.StageVerifier, model.StageVerifier
	m.state.SpinnerActive = true
	fake := &fakeEventSink{}
	m.events = fake

	out, cmd := m.Update(model.CommitNothingMsg{})
	m = out.(MainModel)

	if m.state.Stage != model.StageIdle {
		t.Errorf("Stage = %v, want Idle", m.state.Stage)
	}
	if m.state.SpinnerActive {
		t.Error("SpinnerActive = true, want false")
	}
	if m.layout.InputPanel.ButtonsVisible() {
		t.Error("커밋 검토 버튼이 보임")
	}
	if !logHas(m, "커밋할 변경이 없어 커밋 검토를 건너뜁니다") {
		t.Errorf("안내 로그 없음: %v", m.layout.LogPanel.Content())
	}
	if !logHas(m, "다음 요구사항을 입력하세요.") {
		t.Errorf("Idle 복귀 안내 없음: %v", m.layout.LogPanel.Content())
	}
	if cmd != nil {
		t.Errorf("완료 경로에서 추가 cmd 반환: %T", cmd)
	}
	found := false
	for _, e := range fake.evs {
		if e.Type == events.EventStepCompleted && e.Payload["stage"] == "git" && e.Payload["reason"] == "nothing_to_commit" {
			found = true
		}
	}
	if !found {
		t.Errorf("step_completed(git, nothing_to_commit) 이벤트 없음: %+v", fake.evs)
	}
}

// 여러 단계 업무 — 커밋할 것이 없어도 [다음 단계 진행 (K/N)] 버튼이 떠야 한다.
func TestCommitNothingWorkShowsNextStage(t *testing.T) {
	m := setupPipelineTest(t)
	m = submitBuild(t, m, "두 단계 업무")
	m = passVerifier(t, m, workPlanTwoStages)

	out, _ := m.Update(model.CommitNothingMsg{})
	m = out.(MainModel)

	if m.state.Stage != model.StageIdle || !m.layout.InputPanel.ButtonsVisible() {
		t.Fatalf("Stage=%v buttons=%v", m.state.Stage, m.layout.InputPanel.ButtonsVisible())
	}
	if v := m.layout.InputPanel.View(); !strings.Contains(v, "다음 단계 진행 (2/2)") {
		t.Errorf("다음 단계 버튼 없음: %q", v)
	}
	if !logHas(m, "커밋할 변경이 없어 커밋 검토를 건너뜁니다") {
		t.Errorf("안내 로그 없음: %v", m.layout.LogPanel.Content())
	}
}

// BUILD/Ahead=2 + gitAutoPush=false — 기존 push 확인 화면([Push to remote]/[Skip])으로 간다.
func TestCommitNothingAheadAsksPush(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.StartTask("로그인 기능")
	m.state.Stage, m.wf.Stage = model.StageVerifier, model.StageVerifier
	m.cfg.GitAutoPush = false

	out, cmd := m.Update(model.CommitNothingMsg{Ahead: 2})
	m = out.(MainModel)

	if !logHas(m, "push 대기 커밋 2개") {
		t.Errorf("push 대기 안내 없음: %v", m.layout.LogPanel.Content())
	}
	if m.state.Stage == model.StageConfirmCommit {
		t.Error("커밋 검토 화면으로 진입함")
	}
	// 반환된 cmd는 PhaseStartMsg(StageConfirmPush)를 낸다 — 실행해 화면 전환까지 확인한다.
	var phase model.PhaseStartMsg
	found := false
	for _, msg := range collectMsgs(cmd) {
		if p, ok := msg.(model.PhaseStartMsg); ok && p.Phase == model.StageConfirmPush {
			phase, found = p, true
		}
	}
	if !found {
		t.Fatalf("PhaseStartMsg(StageConfirmPush) 없음: %T", cmd)
	}
	out, _ = m.Update(phase)
	m = out.(MainModel)
	if m.state.Stage != model.StageConfirmPush {
		t.Errorf("Stage = %v, want StageConfirmPush", m.state.Stage)
	}
	if !m.layout.InputPanel.ButtonsVisible() {
		t.Error("push 확인 버튼이 보이지 않음")
	}
}

// BUILD/Ahead=2 + gitAutoPush=true — 자동 push cmd를 반환한다(여기서는 실행하지 않는다).
func TestCommitNothingAheadAutoPush(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.StartTask("로그인 기능")
	m.state.Stage, m.wf.Stage = model.StageVerifier, model.StageVerifier
	m.cfg.GitAutoPush = true

	out, cmd := m.Update(model.CommitNothingMsg{Ahead: 2})
	m = out.(MainModel)

	if !logHas(m, "push 대기 커밋 2개") {
		t.Errorf("push 대기 안내 없음: %v", m.layout.LogPanel.Content())
	}
	if cmd == nil {
		t.Fatal("자동 push cmd가 nil")
	}
	if m.state.Stage == model.StageIdle || logHas(m, "다음 요구사항을 입력하세요.") {
		t.Errorf("push 전에 마무리됨: stage=%v", m.state.Stage)
	}
}

// AheadErr — 경고 한 줄을 남기고 push 없이 완료로 간다(선택 대기로 멈추지 않는다).
func TestCommitNothingAheadErrWarnsAndFinishes(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.StartTask("로그인 기능")
	m.state.Stage, m.wf.Stage = model.StageVerifier, model.StageVerifier

	out, _ := m.Update(model.CommitNothingMsg{AheadErr: "fatal: not a git repository"})
	m = out.(MainModel)

	if !logHas(m, "push 대기 커밋 확인 실패") {
		t.Errorf("경고 로그 없음: %v", m.layout.LogPanel.Content())
	}
	if m.state.Stage != model.StageIdle {
		t.Errorf("Stage = %v, want Idle (멈추지 않고 완료)", m.state.Stage)
	}
	if m.wf.PendingDecision != "" || m.layout.InputPanel.ButtonsVisible() {
		t.Errorf("선택 대기 상태로 멈춤: pending=%q buttons=%v", m.wf.PendingDecision, m.layout.InputPanel.ButtonsVisible())
	}
	if !logHas(m, "다음 요구사항을 입력하세요.") {
		t.Errorf("Idle 복귀 안내 없음: %v", m.layout.LogPanel.Content())
	}
}

// PLAN 업무/Ahead=0 — showPlanDone의 [완료]/[이어서 구현 (BUILD)] 버튼으로 마무리한다.
func TestCommitNothingPlanShowsPlanDone(t *testing.T) {
	m := seedPlanStage(t, model.StageHITL, validPlanDoc)
	m.wf.GitAutoCommit = true

	out, _ := m.Update(model.CommitNothingMsg{})
	m = out.(MainModel)

	if m.state.Stage != model.StageIdle {
		t.Errorf("Stage = %v, want Idle", m.state.Stage)
	}
	if !m.layout.InputPanel.ButtonsVisible() || m.layout.InputPanel.FocusedButton() != layout.ButtonPlanFinish {
		t.Errorf("PLAN 완료 버튼 없음: visible=%v focused=%v", m.layout.InputPanel.ButtonsVisible(), m.layout.InputPanel.FocusedButton())
	}
	if v := m.layout.InputPanel.View(); !strings.Contains(v, "이어서 구현 (BUILD)") {
		t.Errorf("이어서 구현 버튼 없음: %q", v)
	}
	if !logHas(m, "커밋할 변경이 없어 커밋 검토를 건너뜁니다") || !logHas(m, "PLAN 완료") {
		t.Errorf("완료 로그 없음: %v", m.layout.LogPanel.Content())
	}
}
