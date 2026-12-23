package layout

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// pickerWindow는 한 번에 보이는 최대 항목 수다.
const pickerWindow = 10

// Picker는 위/아래로 고르는 단순 선택 목록이다.
type Picker struct {
	title string
	items []string
	index int
	sep   map[int]bool // 선택할 수 없는 구분 항목(Up/Down이 건너뛴다)
}

func NewPicker(title string, items []string) *Picker {
	return &Picker{title: title, items: items}
}

// SetSeparator는 i번째 항목을 선택할 수 없는 구분 항목으로 표시한다.
// 현재 선택이 그 항목이면 아래(없으면 위)의 선택 가능한 항목으로 옮긴다.
func (p *Picker) SetSeparator(i int) {
	if p.sep == nil {
		p.sep = map[int]bool{}
	}
	p.sep[i] = true
	if p.index == i {
		p.Down()
		if p.index == i {
			p.Up()
		}
	}
}

// Up은 선택을 위쪽의 선택 가능한 항목으로 옮긴다(없으면 그대로).
func (p *Picker) Up() {
	for i := p.index - 1; i >= 0; i-- {
		if !p.sep[i] {
			p.index = i
			return
		}
	}
}

// Down은 선택을 아래쪽의 선택 가능한 항목으로 옮긴다(없으면 그대로).
func (p *Picker) Down() {
	for i := p.index + 1; i < len(p.items); i++ {
		if !p.sep[i] {
			p.index = i
			return
		}
	}
}

func (p *Picker) Index() int { return p.index }

// Height는 View가 차지하는 줄 수(제목 1줄 + 보이는 항목)다.
func (p *Picker) Height() int {
	n := len(p.items)
	if n > pickerWindow {
		n = pickerWindow
	}
	return 1 + n
}

// View는 제목과 최대 10줄 창의 목록을 렌더링한다. 선택 줄 앞에 ▶를 붙인다.
func (p *Picker) View(width int) string {
	start := 0
	if p.index >= pickerWindow {
		start = p.index - pickerWindow + 1
	}
	end := start + pickerWindow
	if end > len(p.items) {
		end = len(p.items)
	}

	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("46")).Render(p.title)
	selected := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("46"))
	separator := lipgloss.NewStyle().Faint(true)
	lines := []string{title}
	for i := start; i < end; i++ {
		if p.sep[i] {
			lines = append(lines, separator.Render("  "+p.items[i]))
		} else if i == p.index {
			lines = append(lines, selected.Render("▶ "+p.items[i]))
		} else {
			lines = append(lines, "  "+p.items[i])
		}
	}
	return strings.Join(lines, "\n")
}
