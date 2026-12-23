package main

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// Planner takeover from a Builder usage-limit pause.

const builderLimitLine = "Error: insufficient_quota — You exceeded your current quota"

func stubLookPath(t *testing.T, installed bool) {
	t.Helper()
	old := lookPath
	lookPath = func(cmd string) (string, error) {
		if installed {
			return "/bin/" + cmd, nil
		}
		return "", errors.New("not found")
	}
	t.Cleanup(func() { lookPath = old })
}

// pauseBuilder drives the default configuration (Builder=OpenCode,
// Planner=Claude Code) into a Builder usage-limit pause.
func pauseBuilder(t *testing.T, m MainModel) MainModel {
	t.Helper()
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "opencode", ErrorLog: builderLimitLine})
	if cmd != nil {
		t.Fatal("limit did not pause")
	}
	return out.(MainModel)
}

func hasTakeover(m MainModel) bool {
	m.layout.InputPanel.FocusButton(layout.ButtonTakeover)
	return m.layout.InputPanel.FocusedButton() == layout.ButtonTakeover
}

func TestBuilderLimitOffersPlannerAgent(t *testing.T) {
	stubLookPath(t, true)
	m := pauseBuilder(t, seedStage(t, model.StageBuilder))
	assertUsagePaused(t, m, nil, "builder")
	if k := m.layout.InputPanel.FocusedButton(); k != layout.ButtonRetry {
		t.Errorf("default focus = %v, want retry", k)
	}
	if v := m.layout.InputPanel.View(); !strings.Contains(v, "Claude Code로 이어서 진행") {
		t.Errorf("takeover button missing:\n%s", v)
	}
}

func TestTakeoverKeepsWorkAndRunsPlannerAgent(t *testing.T) {
	stubLookPath(t, true)
	m := seedStage(t, model.StageBuilder)
	fake := &fakeEventSink{}
	m.events = fake
	writeFile(t, "plan.json", "PLAN")
	writeFile(t, "half.go", "package half")
	m.wf.AttemptHistory = []workflow.AttemptSummary{{}}
	m = pauseBuilder(t, m)

	out, cmd := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonTakeover})
	m = out.(MainModel)
	if cmd == nil || cmd() != (model.PhaseStartMsg{Phase: model.StageBuilder}) {
		t.Fatal("Builder step was not restarted")
	}
	if m.wf.RetryCount != 1 || m.wf.Requirement != "원본" || len(m.wf.AttemptHistory) != 1 || m.wf.PendingDecision != "" {
		t.Errorf("attempt state changed: retry=%d req=%q history=%d pending=%q", m.wf.RetryCount, m.wf.Requirement, len(m.wf.AttemptHistory), m.wf.PendingDecision)
	}
	if e, ok := fallbackEvent(fake); !ok || e.Payload["reason"] != takeoverReason || e.Payload["to"] != "Claude Code" {
		t.Errorf("event = %v", e.Payload)
	}

	out, _ = m.Update(model.PhaseStartMsg{Phase: model.StageBuilder})
	m = out.(MainModel)
	if !logHas(m, "Builder를 OpenCode에서 Claude Code(으)로 바꿔") || !strings.Contains(m.layout.LogPanel.Title(), "Claude Code") {
		t.Errorf("notice/title missing: %q %v", m.layout.LogPanel.Title(), m.layout.LogPanel.Content())
	}
	p := m.builderPrompt()
	if !strings.Contains(p, workflow.BuilderPlanFileHint("plan.json")) || !strings.Contains(p, workflow.BuilderTakeoverNote()) {
		t.Errorf("prompt lacks plan path or takeover note: %q", p)
	}
	if n := len(m.wf.Executions); n == 0 || m.wf.Executions[n-1].Cmd != "claude" {
		t.Errorf("usage is not attributed to the new CLI: %+v", m.wf.Executions)
	}
	// The planner's "| tee {filename}" must not reach the Builder run.
	spec, err := agent.DefaultAdapter.BuildCommand(m.activeAgent("builder"), agent.RunRequest{Prompt: p, Filename: "plan.json"})
	if err != nil || spec.OutputFile != "" || spec.Cmd != "claude" {
		t.Errorf("spec = %+v, err = %v", spec, err)
	}
	for f, want := range map[string]string{"plan.json": "PLAN", "half.go": "package half"} {
		if b, _ := os.ReadFile(f); string(b) != want {
			t.Errorf("%s = %q, want %q", f, b, want)
		}
	}
	// A later Builder retry in the same task stays on the new agent; the next task does not.
	out, _ = m.Update(model.PhaseStartMsg{Phase: model.StageBuilder})
	m = out.(MainModel)
	if m.activeAgent("builder").Cmd != "claude" {
		t.Error("retry went back to the limited agent")
	}
	if m.cfg.Agents["builder"].Cmd != "opencode" {
		t.Error("configuration was changed")
	}
	m.resetWorkflow()
	if m.activeAgent("builder").Cmd != "opencode" {
		t.Error("takeover outlived the task")
	}
}

