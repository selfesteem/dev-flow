package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/git"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/knowledge"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// Stage 2 i18n scenario tests: in English mode every user-facing surface the
// UI renders must be free of Hangul, and the default (Korean) mode must keep
// serving the original messages. Data-contract strings (agent prompts, session
// values, log categories) are intentionally out of scope for these checks.

// English fixtures for the scenario states. Plan title/summary are rendered
// through the plan.preview* logs, so they must be English too.
const (
	enPlan          = `{"title":"Login flow","summary":"Add a login form","tasks":[{"id":"T1"}]}`
	enPlanTwoStages = `{"title":"Login flow","slug":"login","summary":"S","tasks":[{"id":"T1"}],"next_stages":["Second stage"]}`
	enFailJSON      = `{"passed": false, "issues": ["missing test"], "fix_requests": ["add a test"], "evidence": ""}`
)

// hasHangul reports whether s contains at least one Hangul syllable.
func hasHangul(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return r >= '가' && r <= '힣'
	})
}

// assertViewNoHangul fails when a rendered view contains Hangul.
func assertViewNoHangul(t *testing.T, where, view string) {
	t.Helper()
	if hasHangul(view) {
		t.Errorf("%s view contains Hangul in English mode:\n%s", where, view)
	}
}

// assertLinesNoHangul fails when any of the lines contains Hangul.
func assertLinesNoHangul(t *testing.T, where string, lines []string) {
	t.Helper()
	for _, l := range lines {
		if hasHangul(l) {
			t.Errorf("%s contains Hangul in English mode: %q", where, l)
		}
	}
}

// assertHelpNoHangul fails when a help entry (key or description) contains Hangul.
func assertHelpNoHangul(t *testing.T, where string, entries []layout.HelpEntry) {
	t.Helper()
	for _, h := range entries {
		if hasHangul(h.Key) || hasHangul(h.Desc) {
			t.Errorf("%s help entry contains Hangul in English mode: %q %q", where, h.Key, h.Desc)
		}
	}
}

