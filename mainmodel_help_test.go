package main

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// hangulRe는 문자열에 한글 음절이 있는지 검사한다(영문 렌더링 확인용).
var hangulRe = regexp.MustCompile(`\p{Hangul}`)

func helpKeys(entries []layout.HelpEntry) []string {
	keys := make([]string, 0, len(entries))
	for _, e := range entries {
		keys = append(keys, e.Key)
	}
	return keys
}

func hasKey(entries []layout.HelpEntry, key string) bool {
	for _, e := range entries {
		if e.Key == key {
			return true
		}
	}
	return false
}

func newHelpTestModel(stage model.Stage) MainModel {
	m := NewMainModel(config.DefaultConfig(), config.SessionState{})
	m.state.Stage = stage
	m.mode = workflow.ModeBuild
	return m
}

func TestHelpEntries_IdleBuild(t *testing.T) {
	e := newHelpTestModel(model.StageIdle).helpEntries()
	for _, k := range []string{"Enter", "alt+k", "alt+p", "alt+o", "ctrl+c", "alt+h"} {
		if !hasKey(e, k) {
			t.Errorf("Idle BUILD에 %q 없음: %v", k, helpKeys(e))
		}
	}
	if hasKey(e, "Tab/Shift+Tab") {
		t.Errorf("버튼 없는 Idle에 Tab 표시: %v", helpKeys(e))
	}
	// textarea의 InsertNewline이 꺼져 있고 Shift+Enter는 Enter로 들어와 제출된다 — 안내하면 안 된다.
	if hasKey(e, "Shift+Enter") {
		t.Errorf("동작하지 않는 Shift+Enter 표시: %v", helpKeys(e))
	}
}

func TestHelpEntries_IdlePlanHidesAttach(t *testing.T) {
	m := newHelpTestModel(model.StageIdle)
	m.mode = workflow.ModePlan
	if e := m.helpEntries(); hasKey(e, "alt+o") {
		t.Errorf("PLAN Idle에 alt+o 표시: %v", helpKeys(e))
	}
}

func TestHelpEntries_OneShotShowsCancel(t *testing.T) {
	m := newHelpTestModel(model.StageIdle)
	m.mode = workflow.ModePlan
	m.oneShotBuild = true
	e := m.helpEntries()
	if !hasKey(e, "alt+p/Esc") || !hasKey(e, "alt+o") {
		t.Errorf("1회성 BUILD 대기에 취소/첨부 키 없음: %v", helpKeys(e))
	}
	if hasKey(e, "alt+p") {
		t.Errorf("1회성 BUILD 대기에 모드 전환 alt+p 표시: %v", helpKeys(e))
	}
}

func TestHelpEntries_PickerOpen(t *testing.T) {
	m := newHelpTestModel(model.StageIdle)
	m.picker = layout.NewPicker("t", []string{"a"})
	e := m.helpEntries()
	if !hasKey(e, "↑/↓") || !hasKey(e, "Esc") {
		t.Errorf("picker 키 없음: %v", helpKeys(e))
	}
	if hasKey(e, "alt+k") {
		t.Errorf("picker 열린 상태에 alt+k 표시: %v", helpKeys(e))
	}
}

func TestHelpEntries_AgentsPicker(t *testing.T) {
	m := newHelpTestModel(model.StageIdle)
	m.openAgentsPicker()
	e := m.helpEntries()
	for _, k := range []string{"↑/↓", "Enter", "Esc"} {
		if !hasKey(e, k) {
			t.Errorf("역할별 CLI 선택 열림 안내에 %q 없음: %v", k, helpKeys(e))
		}
	}
	if hasKey(e, "alt+k") {
		t.Errorf("역할별 CLI 선택 열림 안내에 alt+k 표시: %v", helpKeys(e))
	}

	// 닫힌 Idle 안내에는 alt+a와 /agents가 있다.
	e2 := newHelpTestModel(model.StageIdle).helpEntries()
	if !hasKey(e2, "alt+a") {
		t.Errorf("닫힌 Idle에 alt+a 없음: %v", helpKeys(e2))
	}
	if !hasKey(e2, "/agents") {
		t.Errorf("닫힌 Idle에 /agents 없음: %v", helpKeys(e2))
	}
}

func TestHelpEntries_HITLWithKnowledge(t *testing.T) {
	m := newHelpTestModel(model.StageHITL)
	m.layout.InputPanel.ShowHITLButtons()
	m.wf.Knowledge.Refs = []workflow.KnowledgeRef{{ID: "k1"}}
	e := m.helpEntries()
	if !hasKey(e, "Tab/Shift+Tab") || !hasKey(e, "1~9, a~z") {
		t.Errorf("HITL 키 없음: %v", helpKeys(e))
	}

	m.wf.Knowledge.Refs = nil
	if e := m.helpEntries(); hasKey(e, "1~9, a~z") {
		t.Errorf("지식 없는 HITL에 토글 키 표시: %v", helpKeys(e))
	}
}

