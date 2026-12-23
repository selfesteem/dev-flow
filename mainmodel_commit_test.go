package main

import (
	"os/exec"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// confirmCommitStage는 ConfirmCommit 단계 진입(버튼 표시 포함)까지 세팅한다.
func confirmCommitStage(t *testing.T, m MainModel) MainModel {
	t.Helper()
	out, _ := m.Update(model.CommitReviewMsg{})
	got := out.(MainModel)
	if got.state.Stage != model.StageConfirmCommit {
		t.Fatalf("Stage = %v, want StageConfirmCommit", got.state.Stage)
	}
	return got
}

func logContains(lines []string, want string) bool {
	for _, l := range lines {
		if l == want {
			return true
		}
	}
	return false
}

// 문서 18 결정 3 — 검토 화면에 --stat 요약이 함께 표시된다.
func TestCommitReviewShowsStat(t *testing.T) {
	m := setupPipelineTest(t)
	stat := []string{"   a.go | +3 −0", "1 files changed, +3 −0"}
	out, _ := m.Update(model.CommitReviewMsg{Changes: []string{"?? a.go"}, Stat: stat})
	m2 := out.(MainModel)

	lines := m2.layout.LogPanel.Content()
	for _, want := range stat {
		if !logContains(lines, want) {
			t.Errorf("로그에 stat 줄 %q 없음: %v", want, lines)
		}
	}
}

// 문서 18 결정 3 — 요약 계산 실패는 경고 한 줄만 남기고 검토를 계속한다.
func TestCommitReviewStatErrWarns(t *testing.T) {
	m := setupPipelineTest(t)
	out, _ := m.Update(model.CommitReviewMsg{Changes: []string{"?? a.go"}, StatErr: "boom"})
	m2 := out.(MainModel)

	if !logContains(m2.layout.LogPanel.Content(), "⚠️ 변경 요약 계산 실패: boom") {
		t.Errorf("경고 줄 없음: %v", m2.layout.LogPanel.Content())
	}
	if m2.state.Stage != model.StageConfirmCommit {
		t.Errorf("Stage = %v, want StageConfirmCommit (검토 계속)", m2.state.Stage)
	}
	if !m2.layout.InputPanel.ButtonsVisible() {
		t.Error("버튼이 보이지 않음 (검토 계속)")
	}
}

// 문서 18 결정 4 — alt+d로 diff 표시, alt+d/Esc로 원래 로그 복원.
func TestCommitDiffToggleRestoresLog(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageConfirmCommit
	m.layout.InputPanel.ShowCommitReviewButtons()
	m.layout.LogPanel.SetContent([]string{"x", "y"})

	out, _ := m.Update(model.CommitDiffMsg{Text: "diff --git a b\n+1"})
	m2 := out.(MainModel)
	if !m2.commitDiffView {
		t.Fatal("commitDiffView = false, want true")
	}
	if got := m2.layout.LogPanel.Content(); !logContains(got, "diff --git a b") || !logContains(got, "+1") {
		t.Fatalf("diff 화면 아님: %v", got)
	}

	// alt+d로 복원
	out, _ = m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d"), Alt: true})
	m3 := out.(MainModel)
	if m3.commitDiffView {
		t.Error("alt+d 후에도 commitDiffView = true")
	}
	if got := m3.layout.LogPanel.Content(); len(got) != 2 || got[0] != "x" || got[1] != "y" {
		t.Fatalf("로그 복원 안 됨: %v", got)
	}

	// 다시 열고 Esc로 복원
	out, _ = m3.Update(model.CommitDiffMsg{Text: "diff"})
	m4 := out.(MainModel)
	out, _ = m4.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m5 := out.(MainModel)
	if m5.commitDiffView {
		t.Error("Esc 후에도 commitDiffView = true")
	}
	if got := m5.layout.LogPanel.Content(); len(got) != 2 || got[0] != "x" || got[1] != "y" {
		t.Fatalf("Esc 후 로그 복원 안 됨: %v", got)
	}
}

// 리뷰 초점 1 — diff 화면에서 바로 [커밋 진행]이면 원래 로그를 복원한 뒤 결과가 붙는다.
func TestCommitConfirmRestoresLogFromDiff(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageConfirmCommit
	m.layout.InputPanel.ShowCommitReviewButtons()
	m.layout.LogPanel.SetContent([]string{"원본 로그"})

	out, _ := m.Update(model.CommitDiffMsg{Text: "diff --git"})
	m2 := out.(MainModel)
	if !m2.commitDiffView {
		t.Fatal("사전 조건: diff 화면 아님")
	}

	out, _ = m2.Update(model.CommitConfirmedMsg{})
	m3 := out.(MainModel)
	if m3.commitDiffView {
		t.Error("커밋 진행 후에도 diff 화면")
	}
	if !logContains(m3.layout.LogPanel.Content(), "원본 로그") {
		t.Errorf("원래 로그가 사라짐: %v", m3.layout.LogPanel.Content())
	}
}

// 리뷰 Important 2 — diff 계산 중 커밋으로 전환하면 늦은 결과가 로그를 덮지 않는다.
func TestCommitDiffStaleMsgAfterConfirm(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageConfirmCommit
	m.layout.InputPanel.ShowCommitReviewButtons()
	m.layout.LogPanel.SetContent([]string{"원본 로그"})

	cmd := m.toggleCommitDiff()
	if cmd == nil || !m.commitDiffPending {
		t.Fatal("diff 계산이 시작되지 않음")
	}
	seq := m.commitDiffSeq

	out, _ := m.Update(model.CommitConfirmedMsg{})
	m2 := out.(MainModel) // 커밋 진행 — 시퀀스 무효화

	out, _ = m2.Update(model.CommitDiffMsg{Seq: seq, Text: "diff --git 늦은 결과"})
	m3 := out.(MainModel)
	if m3.commitDiffView {
		t.Error("늦은 diff 결과가 화면을 덮음")
	}
	if got := m3.layout.LogPanel.Content(); !logContains(got, "원본 로그") || logContains(got, "diff --git 늦은 결과") {
		t.Errorf("로그가 오염됨: %v", got)
	}
}

// 리뷰 Important 2 — 계산 중 중복 alt+d는 무시해 백업 오염을 막는다.
func TestCommitDiffDuplicateToggleIgnored(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageConfirmCommit
	m.layout.InputPanel.ShowCommitReviewButtons()
	m.layout.LogPanel.SetContent([]string{"원본 로그"})

	if cmd := m.toggleCommitDiff(); cmd == nil {
		t.Fatal("첫 diff 요청이 시작되지 않음")
	}
	if cmd := m.toggleCommitDiff(); cmd != nil {
		t.Error("계산 중 중복 요청이 Cmd를 반환함")
	}
	if m.commitDiffSeq != 1 {
		t.Errorf("중복 요청이 시퀀스를 증가시킴: seq = %d", m.commitDiffSeq)
	}
}

// 리뷰 Important 2 — diff 화면에서 중복 결과가 와도 백업을 다시 만들지 않는다.
func TestCommitDiffIgnoresStaleSeq(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageConfirmCommit
	m.layout.InputPanel.ShowCommitReviewButtons()
	m.layout.LogPanel.SetContent([]string{"원본 로그"})

	m.toggleCommitDiff() // seq 1 요청 시작
	out, _ := m.Update(model.CommitDiffMsg{Seq: m.commitDiffSeq, Text: "diff 첫 결과"})
	m2 := out.(MainModel)
	if !m2.commitDiffView {
		t.Fatal("사전 조건: diff 화면 아님")
	}

	// 현재 화면의 시퀀스와 다른 오래된 결과는 무시 — 현재 diff 화면이 유지된다.
	out, _ = m2.Update(model.CommitDiffMsg{Seq: m2.commitDiffSeq + 10, Text: "diff 오래된 결과"})
	m3 := out.(MainModel)
	if got := m3.layout.LogPanel.Content(); logContains(got, "diff 오래된 결과") {
		t.Errorf("오래된 결과가 화면에 반영됨: %v", got)
	}
	if got := m3.layout.LogPanel.Content(); !logContains(got, "diff 첫 결과") {
		t.Errorf("현재 diff가 사라짐: %v", got)
	}
}

// 리뷰 Minor 6 — 변경이 없으면 빈 줄 대신 안내를 표시한다.
func TestCommitDiffEmptyShowsNotice(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageConfirmCommit
	m.layout.InputPanel.ShowCommitReviewButtons()

	out, _ := m.Update(model.CommitDiffMsg{Text: ""})
	m2 := out.(MainModel)
	if got := m2.layout.LogPanel.Content(); !logContains(got, "변경 없음") {
		t.Errorf("빈 diff 안내 없음: %v", got)
	}
}

// 문서 18 결정 5 — [메시지 수정]으로 현재 메시지를 불러와 고친 뒤 Enter로 저장.
func TestCommitEditSaveOverride(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.Mode = workflow.ModePlan
	m.wf.Filename = ".dev-flow/plans/PLAN_20261123_x.md"
	m = confirmCommitStage(t, m)

	m.handleButtonAction(layout.ButtonCommitEdit)
	if !m.commitEditing {
		t.Fatal("편집 모드 아님")
	}
	if got := m.layout.InputPanel.Value(); got != "docs: PLAN_20261123_x" {
		t.Fatalf("편집 초기값 = %q, want %q", got, "docs: PLAN_20261123_x")
	}

	m.layout.InputPanel.SetValue("docs: 새 제목\n\n본문")
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m2 := out.(MainModel)
	if m2.commitEditing {
		t.Fatal("Enter 후에도 편집 모드")
	}
	if got := m2.commitMessage(); got != "docs: 새 제목\n\n본문" {
		t.Fatalf("commitMessage = %q", got)
	}
	if !m2.layout.InputPanel.ButtonsVisible() {
		t.Error("저장 후 버튼 미표시")
	}
	if !logContains(m2.layout.LogPanel.Content(), "✏️ 커밋 메시지:") {
		t.Errorf("저장 로그 없음: %v", m2.layout.LogPanel.Content())
	}
}

// 문서 18 결정 5 — 공백만 남기고 저장하면 기본 메시지로 돌아간다.
func TestCommitEditBlankRestoresDefault(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.Mode = workflow.ModePlan
	m.wf.Filename = ".dev-flow/plans/PLAN_20261123_x.md"
	m = confirmCommitStage(t, m)

	m.handleButtonAction(layout.ButtonCommitEdit)
	m.layout.InputPanel.SetValue("  \n ")
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m2 := out.(MainModel)

	if got := m2.commitMessage(); got != m2.defaultCommitMessage() {
		t.Fatalf("commitMessage = %q, want 기본 메시지 %q", got, m2.defaultCommitMessage())
	}
}

// 문서 18 결정 5 — Esc 취소는 이전 값을 그대로 둔다.
func TestCommitEditCancelKeepsPrevious(t *testing.T) {
	m := setupPipelineTest(t)
	m.wf.Mode = workflow.ModePlan
	m.wf.Filename = ".dev-flow/plans/PLAN_20261123_x.md"
	m = confirmCommitStage(t, m)
	m.commitMessageOverride = "feat: A"

	m.handleButtonAction(layout.ButtonCommitEdit)
	m.layout.InputPanel.SetValue("feat: B")
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m2 := out.(MainModel)

	if got := m2.commitMessage(); got != "feat: A" {
		t.Fatalf("취소 후 commitMessage = %q, want %q", got, "feat: A")
	}
	if m2.commitEditing {
		t.Error("취소 후에도 편집 모드")
	}
}

// 리뷰 초점 3 — 편집 중 alt+d·Tab·숫자는 모두 입력창으로 가고 diff·버튼이 움직이지 않는다.
func TestCommitEditSwallowsKeys(t *testing.T) {
	m := setupPipelineTest(t)
	m = confirmCommitStage(t, m)
	m.handleButtonAction(layout.ButtonCommitEdit)

	for _, key := range []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune("d"), Alt: true},
		{Type: tea.KeyTab},
		{Type: tea.KeyRunes, Runes: []rune{'1'}},
	} {
		out, _ := m.Update(key)
		m = out.(MainModel)
		if m.commitDiffView {
			t.Errorf("키 %v 후 commitDiffView = true", key)
		}
		if !m.commitEditing {
			t.Errorf("키 %v 후 편집 모드 해제", key)
		}
		if m.layout.InputPanel.ButtonsVisible() {
			t.Errorf("키 %v 후 버튼 표시됨", key)
		}
	}
	if got := m.layout.InputPanel.Value(); !strings.Contains(got, "1") {
		t.Errorf("숫자 입력이 textarea에 반영되지 않음: %q", got)
	}
}

