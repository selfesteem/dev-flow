package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/git"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// P1-2 체크포인트·롤백 UI 흐름 테스트(임시 Git 저장소).

// initGitRepo는 현재(임시) 디렉터리에 Git 저장소를 만든다.
func initGitRepo(t *testing.T) {
	t.Helper()
	cmd := exec.Command("git", "init", "-b", "main")
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@test",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@test",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init 실패: %v\n%s", err, out)
	}
}

// gitRun은 테스트 식별 정보를 넣어 git을 실행한다.
func gitRun(t *testing.T, args ...string) string {
	t.Helper()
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

// seedBuilderRan은 Builder가 한 번 이상 실행된 작업 상태를 만든다(체크포인트 포함).
func seedBuilderRan(t *testing.T, m MainModel) {
	t.Helper()
	initGitRepo(t)
	os.WriteFile("base.txt", []byte("v1"), 0o644)
	gitRun(t, "add", "-A")
	gitRun(t, "commit", "-m", "baseline")

	m.wf.StartTask("요구사항")
	m.wf.RecordExecution(workflow.StepBuilder, "opencode", time.Now()) // Attempts=1 (Builder 실행 1회)
	cp, err := git.CreateCheckpoint(m.wf.Tasks[0].ID)
	if err != nil {
		t.Fatalf("CreateCheckpoint 실패: %v", err)
	}
	m.wf.Checkpoint = &cp
	// Builder 흉내: 코드 수정.
	os.WriteFile("base.txt", []byte("builder-change"), 0o644)
}

// Builder 실행 후 재시도 예산 소진 [중단] → 롤백 선택이 먼저 뜨고,
// [작업 롤백] 실행 시 워킹 트리가 시작 시점으로 되돌아간다.
func TestRollbackOfferedThenRestoresWorktree(t *testing.T) {
	m := setupPipelineTest(t)
	seedBuilderRan(t, m)
	m.wf.PendingDecision = "retry:builder"
	m.state.Stage = model.StageVerifier
	m.wf.Stage = model.StageVerifier

	// [중단] — 롤백 제안으로 전환된다(즉시 Idle 아님).
	m.handleButtonAction(layout.ButtonAbort)
	if m.wf.PendingDecision != workflow.PendingRollback {
		t.Fatalf("PendingDecision = %q, want rollback", m.wf.PendingDecision)
	}
	if !m.layout.InputPanel.ButtonsVisible() {
		t.Fatal("롤백 버튼이 표시되지 않음")
	}
	if !logHas(m, "되돌릴지 선택하세요") {
		t.Errorf("롤백 안내 로그 없음: %v", m.layout.LogPanel.Content())
	}

	// [작업 롤백] — 워킹 트리 복원 + Idle 복귀.
	m.handleButtonAction(layout.ButtonRollback)
	if m.state.Stage != model.StageIdle || m.wf.PendingDecision != "" || m.wf.Checkpoint != nil {
		t.Errorf("롤백 후 상태 오류: stage=%v pending=%q cp=%v", m.state.Stage, m.wf.PendingDecision, m.wf.Checkpoint)
	}
	if got, _ := os.ReadFile("base.txt"); string(got) != "v1" {
		t.Errorf("base.txt = %q, want v1 (롤백 미적용)", got)
	}
}

// 체크포인트가 없으면(Builder 미실행) [중단]은 기존 중단 경로를 따른다.
func TestAbortWithoutCheckpointSkipsRollbackOffer(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.StartTask("요구사항")
	m.wf.PendingDecision = "retry:builder"

	m.handleButtonAction(layout.ButtonAbort)
	if m.wf.PendingDecision == workflow.PendingRollback {
		t.Error("체크포인트 없이 롤백 제안이 떴음")
	}
	if m.state.Stage != model.StageIdle {
		t.Errorf("stage = %v, want IDLE(기존 중단 경로)", m.state.Stage)
	}
}

// checkpoint.enabled=false면 Builder 시작 시 체크포인트을 만들지 않는다.
func TestEnsureCheckpointDisabled(t *testing.T) {
	m := setupPipelineTest(t)
	m.cfg.Checkpoint.Enabled = false
	m.wf.StartTask("요구사항")

	m.ensureCheckpoint()
	if m.wf.Checkpoint != nil {
		t.Error("비활성 설정인데 체크포인트가 생성됨")
	}
}

// Builder PhaseStart는 활성 설정에서 체크포인트를 만든다(1회).
func TestPhaseStartBuilderCreatesCheckpoint(t *testing.T) {
	m := setupPipelineTest(t)
	initGitRepo(t)
	os.WriteFile("base.txt", []byte("v1"), 0o644)
	gitRun(t, "add", "-A")
	gitRun(t, "commit", "-m", "baseline")
	m.wf.StartTask("요구사항")

	out, _ := m.Update(model.PhaseStartMsg{Phase: model.StageBuilder})
	m2 := out.(MainModel)
	if m2.wf.Checkpoint == nil {
		t.Fatal("Builder 시작 시 체크포인트가 생성되지 않음")
	}
	if !strings.HasPrefix(m2.wf.Checkpoint.Ref, "refs/dev-flow/checkpoints/") {
		t.Errorf("ref = %q, want refs/dev-flow/checkpoints/ prefix", m2.wf.Checkpoint.Ref)
	}

	// 재시도 재진입(PhaseStart Builder)은 기존 체크포인트를 유지한다.
	old := m2.wf.Checkpoint
	out3, _ := m2.Update(model.PhaseStartMsg{Phase: model.StageBuilder})
	m3 := out3.(MainModel)
	if m3.wf.Checkpoint != old {
		t.Error("재진입 시 체크포인트가 재생성됨(1회 규칙 위반)")
	}
}
