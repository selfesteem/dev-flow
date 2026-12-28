package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// Stage4 T5 — 재시도 초과 사용자 선택 UI + 도메인/이벤트 배선 테스트.

type fakeEventSink struct {
	evs []events.Event
}

func (f *fakeEventSink) Emit(e events.Event) error {
	f.evs = append(f.evs, e)
	return nil
}

func (f *fakeEventSink) has(t string) bool {
	for _, e := range f.evs {
		if e.Type == t {
			return true
		}
	}
	return false
}

func seedExceededVerifier(t *testing.T) MainModel {
	t.Helper()
	m := setupPipelineTest(t)
	m.state.Stage = model.StageVerifier
	m.state.Requirement = "원본"
	m.wf.Stage = model.StageVerifier
	m.wf.Requirement = "원본"
	m.wf.RetryCount = 3 // MaxRetries=3 도달
	m.state.VerifierOutput = []string{"여전히 실패"}
	return m
}

// 최대 재시도 초과 → 자동 중단 대신 [다시 시도][중단] 선택 대기 (behavior_change_3).
func TestExceededRetryWaitsForUserDecision(t *testing.T) {
	m := seedExceededVerifier(t)
	fake := &fakeEventSink{}
	m.events = fake

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m2 := out.(MainModel)

	if cmd != nil {
		t.Error("선택 대기 시 Phase 전환 cmd가 반환되면 안 됨")
	}
	if m2.wf.PendingDecision != "retry:builder" {
		t.Errorf("PendingDecision = %q, want retry:builder", m2.wf.PendingDecision)
	}
	if !m2.layout.InputPanel.ButtonsVisible() {
		t.Error("재시도 선택 버튼이 표시되지 않음")
	}
	if m2.state.Stage != model.StageVerifier {
		t.Errorf("Stage = %v, want VERIFIER 유지(대기)", m2.state.Stage)
	}
	if !fake.has(events.EventStepFailed) {
		t.Error("step_failed 이벤트 미발행")
	}

	// 세션에 대기 상태가 저장된다(재시작 후에도 선택 가능).
	deadline := time.Now().Add(2 * time.Second)
	var loaded config.SessionState
	var found bool
	for time.Now().Before(deadline) {
		if s, f, err := config.LoadState(); err == nil && f {
			loaded, found = s, f
			if loaded.PendingDecision != "" {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !found || loaded.PendingDecision != "retry:builder" {
		t.Errorf("세션 pendingDecision 미기록: found=%v pending=%q", found, loaded.PendingDecision)
	}
}

// [다시 시도] → MaxRetries 초기값만큼 연장(반복 허용), RetryCount 유지, 대기 해제,
// 대기 stage 재개 (Pre-flight Ruling 4).
func TestRetryButtonExtendsBudgetAndResumes(t *testing.T) {
	m := seedExceededVerifier(t)
	m.wf.PendingDecision = "retry:builder"
	m.layout.InputPanel.ShowRetryButtons()

	out, cmd := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonRetry})
	m2 := out.(MainModel)

	if cmd == nil {
		t.Error("재시도 선택 시 Phase 재개 cmd가 반환되어야 함")
	}
	if m2.wf.MaxRetries != 6 {
		t.Errorf("MaxRetries = %d, want 6 (초기값만큼 연장)", m2.wf.MaxRetries)
	}
	if m2.wf.RetryCount != 3 {
		t.Errorf("RetryCount = %d, want 3 (유지)", m2.wf.RetryCount)
	}
	if m2.wf.PendingDecision != "" {
		t.Errorf("PendingDecision = %q, want 해제", m2.wf.PendingDecision)
	}
	if m2.layout.InputPanel.ButtonsVisible() {
		t.Error("버튼이 숨겨지지 않음")
	}
}

// 대기 중 [중단] → 기존 중단 경로 + pipeline_aborted 이벤트.
func TestAbortButtonDuringPendingAborts(t *testing.T) {
	m := seedExceededVerifier(t)
	m.wf.PendingDecision = "retry:builder"
	m.layout.InputPanel.ShowRetryButtons()
	fake := &fakeEventSink{}
	m.events = fake
	m.wf.StartTask("원본") // CompleteTask 기록 대상

	out, cmd := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonAbort})
	m2 := out.(MainModel)

	if cmd != nil {
		t.Error("중단 시 추가 cmd가 반환되면 안 됨")
	}
	if m2.state.Stage != model.StageIdle {
		t.Errorf("Stage = %v, want IDLE", m2.state.Stage)
	}
	if m2.wf.PendingDecision != "" {
		t.Errorf("PendingDecision = %q, want 해제", m2.wf.PendingDecision)
	}
	if m2.layout.InputPanel.ButtonsVisible() {
		t.Error("버튼이 숨겨지지 않음")
	}
	if !fake.has(events.EventPipelineAborted) {
		t.Error("pipeline_aborted 이벤트 미발행")
	}
}

