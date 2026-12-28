package layout

import (
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/selfesteem/dev-flow/internal/i18n"
)

type InputPanel struct {
	textarea      textarea.Model
	showButtons   bool
	focusedButton int
	buttons       []Button
	label         string
	width         int
	panelY        int // InputPanel의 터미널 내 Y 시작 좌표
}

type Button struct {
	text   string
	kind   ButtonKind
	active bool
}

type ButtonKind int

const (
	ButtonApprove ButtonKind = iota
	ButtonModify
	ButtonAbort
	ButtonPush
	ButtonSkip
	ButtonCommit
	ButtonCommitSkip
	ButtonResume
	ButtonDiscard
	ButtonRetry
	ButtonPlanFinish
	ButtonPlanBuild
	ButtonRollback
	ButtonKeepChanges
	ButtonStallWait
	ButtonStallKill
	ButtonCommitEdit
	ButtonWorkNext
	ButtonWorkFinish
	ButtonWorkComplete
	ButtonTakeover
)

// 마우스 클릭 메시지
type ButtonClickMsg struct {
	Kind ButtonKind
}

func NewInputPanel() InputPanel {
	ta := textarea.New()
	ta.Placeholder = i18n.T("input.placeholder")
	ta.Focus()
	ta.Prompt = "│ "
	ta.CharLimit = 0
	ta.SetWidth(80)
	ta.SetHeight(3)
	ta.ShowLineNumbers = false
	ta.KeyMap.InsertNewline.SetEnabled(false)

	return InputPanel{
		textarea:      ta,
		showButtons:   false,
		focusedButton: 0,
		buttons:       []Button{},
		label:         i18n.T("input.label"),
	}
}

func (ip *InputPanel) SetLabel(label string) { ip.label = label }

func (ip *InputPanel) GetLabel() string { return ip.label }

func (ip *InputPanel) SetSize(width, height int) {
	ip.width = width
	ip.textarea.SetWidth(width - 6)
	ip.textarea.SetHeight(height - 2)
}

func (ip *InputPanel) SetPanelY(y int) {
	ip.panelY = y
}

func (ip *InputPanel) SetValue(value string) { ip.textarea.SetValue(value) }
func (ip *InputPanel) Value() string         { return ip.textarea.Value() }
func (ip *InputPanel) Focus()                { ip.textarea.Focus() }
func (ip *InputPanel) Blur()                 { ip.textarea.Blur() }

// InputFocused는 요구사항 입력창(textarea)의 포커스 여부다 — 버튼 포커스(FocusedButton)와
// 별개다. 버튼 처리 후 입력창 복귀를 확인하는 테스트가 쓴다.
func (ip *InputPanel) InputFocused() bool                { return ip.textarea.Focused() }
func (ip *InputPanel) Clear()                            { ip.textarea.SetValue("") }
func (ip *InputPanel) SetPlaceholder(placeholder string) { ip.textarea.Placeholder = placeholder }

// SetMultiline은 줄바꿈 키(alt+enter/ctrl+j)를 켜고 끈다(문서 18 결정 5 —
// 커밋 메시지 편집 중에만 여러 줄을 쓸 수 있게 한다. 기본 상태는 꺼짐).
func (ip *InputPanel) SetMultiline(on bool) {
	if on {
		ip.textarea.KeyMap.InsertNewline = key.NewBinding(
			key.WithKeys("alt+enter", "ctrl+j"),
			key.WithHelp("alt+enter/ctrl+j", i18n.T("input.newline")),
		)
		return
	}
	ip.textarea.KeyMap.InsertNewline.SetEnabled(false)
}

func (ip *InputPanel) ShowHITLButtons() { ip.showHITLButtons(i18n.T("button.approveRun")) }

// ShowPlanHITLButtons는 PLAN 모드 HITL 버튼이다 — 승인은 실행 없이 기획서 저장만 하므로 [승인].
func (ip *InputPanel) ShowPlanHITLButtons() { ip.showHITLButtons(i18n.T("button.approve")) }

func (ip *InputPanel) showHITLButtons(approve string) {
	ip.showButtons = true
	ip.focusedButton = 0
	ip.buttons = []Button{
		{text: approve, kind: ButtonApprove, active: true},
		{text: i18n.T("button.modify"), kind: ButtonModify, active: false},
		{text: i18n.T("button.abort"), kind: ButtonAbort, active: false},
	}
}

