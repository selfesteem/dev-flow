package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
	"github.com/selfesteem/dev-flow/rag"
)

// writeFile은 테스트용 파일을 생성한다.
func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatalf("파일 쓰기 실패 %s: %v", name, err)
	}
}

// setupPipelineTest는 재시도 상태 전이 테스트를 위한 격리 환경을 구성한다.
// - cwd를 임시 디렉터리로 이동 (SaveState/ClearState/LogError 부작용 격리)
// - 로컬 설정 파일을 생성해 ConfigWizard가 아닌 Idle로 시작
// - 반환된 tea.Cmd는 절대 실행하지 않는다(실행 시 실제 에이전트 프로세스 기동).
// 프로세스 전역 cwd를 변경하므로 t.Parallel 금지.
func setupPipelineTest(t *testing.T) MainModel {
	t.Helper()

	dir := t.TempDir()
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(oldWd); err != nil {
			t.Errorf("restore cwd: %v", err)
		}
	})
	// 테스트에서는 에이전트가 기동되지 않으므로 PID 대기를 단축한다.
	prevPidWait := sessionPidWait
	sessionPidWait = 20 * time.Millisecond
	t.Cleanup(func() { sessionPidWait = prevPidWait })
	// Cleanup은 LIFO — 비동기 세션 저장 완료 대기 → PID 대기 복원 → cwd 복원 →
	// TempDir 삭제 순. 대기 없이 정리하면 늦은 저장이 삭제 중인 디렉터리에 파일을 만든다.
	t.Cleanup(waitSessionSaves)

	if err := os.MkdirAll(filepath.Join(dir, config.DataDir), 0755); err != nil {
		t.Fatalf("mkdir data dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, config.LocalConfigFile), []byte(`{"maxRetries": 3}`), 0644); err != nil {
		t.Fatalf("write local config: %v", err)
	}

	m := NewMainModel(config.DefaultConfig(), config.SessionState{})
	if m.state.Stage != model.StageIdle {
		t.Fatalf("초기 Stage = %v, want IDLE (설정 파일 존재)", m.state.Stage)
	}
	return m
}

// AgentOutputMsg: verifier 출력이 VerifierOutput에 누적된다.
func TestUpdateAgentOutputAccumulation(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageVerifier

	out, _ := m.Update(model.AgentOutputMsg{Line: "라인1", Agent: "verifier"})
	m2 := out.(MainModel)
	out, _ = m2.Update(model.AgentOutputMsg{Line: "VERIFICATION_PASSED", Agent: "verifier"})
	m3 := out.(MainModel)

	if len(m3.state.VerifierOutput) != 2 {
		t.Fatalf("VerifierOutput 길이 = %d, want 2: %v", len(m3.state.VerifierOutput), m3.state.VerifierOutput)
	}
	if m3.state.VerifierOutput[1] != "VERIFICATION_PASSED" {
		t.Errorf("VerifierOutput[1] = %q, want %q", m3.state.VerifierOutput[1], "VERIFICATION_PASSED")
	}
}

// Verifier 통과(exit 0 + VERIFICATION_PASSED): 재시도 없이 커밋 단계 cmd 반환.
func TestUpdateVerifierPassed(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageVerifier
	m.state.Requirement = "원본 요구사항"
	m.state.Filename = "plans/AI_PLAN_TEST_TEMP.json"
	m.state.SpinnerActive = true
	m.state.VerifierOutput = []string{"검증 결과 이상 없음", "VERIFICATION_PASSED"}
	// Engine 단일 출처 시드(Stage3 — state와 함께 wf도 초기화)
	m.wf.Stage = model.StageVerifier
	m.wf.Requirement = "원본 요구사항"
	m.wf.Filename = "plans/AI_PLAN_TEST_TEMP.json"

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m2 := out.(MainModel)

	if m2.state.SpinnerActive {
		t.Errorf("SpinnerActive = true, want false (에이전트 종료)")
	}
	if m2.state.RetryCount != 0 {
		t.Errorf("RetryCount = %d, want 0 (통과 시 재시도 없음)", m2.state.RetryCount)
	}
	if m2.state.Requirement != "원본 요구사항" {
		t.Errorf("Requirement가 변경됨: %q (통과 시 피드백 추가 없음)", m2.state.Requirement)
	}
	// GitAutoCommit=true(기본값) → 커밋 cmd 반환. 실행은 하지 않는다(검증 대상 아님).
	if cmd == nil {
		t.Errorf("커밋 진행 cmd가 반환되어야 함 (GitAutoCommit=true)")
	}
}