// 재시작 복구: pendingDecision이 있는 세션은 재시도 선택 UI로 진입한다.
func TestPendingDecisionRestoredOnRestart(t *testing.T) {
	setupPipelineTest(t) // cwd 격리만 재사용
	m := NewMainModel(config.DefaultConfig(), config.SessionState{
		Stage:           "verifier",
		Requirement:     "R",
		Filename:        "F",
		PendingDecision: "retry:builder",
	})

	if m.wf.PendingDecision != "retry:builder" {
		t.Errorf("복구된 PendingDecision = %q", m.wf.PendingDecision)
	}
	if !m.layout.InputPanel.ButtonsVisible() {
		t.Error("복구 시 재시도 선택 버튼이 표시되지 않음")
	}
}

// HITL 승인 기록이 도메인에 남는다(behavior_change_1의 근거) + approval_given 이벤트.
func TestHITLApprovalRecordsApprovalStep(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageHITL
	m.wf.Stage = model.StageHITL
	m.layout.InputPanel.ShowHITLButtons()
	fake := &fakeEventSink{}
	m.events = fake
	m.wf.StartTask("R")

	out, cmd := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonApprove})
	m2 := out.(MainModel)

	if cmd == nil {
		t.Error("승인 시 Builder 진행 cmd가 반환되어야 함")
	}
	s, ok := m2.wf.StepByKind(workflow.StepHITL)
	if !ok || !s.Approved {
		t.Errorf("HITL 승인 기록 없음: %+v ok=%v", s, ok)
	}
	if s.Status != workflow.StepPassed {
		t.Errorf("HITL 단계 상태 = %v, want PASSED", s.Status)
	}
	if !fake.has(events.EventApprovalGiven) {
		t.Error("approval_given 이벤트 미발행")
	}
}

// Phase 시작 → 도메인 기록(Step/Execution) + 이벤트 + 실행 로그 경로 준비.
func TestPhaseStartRecordsExecution(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.StartTask("R")
	fake := &fakeEventSink{}
	m.events = fake

	out, cmd := m.Update(model.PhaseStartMsg{Phase: model.StageArchitect})
	m2 := out.(MainModel)

	if cmd == nil {
		t.Fatal("Phase 시작 cmd가 반환되어야 함")
	}
	s, ok := m2.wf.StepByKind(workflow.StepArchitect)
	if !ok || s.Status != workflow.StepRunning || s.Attempts != 1 {
		t.Errorf("Step 기록: %+v ok=%v", s, ok)
	}
	if len(m2.wf.Executions) != 1 {
		t.Fatalf("Executions = %d, want 1", len(m2.wf.Executions))
	}
	if !strings.HasPrefix(m2.currentLogFile, ".dev-flow/logs/executions/exec_") {
		t.Errorf("실행 로그 경로 = %q", m2.currentLogFile)
	}
	if !fake.has(events.EventExecutionStarted) || !fake.has(events.EventStepStarted) {
		t.Errorf("execution_started/step_started 이벤트 미발행: %v", fake.evs)
	}
}