func (ip *InputPanel) ShowPushButtons() {
	ip.showButtons = true
	ip.focusedButton = 0
	ip.buttons = []Button{
		{text: i18n.T("button.push"), kind: ButtonPush, active: true},
		{text: i18n.T("button.skip"), kind: ButtonSkip, active: false},
	}
}

func (ip *InputPanel) ShowCommitReviewButtons() {
	ip.showButtons = true
	ip.focusedButton = 0
	ip.buttons = []Button{
		{text: i18n.T("button.commit"), kind: ButtonCommit, active: true},
		{text: i18n.T("button.commitEdit"), kind: ButtonCommitEdit, active: false},
		{text: i18n.T("button.commitSkip"), kind: ButtonCommitSkip, active: false},
	}
}

func (ip *InputPanel) ShowResumeButtons() {
	ip.showButtons = true
	ip.focusedButton = 0
	ip.buttons = []Button{
		{text: i18n.T("button.resume"), kind: ButtonResume, active: true},
		{text: i18n.T("button.discard"), kind: ButtonDiscard, active: false},
	}
}

// ShowRetryButtons는 최대 재시도 초과 시 사용자 선택 버튼이다(Stage4).
func (ip *InputPanel) ShowRetryButtons() {
	ip.showButtons = true
	ip.focusedButton = 0
	ip.buttons = []Button{
		{text: i18n.T("button.retry"), kind: ButtonRetry, active: true},
		{text: i18n.T("button.stop"), kind: ButtonAbort, active: false},
	}
}

// ShowUsageLimitButtons shows the choices of a Builder usage-limit pause:
// retry, continue with the named agent, stop. Retry keeps the default focus.
func (ip *InputPanel) ShowUsageLimitButtons(agentName string) {
	ip.showButtons = true
	ip.focusedButton = 0
	ip.buttons = []Button{
		{text: i18n.T("button.retry"), kind: ButtonRetry, active: true},
		{text: i18n.T("button.takeover", agentName), kind: ButtonTakeover, active: false},
		{text: i18n.T("button.stop"), kind: ButtonAbort, active: false},
	}
}

// ShowPlanDoneButtons는 PLAN 모드 완료 후 선택 버튼이다(기본 포커스: 완료).
func (ip *InputPanel) ShowPlanDoneButtons() {
	ip.showButtons = true
	ip.focusedButton = 0
	ip.buttons = []Button{
		{text: i18n.T("button.planFinish"), kind: ButtonPlanFinish, active: true},
		{text: i18n.T("button.planBuild"), kind: ButtonPlanBuild, active: false},
	}
}

// ShowWorkNextButtons는 업무 단계 완료 후 남은 단계가 있을 때의 선택 버튼이다(문서 29 4.4).
// next는 다음 단계 번호, total은 전체 단계 수다. 기본 포커스: 다음 단계 진행.
// [나중에]는 업무를 열린 채 대기로 돌아가고, [업무 완료 처리]는 남은 단계를 건너뛰고
// 외부에서 끝낸 업무를 완료 처리한다.
func (ip *InputPanel) ShowWorkNextButtons(next, total int) {
	ip.showButtons = true
	ip.focusedButton = 0
	ip.buttons = []Button{
		{text: i18n.T("button.workNext", next, total), kind: ButtonWorkNext, active: true},
		{text: i18n.T("button.workFinish"), kind: ButtonWorkFinish, active: false},
		{text: i18n.T("button.workComplete"), kind: ButtonWorkComplete, active: false},
	}
}

// ShowRollbackButtons는 작업 중단 후 [작업 롤백]/[변경 유지] 선택 버튼이다(P1-2).
// 기본 포커스는 롤백(시작 시점 되돌리기)이다.
func (ip *InputPanel) ShowRollbackButtons() {
	ip.showButtons = true
	ip.focusedButton = 0
	ip.buttons = []Button{
		{text: i18n.T("button.rollback"), kind: ButtonRollback, active: true},
		{text: i18n.T("button.keepChanges"), kind: ButtonKeepChanges, active: false},
	}
}