// The new agent hitting its own limit pauses again with the two old buttons,
// and Retry goes back to the configured Builder.
func TestTakeoverAgentLimitPausesWithoutButton(t *testing.T) {
	stubLookPath(t, true)
	m := seedStage(t, model.StageBuilder)
	m.wf.Fallback.TakeOver("builder")
	m = pauseBuilder(t, m)
	assertUsagePaused(t, m, nil, "builder")
	if hasTakeover(m) {
		t.Error("takeover offered to the agent that just hit the limit")
	}
	out, _ := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonRetry})
	if got := out.(MainModel).activeAgent("builder").Cmd; got != "opencode" {
		t.Errorf("retry agent = %q, want opencode", got)
	}
}

func TestTakeoverSpawnFailurePauses(t *testing.T) {
	m := seedStage(t, model.StageBuilder)
	fake := &fakeEventSink{}
	m.events = fake
	m.wf.Fallback.TakeOver("builder")
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "opencode", ErrorLog: `failed to start command: exec: "claude": executable file not found in $PATH`})
	if fake.has(events.EventPipelineAborted) {
		t.Error("work aborted instead of pausing")
	}
	assertUsagePaused(t, out.(MainModel), nil, "builder")
}

func TestTakeoverNotOffered(t *testing.T) {
	claude := func(model string) config.AgentConfig {
		args := []string{"--print", "{prompt}"}
		if model != "" {
			args = append(args, "--model", model)
		}
		return config.AgentConfig{Name: "Claude Code", Cmd: "claude", Args: args}
	}
	for name, tc := range map[string]struct {
		builder   config.AgentConfig
		index     int
		installed bool
		stage     string
		want      bool
	}{
		"other CLI":                    {config.AgentConfig{Cmd: "opencode"}, 0, true, "builder", true},
		"verifier paused":              {config.AgentConfig{Cmd: "opencode"}, 0, true, "verifier", false},
		"planner CLI not installed":    {config.AgentConfig{Cmd: "opencode"}, 0, false, "builder", false},
		"same CLI, builder no model":   {claude(""), 0, true, "builder", false},
		"same CLI, same model":         {claude("opus"), 0, true, "builder", false},
		"same CLI, other model":        {claude("sonnet"), 0, true, "builder", true},
		"used-up fallback is the same": {config.AgentConfig{Cmd: "opencode", Fallbacks: []config.AgentConfig{claude("")}}, 1, true, "builder", false},
	} {
		t.Run(name, func(t *testing.T) {
			stubLookPath(t, tc.installed)
			m := setupPipelineTest(t)
			m.cfg.Agents["builder"] = tc.builder
			for i := 0; i < tc.index; i++ {
				m.wf.Fallback.Advance("builder", workflow.FallbackUsage, tc.builder.CandidateCount())
			}
			m.wf.PendingDecision = "usage:" + tc.stage
			m.showUsageLimitChoice(tc.stage)
			if got := hasTakeover(m); got != tc.want {
				t.Errorf("offered = %v, want %v", got, tc.want)
			}
			if !m.layout.InputPanel.ButtonsVisible() {
				t.Error("retry/stop buttons missing")
			}
			if _, cmd := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonTakeover}); (cmd != nil) != tc.want {
				t.Errorf("press started a run = %v, want %v", cmd != nil, tc.want)
			}
		})
	}
}

// Quitting on the choice screen, or after the switch, survives a restart.
func TestTakeoverRestoredOnRestart(t *testing.T) {
	stubLookPath(t, true)
	setupPipelineTest(t)
	s := config.SessionState{Stage: "builder", Requirement: "R", Filename: "F", PendingDecision: "usage:builder"}
	if !hasTakeover(NewMainModel(config.DefaultConfig(), s)) {
		t.Error("takeover button missing after restart")
	}
	s.PendingDecision = ""
	s.AgentFallback = map[string]int{"builder": workflow.TakeoverIndex}
	if got := NewMainModel(config.DefaultConfig(), s).activeAgent("builder").Cmd; got != "claude" {
		t.Errorf("agent after restart = %q, want claude", got)
	}
}

func TestPlanAgentAsBuilder(t *testing.T) {
	for _, role := range []string{"architect", "planner"} {
		for _, name := range config.AgentPresetNames {
			ac, _ := config.AgentPreset(role, name)
			got, ok := config.PlanAgentAsBuilder(ac)
			if joined := strings.Join(got.Args, " "); !ok || got.Cmd != ac.Cmd || strings.Contains(joined, "tee") || strings.Contains(joined, "{filename}") {
				t.Errorf("%s/%s = %v %q", role, name, ok, joined)
			}
			if modelArg(got.Args) != modelArg(ac.Args) || got.PromptInput != ac.PromptInput {
				t.Errorf("%s/%s lost model or prompt input: %+v", role, name, got)
			}
		}
	}
	// {filename} used some other way may write to the plan.
	odd := config.AgentConfig{Cmd: "claude", Args: []string{"--print", "{prompt}", "-o", "{filename}"}}
	if got, ok := config.PlanAgentAsBuilder(odd); !ok || strings.Contains(strings.Join(got.Args, " "), "{filename}") {
		t.Errorf("known CLI = %v %+v", ok, got)
	}
	odd.Cmd = "my-planner"
	if _, ok := config.PlanAgentAsBuilder(odd); ok {
		t.Error("unknown CLI writing to {filename} was accepted")
	}
}
