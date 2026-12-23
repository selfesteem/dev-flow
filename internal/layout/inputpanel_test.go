package layout

import (
	"regexp"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/selfesteem/dev-flow/internal/i18n"
)

// hangulRe는 문자열에 한글 음절이 있는지 검사한다(영문 렌더링 확인용).
var hangulRe = regexp.MustCompile(`\p{Hangul}`)

// 문서 18 결정 5 — 커밋 검토 3버튼: [커밋 진행] [메시지 수정] [커밋 생략], 기본 포커스 0.
// (구 2버튼 검증은 이 테스트가 대체한다.)
func TestCommitReviewButtonsOrder(t *testing.T) {
	ip := NewInputPanel()
	ip.ShowCommitReviewButtons()

	if !ip.showButtons {
		t.Fatal("showButtons가 활성화되지 않음")
	}
	want := []ButtonKind{ButtonCommit, ButtonCommitEdit, ButtonCommitSkip}
	if len(ip.buttons) != len(want) {
		t.Fatalf("버튼 수 = %d, 기대 %d", len(ip.buttons), len(want))
	}
	for i, k := range want {
		if ip.buttons[i].kind != k {
			t.Errorf("buttons[%d].kind = %v, 기대 %v", i, ip.buttons[i].kind, k)
		}
	}
	if ip.focusedButton != 0 || !ip.buttons[0].active {
		t.Errorf("기본 포커스 = %d(active=%v), 기대 0", ip.focusedButton, ip.buttons[0].active)
	}
	if _, ok := buttonThemes[ButtonCommitEdit]; !ok {
		t.Error("ButtonCommitEdit 테마 미등록")
	}
}

func TestShowResumeButtons(t *testing.T) {
	ip := NewInputPanel()
	ip.ShowResumeButtons()

	if !ip.showButtons {
		t.Fatal("showButtons가 활성화되지 않음")
	}
	if len(ip.buttons) != 2 {
		t.Fatalf("버튼 수 = %d, 기대 2", len(ip.buttons))
	}
	if ip.buttons[0].kind != ButtonResume {
		t.Errorf("첫 버튼 kind = %v, 기대 ButtonResume", ip.buttons[0].kind)
	}
	if ip.buttons[1].kind != ButtonDiscard {
		t.Errorf("두 번째 버튼 kind = %v, 기대 ButtonDiscard", ip.buttons[1].kind)
	}
	if !ip.buttons[0].active || ip.buttons[1].active {
		t.Error("첫 버튼에 포커스가 있어야 한다")
	}
}

func TestButtonThemesRegisteredForNewKinds(t *testing.T) {
	for _, k := range []ButtonKind{ButtonCommit, ButtonCommitSkip, ButtonResume, ButtonDiscard} {
		if _, ok := buttonThemes[k]; !ok {
			t.Errorf("ButtonKind %d 테마 미등록", k)
		}
	}
}

func TestButtonsVisible(t *testing.T) {
	ip := NewInputPanel()
	if ip.ButtonsVisible() {
		t.Error("초기 상태에서 ButtonsVisible = true, want false")
	}
	ip.ShowResumeButtons()
	if !ip.ButtonsVisible() {
		t.Error("ShowResumeButtons 후 ButtonsVisible = false, want true")
	}
	ip.HideButtons()
	if ip.ButtonsVisible() {
		t.Error("HideButtons 후 ButtonsVisible = true, want false")
	}
}

// Stage4 T5 — 재시도 초과 선택 버튼 (기존 버튼 패턴 준수: 2버튼, 첫 번째 포커스).
func TestShowRetryButtons(t *testing.T) {
	ip := NewInputPanel()
	ip.ShowRetryButtons()

	if !ip.showButtons {
		t.Fatal("showButtons가 활성화되지 않음")
	}
	if len(ip.buttons) != 2 {
		t.Fatalf("버튼 수 = %d, 기대 2", len(ip.buttons))
	}
	if ip.buttons[0].kind != ButtonRetry {
		t.Errorf("첫 버튼 kind = %v, 기대 ButtonRetry", ip.buttons[0].kind)
	}
	if ip.buttons[1].kind != ButtonAbort {
		t.Errorf("두 번째 버튼 kind = %v, 기대 ButtonAbort", ip.buttons[1].kind)
	}
	if !ip.buttons[0].active || ip.buttons[1].active {
		t.Error("첫 버튼에 포커스가 있어야 한다")
	}
}

