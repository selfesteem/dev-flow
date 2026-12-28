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
	"github.com/selfesteem/dev-flow/internal/housekeeping"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/session"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// Stopping after the plan was approved and starting dev-flow again must go on
// at the stage that stopped, never at planning. Every case drives the real
// message flow, drops the model (the closed window) and loads the session file.

func step(t *testing.T, m MainModel, msg tea.Msg) (MainModel, []tea.Msg) {
	t.Helper()
	out, cmd := m.Update(msg)
	m = out.(MainModel)
	if cmd == nil || m.state.SpinnerActive {
		return m, nil // a started agent run is never executed in tests
	}
	return m, collectMsgs(cmd)
}

func pressButton(t *testing.T, m MainModel, kind layout.ButtonKind) (MainModel, []tea.Msg) {
	t.Helper()
	found := false
	for i := 0; i < 4; i++ {
		if m.layout.InputPanel.FocusedButton() == kind {
			found = true
			break
		}
		m.layout.InputPanel.FocusNextButton()
	}
	if !found {
		t.Fatalf("button %v is not on screen", kind)
	}
	return step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
}

func hasButton(m MainModel, kind layout.ButtonKind) bool {
	for i := 0; i < 4; i++ {
		if m.layout.InputPanel.FocusedButton() == kind {
			return true
		}
		m.layout.InputPanel.FocusNextButton()
	}
	return false
}

func resumeCfg() config.Config {
	cfg := config.DefaultConfig()
	cfg.GitAutoCommit = true
	cfg.Checkpoint.Enabled = true
	return cfg
}

// restart is "close the window and run dev-flow again".
func restart(t *testing.T, cfg config.Config) MainModel {
	t.Helper()
	waitSessionSaves()
	s, _, err := config.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	return NewMainModel(cfg, s)
}

// startBuilder submits a requirement in a git repository, approves the plan and
// starts the Builder, which then changes a file.
func startBuilder(t *testing.T, cfg config.Config) MainModel {
	t.Helper()
	setupPipelineTest(t)
	initGitRepo(t)
	writeFile(t, "base.txt", "v1")
	gitRun(t, "add", "base.txt")
	gitRun(t, "commit", "-m", "baseline")
	m := submitBuild(t, NewMainModel(cfg, config.SessionState{}), "요구")
	return approveAndBuild(t, m)
}

func approveAndBuild(t *testing.T, m MainModel) MainModel {
	t.Helper()
	m, _ = step(t, m, model.PhaseStartMsg{Phase: model.StageArchitect})
	writeFile(t, m.wf.Filename, workPlanTwoStages)
	m, _ = step(t, m, model.AgentDoneMsg{Agent: "claude"})
	m, _ = step(t, m, model.PhaseStartMsg{Phase: model.StageHITL})
	m, msgs := pressButton(t, m, layout.ButtonApprove)
	if phaseOf(msgs) != model.StageBuilder {
		t.Fatalf("approve → %v", msgs)
	}
	m, _ = step(t, m, msgs[0])
	writeFile(t, "base.txt", "builder-change")
	writeFile(t, "new.txt", "builder-new")
	return m
}

func startVerifier(t *testing.T, cfg config.Config) MainModel {
	t.Helper()
	m := startBuilder(t, cfg)
	m, msgs := step(t, m, model.AgentDoneMsg{Agent: "opencode"})
	m, _ = step(t, m, msgs[0])
	return m
}

func phaseOf(msgs []tea.Msg) model.Stage {
	for _, msg := range msgs {
		if p, ok := msg.(model.PhaseStartMsg); ok {
			return p.Phase
		}
	}
	return model.StageIdle
}

