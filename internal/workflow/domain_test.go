package workflow

import (
	"strings"
	"testing"
	"time"
)

// Stage4 T1 — Task/Step/Execution 도메인 모델 (브리프 3.5).
// 상태 문자열은 세션 JSON에 직렬화되므로 값 자체를 고정한다.

func TestDomainConstantsArePinned(t *testing.T) {
	// TaskStatus
	if TaskActive != "ACTIVE" || TaskCompleted != "COMPLETED" || TaskFailed != "FAILED" || TaskAborted != "ABORTED" {
		t.Errorf("TaskStatus 값 변경: %q %q %q %q", TaskActive, TaskCompleted, TaskFailed, TaskAborted)
	}
	// StepKind — 브리프: architect/hitl/builder/verifier/git
	if StepArchitect != "architect" || StepHITL != "hitl" || StepBuilder != "builder" ||
		StepVerifier != "verifier" || StepGit != "git" {
		t.Errorf("StepKind 값 변경: %q %q %q %q %q", StepArchitect, StepHITL, StepBuilder, StepVerifier, StepGit)
	}
	// StepStatus
	if StepPending != "PENDING" || StepRunning != "RUNNING" || StepInterrupted != "INTERRUPTED" ||
		StepPassed != "PASSED" || StepFailed != "FAILED" || StepSkipped != "SKIPPED" {
		t.Errorf("StepStatus 값 변경")
	}
}

// ID 생성 규칙: task_{unix}_{rand4}, step_{kind}_{seq}, exec_{unix}_{rand4}
func TestIDFormats(t *testing.T) {
	if got := NewTaskID(1700000000, "ab3f"); got != "task_1700000000_ab3f" {
		t.Errorf("NewTaskID = %q", got)
	}
	if got := NewStepID(StepBuilder, 1); got != "step_builder_1" {
		t.Errorf("NewStepID = %q", got)
	}
	if got := NewExecID(1700000000, "9xz1"); got != "exec_1700000000_9xz1" {
		t.Errorf("NewExecID = %q", got)
	}
}

func TestRandTokenIsFourHexChars(t *testing.T) {
	for i := 0; i < 20; i++ {
		tok := RandToken()
		if len(tok) != 4 {
			t.Fatalf("RandToken 길이 = %d, want 4", len(tok))
		}
		for _, c := range tok {
			if !strings.ContainsRune("0123456789abcdef", c) {
				t.Fatalf("RandToken 비-HEX 문자: %q", tok)
			}
		}
	}
}

func TestEngineStartTaskCreatesActiveTaskAndResetsHistory(t *testing.T) {
	e := &Engine{MaxRetries: 3}
	// 이전 태스크의 이력이 남아 있는 상태에서 시작
	e.BeginStep(StepBuilder)
	e.RecordExecution(StepBuilder, "opencode", time.Unix(1, 0))

	tsk := e.StartTask("요구사항A")

	if tsk.Status != TaskActive || tsk.Requirement != "요구사항A" || tsk.ID == "" || tsk.CreatedAt.IsZero() {
		t.Errorf("StartTask = %+v", tsk)
	}
	if len(e.Tasks) != 1 {
		t.Errorf("Tasks = %d, want 1 (신규 태스크는 이력을 리셋)", len(e.Tasks))
	}
	if len(e.Steps) != 0 || len(e.Executions) != 0 {
		t.Errorf("이력 리셋 실패: steps=%d execs=%d", len(e.Steps), len(e.Executions))
	}
}

func TestEngineBeginStepCreatesThenReusesStep(t *testing.T) {
	e := &Engine{}
	tsk := e.StartTask("R")

	s := e.BeginStep(StepArchitect)
	if s.Kind != StepArchitect || s.Status != StepRunning || s.TaskID != tsk.ID || s.Attempts != 0 {
		t.Errorf("첫 BeginStep = %+v", s)
	}
	if s.ID != "step_architect_1" {
		t.Errorf("Step ID = %q, want step_architect_1", s.ID)
	}

	// 재시도는 동일 논리 단계를 재사용한다(Attempts는 RecordExecution이 증가).
	e.RecordExecution(StepArchitect, "claude", time.Unix(1, 0))
	s2 := e.BeginStep(StepArchitect)
	if s2.ID != s.ID {
		t.Errorf("재시도가 새 Step을 만듦: %q vs %q", s2.ID, s.ID)
	}
	if s2.Status != StepRunning || s2.Attempts != 1 {
		t.Errorf("재사용 BeginStep = %+v, want RUNNING/Attempts=1", s2)
	}
}

func TestEngineRecordExecutionTracksExecutionAndAttempts(t *testing.T) {
	e := &Engine{}
	e.StartTask("R")
	e.BeginStep(StepBuilder)

	ex := e.RecordExecution(StepBuilder, "opencode", time.Unix(100, 0))
	if ex.StepID != "step_builder_1" || ex.Agent != "opencode" || !ex.StartedAt.Equal(time.Unix(100, 0)) {
		t.Errorf("Execution = %+v", ex)
	}
	if ex.ID == "" || ex.LogFile != "" || ex.EndedAt != (time.Time{}) {
		t.Errorf("신규 Execution 초기값 = %+v (LogFile/End는 종료 시 기록)", ex)
	}
	if len(e.Executions) != 1 {
		t.Errorf("Executions = %d, want 1", len(e.Executions))
	}
	s, _ := e.StepByKind(StepBuilder)
	if s.Attempts != 1 {
		t.Errorf("Attempts = %d, want 1", s.Attempts)
	}

	e.RecordExecution(StepBuilder, "opencode", time.Unix(101, 0))
	s, _ = e.StepByKind(StepBuilder)
	if s.Attempts != 2 {
		t.Errorf("재시도 Attempts = %d, want 2", s.Attempts)
	}
}

func TestEngineFinishStepAndApproveStep(t *testing.T) {
	e := &Engine{}
	e.StartTask("R")
	e.BeginStep(StepVerifier)
	e.FinishStep(StepVerifier, StepPassed)
	s, ok := e.StepByKind(StepVerifier)
	if !ok || s.Status != StepPassed {
		t.Errorf("FinishStep 후 = %+v ok=%v", s, ok)
	}

	// 승인 기록은 Step이 없어도 기록된다(세션 재개 등 이력 부재 시나리오 포함).
	e.ApproveStep(StepHITL)
	s, ok = e.StepByKind(StepHITL)
	if !ok || !s.Approved {
		t.Errorf("ApproveStep 후 = %+v ok=%v, want Approved=true", s, ok)
	}
}

func TestEngineCompleteTask(t *testing.T) {
	e := &Engine{}
	e.StartTask("R")
	e.CompleteTask(TaskCompleted)
	if e.Tasks[0].Status != TaskCompleted {
		t.Errorf("Task.Status = %v, want COMPLETED", e.Tasks[0].Status)
	}
}