// [스모크] 재시도 3종 경로 배선: verifier 실패→Builder, builder 크래시→Architect,
// 예산 초과→중단(nil cmd). 판정·피드백 형식 상세는 internal/workflow/workflow_test.go가
// 담당한다(Stage3 테스트 재배치) — 여기서는 Update 배선과 state 동기화만 단언한다.
func TestRetryPathsSmoke(t *testing.T) {
	// 1) verifier 검증 실패 → Builder 재시도 + 피드백 누적(Engine→state 동기화)
	m := setupPipelineTest(t)
	m.state.Stage = model.StageVerifier
	m.state.Requirement = "원본"
	m.wf.Stage = model.StageVerifier
	m.wf.Requirement = "원본"
	m.state.VerifierOutput = []string{"이슈: X 미구현"}

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m2 := out.(MainModel)
	if cmd == nil {
		t.Error("재시도 시 PhaseStartMsg cmd가 반환되어야 함")
	}
	if m2.state.Stage != model.StageBuilder || m2.state.RetryCount != 1 ||
		!strings.Contains(m2.state.Requirement, "[검증 버그 리포트 - 재시도 1/3]") {
		t.Errorf("verifier 실패 배선: stage=%v retry=%d req=%q", m2.state.Stage, m2.state.RetryCount, m2.state.Requirement)
	}

	// 2) builder 크래시 → Architect 재시도
	m3 := setupPipelineTest(t)
	m3.state.Stage = model.StageBuilder
	m3.wf.Stage = model.StageBuilder
	out3, _ := m3.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "opencode", ErrorLog: "boom"})
	m4 := out3.(MainModel)
	if m4.state.Stage != model.StageArchitect || m4.state.RetryCount != 1 ||
		!strings.Contains(m4.state.Requirement, "[빌드 에러 로그 피드백]") {
		t.Errorf("builder 크래시 배선: stage=%v retry=%d req=%q", m4.state.Stage, m4.state.RetryCount, m4.state.Requirement)
	}

	// 3) 예산 초과(verifier) → 중단(nil cmd, Stage 유지). Requirement는 이번 실패로
	//    재구성된다 — [다시 시도] 직후 Builder가 이 실패를 받도록(attempt_history.go).
	m5 := setupPipelineTest(t)
	m5.state.Stage = model.StageVerifier
	m5.state.Requirement = "원본"
	m5.wf.Stage = model.StageVerifier
	m5.wf.Requirement = "원본"
	m5.wf.RetryCount = 3
	out5, cmd5 := m5.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m6 := out5.(MainModel)
	if cmd5 != nil {
		t.Error("중단 시 cmd = non-nil, want nil")
	}
	if m6.state.Stage != model.StageVerifier || m6.state.RetryCount != 4 ||
		!strings.HasPrefix(m6.state.Requirement, "원본\n\n[검증 버그 리포트 - 시도 4, 재시도 예산 소진]:\n") {
		t.Errorf("초과 중단 배선: stage=%v retry=%d req=%q", m6.state.Stage, m6.state.RetryCount, m6.state.Requirement)
	}
}

