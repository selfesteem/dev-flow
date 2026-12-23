package main

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/logger"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// 역할별 CLI 선택(/agents·alt+a, 설계 21). Idle(버튼 없음)에서 두 단계로 고른다:
// 1단계 역할 → 2단계 CLI 프리셋. 선택 결과는 config.SetLocalAgent로 프로젝트 로컬
// 설정(.dev-flow/config.json)의 agents.{역할}에만 반영되고, 메모리 설정(m.cfg)도
// 함께 갱신된다(다음 단계 실행부터 적용).

// setLocalAgent는 저장 함수를 가리키는 패키지 변수다(테스트 대체용).
var setLocalAgent = config.SetLocalAgent

// agentsRoleLabel은 역할 키의 표시 이름이다.
func agentsRoleLabel(role string) string {
	switch role {
	case "architect":
		return "Architect"
	case "planner":
		return "Planner"
	case "builder":
		return "Builder"
	case "verifier":
		return "Verifier"
	}
	return role
}

// agentsRoleUsedInMode는 현재 모드가 이 역할을 쓰는지 반환한다(BUILD: architect·
// builder·verifier, PLAN: planner — 목록에서 ● 표시).
func (m MainModel) agentsRoleUsedInMode(role string) bool {
	if m.mode == workflow.ModePlan {
		return role == "planner"
	}
	return role == "architect" || role == "builder" || role == "verifier"
}

// agentsRoleItems는 역할 단계 항목이다. 값은 일치하는 프리셋 이름 또는
// "{cmd} (사용자 설정)"이고, 현재 모드가 쓰는 역할은 끝에 ●가 붙는다.
func (m MainModel) agentsRoleItems() []string {
	items := make([]string, 0, len(config.AgentRoles))
	for _, role := range config.AgentRoles {
		ac := m.cfg.Agents[role]
		value := i18n.T("agents.userConfig", ac.Cmd)
		if name := config.MatchAgentPreset(role, ac); name != "" {
			value = name
		}
		mark := ""
		if m.agentsRoleUsedInMode(role) {
			mark = " ●"
		}
		items = append(items, fmt.Sprintf("%-10s  %s%s", agentsRoleLabel(role), value, mark))
	}
	return items
}

// openAgentsPicker는 역할 단계 선택 목록을 연다.
func (m *MainModel) openAgentsPicker() {
	m.agentsRole = ""
	m.agentsPicker = layout.NewPicker(i18n.T("agents.pickerTitle"), m.agentsRoleItems())
	m.layout.SetPicker(m.agentsPicker)
}

// openAgentsCLIPicker는 role의 CLI 단계 선택 목록을 연다. 현재 설정과 일치하는
// 프리셋에 (현재) 표시를 붙이고, 마지막 항목으로 (현재 설정 유지)를 둔다.
func (m *MainModel) openAgentsCLIPicker(role string) {
	current := config.MatchAgentPreset(role, m.cfg.Agents[role])
	items := make([]string, 0, len(config.AgentPresetNames)+1)
	for _, name := range config.AgentPresetNames {
		item := name
		if name == current {
			item += i18n.T("agents.currentSuffix")
		}
		items = append(items, item)
	}
	items = append(items, i18n.T("agents.keepCurrent"))
	m.agentsRole = role
	m.agentsPicker = layout.NewPicker(i18n.T("agents.rolePickerTitle", agentsRoleLabel(role)), items)
	m.layout.SetPicker(m.agentsPicker)
}

// handleAgentsPickerKey는 역할별 CLI 선택 목록이 열려 있을 때의 키 처리다.
// 그 밖의 키는 무시한다(모달 — 입력창으로 새지 않게).
func (m *MainModel) handleAgentsPickerKey(msg tea.KeyMsg) {
	switch msg.Type {
	case tea.KeyUp:
		m.agentsPicker.Up()
	case tea.KeyDown:
		m.agentsPicker.Down()
	case tea.KeyEsc:
		if m.agentsRole != "" {
			m.openAgentsPicker() // CLI 단계 → 역할 단계로 한 단계 뒤로
		} else {
			m.closeAgentsPicker()
		}
	case tea.KeyEnter:
		if m.agentsRole == "" {
			m.openAgentsCLIPicker(config.AgentRoles[m.agentsPicker.Index()])
			return
		}
		m.applyAgentsChoice(m.agentsPicker.Index())
	}
}

// applyAgentsChoice는 CLI 단계 선택을 반영한다. 프리셋 저장에 성공하면 메모리
// 설정을 갱신해 로그·이벤트를 남기고, 실패하면 경고와 에러 로그만 남긴다(메모리
// 설정 불변). (현재 설정 유지)는 아무것도 쓰지 않는다. 처리 후 역할 단계로 돌아간다.
func (m *MainModel) applyAgentsChoice(index int) {
	role := m.agentsRole
	if index < len(config.AgentPresetNames) {
		name := config.AgentPresetNames[index]
		if preset, ok := config.AgentPreset(role, name); ok {
			if err := setLocalAgent(role, preset); err != nil {
				m.layout.LogPanel.AppendLine(i18n.T("agents.saveFail", err))
				logger.LogError("CONFIG", err.Error())
			} else {
				if m.cfg.Agents == nil {
					m.cfg.Agents = map[string]config.AgentConfig{}
				}
				preset.Fallbacks = m.cfg.Agents[role].Fallbacks // 대체 목록은 CLI 선택과 무관하게 유지(설계 23 §7)
				m.cfg.Agents[role] = preset
				m.emitEvent(events.EventAgentCLIChanged, "", "", map[string]string{"role": role, "cli": name})
				m.layout.LogPanel.AppendLine(i18n.T("agents.saved", agentsRoleLabel(role), name))
			}
		}
	}
	m.openAgentsPicker()
}

// closeAgentsPicker는 역할별 CLI 선택 목록을 닫는다.
func (m *MainModel) closeAgentsPicker() {
	m.agentsPicker = nil
	m.agentsRole = ""
	m.layout.SetPicker(nil)
}
