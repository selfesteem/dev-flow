package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/usage"

	_ "modernc.org/sqlite"
)

// opencode session watch — design doc 31 / plan 32 Task 2.

// writeStuckOpenCodeDB creates an opencode 2.x DB with one session in cwd whose
// last message is a failed idle at start+1m.
func writeStuckOpenCodeDB(t *testing.T, cwd string, start time.Time, errType string, status int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	message := "Free usage limit reached."
	if status == 503 {
		message = "No capacity available"
	}
	data := `{"outcome":"failed","error":{"type":"` + errType + `","status":` + strconv.Itoa(status) + `,"message":"` + message + `"}}`
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`CREATE TABLE session_v2 (id TEXT PRIMARY KEY, parent_id TEXT, directory TEXT, time_created INTEGER)`, nil},
		{`CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER, time_created INTEGER, time_updated INTEGER, data TEXT)`, nil},
		{`INSERT INTO session_v2 VALUES ('s1', NULL, ?, ?)`, []any{cwd, start.Add(time.Second).UnixMilli()}},
		{`INSERT INTO session_message VALUES ('m1', 's1', 'idle', 1, ?, ?, ?)`, []any{start.Add(time.Minute).UnixMilli(), start.Add(time.Minute).UnixMilli(), data}},
	} {
		if _, err := db.Exec(q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// startWatchForTest starts a watch whose run began two minutes ago, so the DB
// failure (start+1m) is already past the 60s grace.
func startWatchForTest(t *testing.T, m *MainModel, errType string, status int) {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-4 * time.Minute)
	m.openCodeDBPath = writeStuckOpenCodeDB(t, cwd, start, errType, status)
	m.currentExecID = "exec_watch"
	m.state.SpinnerActive = true
	m.startOpenCodeWatch("exec_watch", "opencode", start)
}

// probe runs the watch cmd once and feeds its message back to Update.
func probe(t *testing.T, m MainModel) MainModel {
	t.Helper()
	cmd := m.checkOpenCodeWatch(time.Now())
	if cmd == nil {
		t.Fatal("probe cmd = nil")
	}
	out, _ := m.Update(cmd())
	return out.(MainModel)
}

func TestOpenCodeWatchStartsOnlyForOpencode(t *testing.T) {
	m := seedStage(t, model.StageBuilder)
	m.startOpenCodeWatch("e1", "/usr/local/bin/opencode", time.Now())
	if m.ocWatch == nil || m.ocWatch.execID != "e1" {
		t.Fatalf("ocWatch = %+v, want started for opencode", m.ocWatch)
	}
	m.startOpenCodeWatch("e2", "claude", time.Now())
	if m.ocWatch != nil {
		t.Errorf("ocWatch = %+v, want nil for claude", m.ocWatch)
	}
}

func TestOpenCodeWatchProbeIntervalAndInFlight(t *testing.T) {
	m := seedStage(t, model.StageBuilder)
	m.state.SpinnerActive = true
	start := time.Now()
	m.startOpenCodeWatch("e1", "opencode", start)
	if c := m.checkOpenCodeWatch(start.Add(14 * time.Second)); c != nil {
		t.Error("probe before 15s")
	}
	if c := m.checkOpenCodeWatch(start.Add(15 * time.Second)); c == nil {
		t.Fatal("no probe at 15s")
	}
	if !m.ocWatch.inFlight {
		t.Error("inFlight = false after probe")
	}
	if c := m.checkOpenCodeWatch(start.Add(31 * time.Second)); c != nil {
		t.Error("second probe while in flight")
	}
}

func TestOpenCodeWatchUsageNoFallbacksPauses(t *testing.T) {
	m := seedStage(t, model.StageBuilder)
	startWatchForTest(t, &m, "provider.free-limit", 429)
	m = probe(t, m)
	if m.ocWatch == nil || m.ocWatch.detected == "" {
		t.Fatalf("detected empty: %+v", m.ocWatch)
	}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: -1, Agent: "opencode"})
	m2 := out.(MainModel)
	if m2.wf.PendingDecision != "usage:builder" {
		t.Errorf("PendingDecision = %q, want usage:builder", m2.wf.PendingDecision)
	}
	if m2.wf.RetryCount != 1 {
		t.Errorf("RetryCount = %d, want 1 (unchanged)", m2.wf.RetryCount)
	}
	if m2.ocWatch != nil {
		t.Error("watch not cleared after AgentDone")
	}
}