// Architect 정상 종료: HITL 전이 cmd 반환.
func TestUpdateArchitectDone(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageArchitect
	m.state.Requirement = "요구사항"
	m.state.Filename = "plans/AI_PLAN_TEST_TEMP.json"
	m.state.SessionID = "sess_test_1"
	m.wf.Stage = model.StageArchitect
	m.wf.Requirement = "요구사항"
	m.wf.Filename = "plans/AI_PLAN_TEST_TEMP.json"
	writeValidPlanFile(t, m.wf.Filename) // Stage5 스키마 검증 게이트 전제

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "claude"})
	m2 := out.(MainModel)

	if cmd == nil {
		t.Errorf("HITL 전이 cmd가 반환되어야 함")
	}
	if m2.state.RetryCount != 0 {
		t.Errorf("RetryCount = %d, want 0", m2.state.RetryCount)
	}
	if m2.state.Requirement != "요구사항" {
		t.Errorf("Requirement = %q, want 불변", m2.state.Requirement)
	}

	// architect 완료 시 세션 상태가 stage=hitl로 저장되는지 검증한다.
	// 이 대기는 SaveState 고루틴(mainmodel.go:467-477)이 cwd 복구 전,
	// 즉 임시 디렉터리 내에서 완료되도록 보장한다 (repo root 오염 방지 — 리뷰 #1).
	// os.Stat은 부분 기록(빈 파일)을 관측할 수 있으므로 LoadState 파싱 성공까지 기다린다.
	deadline := time.Now().Add(2 * time.Second)
	var (
		loaded  config.SessionState
		exists  bool
		loadErr error
	)
	for {
		loaded, exists, loadErr = config.LoadState()
		if loadErr == nil && exists {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("세션 상태가 제한 시간 내 유효하게 기록되지 않음 (architect 완료 → hitl 저장): exists=%v err=%v", exists, loadErr)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if loaded.Stage != config.StageHITL {
		t.Errorf("저장된 stage = %q, want %q", loaded.Stage, config.StageHITL)
	}
	if loaded.Requirement != "요구사항" {
		t.Errorf("저장된 Requirement = %q, want 원문", loaded.Requirement)
	}
	if loaded.Filename != "plans/AI_PLAN_TEST_TEMP.json" {
		t.Errorf("저장된 Filename = %q, want %q", loaded.Filename, "plans/AI_PLAN_TEST_TEMP.json")
	}
	if loaded.SessionID != "sess_test_1" {
		t.Errorf("저장된 SessionID = %q, want %q", loaded.SessionID, "sess_test_1")
	}
}

// GitPushDoneMsg 성공/실패: Idle 복귀 및 상태 초기화.
func TestUpdateGitPushDoneResetsToIdle(t *testing.T) {
	for _, success := range []bool{true, false} {
		m := setupPipelineTest(t)
		m.state.Stage = model.StageConfirmPush
		m.state.Requirement = "요구사항"
		m.state.Filename = "plans/AI_PLAN_DONE.json"

		out, _ := m.Update(model.GitPushDoneMsg{Success: success})
		m2 := out.(MainModel)

		if m2.state.Stage != model.StageIdle {
			t.Errorf("success=%v: Stage = %v, want IDLE", success, m2.state.Stage)
		}
		if m2.state.Requirement != "" {
			t.Errorf("success=%v: Requirement = %q, want 빈 문자열", success, m2.state.Requirement)
		}
		if m2.state.Filename != "" {
			t.Errorf("success=%v: Filename = %q, want 빈 문자열", success, m2.state.Filename)
		}
	}
}

// PushSkippedMsg: Idle 복귀 및 상태 초기화.
func TestUpdatePushSkippedResetsToIdle(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageConfirmPush
	m.state.Requirement = "요구사항"
	m.state.Filename = "plans/AI_PLAN_DONE.json"

	out, _ := m.Update(model.PushSkippedMsg{})
	m2 := out.(MainModel)

	if m2.state.Stage != model.StageIdle {
		t.Errorf("Stage = %v, want IDLE", m2.state.Stage)
	}
	if m2.state.Requirement != "" || m2.state.Filename != "" {
		t.Errorf("Requirement/Filename 초기화 안 됨: %q / %q", m2.state.Requirement, m2.state.Filename)
	}
}

// CommitReviewMsg: StageConfirmCommit 진입 + 커밋 검토 버튼 표시(첫 버튼 포커스).
func TestUpdateCommitReviewEntersConfirmCommit(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageVerifier
	m.state.Filename = "plans/AI_PLAN_TEST_TEMP.json"

	out, _ := m.Update(model.CommitReviewMsg{
		Changes:   []string{" M main.go", "?? plans/AI_PLAN_TEST_TEMP.json"},
		Sensitive: []string{".env"},
	})
	m2 := out.(MainModel)

	if m2.state.Stage != model.StageConfirmCommit {
		t.Errorf("Stage = %v, want CONFIRM_COMMIT", m2.state.Stage)
	}
	if kind := m2.layout.InputPanel.GetFocusedButtonKind(); kind != layout.ButtonCommit {
		t.Errorf("포커스 버튼 = %v, want ButtonCommit", kind)
	}
}

// StageConfirmCommit 버튼: 커밋 진행 → CommitConfirmedMsg, 커밋 생략 → CommitSkippedMsg.
func TestHandleButtonActionConfirmCommit(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageConfirmCommit
	m.layout.InputPanel.ShowCommitReviewButtons()

	cmdCommit := m.handleButtonAction(layout.ButtonCommit)
	if cmdCommit == nil {
		t.Fatal("ButtonCommit → cmd가 nil")
	}
	if _, ok := cmdCommit().(model.CommitConfirmedMsg); !ok {
		t.Errorf("ButtonCommit cmd 메시지 타입 불일치: %T", cmdCommit())
	}

	cmdSkip := m.handleButtonAction(layout.ButtonCommitSkip)
	if cmdSkip == nil {
		t.Fatal("ButtonCommitSkip → cmd가 nil")
	}
	if _, ok := cmdSkip().(model.CommitSkippedMsg); !ok {
		t.Errorf("ButtonCommitSkip cmd 메시지 타입 불일치: %T", cmdSkip())
	}
}

// CommitConfirmedMsg: 민감 파일 제외 스테이징+커밋 cmd 반환(실행은 하지 않음 — Stage1 T5 원칙).
func TestUpdateCommitConfirmedReturnsCommitCmd(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageConfirmCommit
	m.state.Filename = "plans/AI_PLAN_TEST_TEMP.json"

	_, cmd := m.Update(model.CommitConfirmedMsg{})
	if cmd == nil {
		t.Error("CommitConfirmedMsg 처리 시 커밋 cmd가 반환되어야 함")
	}
}

// CommitSkippedMsg: 커밋 생략 → Idle 복귀 및 상태 초기화(GitAutoCommit=false 경로와 동일).
func TestUpdateCommitSkippedResetsToIdle(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageConfirmCommit
	m.state.Requirement = "요구사항"
	m.state.Filename = "plans/AI_PLAN_DONE.json"

	out, _ := m.Update(model.CommitSkippedMsg{})
	m2 := out.(MainModel)

	if m2.state.Stage != model.StageIdle {
		t.Errorf("Stage = %v, want IDLE", m2.state.Stage)
	}
	if m2.state.Requirement != "" || m2.state.Filename != "" {
		t.Errorf("Requirement/Filename 초기화 안 됨: %q / %q", m2.state.Requirement, m2.state.Filename)
	}
}

// runGitPush는 push 전 ValidatePushReadiness를 검사한다 — 검증 실패 시 push를
// 실행하지 않고 GitPushDoneMsg{Success:false}로 사유를 반환한다.
// 실행 환경은 git 저장소가 아닌 임시 디렉터리이므로 검증이 반드시 실패한다.
func TestRunGitPushValidatesReadiness(t *testing.T) {
	m := setupPipelineTest(t)

	msg := m.runGitPush()()
	pushDone, ok := msg.(model.GitPushDoneMsg)
	if !ok {
		t.Fatalf("메시지 타입 = %T, want GitPushDoneMsg", msg)
	}
	if pushDone.Success {
		t.Error("검증 실패 환경에서 Success=true가 반환됨")
	}
	if !strings.Contains(pushDone.Error, "origin") {
		t.Errorf("에러에 사유(origin) 미포함: %q", pushDone.Error)
	}
}

// 복구 세션 존재 시: Idle 진입 + 재개 확인 버튼 표시 + 상태 필드 보존.
func TestNewMainModelRecoveredSessionShowsResumePrompt(t *testing.T) {
	setupPipelineTest(t) // cwd 격리만 재사용

	session := config.SessionState{
		Stage:       "architect",
		Requirement: "이전 요구사항",
		Filename:    "plans/X_TEMP.json",
		RetryCount:  2,
		SessionID:   "s1",
	}
	m := NewMainModel(config.DefaultConfig(), session)

	if m.state.Stage != model.StageIdle {
		t.Errorf("복구 세션 Stage = %v, want IDLE (즉시 재실행 금지)", m.state.Stage)
	}
	if kind := m.layout.InputPanel.GetFocusedButtonKind(); kind != layout.ButtonResume {
		t.Errorf("포커스 버튼 = %v, want ButtonResume", kind)
	}
	if m.state.Requirement != "이전 요구사항" || m.state.Filename != "plans/X_TEMP.json" || m.state.RetryCount != 2 {
		t.Errorf("복구 상태 필드 보존 실패: %q / %q / %d", m.state.Requirement, m.state.Filename, m.state.RetryCount)
	}
}

// 세션 복구 시 Init은 PhaseStartMsg을 즉시 발행하지 않는다(중복 실행 방지).
func TestInitDoesNotAutoResumeRecoveredSession(t *testing.T) {
	setupPipelineTest(t)

	session := config.SessionState{
		Stage:       "builder",
		Requirement: "이전 요구사항",
		Filename:    "plans/X_TEMP.json",
	}
	m := NewMainModel(config.DefaultConfig(), session)

	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init cmd가 nil")
	}
	check := func(msg tea.Msg) {
		if pm, ok := msg.(model.PhaseStartMsg); ok {
			t.Errorf("Init이 복구 세션을 즉시 재실행함: PhaseStartMsg(%v)", pm.Phase)
		}
	}
	switch m := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range m {
			if c == nil {
				continue
			}
			check(c())
		}
	default:
		check(m)
	}
}

