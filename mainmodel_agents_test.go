package main

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
)

// 역할별 CLI 선택(/agents·alt+a) 2단계 선택 UI 테스트.

var altA = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}, Alt: true}

var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// pickerViewItems는 Picker.View 렌더 결과에서 항목 문자열만 뽑는다(ANSI·선택 접두어 제거).
func pickerViewItems(p *layout.Picker) []string {
	lines := strings.Split(p.View(200), "\n")
	items := make([]string, 0, len(lines)-1)
	for _, line := range lines[1:] {
		line = ansiPattern.ReplaceAllString(line, "")
		line = strings.TrimPrefix(line, "▶ ")
		line = strings.TrimPrefix(line, "  ")
		items = append(items, line)
	}
	return items
}

// localAgentsVerifierCmd는 .dev-flow/config.json의 agents.verifier.cmd를 읽는다.
func localAgentsVerifierCmd(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(config.LocalConfigFile)
	if err != nil {
		t.Fatalf("로컬 설정 읽기 실패: %v", err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("로컬 설정 파싱 실패: %v\n%s", err, data)
	}
	var agents map[string]json.RawMessage
	if err := json.Unmarshal(root["agents"], &agents); err != nil {
		t.Fatalf("agents 파싱 실패: %v", err)
	}
	var ac config.AgentConfig
	if err := json.Unmarshal(agents["verifier"], &ac); err != nil {
		t.Fatalf("agents.verifier 파싱 실패: %v", err)
	}
	return ac.Cmd
}

// alt+a로 역할 단계(4항목)가 열리고, /agents 명령도 같게 동작한다.
func TestAltAOpensAgentsPicker(t *testing.T) {
	m := setupPipelineTest(t)
	m = press(m, altA)
	if m.agentsPicker == nil {
		t.Fatal("alt+a로 역할별 CLI 선택이 열리지 않음")
	}
	items := pickerViewItems(m.agentsPicker)
	if len(items) != 4 {
		t.Fatalf("역할 항목 수 = %d, want 4: %v", len(items), items)
	}
	if !strings.HasPrefix(items[0], "Architect") {
		t.Errorf("첫 항목 = %q, want Architect 시작", items[0])
	}
	if m.state.Stage != model.StageIdle {
		t.Errorf("Stage = %v, want IDLE", m.state.Stage)
	}

	// /agents 입력도 동일하게 열린다 — 요구사항으로 제출되지 않는다.
	m2 := setupPipelineTest(t)
	m2, _ = submitInput(m2, "/agents")
	if m2.agentsPicker == nil {
		t.Fatal("/agents로 역할별 CLI 선택이 열리지 않음")
	}
	if m2.state.Stage != model.StageIdle || m2.state.Requirement != "" {
		t.Errorf("요구사항으로 제출됨: stage=%v req=%q", m2.state.Stage, m2.state.Requirement)
	}
}

// Verifier → agy 선택: 메모리 설정·로컬 파일·로그·이벤트 반영 후 역할 단계로 복귀.
func TestAgentsPicker_SelectSaves(t *testing.T) {
	m := setupPipelineTest(t)
	fake := &fakeEventSink{}
	m.events = fake

	m = press(m, altA)
	for i := 0; i < 3; i++ { // Architect→Planner→Builder→Verifier
		m = press(m, tea.KeyMsg{Type: tea.KeyDown})
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.agentsRole != "verifier" {
		t.Fatalf("CLI 단계 진입 실패: agentsRole=%q", m.agentsRole)
	}
	for i := 0; i < 2; i++ { // claude(현재)→opencode→agy
		m = press(m, tea.KeyMsg{Type: tea.KeyDown})
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})

	agy, _ := config.AgentPreset("verifier", "agy")
	if m.cfg.Agents["verifier"].Cmd != "agy" || !reflect.DeepEqual(m.cfg.Agents["verifier"], agy) {
		t.Errorf("m.cfg verifier = %+v, want agy 프리셋 %+v", m.cfg.Agents["verifier"], agy)
	}
	if got := localAgentsVerifierCmd(t); got != "agy" {
		t.Errorf("config.json agents.verifier.cmd = %q, want agy", got)
	}
	if !logHas(m, "🔧 Verifier → agy") {
		t.Errorf("저장 성공 로그 없음: %v", m.layout.LogPanel.Content())
	}
	if !logHas(m, "(.dev-flow/config.json 저장, 다음 실행부터 적용)") {
		t.Errorf("저장 위치 안내 없음: %v", m.layout.LogPanel.Content())
	}
	if !fake.has("agent_cli_changed") {
		t.Errorf("agent_cli_changed 이벤트 미발행: %v", fake.evs)
	}

	// 역할 단계로 돌아가 항목이 갱신된다.
	if m.agentsPicker == nil || m.agentsRole != "" {
		t.Fatalf("역할 단계 복귀 실패: picker=%v role=%q", m.agentsPicker != nil, m.agentsRole)
	}
	items := pickerViewItems(m.agentsPicker)
	if !strings.HasPrefix(items[3], "Verifier    agy") {
		t.Errorf("verifier 항목 갱신 실패: %q, want Verifier    agy 시작", items[3])
	}
}

// 사용자 정의 verifier는 (사용자 설정)으로 표시되고, (현재 설정 유지)는 저장하지 않는다.
func TestAgentsPicker_KeepCurrent(t *testing.T) {
	m := setupPipelineTest(t)
	m.cfg.Agents["verifier"] = config.AgentConfig{Cmd: "x"}

	m = press(m, altA)
	items := pickerViewItems(m.agentsPicker)
	if !strings.HasPrefix(items[3], "Verifier    x (사용자 설정)") {
		t.Errorf("사용자 설정 표시 실패: %q, want Verifier    x (사용자 설정) 시작", items[3])
	}

	for i := 0; i < 3; i++ { // Verifier 선택
		m = press(m, tea.KeyMsg{Type: tea.KeyDown})
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	for i := 0; i < 3; i++ { // claude→opencode→agy→(현재 설정 유지)
		m = press(m, tea.KeyMsg{Type: tea.KeyDown})
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})

	if !reflect.DeepEqual(m.cfg.Agents["verifier"], config.AgentConfig{Cmd: "x"}) {
		t.Errorf("m.cfg verifier 변경됨: %+v, want 유지", m.cfg.Agents["verifier"])
	}
	// 저장하지 않았으므로 파일 내용도 그대로다(setupPipelineTest가 심어 둔 원문).
	data, err := os.ReadFile(config.LocalConfigFile)
	if err != nil {
		t.Fatalf("로컬 설정 읽기 실패: %v", err)
	}
	if string(data) != `{"maxRetries": 3}` {
		t.Errorf("파일이 변경됨: %s, want 원문 그대로", data)
	}
	if m.agentsPicker == nil || m.agentsRole != "" {
		t.Errorf("(현재 설정 유지) 후 역할 단계 복귀 실패: picker=%v role=%q", m.agentsPicker != nil, m.agentsRole)
	}
}

// 저장 실패: 메모리 설정 불변 + 경고 로그.
func TestAgentsPicker_SaveFailure(t *testing.T) {
	m := setupPipelineTest(t)
	orig := setLocalAgent
	setLocalAgent = func(role string, ac config.AgentConfig) error { return errors.New("boom") }
	t.Cleanup(func() { setLocalAgent = orig })

	m = press(m, altA)
	for i := 0; i < 3; i++ { // Verifier
		m = press(m, tea.KeyMsg{Type: tea.KeyDown})
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	for i := 0; i < 2; i++ { // agy
		m = press(m, tea.KeyMsg{Type: tea.KeyDown})
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})

	if m.cfg.Agents["verifier"].Cmd != "claude" {
		t.Errorf("저장 실패 시 m.cfg 변경됨: %+v, want 불변", m.cfg.Agents["verifier"])
	}
	if !logHas(m, "⚠️ CLI 설정 저장 실패") {
		t.Errorf("저장 실패 로그 없음: %v", m.layout.LogPanel.Content())
	}
}

// 모달: 열린 상태의 문자·Enter 키는 입력창/요구사항 제출로 새지 않고, Esc는 단계별 뒤로.
func TestAgentsPicker_ModalKeys(t *testing.T) {
	m := setupPipelineTest(t)
	m = press(m, altA)

	// 문자 키
	m = press(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	if m.state.Stage != model.StageIdle || m.layout.InputPanel.Value() != "" {
		t.Errorf("문자 키가 입력창으로 새어 들어감: stage=%v value=%q", m.state.Stage, m.layout.InputPanel.Value())
	}

	// Enter(역할 단계) — CLI 단계로 이동하며 제출되지 않는다.
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.state.Stage != model.StageIdle || m.layout.InputPanel.Value() != "" || m.state.Requirement != "" {
		t.Errorf("Enter가 제출로 처리됨: stage=%v value=%q req=%q", m.state.Stage, m.layout.InputPanel.Value(), m.state.Requirement)
	}
	if m.agentsRole == "" {
		t.Fatal("CLI 단계 진입 실패")
	}

	// CLI 단계에서 Esc → 역할 단계, 다시 Esc → 닫힘.
	m = press(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.agentsPicker == nil || m.agentsRole != "" {
		t.Fatalf("Esc로 역할 단계 복귀 실패: picker=%v role=%q", m.agentsPicker != nil, m.agentsRole)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.agentsPicker != nil {
		t.Fatal("Esc로 닫히지 않음")
	}
}

// 버튼이 보이는 Idle(세션 복구 등)에서는 alt+a가 무시된다.
func TestAltA_IgnoredWithButtons(t *testing.T) {
	m := setupPipelineTest(t)
	m.layout.InputPanel.ShowResumeButtons()
	m = press(m, altA)
	if m.agentsPicker != nil {
		t.Error("버튼이 보이는 상태에서 alt+a가 선택을 엶")
	}
}

// m.cfg.Agents가 nil이어도 저장 성공 시 패닉 없이 맵을 만들어 반영한다.
func TestAgentsPicker_NilAgentsMap(t *testing.T) {
	m := setupPipelineTest(t)
	m.cfg.Agents = nil
	orig := setLocalAgent
	setLocalAgent = func(role string, ac config.AgentConfig) error { return nil }
	t.Cleanup(func() { setLocalAgent = orig })

	m = press(m, altA)
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter}) // Architect
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter}) // claude
	if m.cfg.Agents["architect"].Cmd != "claude" {
		t.Errorf("architect = %+v, want claude", m.cfg.Agents["architect"])
	}
}

// 프리셋을 골라도 메모리 설정의 fallbacks는 유지된다(설계 23 §7).
func TestAgentsPicker_KeepsFallbacks(t *testing.T) {
	m := setupPipelineTest(t)
	v := m.cfg.Agents["verifier"]
	v.Fallbacks = []config.AgentConfig{{Name: "OpenCode GPT", Cmd: "opencode", Args: []string{"run", "{prompt}"}}}
	m.cfg.Agents["verifier"] = v

	m = press(m, altA)
	for i := 0; i < 3; i++ {
		m = press(m, tea.KeyMsg{Type: tea.KeyDown})
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	for i := 0; i < 2; i++ {
		m = press(m, tea.KeyMsg{Type: tea.KeyDown})
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})

	got := m.cfg.Agents["verifier"]
	if got.Cmd != "agy" {
		t.Fatalf("cmd = %q, want agy", got.Cmd)
	}
	if len(got.Fallbacks) != 1 || got.Fallbacks[0].Cmd != "opencode" {
		t.Errorf("fallbacks = %+v, want 기존 1개 유지", got.Fallbacks)
	}
}
