package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/logger"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// Planner takeover: when the Builder is paused on a usage limit, the user can
// hand the same step to the agent configured for the Planner role. Unlike
// fallbacks it never happens without the user pressing the button, needs no
// configuration, and lasts only for the current task (config is not written).

// lookPath checks that a CLI is installed (a variable so tests can replace it).
var lookPath = exec.LookPath

// takeoverReason is the "reason" value of the agent_fallback event.
const takeoverReason = "user_choice"

// plannerAsBuilder is the Planner agent's configuration in a form that can run
// the Builder step. ok=false when the configuration cannot be used that way.
func (m MainModel) plannerAsBuilder() (config.AgentConfig, bool) {
	return config.PlanAgentAsBuilder(m.cfg.Agents["planner"])
}

// sameAgentQuota reports whether two agents most likely draw from the same
// usage limit: the same CLI, unless both name a different model explicitly.
func sameAgentQuota(a, b config.AgentConfig) bool {
	if filepath.Base(a.Cmd) != filepath.Base(b.Cmd) {
		return false
	}
	ma, mb := modelArg(a.Args), modelArg(b.Args)
	return ma == "" || mb == "" || ma == mb
}

// takeoverOffer decides whether the takeover button is offered for the paused
// stage and under which name. missing is the agent's name when it would be
// offered but its CLI is not installed.
func (m MainModel) takeoverOffer(stage string) (name, missing string) {
	if stage != "builder" || m.wf.Fallback.Index("builder") == workflow.TakeoverIndex {
		return "", ""
	}
	ac, ok := m.plannerAsBuilder()
	if !ok {
		return "", ""
	}
	name = agentDisplayName(ac)
	// Every candidate up to the current one has already hit its limit.
	for i := 0; i <= m.wf.Fallback.Index("builder"); i++ {
		c, ok := m.cfg.Agents["builder"].Candidate(i)
		if !ok {
			continue
		}
		if sameAgentQuota(c, ac) {
			return "", ""
		}
		if filepath.Base(c.Cmd) == filepath.Base(ac.Cmd) {
			name = fmt.Sprintf("%s (%s)", agentDisplayName(ac), modelArg(ac.Args))
		}
	}
	if _, err := lookPath(ac.Cmd); err != nil {
		return "", name
	}
	return name, ""
}

// showUsageLimitChoice shows the choice buttons of a usage-limit pause, adding
// the takeover button (and a line explaining it) when it is available.
func (m *MainModel) showUsageLimitChoice(stage string) {
	name, missing := m.takeoverOffer(stage)
	if missing != "" {
		m.layout.LogPanel.AppendLine(i18n.T("takeover.notInstalled", missing))
	}
	if name == "" {
		m.layout.InputPanel.ShowRetryButtons()
		return
	}
	m.layout.LogPanel.AppendLine(i18n.T("takeover.hint", name))
	m.layout.InputPanel.ShowUsageLimitButtons(name)
}

// takeOverBuilder handles the takeover button: it keeps the retry budget, the
// Requirement, the plan and the working tree, and restarts the Builder step
// with the Planner's agent.
func (m *MainModel) takeOverBuilder() tea.Cmd {
	kind, stage := workflow.ParsePendingDecision(m.wf.PendingDecision)
	if kind != workflow.PendingUsageLimit {
		return nil
	}
	name, _ := m.takeoverOffer(stage)
	if name == "" {
		return nil
	}
	from := agentDisplayName(m.activeAgent("builder"))
	m.wf.PendingDecision = ""
	m.layout.InputPanel.HideButtons()
	m.wf.Fallback.TakeOver("builder")
	m.fallbackNotice = i18n.T("takeover.notice", from, name)
	m.fallbackRerun = true
	m.syncWorkflow()
	logger.LogError("builder", fmt.Sprintf("agent takeover (%s): %s → %s", takeoverReason, from, name))
	m.emitEvent(events.EventAgentFallback, "", "", map[string]string{
		"role": "builder", "reason": takeoverReason, "from": from, "to": name,
		"index": strconv.Itoa(workflow.TakeoverIndex),
	})
	m.saveSessionState(pipelineStageName(m.wf.Stage), false)
	return func() tea.Msg { return model.PhaseStartMsg{Phase: model.StageBuilder} }
}

// usagePausedStage is the stage waiting on a usage-limit choice ("" if none).
func (m MainModel) usagePausedStage() string {
	if kind, stage := workflow.ParsePendingDecision(m.wf.PendingDecision); kind == workflow.PendingUsageLimit {
		return stage
	}
	return ""
}
