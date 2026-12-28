package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/git"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/logger"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/session"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// Continuing a stopped task at the stage it stopped at. There are two records:
//
//   - state.json, the session of the running task. It survives a closed window
//     and ctrl+c, and is offered on the next start.
//   - .dev-flow/sessions/{work}.json, a suspended session. [중단] frees
//     state.json for the next task, so the stopped one moves here. It is offered
//     once at startup and used by /works, /next and alt+n.
//
// Nothing here starts an agent without the user choosing it.

// afterApproval reports whether stage comes after the plan approval, where
// going on must not run the Architect again.
func afterApproval(stage config.Stage) bool {
	switch stage {
	case config.StageBuilder, config.StagePreVerify, config.StageVerifier, config.StageCommit:
		return true
	}
	return false
}

// stageLabel is the on-screen name of a session stage.
func stageLabel(stage config.Stage) string {
	switch stage {
	case config.StageArchitect:
		return "Architect"
	case config.StageHITL:
		return i18n.T("resume.stageApproval")
	case config.StageBuilder:
		return "Builder"
	case config.StagePreVerify:
		return i18n.T("resume.stagePreVerify")
	case config.StageVerifier:
		return "Verifier"
	case config.StageCommit:
		return i18n.T("resume.stageCommit")
	}
	return string(stage)
}

// stoppedStage is the stage to go on from if the task stopped now. A pending
// choice names it (after a failed verification that is the Builder although the
// Engine is still at the Verifier), otherwise it is the running stage.
func (m *MainModel) stoppedStage() config.Stage {
	if m.rollbackStage != "" {
		return m.rollbackStage
	}
	if _, stage := workflow.ParsePendingDecision(m.wf.PendingDecision); stage != "" {
		return config.Stage(stage)
	}
	if m.preVerifying {
		return config.StagePreVerify
	}
	return pipelineStageName(m.wf.Stage)
}

// restoredRollbackStage is the stage behind a rollback question found in the
// session. Sessions of older versions may hold no usable stage; the Builder is
// then the safe choice, as only its changes raise the question.
func restoredRollbackStage(saved config.Stage) config.Stage {
	if afterApproval(saved) {
		return saved
	}
	return config.StageBuilder
}

// planUsable reports whether path still holds a valid BUILD plan.
func planUsable(path string) bool {
	b, err := os.ReadFile(path)
	return err == nil && agent.ValidatePlan(string(b)) == nil
}

// restoreSession loads a saved session into the Engine and the view state. The
// stage stays Idle: only a user choice starts it (resumeAt).
func (m *MainModel) restoreSession(s config.SessionState) {
	m.session = s
	m.state.Requirement = s.Requirement
	m.state.Filename = s.Filename
	m.state.RetryCount = s.RetryCount
	m.state.SessionID = s.SessionID
	m.state.Stage = model.StageIdle

	m.wf.Requirement = s.Requirement
	m.wf.Filename = s.Filename
	m.wf.RetryCount = s.RetryCount
	m.wf.Tasks = s.Tasks
	m.wf.Steps = s.Steps
	m.wf.Executions = s.Executions
	m.wf.PendingDecision = s.PendingDecision
	if s.MaxRetries > 0 {
		m.wf.MaxRetries = s.MaxRetries // extended budget (I4)
	}
	m.wf.BaseRequirement = s.BaseRequirement // feedback rebuild origin (I5)
	m.wf.AttemptHistory = s.AttemptHistory
	m.wf.Checkpoint = s.Checkpoint // rollback stays possible after a restart (P1-2)
	if s.Knowledge != nil {
		m.wf.Knowledge = *s.Knowledge // injected set and exclusions, no new search
		m.knowledgeOffOnce = s.Knowledge.Disabled
	}
	m.knowledgeReq = s.Requirement
	m.wf.Mode = workflow.ParseMode(s.Mode) // old sessions without the field are BUILD
	m.wf.Attached = s.AttachedPlan
	m.wf.Work = s.Work // nil (old sessions) means the flat plan flow
	m.wf.Fallback = workflow.RestoreAgentFallback(s.AgentFallback, m.fallbackCounts())
}