// SessionResumeMsg: 기록된 단계의 PhaseStartMsg을 발행하고 재개 버튼을 숨긴다.
// 재개는 이전 실행의 이어가기가 아니라 해당 단계의 새 실행이다.
func TestUpdateSessionResumeEmitsPhaseStart(t *testing.T) {
	for _, tc := range []struct {
		sessionStage config.Stage
		want         model.Stage
	}{
		{"architect", model.StageArchitect},
		{"builder", model.StageBuilder},
		{"hitl", model.StageHITL},
		{"verifier", model.StageVerifier},
	} {
		m := setupPipelineTest(t)
		writeFile(t, "F", workPlanOneStage) // the approved plan must still exist
		m.restoreSession(config.SessionState{Stage: tc.sessionStage, Requirement: "R", Filename: "F"})
		m.state.Stage = model.StageIdle
		m.layout.InputPanel.ShowResumeButtons()

		out, cmd := m.Update(model.SessionResumeMsg{})
		m2 := out.(MainModel)

		if cmd == nil {
			t.Fatalf("stage=%s: SessionResumeMsg 처리 cmd가 nil", tc.sessionStage)
		}
		pm, ok := cmd().(model.PhaseStartMsg)
		if !ok {
			t.Fatalf("stage=%s: 메시지 타입 = %T, want PhaseStartMsg", tc.sessionStage, cmd())
		}
		if pm.Phase != tc.want {
			t.Errorf("stage=%s: Phase = %v, want %v", tc.sessionStage, pm.Phase, tc.want)
		}
		if m2.layout.InputPanel.ButtonsVisible() {
			t.Errorf("stage=%s: 재개 버튼이 숨겨지지 않음", tc.sessionStage)
		}
	}
}