// ShowRestoredRollbackButtons is the rollback question found again after a
// restart. The task is not running any more, so going on comes first.
func (ip *InputPanel) ShowRestoredRollbackButtons() {
	ip.showButtons = true
	ip.focusedButton = 0
	ip.buttons = []Button{
		{text: i18n.T("button.resume"), kind: ButtonResume, active: true},
		{text: i18n.T("button.rollback"), kind: ButtonRollback, active: false},
		{text: i18n.T("button.keepChanges"), kind: ButtonKeepChanges, active: false},
	}
}

// ShowSuspendedButtons offers a stopped task at startup.
func (ip *InputPanel) ShowSuspendedButtons() {
	ip.showButtons = true
	ip.focusedButton = 0
	ip.buttons = []Button{
		{text: i18n.T("button.resume"), kind: ButtonResume, active: true},
		{text: i18n.T("button.workFinish"), kind: ButtonWorkFinish, active: false},
	}
}

// ShowStallButtons는 무응답 감지 시 [계속 대기]/[강제 종료 후 재시도] 버튼이다(P2-2).
func (ip *InputPanel) ShowStallButtons() {
	ip.showButtons = true
	ip.focusedButton = 0
	ip.buttons = []Button{
		{text: i18n.T("button.stallWait"), kind: ButtonStallWait, active: true},
		{text: i18n.T("button.stallKill"), kind: ButtonStallKill, active: false},
	}
}

// FocusButton은 지정한 종류의 버튼으로 포커스를 옮긴다(Stage5 리뷰 I3 —
// 무효 기획서 HITL에서 [실행/승인] 기본 포커스 회피).
func (ip *InputPanel) FocusButton(kind ButtonKind) {
	for i, b := range ip.buttons {
		if b.kind == kind {
			ip.focusedButton = i
			return
		}
	}
}

// FocusedButton은 현재 포커스된 버튼 종류를 반환한다(버튼 없으면 -1).
func (ip *InputPanel) FocusedButton() ButtonKind {
	if len(ip.buttons) == 0 || ip.focusedButton < 0 || ip.focusedButton >= len(ip.buttons) {
		return ButtonKind(-1)
	}
	return ip.buttons[ip.focusedButton].kind
}

func (ip *InputPanel) HideButtons() {
	ip.showButtons = false
	ip.buttons = []Button{}
}

func (ip *InputPanel) FocusNextButton() {
	if !ip.showButtons || len(ip.buttons) == 0 {
		return
	}
	ip.buttons[ip.focusedButton].active = false
	ip.focusedButton = (ip.focusedButton + 1) % len(ip.buttons)
	ip.buttons[ip.focusedButton].active = true
}

func (ip *InputPanel) FocusPrevButton() {
	if !ip.showButtons || len(ip.buttons) == 0 {
		return
	}
	ip.buttons[ip.focusedButton].active = false
	ip.focusedButton = (ip.focusedButton - 1 + len(ip.buttons)) % len(ip.buttons)
	ip.buttons[ip.focusedButton].active = true
}

func (ip *InputPanel) GetFocusedButtonKind() ButtonKind {
	if !ip.showButtons || len(ip.buttons) == 0 {
		return -1
	}
	return ip.buttons[ip.focusedButton].kind
}

// ButtonsVisible는 버튼 선택 모드 활성 여부를 반환한다.
func (ip *InputPanel) ButtonsVisible() bool {
	return ip.showButtons && len(ip.buttons) > 0
}

// 버튼별 스타일 정의
type buttonTheme struct {
	normal  lipgloss.Style
	focused lipgloss.Style
}

