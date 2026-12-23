package layout

import (
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/reflow/wordwrap"
)

type LogPanel struct {
	viewport viewport.Model
	title    string
	content  []string
	filter   string
	color    lipgloss.Color
	hint     string // 제목 줄 오른쪽 끝에 흐리게 표시(폭이 모자라면 생략)
	width    int
	height   int
}

func NewLogPanel(title string, borderColor lipgloss.Color) LogPanel {
	vp := viewport.New(0, 0)

	return LogPanel{
		viewport: vp,
		title:    title,
		content:  []string{},
		filter:   "",
		color:    borderColor,
	}
}

func (lp *LogPanel) SetSize(width, height int) {
	lp.width = width
	lp.height = height
	// border=2, padding=2, title line=1 → viewport height = height - 5
	lp.viewport.Width = width - 4
	if height > 5 {
		lp.viewport.Height = height - 5
	} else {
		lp.viewport.Height = 1
	}
	// Trigger re-rendering when size changes
	lp.updateViewportContent()
}

func (lp *LogPanel) SetTitle(title string) { lp.title = title }

// SetHint는 제목 줄 오른쪽 끝에 흐리게 표시할 안내 문구를 설정한다.
func (lp *LogPanel) SetHint(hint string) { lp.hint = hint }

// Title은 현재 패널 제목을 돌려준다.
func (lp *LogPanel) Title() string                 { return lp.title }
func (lp *LogPanel) SetColor(color lipgloss.Color) { lp.color = color }

func (lp *LogPanel) SetFilter(keyword string) {
	lp.filter = keyword
	lp.updateViewportContent()
}

func (lp *LogPanel) ClearFilter() {
	lp.filter = ""
	lp.updateViewportContent()
}

func (lp *LogPanel) AppendLine(line string) {
	lp.content = append(lp.content, line)
	lp.updateViewportContent()
	lp.viewport.GotoBottom()
}

func (lp *LogPanel) SetContent(lines []string) {
	lp.content = lines
	lp.updateViewportContent()
	lp.viewport.GotoBottom()
}

// Content는 패널에 추가된 전체 라인을 반환한다(테스트·진단용).
func (lp *LogPanel) Content() []string {
	return lp.content
}

func (lp *LogPanel) Clear() {
	lp.content = []string{}
	lp.updateViewportContent()
}

func (lp *LogPanel) ScrollTop()          { lp.viewport.GotoTop() }
func (lp *LogPanel) ScrollBottom()       { lp.viewport.GotoBottom() }
func (lp *LogPanel) ScrollDown()         { lp.viewport.LineDown(1) }
func (lp *LogPanel) ScrollUp()           { lp.viewport.LineUp(1) }
func (lp *LogPanel) ScrollHalfPageDown() { lp.viewport.HalfViewDown() }
func (lp *LogPanel) ScrollHalfPageUp()   { lp.viewport.HalfViewUp() }

func (lp *LogPanel) View() string {
	if lp.width == 0 || lp.height == 0 {
		return ""
	}

	titleStyle := lipgloss.NewStyle().
		Foreground(lp.color).
		Bold(true).
		PaddingLeft(1)

	borderStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lp.color).
		Width(lp.width - 2).
		Height(lp.height - 2)

	title := titleStyle.Render(lp.title)
	if lp.hint != "" {
		hint := lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render(lp.hint)
		// 테두리 안쪽 폭(width-2)에서 오른쪽 여백 1칸을 남긴다.
		gap := (lp.width - 2) - lipgloss.Width(title) - lipgloss.Width(hint) - 1
		if gap >= 2 {
			title += strings.Repeat(" ", gap) + hint
		}
	}
	content := lp.viewport.View()
	inner := lipgloss.JoinVertical(lipgloss.Left, title, content)

	return borderStyle.Render(inner)
}

func (lp *LogPanel) updateViewportContent() {
	var wrappedLines []string

	if lp.filter == "" {
		for _, line := range lp.content {
			wrappedLines = append(wrappedLines, wrapLine(line, lp.viewport.Width))
		}
		lp.viewport.SetContent(strings.Join(wrappedLines, "\n"))
		return
	}

	lowerFilter := strings.ToLower(lp.filter)
	for _, line := range lp.content {
		if strings.Contains(strings.ToLower(line), lowerFilter) {
			wrappedLines = append(wrappedLines, wrapLine(line, lp.viewport.Width))
		}
	}
	lp.viewport.SetContent(strings.Join(wrappedLines, "\n"))
}

func wrapLine(line string, width int) string {
	if width <= 0 {
		return line
	}
	return wordwrap.String(line, width)
}

func (lp LogPanel) Init() tea.Cmd { return nil }

func (lp LogPanel) Update(msg tea.Msg) (LogPanel, tea.Cmd) {
	var cmd tea.Cmd
	lp.viewport, cmd = lp.viewport.Update(msg)
	return lp, cmd
}