// 에이전트 정상 종료 → Execution 종료 기록 + LastLogPath + step_completed.
func TestAgentDoneFinishesExecution(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.StartTask("R")
	m.wf.Filename = "plans/AI_PLAN_TEST_TEMP.json"
	m.state.Filename = m.wf.Filename
	writeValidPlanFile(t, m.wf.Filename) // Stage5 스키마 검증 게이트 전제
	// architect 실행 중 시드(PhaseStart와 동일 경로 — 반환 모델 캡처 필수:
	// currentExecID는 Update가 반환하는 copy에 담긴다)
	out, _ := m.Update(model.PhaseStartMsg{Phase: model.StageArchitect})
	m = out.(MainModel)
	fake := &fakeEventSink{}
	m.events = fake

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "claude"})
	m2 := out.(MainModel)

	if cmd == nil {
		t.Error("HITL 진행 cmd가 반환되어야 함")
	}
	ex := m2.wf.Executions[0]
	if ex.EndedAt.IsZero() || ex.ExitCode != 0 || ex.LogFile == "" {
		t.Errorf("Execution 종료 기록 누락: %+v", ex)
	}
	if m2.wf.LastLogPath != m2.currentLogFile || m2.wf.LastLogPath == "" {
		t.Errorf("LastLogPath = %q, want %q", m2.wf.LastLogPath, m2.currentLogFile)
	}
	if s, _ := m2.wf.StepByKind(workflow.StepArchitect); s.Status != workflow.StepPassed {
		t.Errorf("architect 단계 상태 = %v, want PASSED", s.Status)
	}
	if !fake.has(events.EventStepCompleted) {
		t.Error("step_completed 이벤트 미발행")
	}
}

