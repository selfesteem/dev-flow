package layout

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func assertMaxLineWidth(t *testing.T, view string, max int) {
	t.Helper()
	for i, line := range strings.Split(view, "\n") {
		if w := lipgloss.Width(line); w > max {
			t.Fatalf("%d번째 줄 폭 %d > %d: %q", i, w, max, line)
		}
	}
}

func sampleEntries() []HelpEntry {
	return []HelpEntry{{Key: "alt+k", Desc: "지식 끄기/켜기"}}
}

func TestHelpPanel_ClosedByDefault(t *testing.T) {
	l := NewLayout()
	l.SetSize(120, 30)
	if l.HelpOpen() {
		t.Fatal("기본 상태가 열림")
	}
	if l.LogPanel.width != 120 {
		t.Fatalf("로그 폭 = %d, want 120", l.LogPanel.width)
	}
	assertMaxLineWidth(t, l.View(), 120)
}

func TestHelpPanel_OpenShrinksMain(t *testing.T) {
	l := NewLayout()
	l.SetSize(120, 30)
	closedLines := len(strings.Split(l.View(), "\n"))
	l.SetHelpEntries(sampleEntries())
	l.ToggleHelp()
	if !l.HelpOpen() {
		t.Fatal("토글 후 닫힘")
	}
	if l.LogPanel.width != 120-helpPanelWidth {
		t.Fatalf("로그 폭 = %d, want %d", l.LogPanel.width, 120-helpPanelWidth)
	}
	if l.InputPanel.width != 120 {
		t.Fatalf("입력 폭 = %d, want 120(입력 패널은 전체 폭 유지)", l.InputPanel.width)
	}
	v := l.View()
	if !strings.Contains(v, "alt+k") || !strings.Contains(v, "지식 끄기/켜기") {
		t.Fatalf("안내 항목이 보이지 않음:\n%s", v)
	}
	assertMaxLineWidth(t, v, 120)
	if n := len(strings.Split(v, "\n")); n != closedLines {
		t.Fatalf("전체 줄 수 = %d, want %d(닫혔을 때와 동일)", n, closedLines)
	}
}

func TestHelpPanel_ToggleTwiceRestores(t *testing.T) {
	l := NewLayout()
	l.SetSize(120, 30)
	l.ToggleHelp()
	l.ToggleHelp()
	if l.HelpOpen() || l.LogPanel.width != 120 {
		t.Fatalf("두 번 토글 후 open=%v width=%d", l.HelpOpen(), l.LogPanel.width)
	}
}

func TestHelpPanel_HiddenWhenNarrow(t *testing.T) {
	l := NewLayout()
	l.SetSize(120, 30)
	l.SetHelpEntries(sampleEntries())
	l.ToggleHelp()

	l.SetSize(helpMinTotalWidth-1, 30)
	if l.LogPanel.width != helpMinTotalWidth-1 {
		t.Fatalf("좁은 폭에서 로그 폭 = %d", l.LogPanel.width)
	}
	if strings.Contains(l.View(), "지식 끄기/켜기") {
		t.Fatal("좁은 폭에서 안내 패널이 그려짐")
	}
	if !l.HelpOpen() {
		t.Fatal("좁은 폭에서 열림 플래그가 꺼짐")
	}

	l.SetSize(100, 30)
	if l.LogPanel.width != 100-helpPanelWidth {
		t.Fatalf("다시 넓혔을 때 로그 폭 = %d", l.LogPanel.width)
	}
}

func TestHelpPanel_PickerFitsWidth(t *testing.T) {
	l := NewLayout()
	l.SetSize(100, 30)
	l.SetHelpEntries(sampleEntries())
	l.ToggleHelp()
	l.SetPicker(NewPicker("첨부할 기획서", []string{strings.Repeat("긴항목", 30), "b"}))
	assertMaxLineWidth(t, l.View(), 100)
}

func TestLogPanel_HintShownWhenWide(t *testing.T) {
	l := NewLayout()
	l.SetSize(120, 30)
	if !strings.Contains(l.LogPanel.View(), "alt+h 단축키") {
		t.Fatal("넓은 폭에서 힌트 없음")
	}
	assertMaxLineWidth(t, l.LogPanel.View(), 120)

	l.SetSize(20, 30)
	if strings.Contains(l.LogPanel.View(), "alt+h 단축키") {
		t.Fatal("좁은 폭에서 힌트가 표시됨")
	}
}

// 패널을 열어도 입력 패널(라벨·버튼 줄)이 줄바꿈되지 않아야 한다 — 버튼 클릭 판정(panelY+2)이 어긋나지 않게.
func TestHelpPanel_ButtonsDoNotWrapAtMinWidth(t *testing.T) {
	l := NewLayout()
	l.SetSize(helpMinTotalWidth, 30)
	l.SetLabel("✅ 기획 완료 - 버튼 선택 (Tab=이동 / Enter=선택 / 마우스 클릭)")
	l.InputPanel.ShowHITLButtons()
	closedInput := lipgloss.Height(l.InputPanel.View())
	closedTotal := lipgloss.Height(l.View())
	l.ToggleHelp()
	if h := lipgloss.Height(l.InputPanel.View()); h != closedInput {
		t.Fatalf("패널 열림 후 입력 패널 높이 %d, 닫힘 %d", h, closedInput)
	}
	if h := lipgloss.Height(l.View()); h != closedTotal {
		t.Fatalf("패널 열림 후 전체 높이 %d, 닫힘 %d", h, closedTotal)
	}
	assertMaxLineWidth(t, l.View(), helpMinTotalWidth)
}