// resumeAt starts the restored task at stage.
func (m *MainModel) resumeAt(stage config.Stage) tea.Cmd {
	m.layout.InputPanel.HideButtons()
	m.wf.PendingDecision = ""
	if afterApproval(stage) && !fileExists(m.wf.Filename) {
		// Starting anyway would fail and fall back to planning on its own.
		m.layout.LogPanel.AppendLine(i18n.T("resume.planMissing", m.wf.Filename))
		m.session.Stage = stage
		m.layout.InputPanel.ShowResumeButtons()
		return nil
	}
	m.rollbackStage = ""
	m.keepCheckpointRef()
	m.extendSpentBudget(stage)
	m.layout.LogPanel.AppendLine(i18n.T("log.sessionResuming"))
	m.emitEvent(events.EventSessionResumed, "", "", map[string]string{"stage": string(stage)})

	start := func(phase model.Stage) tea.Cmd {
		return func() tea.Msg { return model.PhaseStartMsg{Phase: phase} }
	}
	switch stage {
	case config.StageArchitect:
		return start(model.StageArchitect)
	case config.StageHITL:
		return start(model.StageHITL)
	case config.StageBuilder:
		m.builderResumed = true
		return start(model.StageBuilder)
	case config.StagePreVerify:
		if !m.preVerifyEnabled() {
			return start(model.StageVerifier)
		}
		m.wf.Stage, m.state.Stage = model.StageBuilder, model.StageBuilder
		if ex, ok := m.wf.LastExecution(workflow.StepBuilder); ok {
			m.currentLogFile = ex.LogFile
		}
		var cmds []tea.Cmd
		m.startPreVerify(&cmds)
		return tea.Batch(cmds...)
	case config.StageVerifier:
		return start(model.StageVerifier)
	case config.StageCommit:
		m.layout.LogPanel.AppendLine(i18n.T("resume.alreadyVerified"))
		if !m.cfg.GitAutoCommit {
			m.wf.BeginStep(workflow.StepGit)
			m.finishGitSkipped()
			return nil
		}
		m.wf.Stage, m.state.Stage = model.StageConfirmCommit, model.StageConfirmCommit
		return m.runCommitReview()
	}
	m.layout.LogPanel.AppendLine(i18n.T("log.sessionUnknownStage", stage))
	m.resetWorkflow()
	m.session = config.SessionState{}
	m.clearSessionState()
	return nil
}

// extendSpentBudget gives a task that stopped with its retry budget spent the
// same extension as [다시 시도]; otherwise the next failure would stop it at once.
func (m *MainModel) extendSpentBudget(stage config.Stage) {
	if !afterApproval(stage) || m.wf.RetryCount <= m.wf.MaxRetries {
		return
	}
	m.wf.MaxRetries += m.cfg.MaxRetries
	m.layout.LogPanel.AppendLine(i18n.T("log.resumeRetryExtended", m.wf.MaxRetries, stageLabel(stage)))
	if stage == config.StageBuilder {
		m.prepareKnowledgeRetry(agent.Verdict{})
	}
}

// keepCheckpointRef pins the checkpoint again before going on. Older versions
// deleted the ref on [변경 유지] but left the checkpoint in the session; if its
// snapshot is gone, the Builder start takes a new one.
func (m *MainModel) keepCheckpointRef() {
	if m.wf.Checkpoint == nil {
		return
	}
	if err := git.PinCheckpoint(*m.wf.Checkpoint); err != nil {
		logger.LogError("checkpoint", err.Error())
		m.wf.Checkpoint = nil
	}
}

// resetLimitedAgent puts a role that stopped at a usage limit back to its
// configured agent, like [다시 시도]: the limit may be over when the task goes on.
func (m *MainModel) resetLimitedAgent() {
	if kind, stage := workflow.ParsePendingDecision(m.wf.PendingDecision); kind == workflow.PendingUsageLimit {
		m.wf.Fallback.ResetRole(m.pendingStageRole(stage))
	}
}

// --- suspended sessions ---

// suspendSession keeps the stopped task so that it can go on at stage. It must
// run before the Engine is reset. false means there is nothing to continue: no
// work folder, a PLAN task, a stop before the approval, or a broken plan.
func (m *MainModel) suspendSession(stage config.Stage) bool {
	ref := m.wf.Work
	if ref == nil || m.wf.Mode == workflow.ModePlan || !planUsable(m.wf.Filename) {
		return false
	}
	if !afterApproval(stage) && stage != config.StageHITL {
		return false
	}
	if _, err := agent.ReadWork(ref.Dir); err != nil {
		return false // the work list could not show it
	}
	m.resetLimitedAgent()
	snap := m.sessionSnapshot(stage)
	snap.PendingDecision = ""
	snap.Checkpoint = nil // the user just decided about it; going on takes a new one
	if stage == config.StageHITL {
		// Rolled back: the feedback is about code that no longer exists.
		if snap.BaseRequirement != "" {
			snap.Requirement = snap.BaseRequirement
		}
		snap.RetryCount, snap.MaxRetries, snap.AttemptHistory = 0, 0, nil
	}
	if err := m.suspended(ref.Dir).Save(snap); err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("resume.saveFail", err))
		logger.LogError("SESSION", fmt.Sprintf("suspend %s: %v", ref.Dir, err))
		return false
	}
	return true
}

// suspended is the store of the suspended session of a work folder.
func (m *MainModel) suspended(dir string) session.Repository {
	return session.NewSuspendedRepository("", dir)
}

// dropSuspended forgets the suspended session of a work folder.
func (m *MainModel) dropSuspended(dir string) {
	if dir == "" {
		return
	}
	if err := m.suspended(dir).Clear(); err != nil {
		logger.LogError("SESSION", fmt.Sprintf("drop suspended %s: %v", dir, err))
	}
}

