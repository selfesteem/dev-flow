// Package layout assembles the TUI layout: the log viewport, input forms,
// button groups, and help panel.
package layout

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/selfesteem/dev-flow/internal/i18n"
)

// 입력 패널(및 대체 표시되는 picker)에 할당되는 높이: border(2) + label(1) + textarea(3) + padding(1)
const inputPanelHeight = 7

type Layout struct {
	width  int
	height int

	LogPanel   LogPanel
	InputPanel InputPanel

	picker *Picker // 활성 시 입력 패널 자리에 렌더링

	helpOpen    bool        // 단축키 안내 패널 열림(alt+h). 저장하지 않는다
	helpEntries []HelpEntry // 현재 화면에서 쓸 수 있는 키 목록
}

func NewLayout() Layout {
	l := Layout{
		LogPanel:   NewLogPanel(i18n.T("idle.title"), lipgloss.Color("46")),
		InputPanel: NewInputPanel(),
	}
	l.LogPanel.SetHint(i18n.T("log.hintShortcuts"))
	return l
}

func (l *Layout) SetSize(width, height int) {
	l.width = width
	l.height = height

	l.applySizes()
}

// applySizes는 picker 활성 여부에 따라 로그/입력 영역 높이를 배분한다.
// picker는 입력 패널 자리를 차지하되, 목록이 더 길면 로그 패널이 그만큼 줄어든다.
func (l *Layout) applySizes() {
	inputHeight := inputPanelHeight
	if l.picker != nil && l.picker.Height() > inputHeight {
		inputHeight = l.picker.Height()
	}
	logHeight := l.height - inputHeight

	// 안내 패널은 로그 패널 옆에만 붙는다 — 입력 패널(라벨·버튼 줄)은 전체 폭을 유지해
	// 줄바꿈으로 버튼 클릭 판정 줄(panelY+2)이 어긋나지 않게 한다.
	l.LogPanel.SetSize(l.logWidth(), logHeight)
	l.InputPanel.SetSize(l.width, inputPanelHeight)
	l.InputPanel.SetPanelY(l.height - inputPanelHeight)
}

// helpVisible은 안내 패널을 실제로 그릴지 반환한다(열림 + 충분한 폭).
func (l Layout) helpVisible() bool {
	return l.helpOpen && l.width >= helpMinTotalWidth
}

// logWidth는 로그 패널 폭이다(안내 패널이 보이면 그만큼 줄어든다).
func (l Layout) logWidth() int {
	if l.helpVisible() {
		return l.width - helpPanelWidth
	}
	return l.width
}

// ToggleHelp는 단축키 안내 패널을 열고 닫는다.
func (l *Layout) ToggleHelp() {
	l.helpOpen = !l.helpOpen
	if l.width > 0 && l.height > 0 {
		l.applySizes()
	}
}

// HelpOpen은 안내 패널 열림 여부를 반환한다(폭이 좁아 숨겨진 경우도 true).
func (l Layout) HelpOpen() bool { return l.helpOpen }

// SetHelpEntries는 안내 패널에 보여줄 키 목록을 설정한다.
func (l *Layout) SetHelpEntries(entries []HelpEntry) { l.helpEntries = entries }

// SetPicker는 선택 목록을 설정한다(nil이면 해제).
func (l *Layout) SetPicker(p *Picker) {
	l.picker = p
	if l.width > 0 && l.height > 0 {
		l.applySizes()
	}
}

// PickerActive는 선택 목록이 표시 중인지 반환한다.
func (l Layout) PickerActive() bool {
	return l.picker != nil
}

func (l *Layout) SetLabel(label string) {
	l.InputPanel.SetLabel(label)
}

func (l *Layout) SetLogTitle(title string, color lipgloss.Color) {
	l.LogPanel.SetTitle(title)
	l.LogPanel.SetColor(color)
}

func (l *Layout) View() string {
	if l.width == 0 || l.height == 0 {
		return i18n.T("layout.initializing")
	}
	top := l.LogPanel.View()
	if l.helpVisible() {
		top = lipgloss.JoinHorizontal(lipgloss.Top, top, renderHelpPanel(l.helpEntries, helpPanelWidth, lipgloss.Height(top)))
	}
	if l.picker != nil {
		h := l.picker.Height()
		if h < inputPanelHeight {
			h = inputPanelHeight
		}
		box := lipgloss.NewStyle().Height(h).MaxHeight(h).Width(l.width)
		return lipgloss.JoinVertical(lipgloss.Left, top, box.Render(l.picker.View(l.width)))
	}
	return lipgloss.JoinVertical(lipgloss.Left, top, l.InputPanel.View())
}

func (l Layout) Init() tea.Cmd {
	return nil
}

func (l Layout) Update(msg tea.Msg) (Layout, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		l.SetSize(msg.Width, msg.Height)
	}
	return l, nil
}