var buttonThemes = map[ButtonKind]buttonTheme{
	ButtonApprove: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("22")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("46")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	ButtonModify: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("220")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("226")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	ButtonAbort: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("124")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("196")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	ButtonPush: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("90")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("201")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	ButtonSkip: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("18")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("39")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	ButtonCommit: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("22")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("46")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	ButtonCommitSkip: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("18")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("39")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	ButtonResume: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("22")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("46")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	// 재시도 선택 버튼 — 1차(승인 계열) 스타일과 동일한 강조
	ButtonRetry: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("22")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("46")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	// Continue with another agent: secondary choice (navy).
	ButtonTakeover: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("18")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("39")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	ButtonPlanFinish: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("18")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("39")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	ButtonPlanBuild: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("22")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("46")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	ButtonWorkNext: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("22")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("46")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	ButtonWorkFinish: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("18")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("39")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	// 업무 수동 완료 처리 — 명시적 사용자 판단 선택(황금색 계열).
	ButtonWorkComplete: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("220")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("226")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	ButtonDiscard: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("124")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("196")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	// P1-2 작업 롤백 — 중단 계열(붉은 배경) 강조.
	ButtonRollback: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("124")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("196")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	// P1-2 변경 유지 — 보조 선택(남색 계열).
	ButtonKeepChanges: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("18")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("39")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	// P2-2 Stall 대기 — 보조 선택(남색 계열).
	ButtonStallWait: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("18")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("39")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	// P2-2 강제 종료 후 재시도 — 중단 계열(붉은 배경).
	ButtonStallKill: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("124")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("196")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
	// 문서 18 — 커밋 메시지 수정: 진행(녹색)·생략(남색)과 구분되는 중립색(회색).
	ButtonCommitEdit: {
		normal:  lipgloss.NewStyle().Foreground(lipgloss.Color("255")).Background(lipgloss.Color("240")).Padding(0, 2).MarginRight(1),
		focused: lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("252")).Padding(0, 2).MarginRight(1).Bold(true).Underline(true),
	},
}

// Update - 마우스 클릭 처리 포함
func (ip InputPanel) Update(msg tea.Msg) (InputPanel, tea.Cmd) {
	if ip.showButtons {
		// 마우스 클릭 처리
		if mouse, ok := msg.(tea.MouseMsg); ok {
			if mouse.Action == tea.MouseActionRelease && mouse.Button == tea.MouseButtonLeft {
				// 버튼 영역 계산: buttonRow는 panelY + 1(border) + 1(label) = panelY+2 에 위치
				// 좌측 border(1) + '  ' prefix(2) = col 3부터 버튼 시작
				col := mouse.X - 3 // border(1) + '  ' prefix(2) = 3 chars offset
				if mouse.Y == ip.panelY+2 && col >= 0 {
					cursor := 0
					for i, btn := range ip.buttons {
						theme, ok := buttonThemes[btn.kind]
						if !ok {
							continue
						}
						// View()와 동일한 텍스트로 너비 계산하여 히트박스 일치
						btnWidth := lipgloss.Width(theme.normal.Render("  " + btn.text + "  "))
						if col >= cursor && col < cursor+btnWidth {
							ip.buttons[ip.focusedButton].active = false
							ip.focusedButton = i
							ip.buttons[ip.focusedButton].active = true
							return ip, func() tea.Msg {
								return ButtonClickMsg{Kind: btn.kind}
							}
						}
						cursor += btnWidth
					}
				}
			}
		}
		return ip, nil
	}

	var cmd tea.Cmd
	ip.textarea, cmd = ip.textarea.Update(msg)
	return ip, cmd
}

func (ip *InputPanel) View() string {
	labelStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("63")).
		Bold(true).
		PaddingLeft(1)

	borderStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("63"))

	if ip.width > 0 {
		borderStyle = borderStyle.Width(ip.width - 2)
	}

	label := labelStyle.Render(ip.label)

	if ip.showButtons {
		buttonRow := ""
		for _, btn := range ip.buttons {
			theme, ok := buttonThemes[btn.kind]
			if !ok {
				continue
			}
			if btn.active {
				// 포커스: 밝은 색 + 굵게 + 밑줄 + 화살표
				buttonRow += theme.focused.Render("▶ " + btn.text + " ◀")
			} else {
				buttonRow += theme.normal.Render("  " + btn.text + "  ")
			}
		}
		hint := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render(i18n.T("input.hint"))
		inner := lipgloss.JoinVertical(lipgloss.Left, label, "  "+buttonRow, hint)
		return borderStyle.Render(inner)
	}

	inner := lipgloss.JoinVertical(lipgloss.Left, label, ip.textarea.View())
	return borderStyle.Render(inner)
}

func (ip *InputPanel) Reset() {
	ip.textarea.Reset()
	ip.textarea.Placeholder = i18n.T("input.placeholder")
	ip.textarea.Focus()
	ip.HideButtons()
}
