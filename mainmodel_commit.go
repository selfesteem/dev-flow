package main

// 커밋 검토 UI 상태(문서 18: 커밋 diff 보기·메시지 편집) — diff 화면 전환, 로그 백업,
// 메시지 편집 모드, 수정 메시지 보관을 한곳에 모은다. diff·stat 계산 자체는
// internal/git(diff.go)이 담당하고 여기는 MainModel 배선만 한다.

import (
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/git"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/knowledge"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// defaultCommitMessage는 수정이 없을 때 쓰는 기본 커밋 메시지다.
// PLAN은 "docs: {이름}", BUILD는 기획서 JSON title 기반(P1-1)을 그대로 계승한다.
func (m MainModel) defaultCommitMessage() string {
	if m.isPlanTask() {
		if m.wf.Work != nil {
			return "docs: " + filepath.Base(m.wf.Work.Dir) // 업무 폴더 PLAN — 폴더명이 이름이다
		}
		return workflow.DocsCommitMessage(m.wf.Filename)
	}
	title := ""
	if data, err := os.ReadFile(m.wf.Filename); err == nil {
		title = agent.PlanTitle(string(data))
	}
	msg := planKeyCommitMessage(workflow.CommitMessage(m.wf.Filename, title), m.wf.Filename)
	if suffix := m.workSuffix(); suffix != "" {
		// 업무 단계 표시는 제목 줄 끝에 붙인다(본문의 plan: 줄은 그대로).
		if i := strings.Index(msg, "\n"); i >= 0 {
			return msg[:i] + suffix + msg[i:]
		}
		return msg + suffix
	}
	return msg
}

// planKeyCommitMessage는 CommitMessage가 넣은 기획서 이름(파일명)을 지식 키와 같은 plans 기준
// 상대경로로 바꾼다 — 업무 폴더 단계는 "plan: {폴더}/stage1"처럼 업무를 구분한다.
// 평면 기획서는 키가 파일명과 같아 메시지가 바뀌지 않는다.
func planKeyCommitMessage(msg, filename string) string {
	base := strings.TrimSuffix(filepath.Base(filename), ".json")
	key := strings.TrimSuffix(knowledge.PlanKey(config.PlansDir, filename), ".json")
	if key == base {
		return msg
	}
	if strings.HasSuffix(msg, "\n\nplan: "+base) {
		return strings.TrimSuffix(msg, base) + key
	}
	if msg == "feat: "+base {
		return "feat: " + key
	}
	return msg
}

// commitMessage는 수정 메시지(공백이 아니면) 우선, 아니면 기본 메시지다.
func (m MainModel) commitMessage() string {
	if strings.TrimSpace(m.commitMessageOverride) != "" {
		return m.commitMessageOverride
	}
	return m.defaultCommitMessage()
}

// handleCommitKey는 ConfirmCommit 단계 전용 키 처리다(문서 18 결정 4·5).
// 편집 중에는 모든 키를 입력창이 받아 diff 토글·버튼 이동으로 새지 않게 하고,
// 편집 중이 아니면 alt+d(diff 토글)와 diff 화면의 Esc(닫기)만 가로챈다.
// 나머지는 false를 반환해 기존 단계 분기(버튼 Tab/Enter)로 흘린다.
func (m *MainModel) handleCommitKey(msg tea.KeyMsg) (bool, tea.Cmd) {
	if m.state.Stage != model.StageConfirmCommit {
		return false, nil
	}
	if m.commitEditing {
		switch {
		case msg.Type == tea.KeyEnter && !msg.Alt:
			m.saveCommitEdit()
			return true, nil
		case msg.Type == tea.KeyEsc:
			m.cancelCommitEdit()
			return true, nil
		default:
			var cmd tea.Cmd
			m.layout.InputPanel, cmd = m.layout.InputPanel.Update(msg)
			return true, cmd
		}
	}
	if msg.String() == "alt+d" {
		return true, m.toggleCommitDiff()
	}
	if msg.Type == tea.KeyEsc && m.commitDiffView {
		m.restoreCommitLog()
		return true, nil
	}
	return false, nil
}

// toggleCommitDiff는 diff 화면을 연다/닫는다. 열 때는 실제 커밋 대상
// (PLAN: 기획서 md, BUILD: 민감·런타임 제외 대상)으로 diff를 다시 계산한다.
func (m *MainModel) toggleCommitDiff() tea.Cmd {
	if m.commitDiffView {
		m.restoreCommitLog()
		return nil
	}
	if m.commitDiffPending {
		return nil // 계산 중 중복 토글 — 두 번째 결과가 백업을 오염시키지 않게 무시
	}
	isPlan := m.isPlanTask()
	final := m.wf.Filename
	m.commitDiffSeq++
	seq := m.commitDiffSeq
	m.commitDiffPending = true
	return func() tea.Msg {
		var (
			targets []git.FileChange
			text    string
			err     error
		)
		if isPlan {
			targets, err = git.PathTargets([]string{final})
		} else {
			targets, err = git.BuildCommitTargets()
		}
		if err == nil {
			text, err = git.Diff(targets, git.MaxDiffBytes)
		}
		if err != nil {
			return model.CommitDiffMsg{Seq: seq, Err: err.Error()}
		}
		return model.CommitDiffMsg{Seq: seq, Text: text}
	}
}

// commitDiffMsgStale은 늦게 도착했거나 화면 상태가 바뀐 diff 결과를 폐기할지 판단한다.
func (m MainModel) commitDiffMsgStale(msg model.CommitDiffMsg) bool {
	return msg.Seq != m.commitDiffSeq ||
		m.state.Stage != model.StageConfirmCommit || m.commitEditing || m.commitDiffView
}

// applyCommitDiff는 계산된 diff로 로그 화면을 교체한다(제목·백업 포함).
func (m *MainModel) applyCommitDiff(text string) {
	if m.state.Stage != model.StageConfirmCommit || m.commitEditing || m.commitDiffView {
		return
	}
	m.commitLogBackup = m.layout.LogPanel.Content()
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) == 0 || lines[0] == "" {
		lines = []string{i18n.T("commit.noChanges")} // 빈 diff는 빈 줄 대신 명시적 안내(리뷰 지적)
	}
	m.layout.LogPanel.SetContent(lines)
	m.layout.LogPanel.ScrollTop()
	m.layout.SetLogTitle(i18n.T("commit.diffTitle"), lipgloss.Color("46"))
	m.commitDiffView = true
}

