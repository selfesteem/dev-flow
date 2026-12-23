package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/update"
	"github.com/selfesteem/dev-flow/internal/version"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// slashCommand는 입력창 슬래시 명령 하나(이름과 현재 언어의 설명)다.
type slashCommand struct {
	name string
	desc string
}

// slashCommands는 등록된 슬래시 명령 목록을 현재 UI 언어로 돌려준다.
// Idle(버튼 없음)에서 입력 전체가 아래 명령과 정확히 같을 때만 처리한다.
// `/api/users 수정`처럼 `/`로 시작하는 요구사항은 그대로 제출되도록 모르는 명령은 처리하지 않는다.
// 패키지 전역 var 대신 함수로 두어 i18n.SetLang 이후 값이 반영되게 한다.
// 명령을 바꾸면 mainmodel_help.go의 안내 목록도 함께 고친다.
func slashCommands() []slashCommand {
	return []slashCommand{
		{"/exit", i18n.T("cmd.exitDesc")},
		{"/plan", i18n.T("cmd.planDesc")},
		{"/build", i18n.T("cmd.buildDesc")},
		{"/attach", i18n.T("cmd.attachDesc")},
		{"/next", i18n.T("cmd.nextDesc")},
		{"/works", i18n.T("cmd.worksDesc")},
		{"/kb", i18n.T("cmd.kbDesc")},
		{"/version", i18n.T("cmd.versionDesc")},
		{"/update", i18n.T("cmd.updateDesc")},
		{"/agents", i18n.T("cmd.agentsDesc")},
		{"/help", i18n.T("cmd.helpDesc")},
	}
}

// quit은 ctrl+c와 같은 종료 경로다 — 실행 중 프로세스와 Curator를 정리한 뒤 종료한다.
func (m *MainModel) quit() tea.Cmd {
	m.state.Quitting = true
	agent.KillActiveProcess()
	m.cancelCurators()
	return tea.Quit
}

// handleSlashCommand는 value가 등록된 명령이면 실행하고 handled=true를 돌려준다.
// cmd는 종료처럼 Update가 반환해야 할 명령이다(없으면 nil).
func (m *MainModel) handleSlashCommand(value string) (handled bool, cmd tea.Cmd) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "/exit", "/quit":
		return true, m.quit()
	case "/plan":
		switch {
		case m.oneShotBuild:
			m.cancelOneShot() // 저장된 모드가 PLAN이므로 1회성 BUILD만 취소하면 된다
		case m.mode == workflow.ModePlan:
			m.layout.LogPanel.AppendLine(i18n.T("cmd.alreadyPlan"))
		default:
			m.toggleMode()
		}
	case "/build":
		switch {
		case m.oneShotBuild:
			m.layout.LogPanel.AppendLine(i18n.T("cmd.alreadyOneShotBuild"))
		case m.mode == workflow.ModeBuild:
			m.layout.LogPanel.AppendLine(i18n.T("cmd.alreadyBuild"))
		default:
			m.toggleMode()
		}
	case "/attach":
		if m.mode != workflow.ModeBuild && !m.oneShotBuild {
			m.layout.LogPanel.AppendLine(i18n.T("cmd.attachBuildOnly"))
		} else {
			m.openAttachPicker()
		}
	case "/next":
		return true, m.nextWork("") // 입력 전체가 명령이므로 추가 지시는 없다(alt+n은 입력창 내용을 붙인다)
	case "/works":
		m.openWorksPicker()
	case "/agents":
		m.openAgentsPicker()
	case "/kb":
		m.toggleKnowledgeOff()
	case "/version":
		m.handleVersionCommand()
	case "/update":
		m.handleUpdateCommand()
	case "/help":
		m.layout.ToggleHelp()
	default:
		return false, nil
	}
	return true, nil
}

// handleVersionCommand는 /version — 현재 버전과 마지막 원격 확인 결과를
// 로그에 남긴다(T9). 확인 자체는 하지 않는다(시작 확인·CLI --check 담당).
func (m *MainModel) handleVersionCommand() {
	b := version.Info()
	m.layout.LogPanel.AppendLine(fmt.Sprintf("🏷 %s", b.String()))
	if b.SourceDir != "" {
		m.layout.LogPanel.AppendLine(i18n.T("cmd.versionSource", b.SourceDir))
	}
	if st, err := update.LoadCache(); err == nil && !st.CheckedAt.IsZero() {
		m.layout.LogPanel.AppendLine(i18n.T("cmd.versionLastCheck",
			st.CheckedAt.Format("2006-01-02 15:04"),
			version.ShortCommit(st.Current), version.ShortCommit(st.Latest),
			update.StatusText(st.Status)))
	} else {
		m.layout.LogPanel.AppendLine(i18n.T("cmd.versionNoCheck"))
	}
}

// handleUpdateCommand는 /update — TUI 안에서 직접 업데이트하지 않는다.
// 실행 중 바이너리 교체·세션 충돌을 피하기 위해 종료 후 CLI 실행을 안내한다(T9).
func (m *MainModel) handleUpdateCommand() {
	if st, err := update.LoadCache(); err == nil && st.UpdateAvailable {
		m.layout.LogPanel.AppendLine(i18n.T("cmd.updateAvailable",
			version.ShortCommit(st.Current), version.ShortCommit(st.Latest),
			roundDuration(time.Since(st.CheckedAt))))
	} else {
		m.layout.LogPanel.AppendLine(i18n.T("cmd.updateNone"))
	}
	m.layout.LogPanel.AppendLine(i18n.T("cmd.updateNoDirect"))
	m.layout.LogPanel.AppendLine(i18n.T("cmd.updateRunCLI"))
}

// roundDuration은 경과 시간을 시·분 단위로 반올림해 표기한다.
func roundDuration(d time.Duration) string {
	switch {
	case d >= time.Hour:
		return i18n.T("duration.hours", d.Hours())
	case d >= time.Minute:
		return i18n.T("duration.minutes", d.Minutes())
	default:
		return i18n.T("duration.justNow")
	}
}