// 문서 18 결정 5 — alt+enter는 저장이 아니라 줄바꿈이다.
func TestCommitEditAltEnterIsNewline(t *testing.T) {
	m := setupPipelineTest(t)
	m = confirmCommitStage(t, m)
	m.handleButtonAction(layout.ButtonCommitEdit)
	m.layout.InputPanel.SetValue("a")

	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	m2 := out.(MainModel)

	if !m2.commitEditing {
		t.Fatal("alt+enter로 저장되었음 (줄바꿈이어야 함)")
	}
	if got := m2.layout.InputPanel.Value(); !strings.Contains(got, "\n") {
		t.Fatalf("Value = %q, 줄바꿈 포함 기대", got)
	}
}

// 리뷰 초점 2 — 커밋 실패 후 재시도에도 수정한 메시지를 쓴다.
func TestCommitOverrideSurvivesCommitFailure(t *testing.T) {
	m := setupPipelineTest(t)
	m = confirmCommitStage(t, m)
	m.commitMessageOverride = "feat: X"

	out, _ := m.Update(model.GitCommitDoneMsg{Success: false, Error: "e"})
	m2 := out.(MainModel)

	if got := m2.commitMessage(); got != "feat: X" {
		t.Fatalf("재시도 commitMessage = %q, want %q", got, "feat: X")
	}
	if !m2.layout.InputPanel.ButtonsVisible() {
		t.Error("커밋 실패 후 버튼 미표시 (재시도 불가)")
	}
}