// seedEnglishWork writes a work folder with English-only user data under PlansDir.
func seedEnglishWork(t *testing.T, name string, status workflow.WorkStatus, stages []workflow.WorkStage) {
	t.Helper()
	dir := filepath.Join(config.PlansDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	w := workflow.Work{Version: 1, ID: name, Title: "Login flow", Origin: "build", Requirement: "Build the login page", Status: status, Stages: stages}
	if err := agent.WriteWork(dir, w); err != nil {
		t.Fatal(err)
	}
}

// TestEnglishScenarioNoHangul walks the states an English user reaches without
// external agents (idle, architect running, architect crash decision), the
// shared display helpers (progress status, HITL knowledge list) and the
// pipeline decision screens driven by injected messages (HITL approval, builder
// start, verifier retry, commit review, push confirmation, work-next buttons,
// /works picker, usage-limit pause, agent fallback, rollback confirmation,
// stall buttons), asserting no Hangul leaks into the rendered output.
func TestEnglishScenarioNoHangul(t *testing.T) {
	m := setupPipelineTest(t)
	i18n.SetLang(i18n.LangEn)
	t.Cleanup(func() { i18n.SetLang(i18n.LangKo) })

	// Idle screen (input form, help, badges).
	assertViewNoHangul(t, "idle", m.View())

	// Requirement submitted — architect stage label and the acceptance log
	// lines. The returned tea.Cmd is never run, so no agent is spawned.
	m2 := submit(t, m, "build a login page")
	assertViewNoHangul(t, "running", m2.View())
	assertLinesNoHangul(t, "running logs", m2.layout.LogPanel.Content())

	// Architect crash — decision buttons and the crash log lines.
	out, _ := m2.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "claude", ErrorLog: "architect boom"})
	m3 := out.(MainModel)
	if m3.wf.PendingDecision == "" {
		t.Fatal("no pending decision after the architect crash")
	}
	assertViewNoHangul(t, "crash-choice", m3.View())
	assertLinesNoHangul(t, "crash-choice logs", m3.layout.LogPanel.Content())

	// Progress status (elapsed / no output / last output).
	var p model.Progress
	t0 := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	p.Start(t0)
	p.MarkOutput(t0.Add(time.Minute))
	if s := p.Status(t0.Add(3 * time.Minute)); hasHangul(s) {
		t.Errorf("progress status contains Hangul in English mode: %q", s)
	}
	var p2 model.Progress
	p2.Start(t0)
	if s := p2.Status(t0.Add(time.Minute)); hasHangul(s) {
		t.Errorf("no-output status contains Hangul in English mode: %q", s)
	}

	// HITL knowledge reference list (header and kind labels).
	lines := knowledge.FormatHITLList(workflow.KnowledgeState{
		Refs: []workflow.KnowledgeRef{
			{ID: "k1", Kind: "plan", Title: "past plan", Stages: []string{"builder"}},
			{ID: "k2", Kind: "rule", Title: "team rule", Stages: []string{"verifier"}},
		},
		Excluded: []string{"k2"},
	})
	if len(lines) != 3 {
		t.Fatalf("HITL list lines = %d, want 3: %v", len(lines), lines)
	}
	assertLinesNoHangul(t, "hitl list", lines)

	// HITL approval screen: an architect success with a valid plan moves to
	// HITL through the returned transition cmd (the agent run cmd is never run).
	t.Run("hitl approval", func(t *testing.T) {
		m := setupPipelineTest(t)
		m = submitBuild(t, m, "build a login page")
		writeFile(t, m.wf.Filename, enPlan)
		out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "claude"})
		m = out.(MainModel)
		msgs := collectMsgs(cmd)
		if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageHITL}) {
			t.Fatalf("architect-pass cmd msgs = %#v, want one HITL phase start", msgs)
		}
		out, _ = m.Update(msgs[0])
		m = out.(MainModel)
		if m.state.Stage != model.StageHITL {
			t.Fatalf("stage = %v, want HITL", m.state.Stage)
		}
		assertViewNoHangul(t, "hitl", m.View())
		assertLinesNoHangul(t, "hitl logs", m.layout.LogPanel.Content())
		assertHelpNoHangul(t, "hitl", m.helpEntries())
	})

	// Builder start: the checkpoint creation log (needs a real git repo so the
	// checkpoint succeeds and no Korean error from internal/git is rendered)
	// and the running view.
	t.Run("builder start", func(t *testing.T) {
		m := setupPipelineTest(t)
		initGitRepo(t)
		writeFile(t, "base.txt", "v1")
		gitRun(t, "add", "-A")
		gitRun(t, "commit", "-m", "baseline")
		m = submitBuild(t, m, "build a login page")
		out, _ := m.Update(model.PhaseStartMsg{Phase: model.StageBuilder})
		m = out.(MainModel)
		if m.wf.Checkpoint == nil {
			t.Fatalf("no checkpoint after the builder phase start: %v", m.layout.LogPanel.Content())
		}
		assertViewNoHangul(t, "builder", m.View())
		assertLinesNoHangul(t, "builder logs", m.layout.LogPanel.Content())
	})

	// Verifier failure: the structured verdict drives the bugfix retry log and
	// the builder phase-start transition cmd.
	t.Run("verifier failure", func(t *testing.T) {
		m := setupPipelineTest(t)
		m = submitBuild(t, m, "build a login page")
		writeFile(t, m.wf.Filename, enPlan)
		m.state.Stage, m.wf.Stage = model.StageVerifier, model.StageVerifier
		m.wf.BeginStep(workflow.StepVerifier)
		m.state.VerifierOutput = []string{enFailJSON}
		out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
		m = out.(MainModel)
		if !logHas(m, "Bugfix loop") {
			t.Fatalf("verifier retry log missing: %v", m.layout.LogPanel.Content())
		}
		if msgs := collectMsgs(cmd); len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageBuilder}) {
			t.Fatalf("verifier-retry cmd msgs = %#v, want one builder phase start", msgs)
		}
		assertViewNoHangul(t, "verifier-failed", m.View())
		assertLinesNoHangul(t, "verifier-failed logs", m.layout.LogPanel.Content())
	})

	// Commit review: changed-file list, stat summary and review buttons.
	t.Run("commit review", func(t *testing.T) {
		m := setupPipelineTest(t)
		out, _ := m.Update(model.CommitReviewMsg{
			Changes: []string{"M  src/main.go +10 -2"},
			Stat:    []string{"1 file changed, 2 insertions(+), 1 deletion(-)"},
		})
		m = out.(MainModel)
		if m.state.Stage != model.StageConfirmCommit {
			t.Fatalf("stage = %v, want ConfirmCommit", m.state.Stage)
		}
		assertViewNoHangul(t, "commit-review", m.View())
		assertLinesNoHangul(t, "commit-review logs", m.layout.LogPanel.Content())
		assertHelpNoHangul(t, "commit-review", m.helpEntries())
	})

	// Push confirmation: a successful commit offers the push choice.
	t.Run("push confirm", func(t *testing.T) {
		m := setupPipelineTest(t)
		out, cmd := m.Update(model.GitCommitDoneMsg{Success: true})
		m = out.(MainModel)
		if !logHas(m, "Git commit complete") {
			t.Fatalf("commit done log missing: %v", m.layout.LogPanel.Content())
		}
		msgs := collectMsgs(cmd)
		if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageConfirmPush}) {
			t.Fatalf("commit-done cmd msgs = %#v, want one push phase start", msgs)
		}
		out, _ = m.Update(msgs[0])
		m = out.(MainModel)
		if m.state.Stage != model.StageConfirmPush {
			t.Fatalf("stage = %v, want ConfirmPush", m.state.Stage)
		}
		assertViewNoHangul(t, "push", m.View())
		assertLinesNoHangul(t, "push logs", m.layout.LogPanel.Content())
		assertHelpNoHangul(t, "push", m.helpEntries())
	})

	// Work-next buttons: a verifier pass with gitAutoCommit=false finalizes the
	// work and offers the next stage.
	t.Run("work next buttons", func(t *testing.T) {
		m := setupPipelineTest(t)
		m = submitBuild(t, m, "build a login page")
		m = passVerifierNoGit(t, m, enPlanTwoStages)
		if m.state.Stage != model.StageIdle || !m.layout.InputPanel.ButtonsVisible() {
			t.Fatalf("stage = %v, buttons = %v, want idle with next-stage buttons", m.state.Stage, m.layout.InputPanel.ButtonsVisible())
		}
		if !logHas(m, "Stage 1/2 done") || !logHas(m, "Next: stage 2") {
			t.Fatalf("work-next logs missing: %v", m.layout.LogPanel.Content())
		}
		assertViewNoHangul(t, "work-next", m.View())
		assertLinesNoHangul(t, "work-next logs", m.layout.LogPanel.Content())
		assertHelpNoHangul(t, "work-next", m.helpEntries())
	})

	// /works picker: active + plan-only work list, and the empty case.
	t.Run("works picker", func(t *testing.T) {
		m := setupPipelineTest(t)
		seedEnglishWork(t, "20261217_login", workflow.WorkActive, []workflow.WorkStage{
			{Index: 1, Title: "First stage", Status: workflow.StageDone, Plan: "stage1.json", Result: "stage1_RESULT.json"},
			{Index: 2, Title: "Second stage", Status: workflow.StagePending},
		})
		seedEnglishWork(t, "20261217_docs", workflow.WorkPlanned, nil)
		m, cmd := submitInput(m, "/works")
		if cmd != nil || m.picker == nil || m.pickerKind != pickerWork {
			t.Fatalf("picker not opened: cmd=%v picker=%v kind=%q", cmd, m.picker, m.pickerKind)
		}
		assertViewNoHangul(t, "works-picker", m.View())
		assertLinesNoHangul(t, "works-picker", strings.Split(m.picker.View(80), "\n"))
		assertHelpNoHangul(t, "works-picker", m.helpEntries())

		// No work at all — a single English notice line.
		m2 := setupPipelineTest(t)
		m2, _ = submitInput(m2, "/works")
		if m2.picker != nil || !logHas(m2, "No active work") {
			t.Fatalf("empty works: picker=%v logs=%v", m2.picker, m2.layout.LogPanel.Content())
		}
		assertViewNoHangul(t, "works-empty", m2.View())
		assertLinesNoHangul(t, "works-empty logs", m2.layout.LogPanel.Content())
	})

	// Usage-limit pause: retry buttons and the pause log lines.
	t.Run("usage limit pause", func(t *testing.T) {
		m := seedStage(t, model.StageVerifier)
		m.state.Requirement, m.wf.Requirement = "Build the login page", "Build the login page"
		out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "verifier", ErrorLog: usageMsg})
		m = out.(MainModel)
		if cmd != nil || m.wf.PendingDecision != "usage:verifier" {
			t.Fatalf("usage pause: cmd=%v pending=%q", cmd, m.wf.PendingDecision)
		}
		if !logHas(m, "usage limit") {
			t.Fatalf("usage pause log missing: %v", m.layout.LogPanel.Content())
		}
		assertViewNoHangul(t, "usage-pause", m.View())
		assertLinesNoHangul(t, "usage-pause logs", m.layout.LogPanel.Content())
		assertHelpNoHangul(t, "usage-pause", m.helpEntries())
	})

	// Builder usage-limit pause: the takeover button, its hint and notice.
	t.Run("planner takeover", func(t *testing.T) {
		stubLookPath(t, true)
		m := seedStage(t, model.StageBuilder)
		m.state.Requirement, m.wf.Requirement = "Build the login page", "Build the login page"
		m = pauseBuilder(t, m)
		sized, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		m = sized.(MainModel)
		if !strings.Contains(m.View(), "Continue with Claude Code") {
			t.Fatalf("takeover button missing:\n%s", m.View())
		}
		assertViewNoHangul(t, "takeover", m.View())
		assertHelpNoHangul(t, "takeover", m.helpEntries())
		out, cmd := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonTakeover})
		out, _ = out.(MainModel).Update(cmd())
		m = out.(MainModel)
		assertLinesNoHangul(t, "takeover logs", m.layout.LogPanel.Content())

		stubLookPath(t, false)
		m.wf.Fallback.ResetRole("builder")
		m.showUsageLimitChoice("builder")
		assertLinesNoHangul(t, "takeover missing CLI", m.layout.LogPanel.Content())
	})

	// Agent fallback: a quota error switches the verifier and re-enters the
	// stage, printing the fallback notice.
	t.Run("fallback transition", func(t *testing.T) {
		m, _ := seedVerifierFallback(t)
		m.state.Requirement, m.wf.Requirement = "Build the login page", "Build the login page"
		out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "verifier", ErrorLog: agyQuotaLine})
		m = out.(MainModel)
		msgs := collectMsgs(cmd)
		if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageVerifier}) {
			t.Fatalf("fallback cmd msgs = %#v, want one verifier phase start", msgs)
		}
		out, _ = m.Update(msgs[0])
		m = out.(MainModel)
		if !logHas(m, "switching to agy GPT-OSS") {
			t.Fatalf("fallback notice missing: %v", m.layout.LogPanel.Content())
		}
		assertViewNoHangul(t, "fallback", m.View())
		assertLinesNoHangul(t, "fallback logs", m.layout.LogPanel.Content())
	})

	// Rollback confirmation: aborting with a checkpoint offers the rollback
	// choice instead of stopping immediately.
	t.Run("rollback confirm", func(t *testing.T) {
		m := setupPipelineTest(t)
		initGitRepo(t)
		writeFile(t, "base.txt", "v1")
		gitRun(t, "add", "-A")
		gitRun(t, "commit", "-m", "baseline")
		m.wf.StartTask("Build the login page")
		m.wf.RecordExecution(workflow.StepBuilder, "opencode", time.Now())
		cp, err := git.CreateCheckpoint(m.wf.Tasks[0].ID)
		if err != nil {
			t.Fatalf("create checkpoint: %v", err)
		}
		m.wf.Checkpoint = &cp
		writeFile(t, "base.txt", "builder-change")
		m.wf.PendingDecision = "retry:builder"
		m.state.Stage, m.wf.Stage = model.StageVerifier, model.StageVerifier
		m.handleButtonAction(layout.ButtonAbort)
		if m.wf.PendingDecision != workflow.PendingRollback {
			t.Fatalf("pending = %q, want rollback", m.wf.PendingDecision)
		}
		assertViewNoHangul(t, "rollback", m.View())
		assertLinesNoHangul(t, "rollback logs", m.layout.LogPanel.Content())
		assertHelpNoHangul(t, "rollback", m.helpEntries())
	})

	// Stall detection: the no-output warning and keep/kill buttons.
	t.Run("stall buttons", func(t *testing.T) {
		m, _ := seedStallTest(t)
		m.state.Requirement, m.wf.Requirement = "Build the login page", "Build the login page"
		m.wf.BaseRequirement = "Build the login page"
		m.cfg.Timeouts.StallSeconds = 5
		out, _ := m.Update(model.SpinnerTickMsg{})
		m = out.(MainModel)
		if !m.stallActive || !logHas(m, "No output for 5s") {
			t.Fatalf("stall: active=%v logs=%v", m.stallActive, m.layout.LogPanel.Content())
		}
		assertViewNoHangul(t, "stall", m.View())
		assertLinesNoHangul(t, "stall logs", m.layout.LogPanel.Content())
		assertHelpNoHangul(t, "stall", m.helpEntries())
	})

	// Stage limit timeout: the kill notice, the timeout summary line and the
	// auto-retry notice (the Korean feedback header goes to the agent prompt,
	// never to the screen).
	t.Run("stage timeout", func(t *testing.T) {
		m, _ := seedStallTest(t)
		m.state.Requirement, m.wf.Requirement = "Build the login page", "Build the login page"
		m.wf.BaseRequirement = "Build the login page"
		m.cfg.Timeouts.Stages = map[string]int{"builder": 1}
		out, _ := m.Update(model.SpinnerTickMsg{})
		m = out.(MainModel)
		if m.timedOutStage != "builder" || m.stallActive || m.layout.InputPanel.ButtonsVisible() {
			t.Fatalf("timeout detection: stage=%q stall=%v buttons=%v", m.timedOutStage, m.stallActive, m.layout.InputPanel.ButtonsVisible())
		}
		assertViewNoHangul(t, "stage-timeout-kill", m.View())
		assertLinesNoHangul(t, "stage-timeout-kill logs", m.layout.LogPanel.Content())

		out, cmd := m.Update(model.AgentDoneMsg{ExitCode: -1, Agent: "opencode", ErrorLog: "signal: terminated"})
		m = out.(MainModel)
		msgs := collectMsgs(cmd)
		if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageBuilder}) {
			t.Fatalf("stage-timeout cmd msgs = %#v, want one builder phase start", msgs)
		}
		if !logHas(m, "Stage timed out") {
			t.Fatalf("stage-timeout summary log missing: %v", m.layout.LogPanel.Content())
		}
		assertViewNoHangul(t, "stage-timeout", m.View())
		assertLinesNoHangul(t, "stage-timeout logs", m.layout.LogPanel.Content())
	})
}

// TestKoreanScenarioDefaultLang sanity-checks the default: without SetLang the
// catalog serves the original Korean messages.
func TestKoreanScenarioDefaultLang(t *testing.T) {
	if i18n.Current() != i18n.LangKo {
		t.Fatalf("default language = %q, want ko", i18n.Current())
	}
	m := setupPipelineTest(t)
	if view := m.View(); !hasHangul(view) {
		t.Errorf("idle view has no Hangul in the default Korean mode:\n%s", view)
	}

	var p model.Progress
	t0 := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	p.Start(t0)
	if s := p.Status(t0.Add(30 * time.Second)); !strings.Contains(s, "경과") {
		t.Errorf("progress status = %q, want the Korean elapsed prefix", s)
	}

	lines := knowledge.FormatHITLList(workflow.KnowledgeState{
		Refs: []workflow.KnowledgeRef{{ID: "k1", Kind: "rule", Title: "team rule"}},
	})
	if len(lines) != 2 || !strings.Contains(lines[0], "과거 지식") {
		t.Errorf("HITL list = %v, want the Korean header", lines)
	}
}