// C2 회귀: 재시도 버튼은 테마가 없어 렌더링에서 누락되었었다.
func TestRetryButtonsRenderedInView(t *testing.T) {
	ip := NewInputPanel()
	ip.ShowRetryButtons()

	view := ip.View()
	if !contains(view, "다시 시도") {
		t.Error("View에 '다시 시도' 버튼이 렌더링되지 않음 (테마 누락)")
	}
	if !contains(view, "중단") {
		t.Error("View에 '중단' 버튼이 렌더링되지 않음")
	}
	// 포커스 버튼이 조회 가능해야 키보드 Enter 경로가 동작한다.
	if kind := ip.GetFocusedButtonKind(); kind != ButtonRetry {
		t.Errorf("초기 포커스 kind = %v, want ButtonRetry", kind)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

func TestShowPlanDoneButtons(t *testing.T) {
	ip := NewInputPanel()
	ip.ShowPlanDoneButtons()

	if !ip.showButtons || len(ip.buttons) != 2 {
		t.Fatalf("showButtons=%v 버튼 수=%d, 기대 true/2", ip.showButtons, len(ip.buttons))
	}
	if ip.buttons[0].kind != ButtonPlanFinish || ip.buttons[0].text != "완료" {
		t.Errorf("첫 버튼 = %+v", ip.buttons[0])
	}
	if ip.buttons[1].kind != ButtonPlanBuild || ip.buttons[1].text != "이어서 구현 (BUILD)" {
		t.Errorf("두 번째 버튼 = %+v", ip.buttons[1])
	}
	if kind := ip.GetFocusedButtonKind(); kind != ButtonPlanFinish {
		t.Errorf("기본 포커스 = %v, want ButtonPlanFinish", kind)
	}
}

// PLAN HITL은 [승인](설계 §4.2.3), BUILD HITL은 [실행/승인] — 동작 종류는 같은 ButtonApprove.
func TestShowPlanHITLButtonsLabel(t *testing.T) {
	ip := NewInputPanel()
	ip.ShowPlanHITLButtons()
	if len(ip.buttons) != 3 || ip.buttons[0].kind != ButtonApprove || ip.buttons[0].text != "승인" {
		t.Fatalf("PLAN HITL 버튼 = %+v", ip.buttons)
	}
	if ip.buttons[1].kind != ButtonModify || ip.buttons[2].kind != ButtonAbort {
		t.Errorf("PLAN HITL 나머지 버튼 = %+v", ip.buttons[1:])
	}
	ip.ShowHITLButtons()
	if ip.buttons[0].text != "실행/승인" {
		t.Errorf("BUILD HITL 승인 라벨 = %q", ip.buttons[0].text)
	}
}

// 문서 18 결정 5 — 편집 중에만 alt+enter/ctrl+j로 줄바꿈한다.
func TestSetMultilineInsertsNewline(t *testing.T) {
	ip := NewInputPanel()
	ip.SetMultiline(true)
	ip.Focus()
	ip.SetValue("a")
	// InputPanel.Update는 값 리시버 — 반환된 모델을 다시 할당해야 반영된다.
	out, _ := ip.Update(tea.KeyMsg{Type: tea.KeyCtrlJ})
	out, _ = out.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if got := out.Value(); got != "a\nb" {
		t.Fatalf("multiline Value = %q, 기대 %q", got, "a\nb")
	}

	ip.SetMultiline(false)
	ip.SetValue("a")
	out, _ = ip.Update(tea.KeyMsg{Type: tea.KeyCtrlJ})
	out, _ = out.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	if got := out.Value(); got != "ab" {
		t.Fatalf("off 상태 Value = %q, 기대 %q", got, "ab")
	}
}

// 문서 18 결정 5 — 두 번째 버튼([메시지 수정]) 영역 클릭 히트박스.
func TestCommitEditButtonHitbox(t *testing.T) {
	ip := NewInputPanel()
	ip.ShowCommitReviewButtons()
	ip.SetPanelY(0)

	// View()와 동일한 계산으로 두 번째 버튼 시작 col을 구한다.
	cursor := 0
	for _, btn := range ip.buttons[:1] {
		theme := buttonThemes[btn.kind]
		cursor += lipgloss.Width(theme.normal.Render("  " + btn.text + "  "))
	}
	clickCol := cursor + 1 // 두 번째 버튼 내부
	out, cmd := ip.Update(tea.MouseMsg{
		X: clickCol + 3, Y: 2, Type: tea.MouseRelease,
		Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease,
	})
	if cmd == nil {
		t.Fatal("클릭 cmd = nil")
	}
	msg := cmd()
	click, ok := msg.(ButtonClickMsg)
	if !ok {
		t.Fatalf("cmd 메시지 = %T, 기대 ButtonClickMsg", msg)
	}
	if click.Kind != ButtonCommitEdit {
		t.Errorf("클릭 kind = %v, 기대 ButtonCommitEdit", click.Kind)
	}
	if kind := out.FocusedButton(); kind != ButtonCommitEdit {
		t.Errorf("클릭 후 포커스 = %v, 기대 ButtonCommitEdit", kind)
	}
}

// 다국어: en 모드에서 모든 버튼 세트의 렌더링에 한글이 남지 않아야 한다.
func TestEnglishButtonLabelsRenderWithoutHangul(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangKo) })
	i18n.SetLang(i18n.LangEn)

	cases := []struct {
		name string
		show func(ip *InputPanel)
	}{
		{"HITL", func(ip *InputPanel) { ip.ShowHITLButtons() }},
		{"plan HITL", func(ip *InputPanel) { ip.ShowPlanHITLButtons() }},
		{"commit review", func(ip *InputPanel) { ip.ShowCommitReviewButtons() }},
		{"push", func(ip *InputPanel) { ip.ShowPushButtons() }},
		{"resume", func(ip *InputPanel) { ip.ShowResumeButtons() }},
		{"retry", func(ip *InputPanel) { ip.ShowRetryButtons() }},
		{"plan done", func(ip *InputPanel) { ip.ShowPlanDoneButtons() }},
		{"work next", func(ip *InputPanel) { ip.ShowWorkNextButtons(2, 3) }},
		{"rollback", func(ip *InputPanel) { ip.ShowRollbackButtons() }},
		{"stall", func(ip *InputPanel) { ip.ShowStallButtons() }},
	}
	for _, c := range cases {
		ip := NewInputPanel()
		c.show(&ip)
		if v := ip.View(); hangulRe.MatchString(v) {
			t.Errorf("%s: en 렌더링에 한글이 남음:\n%s", c.name, v)
		}
	}
}