// loadSuspended returns the suspended session of dir if it can still go on: the
// work is open and the approved plan of its current stage is intact.
func (m *MainModel) loadSuspended(dir string) (config.SessionState, bool) {
	s, found, err := m.suspended(dir).Load()
	if err != nil {
		logger.LogError("SESSION", fmt.Sprintf("load suspended %s: %v", dir, err))
	}
	if err != nil || !found || !suspendedUsable(s) || filepath.Clean(s.Work.Dir) != filepath.Clean(dir) {
		return config.SessionState{}, false
	}
	return config.FromSession(s), true
}

func suspendedUsable(s session.Session) bool {
	if s.Work == nil || !planUsable(s.Filename) {
		return false
	}
	w, err := agent.ReadWork(s.Work.Dir)
	if err != nil || w.Status != workflow.WorkActive {
		return false
	}
	if len(w.Stages) == 0 {
		return s.Work.Stage == 1
	}
	next, ok := w.NextPendingStage()
	return ok && next.Index == s.Work.Stage
}

// resumeSuspended goes on with the stopped task of dir. ok=false means there is
// none and the caller takes its usual path. extra is appended as [추가 지시];
// only the Builder can act on it, so a later stage goes back to the Builder.
func (m *MainModel) resumeSuspended(dir, extra string) (cmd tea.Cmd, ok bool) {
	s, ok := m.loadSuspended(dir)
	if !ok {
		return nil, false
	}
	stage := s.Stage
	if extra != "" {
		s.BaseRequirement, s.Requirement = appendExtra(s.BaseRequirement, s.Requirement, workflow.ExtraInstructionPrefix()+extra)
		s.Work.Extra = extra
		if afterApproval(stage) {
			stage = config.StageBuilder
		}
	}
	prevPlan, prevWork := m.state.Filename, m.wf.Work // an abandoned [기획수정]
	if prevWork != nil && filepath.Clean(prevWork.Dir) != filepath.Clean(dir) {
		m.discardTempWorkDir(prevWork.Dir, i18n.T("work.discardReasonPlanEdit"))
	}
	m.discardRevisedPlan(prevPlan, s.Filename)

	m.resetWorkflow()
	m.wf.MaxRetries = m.cfg.MaxRetries
	m.restoreSession(s)
	m.session.Stage = stage
	m.layout.InputPanel.Clear()
	m.layout.InputPanel.Blur()
	m.layout.LogPanel.AppendLine(i18n.T("resume.continueAt", stageLabel(stage)))
	// Back to state.json first: closing the window right now must not lose it.
	if err := m.sessions.Save(m.sessionSnapshot(stage)); err != nil {
		logger.LogError("SESSION", err.Error())
	} else {
		m.dropSuspended(dir)
	}
	return m.resumeAt(stage), true
}

// appendExtra adds an instruction to the base requirement, keeping the retry
// feedback that follows the base in requirement.
func appendExtra(base, requirement, extra string) (newBase, newRequirement string) {
	if base == "" {
		base = requirement
	}
	if len(requirement) >= len(base) && requirement[:len(base)] == base {
		return base + extra, base + extra + requirement[len(base):]
	}
	return base + extra, requirement + extra
}

// offerSuspended shows the choice to go on with the most recently stopped task
// at startup. Tasks the user rolled back or already declined are left to the
// work list.
func (m *MainModel) offerSuspended() {
	for _, s := range session.ListSuspended("") {
		stage := config.Stage(s.Stage)
		if s.OfferDismissed || !afterApproval(stage) || !suspendedUsable(s) {
			continue
		}
		m.suspendedOffer = s.Work.Dir
		m.layout.LogPanel.AppendLine(i18n.T("resume.offer", interruptedWorkTitle(s.Work.Dir), stageLabel(stage)))
		m.layout.LogPanel.AppendLine(i18n.T("log.sessionPrevRequirement", s.Requirement))
		m.layout.InputPanel.Blur()
		m.layout.InputPanel.ShowSuspendedButtons()
		return
	}
}

// declineSuspended handles [나중에] of the startup offer.
func (m *MainModel) declineSuspended(dir string) {
	repo := m.suspended(dir)
	if s, found, err := repo.Load(); err == nil && found {
		s.OfferDismissed = true
		if err := repo.Save(s); err != nil && !errors.Is(err, os.ErrNotExist) {
			logger.LogError("SESSION", err.Error())
		}
	}
	m.layout.InputPanel.HideButtons()
	m.layout.InputPanel.Focus()
	m.layout.LogPanel.AppendLine(i18n.T("resume.offerLater"))
}

// interruptedWorkTitle is the display title of a stopped work.
func interruptedWorkTitle(dir string) string {
	w, err := agent.ReadWork(dir)
	if err != nil {
		return filepath.Base(dir)
	}
	e := agent.WorkEntry{Dir: dir, Work: w}
	if b, err := os.ReadFile(agent.StagePlanPath(dir, 1)); err == nil {
		if title, _, err := agent.PlanPreview(string(b)); err == nil {
			e.DisplayTitle = title
		}
	}
	if w.Title != "" {
		e.DisplayTitle = w.Title
	}
	return interruptedTitle(e)
}
