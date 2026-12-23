package main

import (
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// helpEntries는 단축키 안내 패널(alt+h)에 보여줄, 지금 화면에서 실제로 동작하는 키 목록이다.
// 조건은 Update의 키 분기와 같아야 한다 — 키 처리를 바꾸면 여기와 mainmodel_help_test.go도 함께 고친다.
func (m MainModel) helpEntries() []layout.HelpEntry {
	var e []layout.HelpEntry
	add := func(key, desc string) { e = append(e, layout.HelpEntry{Key: key, Desc: desc}) }

	buttons := m.layout.InputPanel.ButtonsVisible()
	switch {
	case m.state.Stage == model.StageConfigWizard:
		add("Enter", i18n.T("help.submitAnswer"))
		add("/exit", i18n.T("help.quit"))
	case m.state.Stage == model.StageIdle && m.picker != nil && m.pickerKind == pickerWork:
		add("↑/↓", i18n.T("help.moveSelection"))
		add("Enter", i18n.T("help.workPickerEnter"))
		add("x x", i18n.T("help.finishWork"))
		add("d d", i18n.T("help.completeWork"))
		add("Esc", i18n.T("help.close"))
	case m.state.Stage == model.StageIdle && m.picker != nil:
		add("↑/↓", i18n.T("help.moveSelection"))
		add("Enter", i18n.T("help.attach"))
		add("Esc", i18n.T("help.close"))
	case m.state.Stage == model.StageIdle && m.agentsPicker != nil:
		add("↑/↓", i18n.T("help.moveSelection"))
		if m.agentsRole != "" {
			add("Enter", i18n.T("help.save"))
			add("Esc", i18n.T("help.back"))
		} else {
			add("Enter", i18n.T("help.next"))
			add("Esc", i18n.T("help.close"))
		}
	case m.state.Stage == model.StageIdle && !buttons:
		add("Enter", i18n.T("help.submitRequirement"))
		add("alt+k", i18n.T("help.toggleKnowledge"))
		if m.oneShotBuild {
			add("alt+p/Esc", i18n.T("help.cancelOneShot"))
		} else {
			add("alt+p", i18n.T("help.toggleMode"))
		}
		if m.mode == workflow.ModeBuild || m.oneShotBuild {
			add("alt+o", i18n.T("help.attachPlan"))
		}
		add("alt+n", i18n.T("help.nextStep"))
		add("alt+a", i18n.T("help.chooseAgents"))
		for _, c := range slashCommands() {
			add(c.name, c.desc)
		}
	}

	// mainmodel.go Update의 버튼 입력 조건과 동일하다. 커밋 메시지 편집 중에는
	// 버튼이 숨겨지므로 버튼 안내 대신 편집 키만 표시한다(문서 18 결정 5).
	if m.state.Stage == model.StageConfirmCommit && m.commitEditing {
		add("Enter", i18n.T("help.saveMessage"))
		add("alt+enter/ctrl+j", i18n.T("help.newline"))
		add("Esc", i18n.T("help.cancelEdit"))
	} else if m.state.Stage == model.StageHITL || m.state.Stage == model.StageConfirmCommit || m.state.Stage == model.StageConfirmPush ||
		(m.state.Stage == model.StageIdle && buttons && m.picker == nil && m.agentsPicker == nil) ||
		m.wf.PendingDecision != "" || m.stallActive {
		add("Tab/Shift+Tab", i18n.T("help.moveButtons"))
		add("Enter", i18n.T("help.selectButton"))
		add(i18n.T("help.keyClick"), i18n.T("help.selectButton"))
	}
	// 문서 18 결정 4·5 — 커밋 검토 전용: diff 토글과 [메시지 수정] 버튼.
	if m.state.Stage == model.StageConfirmCommit && !m.commitEditing {
		add("alt+d", i18n.T("help.toggleDiff"))
		add("["+i18n.T("button.commitEdit")+"]", i18n.T("help.editCommitMessage"))
	}
	// P1-2: 롤백 선택 대기 중에는 버튼 의미를 안내한다.
	if m.wf.PendingDecision == workflow.PendingRollback {
		add("["+i18n.T("button.rollback")+"]", i18n.T("help.rollback"))
		add("["+i18n.T("button.keepChanges")+"]", i18n.T("help.keepChanges"))
	}
	// 업무 단계 완료 버튼 대기 중에는 버튼 의미를 안내한다.
	if m.workNextDir != "" {
		add("["+i18n.T("button.workFinish")+"]", i18n.T("help.workLater"))
		add("["+i18n.T("button.workComplete")+"]", i18n.T("help.workComplete"))
	}
	if name, _ := m.takeoverOffer(m.usagePausedStage()); name != "" {
		add("["+i18n.T("button.takeover", name)+"]", i18n.T("help.takeover"))
	}
	// P2-2: 무응답 감지 시 버튼 의미를 안내한다(프로세스는 계속 실행 중).
	if m.stallActive {
		add("["+i18n.T("button.stallWait")+"]", i18n.T("help.stallWait"))
		add("["+i18n.T("button.stallKill")+"]", i18n.T("help.stallKill"))
	}
	if m.state.Stage == model.StageHITL && len(m.wf.Knowledge.Refs) > 0 {
		add("1~9, a~z", i18n.T("help.knowledgeExclude"))
	}

	add(`ctrl+\`, i18n.T("help.mouseSelect"))
	add("ctrl+c", i18n.T("help.quit"))
	add("alt+h", i18n.T("help.closePanel"))
	return e
}