// SessionDiscardMsg: 세션 폐기 후 완전 초기화.
func TestUpdateSessionDiscardResets(t *testing.T) {
	m := setupPipelineTest(t)
	m.session = config.SessionState{Stage: "verifier", Requirement: "R", Filename: "F", RetryCount: 2, SessionID: "s"}
	m.state.Stage = model.StageIdle
	m.state.Requirement = "R"
	m.state.Filename = "F"
	m.state.RetryCount = 2
	m.layout.InputPanel.ShowResumeButtons()

	out, _ := m.Update(model.SessionDiscardMsg{})
	m2 := out.(MainModel)

	if m2.state.Stage != model.StageIdle {
		t.Errorf("Stage = %v, want IDLE", m2.state.Stage)
	}
	if m2.state.Requirement != "" || m2.state.Filename != "" || m2.state.RetryCount != 0 || m2.state.SessionID != "" {
		t.Errorf("초기화 누락: %q / %q / %d / %q", m2.state.Requirement, m2.state.Filename, m2.state.RetryCount, m2.state.SessionID)
	}
	if m2.layout.InputPanel.ButtonsVisible() {
		t.Error("재개 버튼이 숨겨지지 않음")
	}
}

// previousRunAlive 판정은 session.PreviousAlive로 이동했다(Stage3) —
// 해당 테스트는 internal/session/session_test.go의 TestPreviousAlive가 담당.