// 세션 저장이 Engine 이력(Tasks/Steps/Executions)을 동기화한다.
func TestSessionSaveSyncsV2History(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.StartTask("R")
	m.Update(model.PhaseStartMsg{Phase: model.StageArchitect})

	m.saveSessionState("architect", false)
	deadline := time.Now().Add(2 * time.Second)
	var loaded config.SessionState
	found := false
	for time.Now().Before(deadline) {
		if s, f, err := config.LoadState(); err == nil && f {
			loaded, found = s, f
			if len(loaded.Executions) > 0 {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !found || len(loaded.Tasks) != 1 || len(loaded.Steps) != 1 || len(loaded.Executions) != 1 {
		t.Errorf("세션 v2 이력 동기화 실패: tasks=%d steps=%d execs=%d found=%v",
			len(loaded.Tasks), len(loaded.Steps), len(loaded.Executions), found)
	}
}

// ===== 최종 리뷰 수정 패스 (C1/C3/I1/I2/I4/I5/I6) =====

// C1 회귀: Builder 크래시 재시도가 Engine 판정(d.Next)을 따른다 —
// 기획서 존재+승인이면 Builder만 재시도(behavior_change_1이 실제 배선에서 동작).
func TestBuilderCrashRetryRespectsApprovedPlan(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageBuilder
	m.wf.Stage = model.StageBuilder
	m.wf.Requirement = "원본"
	m.wf.Filename = "plans/AI_PLAN_X_TEMP.json"
	if err := os.MkdirAll("plans", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("plans/AI_PLAN_X_TEMP.json", []byte("{}"), 0o644); err != nil {
		t.Fatalf("기획서 작성 실패: %v", err)
	}
	m.wf.ApproveStep(workflow.StepHITL)
	fake := &fakeEventSink{}
	m.events = fake

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "opencode", ErrorLog: "boom"})
	_ = out // m.wf는 포인터 공유 — mainmodel copy의 추가 단언 불필요
	if cmd == nil {
		t.Fatal("재시도 cmd가 반환되어야 함")
	}
	msg := cmd()
	ps, ok := msg.(model.PhaseStartMsg)
	if !ok {
		t.Fatalf("cmd 실행 결과 = %T, want PhaseStartMsg", msg)
	}
	if ps.Phase != model.StageBuilder {
		t.Errorf("재시도 대상 = %v, want BUILDER (behavior_change_1)", ps.Phase)
	}
	for _, e := range fake.evs {
		if e.Type == events.EventRetryScheduled && e.Payload["to"] != "builder" {
			t.Errorf("retry_scheduled to = %q, want builder", e.Payload["to"])
		}
	}
}

// C3 회귀: 선택 대기 상태에서 Tab/Enter가 버튼으로 라우팅된다 —
// 라우팅 게이트가 pendingDecision을 고려하지 않아 입력이 막혔었다.
func TestRetryButtonsReachableDuringPending(t *testing.T) {
	m := seedExceededVerifier(t)
	m.wf.PendingDecision = "retry:builder"
	m.layout.InputPanel.ShowRetryButtons()

	// 초기 포커스 = [다시 시도](active) — Enter로 활성화(Tab은 포커스를 이동시키므로 생략)
	out2, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m3 := out2.(MainModel)

	if cmd == nil {
		t.Fatal("Enter가 재시도 선택으로 이어지지 않았다 (라우팅 게이트 막힘)")
	}
	if m3.wf.MaxRetries != 6 {
		t.Errorf("MaxRetries = %d, want 6 (선택 처리 안 됨)", m3.wf.MaxRetries)
	}
}

// C3(마우스) 회귀: 같은 게이트가 마우스 전달도 막았다 — MouseMsg가 InputPanel에
// 전달되어 ButtonClickMsg가 발화되는지 검증한다.
func TestRetryButtonsClickableDuringPending(t *testing.T) {
	m := seedExceededVerifier(t)
	m.wf.PendingDecision = "retry:builder"
	m.layout.InputPanel.ShowRetryButtons()
	// 버튼 행은 panelY+2(기본 panelY=0 → Y=2), 첫 버튼 영역 X=5에서 클릭
	out, cmds := m.Update(tea.MouseMsg{X: 5, Y: 2, Type: tea.MouseRelease, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	m2 := out.(MainModel)

	// InputPanel.Update가 발화한 ButtonClickMsg는 cmd로 반환된다 — 배치를 실행해
	// 실제 클릭→선택 파이프라인을 검증한다(단일 cmd는 축약 반환됨).
	if cmds != nil {
		var clickMsg tea.Msg
		if batch, ok := cmds().(tea.BatchMsg); ok {
			for _, c := range batch {
				if msg := c(); msg != nil {
					clickMsg = msg
					break
				}
			}
		} else if msg := cmds(); msg != nil {
			clickMsg = msg
		}
		if clickMsg != nil {
			outNext, _ := m2.Update(clickMsg)
			m2 = outNext.(MainModel)
		}
	}

	if m2.wf.MaxRetries != 6 {
		t.Errorf("마우스 클릭이 선택으로 이어지지 않았다: MaxRetries = %d", m2.wf.MaxRetries)
	}
}

// I1 회귀: 정책 거부(UserCancel/ConfigError)는 "최대 초과"가 아니라 즉시 중단이며
// 재시도 버튼을 제공하지 않는다. PTY 스폰 실패도 설정 오류로 분류된다.
func TestPolicyRejectionAbortsImmediately(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageVerifier
	m.wf.Stage = model.StageVerifier
	m.wf.Requirement = "원본"
	fake := &fakeEventSink{}
	m.events = fake

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: -1, Agent: "verifier", ErrorLog: "failed to start PTY: open /dev/ptmx: too many open files"})
	m2 := out.(MainModel)

	if cmd != nil {
		t.Error("정책 거부 중단에 cmd가 반환되면 안 됨")
	}
	if m2.wf.PendingDecision != "" {
		t.Errorf("PendingDecision = %q, want 없음 (정책 거부는 재시도 제공 금지)", m2.wf.PendingDecision)
	}
	if m2.layout.InputPanel.ButtonsVisible() {
		t.Error("정책 거부에 재시도 버튼이 표시됨")
	}
	if m2.state.Stage != model.StageIdle {
		t.Errorf("Stage = %v, want IDLE (즉시 중단)", m2.state.Stage)
	}
	if !fake.has(events.EventPipelineAborted) {
		t.Error("pipeline_aborted 이벤트 미발행")
	}
}

// I2 회귀: 푸시 성공이 git 단계를 SKIPPED로 덮어쓰고, 실패가 COMPLETED로 기록되었었다.
func TestPushOutcomeRecordsGitStep(t *testing.T) {
	// 성공: git 단계 PASSED + 태스크 COMPLETED
	m := setupPipelineTest(t)
	m.wf.StartTask("R")
	m.wf.BeginStep(workflow.StepGit)
	out, _ := m.Update(model.GitPushDoneMsg{Success: true})
	m2 := out.(MainModel)
	if s, ok := m2.wf.StepByKind(workflow.StepGit); !ok || s.Status != workflow.StepPassed {
		t.Errorf("푸시 성공 후 git 단계 = %+v, want PASSED", s)
	}
	if len(m2.wf.Tasks) == 0 || m2.wf.Tasks[len(m2.wf.Tasks)-1].Status != workflow.TaskCompleted {
		t.Errorf("푸시 성공 후 태스크 상태 불일치: %+v", m2.wf.Tasks)
	}

	// 실패: git 단계 FAILED + 태스크 FAILED (완료로 위장 금지)
	m3 := setupPipelineTest(t)
	m3.wf.StartTask("R")
	m3.wf.BeginStep(workflow.StepGit)
	out3, _ := m3.Update(model.GitPushDoneMsg{Success: false})
	m4 := out3.(MainModel)
	if s, ok := m4.wf.StepByKind(workflow.StepGit); !ok || s.Status != workflow.StepFailed {
		t.Errorf("푸시 실패 후 git 단계 = %+v, want FAILED", s)
	}
	if len(m4.wf.Tasks) == 0 || m4.wf.Tasks[len(m4.wf.Tasks)-1].Status != workflow.TaskFailed {
		t.Errorf("푸시 실패 후 태스크 상태 불일치: %+v", m4.wf.Tasks)
	}
}

// I4 회귀: [다시 시도]의 예산 연장·대기 해제가 세션에 저장된다.
func TestRetryExtensionPersists(t *testing.T) {
	m := seedExceededVerifier(t)
	m.wf.PendingDecision = "retry:builder"
	m.layout.InputPanel.ShowRetryButtons()

	m.Update(layout.ButtonClickMsg{Kind: layout.ButtonRetry})

	deadline := time.Now().Add(2 * time.Second)
	var loaded config.SessionState
	found := false
	for time.Now().Before(deadline) {
		if s, f, err := config.LoadState(); err == nil && f && s.MaxRetries == 6 {
			loaded, found = s, f
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !found {
		t.Fatalf("연장된 예산이 세션에 저장되지 않음: %+v", loaded)
	}
	if loaded.PendingDecision != "" {
		t.Errorf("세션 PendingDecision = %q, want 해제", loaded.PendingDecision)
	}
}

// I4 회귀: HITL 승인 기록이 즉시 세션에 저장된다(재시작 후 behavior_change_1 유지).
func TestHITLApprovalPersists(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageHITL
	m.wf.Stage = model.StageHITL
	m.wf.Requirement = "R"
	m.wf.Filename = "F"
	m.layout.InputPanel.ShowHITLButtons()
	m.wf.StartTask("R")

	m.Update(layout.ButtonClickMsg{Kind: layout.ButtonApprove})

	deadline := time.Now().Add(2 * time.Second)
	var loaded config.SessionState
	found := false
	for time.Now().Before(deadline) {
		if s, f, err := config.LoadState(); err == nil && f && len(s.Steps) > 0 {
			loaded, found = s, f
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !found {
		t.Fatalf("승인 기록이 세션에 저장되지 않음")
	}
	if loaded.Stage != config.StageBuilder {
		t.Errorf("저장 stage = %q, want builder", loaded.Stage)
	}
	approved := false
	for _, s := range loaded.Steps {
		if s.Kind == workflow.StepHITL && s.Approved {
			approved = true
		}
	}
	if !approved {
		t.Errorf("승인된 HITL 단계가 세션에 없음: %+v", loaded.Steps)
	}
}

// I4/I5 회귀: 세션의 예산·기준 요구사항이 복구되고, 재개 후 재시도 피드백이
// 누적되지 않는다(behavior_change_2가 재개 후에도 유지).
func TestSessionRestoresBudgetBaseAndFeedbackIsolation(t *testing.T) {
	setupPipelineTest(t) // cwd 격리만 재사용
	sessionWithHistory := config.SessionState{
		Stage:           "verifier",
		Requirement:     "원본\n\n[검증 버그 리포트 - 재시도 1/3]:\n이전실패",
		BaseRequirement: "원본",
		MaxRetries:      6,
		RetryCount:      1,
		Filename:        "plans/X.json",
	}
	m := NewMainModel(config.DefaultConfig(), sessionWithHistory)

	if m.wf.MaxRetries != 6 {
		t.Errorf("복구된 MaxRetries = %d, want 6", m.wf.MaxRetries)
	}
	if m.wf.BaseRequirement != "원본" {
		t.Errorf("복구된 BaseRequirement = %q, want 원본", m.wf.BaseRequirement)
	}

	m.state.Stage = model.StageVerifier
	m.wf.Stage = model.StageVerifier
	m.state.VerifierOutput = []string{"새로운실패"}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m2 := out.(MainModel)

	if strings.Contains(m2.wf.Requirement, "이전실패") {
		t.Errorf("재개 후 피드백이 누적됨(behavior_change_2 위반): %q", m2.wf.Requirement)
	}
	if !strings.Contains(m2.wf.Requirement, "새로운실패") {
		t.Errorf("직전 피드백 누락: %q", m2.wf.Requirement)
	}
}

// I6 회귀: 재시도 대기 중 [중단]은 기획서 파일을 보존한다(기존 최대초과 중단과 동일).
func TestPendingAbortPreservesPlan(t *testing.T) {
	m := seedExceededVerifier(t)
	m.wf.PendingDecision = "retry:builder"
	m.layout.InputPanel.ShowRetryButtons()
	m.wf.Filename = "plans/KEEP.json"
	if err := os.MkdirAll("plans", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("plans/KEEP.json", []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.state.Filename = "plans/KEEP.json"

	m.Update(layout.ButtonClickMsg{Kind: layout.ButtonAbort})

	if _, err := os.Stat("plans/KEEP.json"); err != nil {
		t.Error("재시도 대기 중 중단이 기획서를 삭제했다 (허용되지 않은 동작 변경)")
	}
}

// I3 회귀: 호출부 go로 감싸지 않는다 — 대기 저장의 스냅샷이 호출 시점에 확정된다.
// GOMAXPROCS(1)로 저장 goroutine의 지연 실행을 강제해 스냅샷 이후 변이가
// 기록에 흡수되지 않음을 검증한다.
func TestEnterPendingDecisionSnapshotImmediate(t *testing.T) {
	old := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(old)

	m := seedExceededVerifier(t)
	m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"}) // enterPendingDecision 발생
	m.wf.PendingDecision = ""                                    // 즉시 변이(이후 전이 시뮬레이션)

	deadline := time.Now().Add(2 * time.Second)
	var loaded config.SessionState
	found := false
	for time.Now().Before(deadline) {
		if s, f, err := config.LoadState(); err == nil && f {
			loaded, found = s, f
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !found {
		t.Fatal("대기 상태가 저장되지 않음")
	}
	if loaded.PendingDecision != "retry:builder" {
		t.Errorf("저장 스냅샷이 호출 이후 변이를 흡수했다: pending=%q", loaded.PendingDecision)
	}
}
