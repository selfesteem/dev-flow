package layout

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/selfesteem/dev-flow/internal/i18n"
)

// helpPanelWidth는 단축키 안내 패널이 차지하는 폭(테두리 포함)이다.
const helpPanelWidth = 34

// helpMinTotalWidth보다 터미널이 좁으면 안내 패널을 그리지 않는다(열림 상태는 유지).
const helpMinTotalWidth = 80

// HelpEntry는 안내 패널의 한 줄(키와 설명)이다.
type HelpEntry struct {
	Key  string
	Desc string
}

// renderHelpPanel은 width×height 크기의 테두리 박스에 안내 항목을 그린다.
// 높이를 넘는 항목은 잘라낸다.
func renderHelpPanel(entries []HelpEntry, width, height int) string {
	inner := width - 4 // border(2) + 좌우 padding(2)
	keyW := 0
	for _, e := range entries {
		if w := lipgloss.Width(e.Key); w > keyW {
			keyW = w
		}
	}
	if maxKey := inner / 2; keyW > maxKey {
		keyW = maxKey
	}

	keyStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("229")).Width(keyW).MaxWidth(keyW)
	descStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("63"))

	lines := []string{titleStyle.Render(i18n.T("help.panelTitle")), ""}
	for _, e := range entries {
		line := keyStyle.Render(e.Key) + " " + descStyle.Render(e.Desc)
		lines = append(lines, truncateToWidth(line, inner))
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("63")).
		Padding(0, 1).
		Width(width - 2).
		Height(height - 2).
		MaxHeight(height)
	return box.Render(strings.Join(lines, "\n"))
}

// truncateToWidth는 화면 폭 기준으로 문자열을 자른다(스타일 포함 문자열도 안전).
func truncateToWidth(s string, width int) string {
	return lipgloss.NewStyle().MaxWidth(width).Render(s)
}