// I1 회귀: 이미 stage된 민감 파일이 있으면 커밋을 중단하고 그 사실을 반환한다.
// 사용자 stage를 임의 해제하지 않는 플랜 제약 하에, 조용히 커밋하는 것보다
// 중단이 올바른 동작이다.
func TestRunCommitExecuteAbortsOnStagedSensitive(t *testing.T) {
	m := setupPipelineTest(t)

	// 임시 git 저장소 구성(식별 정보 주입)
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@test",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@test",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v 실패: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("init", "-b", "main")
	writeFile(t, ".env", "SECRET=1\n")
	run("add", ".env")
	m.state.Filename = "plans/X_TEMP.json"

	msg := m.runCommitExecute()()
	done, ok := msg.(model.GitCommitDoneMsg)
	if !ok {
		t.Fatalf("메시지 타입 = %T, want GitCommitDoneMsg", msg)
	}
	if done.Success {
		t.Error("staged 민감 파일이 있는데 커밋이 성공함")
	}
	if !strings.Contains(done.Error, "스테이징된 민감") {
		t.Errorf("에러에 사유 미포함: %q", done.Error)
	}
	// 커밋이 실제로 생성되지 않았는지 확인(커밋 없는 저장소에서 HEAD 검증 실패해야 정상)
	if err := exec.Command("git", "rev-parse", "--verify", "HEAD").Run(); err == nil {
		t.Error("커밋이 생성되면 안 됨")
	}
}

// I4 회귀: 커밋 실패 시에도 검토 화면이 복구된다(버튼 재표시 — [커밋 생략] 탈출구 보장).
// 무변경·전체 민감·git 훅 실패 등 평범한 케이스가 죽은 모달로 남으면 안 된다.
func TestGitCommitDoneFailureRestoresReviewButtons(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageConfirmCommit
	m.state.Filename = "plans/X_TEMP.json"
	m.layout.InputPanel.ShowCommitReviewButtons()
	m.layout.InputPanel.HideButtons() // [커밋 진행] 선택 직후의 숨김 상태 재현

	out, _ := m.Update(model.GitCommitDoneMsg{Success: false, Error: "커밋할 파일이 없습니다"})
	m2 := out.(MainModel)

	if !m2.layout.InputPanel.ButtonsVisible() {
		t.Error("커밋 실패 후 검토 버튼이 복구되지 않음 — 탈출구 없는 정지 상태")
	}
	if kind := m2.layout.InputPanel.GetFocusedButtonKind(); kind != layout.ButtonCommit {
		t.Errorf("포커스 버튼 = %v, want ButtonCommit", kind)
	}
}

// I5 회귀: ClearState 시 보류 중인 세션 저장은 폐기되어야 한다 — 지연 저장이
// 나중에 상태 파일을 재생성하면 다음 실행에서 유령 복구 프롬프트가 뜬다.
func TestClearSessionStateDiscardsPendingSave(t *testing.T) {
	m := setupPipelineTest(t)

	// waitForPid=true는 PID 대기로 저장을 최대 1초 지연시킨다 — 그 사이에 폐기.
	m.saveSessionState("architect", true)
	m.clearSessionState()

	// 지연 저장 goroutine이 깨어났을 시간을 충분히 준다.
	time.Sleep(1200 * time.Millisecond)

	if _, found, err := config.LoadState(); found || err != nil {
		t.Errorf("폐기 후 보류 저장이 상태 파일을 (재)생성했다: found=%v err=%v", found, err)
	}
}