// 전역 제약 — resetWorkflow에서 커밋 UI 상태를 초기화한다.
func TestResetWorkflowClearsCommitUI(t *testing.T) {
	m := setupPipelineTest(t)
	m.commitMessageOverride = "feat: X"
	m.commitEditing = true
	m.commitDiffView = true
	m.commitLogBackup = []string{"old"}
	m.layout.InputPanel.SetMultiline(true)

	m.resetWorkflow()

	if m.commitMessageOverride != "" || m.commitEditing || m.commitDiffView || m.commitLogBackup != nil {
		t.Fatalf("초기화 안 됨: override=%q editing=%v diffView=%v backup=%v",
			m.commitMessageOverride, m.commitEditing, m.commitDiffView, m.commitLogBackup)
	}
}

// 문서 18 결정 6 — PLAN 커밋도 수정한 메시지를 쓴다.
func TestPlanCommitUsesOverride(t *testing.T) {
	m := setupPipelineTest(t)
	runGitMain(t, "init", "-b", "main")
	writeFile(t, "PLAN_x.md", "# plan\n")

	m.wf.Mode = workflow.ModePlan
	m.wf.Filename = "PLAN_x.md"
	m.commitMessageOverride = "docs: 수정됨"

	msg := m.runPlanCommitExecute()()
	done, ok := msg.(model.GitCommitDoneMsg)
	if !ok || !done.Success {
		t.Fatalf("runPlanCommitExecute 결과 = %#v", msg)
	}
	out := runGitMain(t, "log", "-1", "--format=%B")
	if !strings.HasPrefix(out, "docs: 수정됨") {
		t.Fatalf("커밋 메시지 = %q, want %q 시작", out, "docs: 수정됨")
	}
}

// runGitMain은 메인 패키지 테스트용 git 실행 헬퍼다(git_test.go와 별도).
func runGitMain(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Env = append(cmd.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@test",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@test",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v 실패: %v\n%s", args, err, out)
	}
	return string(out)
}