// 다국어: 라벨 폭이 바뀌어도 마우스 클릭 히트박스가 맞아야 한다(버튼 텍스트로 폭 계산).
func TestEnglishButtonHitbox(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangKo) })
	i18n.SetLang(i18n.LangEn)

	ip := NewInputPanel()
	ip.ShowCommitReviewButtons()
	ip.SetPanelY(0)

	cursor := 0
	for _, btn := range ip.buttons[:1] {
		theme := buttonThemes[btn.kind]
		cursor += lipgloss.Width(theme.normal.Render("  " + btn.text + "  "))
	}
	clickCol := cursor + 1
	out, cmd := ip.Update(tea.MouseMsg{
		X: clickCol + 3, Y: 2, Type: tea.MouseRelease,
		Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease,
	})
	if cmd == nil {
		t.Fatal("클릭 cmd = nil")
	}
	msg := cmd()
	click, ok := msg.(ButtonClickMsg)
	if !ok {
		t.Fatalf("cmd 메시지 = %T, 기대 ButtonClickMsg", msg)
	}
	if click.Kind != ButtonCommitEdit {
		t.Errorf("클릭 kind = %v, 기대 ButtonCommitEdit", click.Kind)
	}
	if kind := out.FocusedButton(); kind != ButtonCommitEdit {
		t.Errorf("클릭 후 포커스 = %v, 기대 ButtonCommitEdit", kind)
	}
}