// 최신 세대 저장은 폐기되지 않는다(정상 경로 보호).
func TestSaveSessionStateWritesLatestGeneration(t *testing.T) {
	m := setupPipelineTest(t)

	m.saveSessionState("architect", false)
	// 비동기 저장 완료 대기
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, found, _ := config.LoadState(); found {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, found, err := config.LoadState(); !found || err != nil {
		t.Errorf("정상 저장이 유실됨: found err=%v", err)
	}
}

// I7 회귀: 새 요구사항 제출 시 재시도 예산이 초기화되어야 한다 — 이전 파이프라인의
// 소진된 RetryCount가 다음 파이프라인 첫 실패를 즉시 "최대 초과"로 만들면 안 된다.
func TestRequirementSubmitResetsRetryCount(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.RetryCount = 3 // 이전 파이프라인이 예산을 모두 사용한 상태
	m.layout.InputPanel.SetValue("새 요구사항")

	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m2 := out.(MainModel)

	if m2.state.RetryCount != 0 {
		t.Errorf("RetryCount = %d, want 0 (새 요구사항은 예산을 새로 받아야 함)", m2.state.RetryCount)
	}
}

// I1 회귀: saveSessionState는 호출 시점의 Engine 값을 스냅샷으로 저장해야 한다 —
// 지연 저장 goroutine이 이후 변이(재시도 피드백 누적)를 읽어 모순된 복구 지점을
// 기록하면 안 된다.
func TestSaveSessionStateSnapshotsEngineAtCallTime(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.Stage = model.StageVerifier
	m.wf.Requirement = "원본"
	m.wf.Filename = "plans/X.json"
	m.wf.RetryCount = 0
	m.state.SessionID = "s1"

	// waitForPid=true → 에이전트가 없어 PID 대기로 저장이 최대 1초 지연된다.
	// 그 사이에 재시도가 Engine을 변이시킨다(실제 재시도 경로와 동일한 변이).
	m.saveSessionState("verifier", true)
	m.wf.RetryCount = 1
	m.wf.Requirement = "원본\n\n[검증 버그 리포트 - 재시도 1/3]:\n출력"
	m.wf.Stage = model.StageBuilder

	// 저장 완료 대기(PID 대기 1초 + 여유).
	time.Sleep(1500 * time.Millisecond)

	loaded, found, err := config.LoadState()
	if !found || err != nil {
		t.Fatalf("저장 미발견: found=%v err=%v", found, err)
	}
	if loaded.Requirement != "원본" || loaded.RetryCount != 0 || loaded.Stage != config.StageVerifier {
		t.Errorf("저장이 호출 이후 변이를 흡수했다(스냅샷 위반): stage=%q req=%q retry=%d", loaded.Stage, loaded.Requirement, loaded.RetryCount)
	}
}

// M2 회귀: Engine Stage는 NewMainModel 시점부터 state와 동일해야 한다 —
// zero 값(ConfigWizard)이 남으면 늦은 메시지의 syncWorkflow가 상태를 되돌린다.
func TestNewMainModelSeedsEngineStage(t *testing.T) {
	m := setupPipelineTest(t)
	if m.wf.Stage != model.StageIdle {
		t.Errorf("wf.Stage = %v, want IDLE (zero 값 ConfigWizard 유지 금지)", m.wf.Stage)
	}

	m2 := NewMainModel(config.DefaultConfig(), config.SessionState{Stage: "architect", Requirement: "R", Filename: "F"})
	if m2.wf.Stage != model.StageIdle {
		t.Errorf("복구 세션 wf.Stage = %v, want IDLE", m2.wf.Stage)
	}
}

// Verifier 통과 + GitAutoCommit=false: Idle 복귀 시 완료 사실을 로그에 남겨야 한다
// (회귀: 아무 메시지 없이 Idle로 돌아가 사용자가 "멈춤"으로 오인).
func TestUpdateVerifierPassedNoAutoCommitAnnouncesCompletion(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.GitAutoCommit = false
	m.state.Stage = model.StageVerifier
	m.state.Requirement = "원본 요구사항"
	m.state.Filename = "plans/AI_PLAN_DONE.json"
	m.state.SpinnerActive = true
	m.state.VerifierOutput = []string{"검증 결과 이상 없음", "VERIFICATION_PASSED"}
	m.wf.Stage = model.StageVerifier
	m.wf.Requirement = "원본 요구사항"
	m.wf.Filename = "plans/AI_PLAN_DONE.json"

	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m2 := out.(MainModel)

	if m2.state.Stage != model.StageIdle {
		t.Fatalf("Stage = %v, want IDLE", m2.state.Stage)
	}
	joined := strings.Join(m2.layout.LogPanel.Content(), "\n")
	if !strings.Contains(joined, "Phase 3 검증 완료") {
		t.Errorf("검증 완료 로그 누락:\n%s", joined)
	}
	if !strings.Contains(joined, "AI_PLAN_DONE.json") {
		t.Errorf("완료 안내에 기획서 파일명 누락:\n%s", joined)
	}
}

// builder CLI args에 {filename}이 없는(-f 없는) CLI일 때만 기획서 경로 안내가
// Builder 프롬프트에 붙는다. 기본(opencode) 설정은 기존 프롬프트와 바이트 단위 동일.
func TestBuilderPrompt_PlanHintOnlyWithoutFilenameArg(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.Requirement = "요구"
	m.state.Filename = "x.json"

	// 기본(opencode) 설정: -f {filename}이 있으므로 힌트가 없어야 한다.
	if p := m.builderPrompt(); strings.Contains(p, "기획서 파일:") {
		t.Errorf("기본 builder 프롬프트에 힌트가 붙음: %q", p)
	}
	if p, want := m.builderPrompt(), workflow.AppendKnowledge(workflow.BuilderPrompt("요구"), ""); p != want {
		t.Errorf("기본 builder 프롬프트가 변경됨:\n got %q\nwant %q", p, want)
	}

	// claude 프리셋(-f 없음): 힌트가 프롬프트 끝에 붙는다.
	claude, ok := config.AgentPreset("builder", "claude")
	if !ok {
		t.Fatal("builder/claude 프리셋 없음")
	}
	m.cfg.Agents["builder"] = claude
	if p := m.builderPrompt(); !strings.HasSuffix(p, workflow.BuilderPlanFileHint("x.json")) {
		t.Errorf("claude builder 프롬프트가 힌트로 끝나지 않음: %q", p)
	}

	// 지식 섹션이 있으면 힌트는 요구사항 바로 뒤(지식 섹션보다 앞)에 붙는다.
	m2, s := withStores(t, setupPipelineTest(t))
	m2.wf.Requirement = "요구"
	m2.state.Filename = "x.json"
	m2.cfg.Agents["builder"] = claude
	e := addEntry(t, s.Global, rag.KindRule, "규칙테스트")
	m2.wf.Knowledge = workflow.KnowledgeState{Refs: []workflow.KnowledgeRef{
		{ID: e.ID, Scope: "global", Kind: "rule", Title: "규칙테스트", Stages: []string{"builder"}},
	}}
	p := m2.builderPrompt()
	hint := workflow.BuilderPlanFileHint("x.json")
	if !strings.Contains(p, hint) {
		t.Fatalf("지식 섹션이 있어도 힌트 필요: %q", p)
	}
	if !strings.Contains(p, "[참고: 과거 지식") {
		t.Fatalf("지식 섹션 없음: %q", p)
	}
	if !strings.Contains(p, workflow.BuilderPrompt("요구")+hint) {
		t.Errorf("힌트가 요구사항 바로 뒤에 붙지 않음: %q", p)
	}
	if strings.Index(p, hint) > strings.Index(p, "[참고: 과거 지식") {
		t.Errorf("힌트가 지식 섹션 뒤에 붙음: %q", p)
	}
}