func assertBuilderFilesKept(t *testing.T) {
	t.Helper()
	for name, want := range map[string]string{"base.txt": "builder-change", "new.txt": "builder-new"} {
		if got, _ := os.ReadFile(name); string(got) != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func limitHit(name string) model.AgentDoneMsg {
	return model.AgentDoneMsg{Agent: name, ExitCode: 1, ErrorLog: usageMsg}
}

func ctrlC(t *testing.T, m MainModel) MainModel {
	t.Helper()
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	return m
}

// The stop × restart matrix: whatever the user did to stop, [이어서 진행] (or
// [다시 시도] of a limit pause) is on the first screen and starts that stage.
func TestRestartContinuesAtStoppedStage(t *testing.T) {
	stops := []struct {
		name  string
		stop  func(t *testing.T, m MainModel, agentName string)
		press layout.ButtonKind
	}{
		{"window closed while running", func(t *testing.T, m MainModel, _ string) {}, layout.ButtonResume},
		{"limit, window closed", func(t *testing.T, m MainModel, a string) {
			step(t, m, limitHit(a))
		}, layout.ButtonRetry},
		{"ctrl+c, keep changes", func(t *testing.T, m MainModel, _ string) {
			m = ctrlC(t, m)
			m, _ = pressButton(t, m, layout.ButtonKeepChanges)
			if !m.state.Quitting {
				t.Error("not quitting")
			}
		}, layout.ButtonResume},
		{"ctrl+c twice", func(t *testing.T, m MainModel, _ string) {
			ctrlC(t, ctrlC(t, m))
		}, layout.ButtonResume},
		{"limit, stop, window closed at the rollback question", func(t *testing.T, m MainModel, a string) {
			m, _ = step(t, m, limitHit(a))
			pressButton(t, m, layout.ButtonAbort)
		}, layout.ButtonResume},
		{"limit, stop, keep changes", func(t *testing.T, m MainModel, a string) {
			m, _ = step(t, m, limitHit(a))
			m, _ = pressButton(t, m, layout.ButtonAbort)
			m, _ = pressButton(t, m, layout.ButtonKeepChanges)
			if m.state.Stage != model.StageIdle {
				t.Errorf("stage = %v", m.state.Stage)
			}
		}, layout.ButtonResume},
	}
	stages := []struct {
		name  string
		agent string
		start func(*testing.T, config.Config) MainModel
		want  model.Stage
	}{
		{"builder", "opencode", startBuilder, model.StageBuilder},
		{"verifier", "verifier", startVerifier, model.StageVerifier},
	}
	for _, sg := range stages {
		for _, sp := range stops {
			t.Run(sg.name+"/"+sp.name, func(t *testing.T) {
				m := sg.start(t, resumeCfg())
				plan := m.wf.Filename
				sp.stop(t, m, sg.agent)

				m = restart(t, resumeCfg())
				if !hasButton(m, sp.press) {
					t.Fatalf("no continue button on the first screen: %v", m.layout.LogPanel.Content())
				}
				m, msgs := pressButton(t, m, sp.press)
				if len(msgs) == 1 {
					if _, ok := msgs[0].(model.SessionResumeMsg); ok {
						m, msgs = step(t, m, msgs[0])
					}
				}
				if got := phaseOf(msgs); got != sg.want {
					t.Fatalf("continued at %v, want %v", got, sg.want)
				}
				if m.wf.Filename != plan || !exists(plan) {
					t.Errorf("plan = %q, want %q", m.wf.Filename, plan)
				}
				if s, ok := m.wf.StepByKind(workflow.StepHITL); !ok || !s.Approved {
					t.Error("the approval was lost")
				}
				assertBuilderFilesKept(t)
			})
		}
	}
}

// Later stages of a work used to run the Architect again after [중단].
func TestLaterStageStopThenNextContinuesAtBuilder(t *testing.T) {
	setupPipelineTest(t)
	initGitRepo(t)
	writeFile(t, "base.txt", "v1")
	gitRun(t, "add", "base.txt")
	gitRun(t, "commit", "-m", "baseline")
	cfg := resumeCfg()
	seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	m, _ := submitInput(NewMainModel(cfg, config.SessionState{}), "/next")
	m = approveAndBuild(t, m)
	plan := m.wf.Filename
	if filepath.Base(plan) != "stage2_TEMP.json" {
		t.Fatalf("plan = %q", plan)
	}
	m, _ = step(t, m, limitHit("opencode"))
	m, _ = pressButton(t, m, layout.ButtonAbort)
	m, _ = pressButton(t, m, layout.ButtonKeepChanges)

	// Same window, /next.
	m, cmd := submitInput(m, "/next")
	if got := phaseOf(collectMsgs(cmd)); got != model.StageBuilder {
		t.Fatalf("/next continued at %v, want BUILDER", got)
	}
	if m.wf.Filename != plan || m.wf.Work == nil || m.wf.Work.Stage != 2 {
		t.Errorf("filename = %q, work = %+v", m.wf.Filename, m.wf.Work)
	}
	assertBuilderFilesKept(t)
}

// The first-stage work picked in /works after [중단].
func TestWorksPickerContinuesAtStoppedStage(t *testing.T) {
	m := startVerifier(t, resumeCfg())
	m, _ = step(t, m, limitHit("verifier"))
	m, _ = pressButton(t, m, layout.ButtonAbort)
	m, _ = pressButton(t, m, layout.ButtonKeepChanges)
	m, _ = submitInput(m, "/works")
	m, msgs := step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if got := phaseOf(msgs); got != model.StageVerifier {
		t.Fatalf("continued at %v, want VERIFIER: %v", got, strings.Join(m.layout.LogPanel.Content(), "\n"))
	}
	if m.wf.Work == nil || !agent.IsTempWorkDir(m.wf.Work.Dir) {
		t.Errorf("work = %+v", m.wf.Work)
	}
}

// resumeFirstScreen presses [이어서 진행] of the first screen after a restart.
func resumeFirstScreen(t *testing.T, m MainModel) (MainModel, []tea.Msg) {
	t.Helper()
	m, msgs := pressButton(t, m, layout.ButtonResume)
	if len(msgs) == 1 {
		if _, ok := msgs[0].(model.SessionResumeMsg); ok {
			return step(t, m, msgs[0])
		}
	}
	return m, msgs
}

// Quitting kills the agent. Its exit must not be taken for a crash, which used
// up a retry and could start the next run while the program was closing.
func TestQuitIgnoresKilledRun(t *testing.T) {
	cfg := resumeCfg()
	cfg.Checkpoint.Enabled = false // ctrl+c quits at once
	m := ctrlC(t, startBuilder(t, cfg))
	if !m.state.Quitting {
		t.Fatal("not quitting")
	}
	m, msgs := step(t, m, model.AgentDoneMsg{Agent: "opencode", ExitCode: -1, ErrorLog: "signal: killed"})
	if len(msgs) != 0 || m.wf.RetryCount != 0 {
		t.Errorf("msgs = %v, retry = %d", msgs, m.wf.RetryCount)
	}
	m = restart(t, cfg)
	if m.wf.RetryCount != 0 {
		t.Errorf("restored retry = %d", m.wf.RetryCount)
	}
	if _, msgs := resumeFirstScreen(t, m); phaseOf(msgs) != model.StageBuilder {
		t.Errorf("continued at %v", msgs)
	}
}

// The stage is on disk as soon as it starts, before the agent's PID is known.
func TestStageSavedBeforePID(t *testing.T) {
	m := setupPipelineTest(t)
	sessionPidWait = 5 * time.Second
	defer func() { sessionPidWait = 20 * time.Millisecond }()
	m.wf.Requirement = "R"
	m.saveSessionState(config.StageVerifier, true)
	deadline := time.Now().Add(time.Second)
	for {
		if s, ok, _ := config.LoadState(); ok && s.Stage == config.StageVerifier {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the stage is not saved while waiting for the PID")
		}
		time.Sleep(5 * time.Millisecond)
	}
	m.clearSessionState()
}

// The continued Builder is told to go on from the existing changes, and a
// rollback still goes back to the start of the task.
func TestContinuedBuilderKeepsCheckpointAndPrompt(t *testing.T) {
	m := startBuilder(t, resumeCfg())
	if strings.Contains(m.builderPrompt(), workflow.BuilderResumeNote()) {
		t.Error("the first run must not get the note")
	}
	first := *m.wf.Checkpoint
	m = ctrlC(t, m)
	pressButton(t, m, layout.ButtonKeepChanges)

	m, msgs := resumeFirstScreen(t, restart(t, resumeCfg()))
	m, _ = step(t, m, msgs[0])
	if !strings.Contains(m.builderPrompt(), workflow.BuilderResumeNote()) {
		t.Error("the continued run has no note")
	}
	if m.wf.Checkpoint == nil || m.wf.Checkpoint.Sha != first.Sha {
		t.Errorf("checkpoint = %+v, want the first one", m.wf.Checkpoint)
	}
	m = ctrlC(t, m)
	pressButton(t, m, layout.ButtonRollback)
	if got, _ := os.ReadFile("base.txt"); string(got) != "v1" || exists("new.txt") {
		t.Errorf("rollback after continuing: base.txt = %q, new.txt exists = %v", got, exists("new.txt"))
	}
}

// Sessions written by older versions: the ref was deleted on [변경 유지] and a
// restart during a limit pause lost the stage name.
func TestOldRollbackSessionContinues(t *testing.T) {
	m := startBuilder(t, resumeCfg())
	cp := *m.wf.Checkpoint
	m = ctrlC(t, m)
	waitSessionSaves()
	gitRun(t, "update-ref", "-d", cp.Ref)
	s, _, _ := config.LoadState()
	s.Stage = "IDLE"
	if err := config.SaveState(s); err != nil {
		t.Fatal(err)
	}
	m, msgs := resumeFirstScreen(t, restart(t, resumeCfg()))
	if phaseOf(msgs) != model.StageBuilder {
		t.Fatalf("continued at %v", msgs)
	}
	if got := strings.TrimSpace(gitRun(t, "rev-parse", cp.Ref)); got != cp.Sha {
		t.Errorf("ref = %q, want %q", got, cp.Sha)
	}
	assertBuilderFilesKept(t)
}

// A spent retry budget goes back to the Builder with a fresh extension.
func TestContinueAfterSpentBudget(t *testing.T) {
	cfg := resumeCfg()
	cfg.MaxRetries = 0
	m := startVerifier(t, cfg)
	m, _ = step(t, m, model.AgentOutputMsg{Agent: "verifier", Line: `{"passed": false, "issues": ["빠진 항목"], "fix_requests": ["추가"], "evidence": ""}`})
	m, _ = step(t, m, model.AgentDoneMsg{Agent: "verifier"})
	if m.wf.PendingDecision != "retry:builder" {
		t.Fatalf("pending = %q", m.wf.PendingDecision)
	}
	m, _ = pressButton(t, m, layout.ButtonAbort)
	pressButton(t, m, layout.ButtonKeepChanges)

	cfg.MaxRetries = 2
	m, msgs := resumeFirstScreen(t, restart(t, cfg))
	if phaseOf(msgs) != model.StageBuilder {
		t.Fatalf("continued at %v, want BUILDER", msgs)
	}
	if m.wf.RetryCount != 1 || m.wf.MaxRetries != 2 {
		t.Errorf("retry = %d/%d", m.wf.RetryCount, m.wf.MaxRetries)
	}
	if !strings.Contains(m.wf.Requirement, "빠진 항목") {
		t.Errorf("the verifier's feedback was lost: %q", m.wf.Requirement)
	}
}

func TestRestartContinuesAtLocalChecks(t *testing.T) {
	cfg := resumeCfg()
	cfg.PreVerify.Enabled = true
	cfg.PreVerify.Commands = []string{"true"}
	m := startBuilder(t, cfg)
	step(t, m, model.AgentDoneMsg{Agent: "opencode"})
	m, _ = resumeFirstScreen(t, restart(t, cfg))
	if !m.preVerifying || m.wf.Stage != model.StageBuilder {
		t.Fatalf("preVerifying = %v, stage = %v", m.preVerifying, m.wf.Stage)
	}
	if s, _ := m.wf.StepByKind(workflow.StepBuilder); s.Attempts > 1 {
		t.Errorf("the Builder ran again: %d", s.Attempts)
	}
	m, msgs := step(t, m, model.PreVerifyDoneMsg{})
	if phaseOf(msgs) != model.StageVerifier {
		t.Errorf("after the checks: %v", msgs)
	}
	// Turned off in between: straight to the Verifier.
	if _, msgs := resumeFirstScreen(t, restart(t, resumeCfg())); phaseOf(msgs) != model.StageVerifier {
		t.Errorf("gate off: %v", msgs)
	}
}

// Closing the window at the commit review does not verify (or plan) again.
func TestRestartContinuesAtCommitReview(t *testing.T) {
	m := startVerifier(t, resumeCfg())
	m, _ = step(t, m, model.AgentOutputMsg{Agent: "verifier", Line: passJSON})
	m, msgs := step(t, m, model.AgentDoneMsg{Agent: "verifier"})
	step(t, m, msgs[0])
	m, msgs = resumeFirstScreen(t, restart(t, resumeCfg()))
	if len(msgs) != 1 {
		t.Fatalf("msgs = %v", msgs)
	}
	m, _ = step(t, m, msgs[0])
	if m.state.Stage != model.StageConfirmCommit || !hasButton(m, layout.ButtonCommit) {
		t.Fatalf("stage = %v: %v", m.state.Stage, m.layout.LogPanel.Content())
	}
	m, _ = pressButton(t, m, layout.ButtonCommitSkip)
	m, _ = step(t, m, model.CommitSkippedMsg{})
	if !hasButton(m, layout.ButtonWorkNext) { // the plan has a second stage
		t.Errorf("no next stage button: %v", m.layout.LogPanel.Content())
	}
}

// [작업 롤백] undoes the Builder, so the kept plan is approved again: planning is
// not repeated, and nothing is offered at startup.
func TestRollbackContinuesAtApproval(t *testing.T) {
	m := startBuilder(t, resumeCfg())
	m, _ = step(t, m, limitHit("opencode"))
	m, _ = pressButton(t, m, layout.ButtonAbort)
	pressButton(t, m, layout.ButtonRollback)
	m = restart(t, resumeCfg())
	if m.layout.InputPanel.ButtonsVisible() {
		t.Error("a rolled back task must not be offered")
	}
	m, _ = submitInput(m, "/works")
	_, msgs := step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if phaseOf(msgs) != model.StageHITL {
		t.Errorf("continued at %v, want HITL", msgs)
	}
}

func suspendAtBuilder(t *testing.T) string {
	t.Helper()
	m := startBuilder(t, resumeCfg())
	dir := m.wf.Work.Dir
	m, _ = step(t, m, limitHit("opencode"))
	m, _ = pressButton(t, m, layout.ButtonAbort)
	pressButton(t, m, layout.ButtonKeepChanges)
	return dir
}

// [나중에] is asked once; the work list still continues at the stage, also after
// another task was started, and [추가 지시] reaches the Builder.
func TestSuspendedOfferLater(t *testing.T) {
	dir := suspendAtBuilder(t)
	m, _ := pressButton(t, restart(t, resumeCfg()), layout.ButtonWorkFinish)
	if m.layout.InputPanel.ButtonsVisible() || !m.layout.InputPanel.InputFocused() {
		t.Error("the input is not ready")
	}
	m = submitBuild(t, m, "다른 요구")
	m, _ = step(t, m, model.PhaseStartMsg{Phase: model.StageArchitect})
	m, _ = step(t, m, limitHit("claude"))
	pressButton(t, m, layout.ButtonAbort)

	m = restart(t, resumeCfg())
	if m.layout.InputPanel.ButtonsVisible() {
		t.Error("offered again")
	}
	if !logHas(m, "Builder 단계에서 멈춤") {
		t.Errorf("banner = %v", m.layout.LogPanel.Content())
	}
	m, _ = submitInput(m, "/works")
	m.layout.InputPanel.SetValue("테스트도 추가")
	m, msgs := step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if phaseOf(msgs) != model.StageBuilder || m.wf.Work.Dir != dir {
		t.Fatalf("continued at %v in %+v", msgs, m.wf.Work)
	}
	if !strings.Contains(m.wf.Requirement, "요구") || !strings.Contains(m.wf.Requirement, "[추가 지시]: 테스트도 추가") {
		t.Errorf("requirement = %q", m.wf.Requirement)
	}
	assertBuilderFilesKept(t)
	// Continued: it lives in state.json again and nowhere else.
	if files, _ := filepath.Glob(filepath.Join(session.SuspendedDir, "*.json")); len(files) != 0 {
		t.Errorf("suspended files left: %v", files)
	}
	if s, ok, _ := config.LoadState(); !ok || s.Stage != config.StageBuilder {
		t.Errorf("state.json = %v %q", ok, s.Stage)
	}
}

// Without its plan a task cannot go on; it must not start planning by itself.
func TestContinueWithoutPlanStops(t *testing.T) {
	m := startBuilder(t, resumeCfg())
	if err := os.Remove(m.wf.Filename); err != nil {
		t.Fatal(err)
	}
	m, msgs := resumeFirstScreen(t, restart(t, resumeCfg()))
	if len(msgs) != 0 || !logHas(m, "승인된 기획서 파일") || !hasButton(m, layout.ButtonDiscard) {
		t.Errorf("msgs = %v, log = %v", msgs, m.layout.LogPanel.Content())
	}
}

// [초기화하고 새로 시작] ends the task: no offer, no leftover ref, changes kept.
func TestDiscardEndsStoppedTask(t *testing.T) {
	m := startBuilder(t, resumeCfg())
	ref := m.wf.Checkpoint.Ref
	m, msgs := pressButton(t, restart(t, resumeCfg()), layout.ButtonDiscard)
	step(t, m, msgs[0])
	if got := gitRun(t, "for-each-ref", ref); got != "" {
		t.Errorf("checkpoint ref left: %s", got)
	}
	if m = restart(t, resumeCfg()); m.layout.InputPanel.ButtonsVisible() {
		t.Error("offered after discarding")
	}
	assertBuilderFilesKept(t)
}

// The stopped-stage file is a runtime file: never committed, and the plan it
// points to is safe from the cleanup.
func TestSuspendedFileIsRuntimeOnly(t *testing.T) {
	dir := suspendAtBuilder(t)
	files, _ := filepath.Glob(filepath.Join(session.SuspendedDir, "*.json"))
	if len(files) != 1 || !git.IsRuntimeArtifact(filepath.ToSlash(files[0])) {
		t.Errorf("files = %v", files)
	}
	wd, _ := os.Getwd()
	p := housekeeping.NewProtectSet(wd, housekeeping.ProtectPathsFromSuspended(wd)...)
	if !p.Has(filepath.Join(wd, agent.StagePlanPath(dir, 1))) {
		t.Error("the plan is not protected")
	}
}

// Ending the work with x x also forgets the stage.
func TestAbandonForgetsStoppedStage(t *testing.T) {
	suspendAtBuilder(t)
	m, _ := pressButton(t, restart(t, resumeCfg()), layout.ButtonWorkFinish)
	m, _ = submitInput(m, "/works")
	x := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")}
	m, _ = step(t, m, x)
	step(t, m, x)
	if got := session.ListSuspended(""); len(got) != 0 {
		t.Errorf("suspended = %v", got)
	}
}

// After a limit the next run starts with the configured agent again; without a
// limit the agent the user switched to is kept.
func TestContinueAgentAfterLimit(t *testing.T) {
	for _, limited := range []bool{true, false} {
		m := startBuilder(t, resumeCfg())
		m.wf.Fallback.TakeOver("builder")
		if limited {
			m, _ = step(t, m, limitHit("opencode"))
			m, _ = pressButton(t, m, layout.ButtonAbort)
		} else {
			m = ctrlC(t, m)
		}
		pressButton(t, m, layout.ButtonKeepChanges)
		m = restart(t, resumeCfg())
		m, _ = resumeFirstScreen(t, m)
		want := workflow.TakeoverIndex
		if limited {
			want = 0
		}
		if got := m.wf.Fallback.Index("builder"); got != want {
			t.Errorf("limited = %v: agent index = %d, want %d", limited, got, want)
		}
	}
}