func TestOpenCodeWatchUsageWithFallbacksSwitches(t *testing.T) {
	m, fake := seedBuilderFallback(t)
	startWatchForTest(t, &m, "provider.quota", 429)
	m = probe(t, m)
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: -1, Agent: "opencode"})
	m2 := out.(MainModel)
	e, ok := fallbackEvent(fake)
	if !ok {
		t.Fatal("no agent_fallback event")
	}
	if e.Payload["reason"] != "usage" || e.Payload["role"] != "builder" {
		t.Errorf("payload = %v", e.Payload)
	}
	if m2.wf.PendingDecision != "" {
		t.Errorf("PendingDecision = %q, want empty", m2.wf.PendingDecision)
	}
}

func TestOpenCodeWatchCapacityWithFallbacksSwitches(t *testing.T) {
	m, fake := seedBuilderFallback(t)
	startWatchForTest(t, &m, "provider.unavailable", 503)
	m = probe(t, m)
	m.Update(model.AgentDoneMsg{ExitCode: -1, Agent: "opencode"})
	if e, ok := fallbackEvent(fake); !ok || e.Payload["reason"] != "capacity" {
		t.Fatalf("fallback event = %v ok=%v, want capacity", e.Payload, ok)
	}
}

func TestOpenCodeWatchStaleResultIgnored(t *testing.T) {
	m := seedStage(t, model.StageBuilder)
	m.state.SpinnerActive = true
	m.startOpenCodeWatch("exec_now", "opencode", time.Now())
	f := &usage.SessionFailure{Kind: usage.FailureUsage, Type: "provider.quota", Status: 429, Message: "x"}
	out, _ := m.Update(model.OpenCodeWatchMsg{ExecID: "old", Failure: f})
	m = out.(MainModel)
	if m.ocWatch.detected != "" {
		t.Fatalf("stale result accepted: %q", m.ocWatch.detected)
	}
	out, _ = m.Update(model.AgentDoneMsg{ExitCode: -1, Agent: "opencode"})
	if pd := out.(MainModel).wf.PendingDecision; strings.HasPrefix(pd, "usage:") {
		t.Errorf("PendingDecision = %q, want non-usage crash path", pd)
	}
}

func TestOpenCodeWatchOverridesTimeoutAndStall(t *testing.T) {
	m := seedStage(t, model.StageBuilder)
	startWatchForTest(t, &m, "provider.free-limit", 429)
	m.stallActive = true
	m.stallStage = "builder"
	m.timedOutStage = "builder"
	m.timedOutSeconds = 600
	m = probe(t, m)
	if m.stallActive {
		t.Fatal("stall buttons still active after detection")
	}
	// Review I1: a tick racing ahead of AgentDoneMsg must not reopen the stall prompt.
	m.cfg.Timeouts.StallSeconds = 1
	m.progress.Start(time.Now().Add(-time.Hour)) // stall threshold first reached in the gap
	m.checkStall(time.Now())
	if m.stallActive {
		t.Fatal("stall prompt reopened after detection")
	}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: -1, Agent: "opencode"})
	if pd := out.(MainModel).wf.PendingDecision; pd != "usage:builder" {
		t.Errorf("PendingDecision = %q, want usage:builder", pd)
	}
}

func TestOpenCodeWatchErrorLoggedOnce(t *testing.T) {
	m := seedStage(t, model.StageBuilder)
	m.state.SpinnerActive = true
	m.startOpenCodeWatch("e1", "opencode", time.Now())
	m.ocWatch.inFlight = true
	if err := os.MkdirAll(config.LogsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		out, _ := m.Update(model.OpenCodeWatchMsg{ExecID: "e1", Err: os.ErrNotExist})
		m = out.(MainModel)
	}
	if !m.ocWatch.errLogged || m.ocWatch.inFlight || m.ocWatch.detected != "" {
		t.Errorf("watch = %+v, want errLogged, not in flight, no detection", m.ocWatch)
	}
	data, _ := os.ReadFile(filepath.Join(config.LogsDir, "dev-flow-error.log"))
	if n := strings.Count(string(data), "OPENCODE_WATCH"); n != 1 {
		t.Errorf("OPENCODE_WATCH log lines = %d, want 1", n)
	}
}

func TestResetWorkflowClearsOpenCodeWatch(t *testing.T) {
	m := seedStage(t, model.StageBuilder)
	m.startOpenCodeWatch("e1", "opencode", time.Now())
	m.resetWorkflow()
	if m.ocWatch != nil {
		t.Error("ocWatch not cleared by resetWorkflow")
	}
}

// Review I2: opencode may exit 0 on SIGTERM; a killed run must not count as a success.
func TestOpenCodeWatchKilledExitZeroStillPauses(t *testing.T) {
	m := seedStage(t, model.StageBuilder)
	startWatchForTest(t, &m, "provider.free-limit", 429)
	m = probe(t, m)
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "opencode"})
	if pd := out.(MainModel).wf.PendingDecision; pd != "usage:builder" {
		t.Errorf("PendingDecision = %q, want usage:builder", pd)
	}
}