// restoreCommitLog는 diff 화면이면 백업한 원래 로그를 복원한다.
func (m *MainModel) restoreCommitLog() {
	m.commitDiffSeq++ // 진행 중인 계산 결과를 무효화(복원 뒤 늦은 diff가 다시 덮지 않게)
	m.commitDiffPending = false
	if !m.commitDiffView {
		return
	}
	m.commitDiffView = false
	if m.commitLogBackup != nil {
		m.layout.LogPanel.SetContent(m.commitLogBackup)
	}
	m.commitLogBackup = nil
	m.layout.SetLogTitle(i18n.T("commit.reviewTitle"), lipgloss.Color("220"))
	m.layout.LogPanel.ScrollBottom()
}

// startCommitEdit는 [메시지 수정] 진입 — 버튼을 숨기고 현재 메시지로 입력창을 채운다.
func (m *MainModel) startCommitEdit() {
	m.restoreCommitLog()
	m.layout.InputPanel.HideButtons()
	m.layout.InputPanel.SetMultiline(true)
	m.layout.InputPanel.SetValue(m.commitMessage())
	m.layout.InputPanel.Focus()
	m.commitEditing = true
}

// saveCommitEdit는 편집 값을 저장한다. 공백만 남겼으면 기본 메시지로 돌아간다.
// 저장 후 수정 메시지 미리보기를 로그에 남긴다.
func (m *MainModel) saveCommitEdit() {
	value := strings.TrimSpace(m.layout.InputPanel.Value())
	if value == "" {
		m.commitMessageOverride = ""
	} else {
		m.commitMessageOverride = value
	}
	m.finishCommitEdit()
	m.layout.LogPanel.AppendLine(i18n.T("commit.messageEdit"))
	for _, line := range strings.Split(m.commitMessage(), "\n") {
		m.layout.LogPanel.AppendLine("   " + line)
	}
}

// cancelCommitEdit는 편집을 취소한다 — 이전 값은 그대로 유지된다.
func (m *MainModel) cancelCommitEdit() {
	m.finishCommitEdit()
}

// finishCommitEdit는 저장·취소 공통 마무리다.
func (m *MainModel) finishCommitEdit() {
	m.layout.InputPanel.SetMultiline(false)
	m.layout.InputPanel.Clear()
	m.layout.InputPanel.Blur()
	m.layout.InputPanel.ShowCommitReviewButtons()
	m.commitEditing = false
}

// clearCommitUI는 커밋 UI 상태를 모두 초기화한다(resetWorkflow에서 호출).
func (m *MainModel) clearCommitUI() {
	m.commitDiffView = false
	m.commitLogBackup = nil
	m.commitDiffSeq++
	m.commitDiffPending = false
	m.commitEditing = false
	m.commitMessageOverride = ""
	m.layout.InputPanel.SetMultiline(false)
}