func TestHelpEntries_RunningStageOnlyGlobal(t *testing.T) {
	e := newHelpTestModel(model.StageBuilder).helpEntries()
	want := []string{`ctrl+\`, "ctrl+c", "alt+h"}
	if got := helpKeys(e); !reflect.DeepEqual(got, want) {
		t.Errorf("실행 중 키 = %v, want %v", got, want)
	}
}

func TestHelpEntries_PendingDecisionShowsButtons(t *testing.T) {
	m := newHelpTestModel(model.StageBuilder)
	m.wf.PendingDecision = "retry"
	if e := m.helpEntries(); !hasKey(e, "Tab/Shift+Tab") {
		t.Errorf("재시도 선택 대기에 버튼 키 없음: %v", helpKeys(e))
	}
}

func TestHelpEntries_Wizard(t *testing.T) {
	e := newHelpTestModel(model.StageConfigWizard).helpEntries()
	if !hasKey(e, "Enter") || hasKey(e, "alt+k") {
		t.Errorf("위자드 키 = %v", helpKeys(e))
	}
}

// 문서 18 — 커밋 검토(버튼 표시 중): alt+d diff·[메시지 수정] 안내가 버튼 키와 함께 표시된다.
func TestHelpEntriesConfirmCommit(t *testing.T) {
	m := newHelpTestModel(model.StageConfirmCommit)
	m.layout.InputPanel.ShowCommitReviewButtons()
	e := m.helpEntries()
	for _, k := range []string{"alt+d", "[메시지 수정]", "Tab/Shift+Tab"} {
		if !hasKey(e, k) {
			t.Errorf("커밋 검토 안내에 %q 없음: %v", k, helpKeys(e))
		}
	}
}

// 문서 18 — 메시지 편집 중: 버튼 안내 대신 편집 키만 표시된다.
func TestHelpEntriesCommitEditing(t *testing.T) {
	m := newHelpTestModel(model.StageConfirmCommit)
	m.commitEditing = true
	e := m.helpEntries()
	for _, k := range []string{"Enter", "alt+enter/ctrl+j", "Esc"} {
		if !hasKey(e, k) {
			t.Errorf("편집 중 안내에 %q 없음: %v", k, helpKeys(e))
		}
	}
	if hasKey(e, "Tab/Shift+Tab") {
		t.Errorf("편집 중 버튼 이동 키 표시: %v", helpKeys(e))
	}
}

var altH = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}, Alt: true}

func sendKey(t *testing.T, m MainModel, msg tea.Msg) MainModel {
	t.Helper()
	next, _ := m.Update(msg)
	return next.(MainModel)
}

func sizedHelpModel(t *testing.T, stage model.Stage) MainModel {
	t.Helper()
	t.Chdir(t.TempDir()) // 세션 저장 등 부수 파일이 저장소에 남지 않게
	m := newHelpTestModel(stage)
	return sendKey(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
}

func TestAltH_TogglesHelp(t *testing.T) {
	m := sizedHelpModel(t, model.StageIdle)
	m = sendKey(t, m, altH)
	if !m.layout.HelpOpen() {
		t.Fatal("alt+h 후 안내 패널이 열리지 않음")
	}
	if v := m.View(); !strings.Contains(v, "BUILD/PLAN 전환") {
		t.Fatalf("열린 패널에 Idle 키 설명 없음:\n%s", v)
	}
	m = sendKey(t, m, altH)
	if m.layout.HelpOpen() {
		t.Fatal("alt+h 두 번째에 닫히지 않음")
	}
}

func TestAltH_DoesNotTypeIntoInput(t *testing.T) {
	for _, stage := range []model.Stage{model.StageIdle, model.StageConfigWizard} {
		m := sizedHelpModel(t, stage)
		m.layout.InputPanel.Focus()
		m.layout.InputPanel.SetValue("abc")
		m = sendKey(t, m, altH)
		if got := m.layout.InputPanel.Value(); got != "abc" {
			t.Errorf("stage %v: 입력값 = %q, want %q", stage, got, "abc")
		}
	}
}

func TestAltH_HITLDoesNotToggleKnowledge(t *testing.T) {
	m := sizedHelpModel(t, model.StageHITL)
	m.layout.InputPanel.ShowHITLButtons()
	refs := make([]workflow.KnowledgeRef, 20) // 'h'가 가리키는 17번 항목까지 존재하게
	for i := range refs {
		refs[i].ID = fmt.Sprintf("k%d", i)
	}
	m.wf.Knowledge.Refs = refs
	m = sendKey(t, m, altH)
	if len(m.wf.Knowledge.Excluded) != 0 {
		t.Fatalf("alt+h가 지식 항목을 제외함: %v", m.wf.Knowledge.Excluded)
	}
	if !m.layout.HelpOpen() {
		t.Fatal("HITL에서 안내 패널이 열리지 않음")
	}
}

func TestAltH_WorksWhilePickerOpen(t *testing.T) {
	m := sizedHelpModel(t, model.StageIdle)
	p := layout.NewPicker("t", []string{"a"})
	m.picker = p
	m.layout.SetPicker(p)
	m = sendKey(t, m, altH)
	if !m.layout.HelpOpen() || m.picker == nil {
		t.Fatalf("picker 열린 상태 alt+h: open=%v picker=%v", m.layout.HelpOpen(), m.picker)
	}
}

func TestHelpPanel_HITLKnowledgeLineNotTruncated(t *testing.T) {
	m := sizedHelpModel(t, model.StageHITL)
	m.layout.InputPanel.ShowHITLButtons()
	m.wf.Knowledge.Refs = []workflow.KnowledgeRef{{ID: "k1"}}
	m = sendKey(t, m, altH)
	v := m.View()
	for _, e := range m.helpEntries() {
		if !strings.Contains(v, e.Desc) {
			t.Errorf("안내 설명 %q가 잘림", e.Desc)
		}
	}
}

func TestHelpEntriesIncludeAltN(t *testing.T) {
	m := newHelpTestModel(model.StageIdle)
	e := m.helpEntries()
	if !hasKey(e, "alt+n") || !hasKey(e, "/next") {
		t.Errorf("alt+n·/next 없음: %v", helpKeys(e))
	}
	m.picker = layout.NewPicker("t", []string{"a"})
	m.pickerKind = pickerWork
	e = m.helpEntries()
	if !hasKey(e, "x x") || !hasKey(e, "d d") || !hasKey(e, "Enter") {
		t.Errorf("업무 picker 안내 = %v", helpKeys(e))
	}
}

// 다국어: en 모드에서 단축키 안내 항목(키·설명)에 한글이 남지 않아야 한다.
// 버튼 라벨을 키로 쓰는 항목([메시지 수정] 등)도 en 라벨을 따라야 한다.
func TestHelpEntriesEnglishNoHangul(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangKo) })
	i18n.SetLang(i18n.LangEn)

	hitl := newHelpTestModel(model.StageHITL)
	hitl.layout.InputPanel.ShowHITLButtons()
	hitl.wf.Knowledge.Refs = []workflow.KnowledgeRef{{ID: "k1"}}

	commit := newHelpTestModel(model.StageConfirmCommit)
	commit.layout.InputPanel.ShowCommitReviewButtons()

	rollback := newHelpTestModel(model.StageIdle)
	rollback.wf.PendingDecision = workflow.PendingRollback

	stall := newHelpTestModel(model.StageIdle)
	stall.stallActive = true

	work := newHelpTestModel(model.StageIdle)
	work.workNextDir = "x"

	workPicker := newHelpTestModel(model.StageIdle)
	workPicker.picker = layout.NewPicker("t", []string{"a"})
	workPicker.pickerKind = pickerWork

	for name, m := range map[string]MainModel{
		"HITL":       hitl,
		"commit":     commit,
		"rollback":   rollback,
		"stall":      stall,
		"work":       work,
		"workPicker": workPicker,
		"idle":       newHelpTestModel(model.StageIdle),
	} {
		for _, e := range m.helpEntries() {
			if hangulRe.MatchString(e.Key) || hangulRe.MatchString(e.Desc) {
				t.Errorf("%s: en 안내 항목에 한글: %+v", name, e)
			}
		}
	}
}

// 다국어: en 모드에서 단축키 안내 패널 렌더링에 한글이 없어야 한다.
func TestHelpPanelEnglishNoHangul(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangKo) })
	i18n.SetLang(i18n.LangEn)

	m := newHelpTestModel(model.StageConfirmCommit)
	m.layout.InputPanel.ShowCommitReviewButtons()

	l := layout.NewLayout()
	l.SetSize(120, 30)
	l.SetHelpEntries(m.helpEntries())
	l.ToggleHelp()
	if v := l.View(); hangulRe.MatchString(v) {
		t.Errorf("en 단축키 패널 렌더링에 한글이 남음:\n%s", v)
	}
}
