package main

import (
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/logger"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/usage"
)

// opencode session watch (design doc 31).
//
// When every provider in opencode's own fallback chain is out of quota, the
// opencode server marks the session failed but `opencode run` neither prints
// the error nor exits. While an opencode execution runs, dev-flow polls
// opencode.db; on a terminal quota/capacity failure it kills the process and
// hands the normalized error line to the usual AgentDoneMsg handling, which then
// switches to a fallback agent or pauses with usage:{stage}.

const (
	openCodeWatchInterval = 15 * time.Second
	openCodeWatchGrace    = 120 * time.Second
)

type openCodeWatch struct {
	execID    string
	dbPath    string
	cwd       string
	start     time.Time
	lastProbe time.Time
	inFlight  bool
	errLogged bool
	detected  string // normalized failure line, set once the watcher killed the process
}

// startOpenCodeWatch begins watching the execution when its command is opencode;
// any other command clears the watch.
func (m *MainModel) startOpenCodeWatch(execID, cmd string, now time.Time) {
	m.ocWatch = nil
	if usage.CLIKind(cmd) != "opencode" {
		return
	}
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	dbPath := m.openCodeDBPath
	if dbPath == "" {
		dbPath = usage.DefaultOpenCodeDB()
	}
	m.ocWatch = &openCodeWatch{execID: execID, dbPath: dbPath, cwd: cwd, start: now, lastProbe: now}
}

// checkOpenCodeWatch returns a background probe when one is due.
func (m *MainModel) checkOpenCodeWatch(now time.Time) tea.Cmd {
	w := m.ocWatch
	if w == nil || w.detected != "" || w.inFlight || !m.state.SpinnerActive || m.preVerifying ||
		now.Sub(w.lastProbe) < openCodeWatchInterval {
		return nil
	}
	w.inFlight = true
	w.lastProbe = now
	execID, dbPath, cwd, start := w.execID, w.dbPath, w.cwd, w.start
	return func() tea.Msg {
		f, err := usage.DetectStuckOpenCodeFailure(dbPath, cwd, start, time.Now(), openCodeWatchGrace)
		return model.OpenCodeWatchMsg{ExecID: execID, Failure: f, Err: err}
	}
}

// handleOpenCodeWatch applies a probe result. Results from an earlier execution
// are ignored.
func (m *MainModel) handleOpenCodeWatch(msg model.OpenCodeWatchMsg) {
	w := m.ocWatch
	if w == nil || msg.ExecID != w.execID {
		return
	}
	w.inFlight = false
	if msg.Err != nil {
		if !w.errLogged {
			w.errLogged = true
			logger.LogError("OPENCODE_WATCH", fmt.Sprintf("opencode session watch disabled for %s: %v", w.execID, msg.Err))
		}
		return
	}
	if msg.Failure == nil || w.detected != "" {
		return
	}
	f := msg.Failure
	w.detected = f.Line()
	m.layout.LogPanel.AppendLine(i18n.T("opencodeWatch.detected", f.Type, f.Message))
	logger.LogError("OPENCODE_WATCH", fmt.Sprintf("stuck opencode run %s: %s", w.execID, w.detected))
	// The watcher's verdict wins over a pending stall choice; checkStall and
	// checkStageTimeout stay quiet until AgentDoneMsg (openCodeWatchDetected).
	if m.stallActive {
		m.stallActive = false
		m.stallStage = ""
		m.layout.InputPanel.HideButtons()
	}
	agent.KillActiveProcess()
}

// openCodeWatchDetected reports that the watcher already killed the running execution.
func (m *MainModel) openCodeWatchDetected() bool {
	return m.ocWatch != nil && m.ocWatch.detected != ""
}

// takeOpenCodeWatchFailure ends the watch for the finished execution and returns
// the detected failure line, if any.
func (m *MainModel) takeOpenCodeWatchFailure() string {
	if m.ocWatch == nil {
		return ""
	}
	line := m.ocWatch.detected
	m.ocWatch = nil
	return line
}
