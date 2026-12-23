package main

import (
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/model"
)

func countExactLog(m MainModel, line string) int {
	n := 0
	for _, l := range m.layout.LogPanel.Content() {
		if l == line {
			n++
		}
	}
	return n
}

// Progress lines are for the screen only: words in a command or a file must
// not pass a verification or look like a usage limit.
func TestProgressLinesStayOutOfDecisions(t *testing.T) {
	m := seedStage(t, model.StageVerifier)
	m.progress.Start(time.Now())
	for _, l := range []string{"  💻 grep VERIFICATION_PASSED", "  💻 echo usage limit reached", `{"passed": true}`} {
		out, _ := m.Update(model.AgentOutputMsg{Agent: "verifier", Line: l, Progress: true})
		m = out.(MainModel)
		if countExactLog(m, l) != 1 {
			t.Errorf("%q not on screen", l)
		}
	}
	if len(m.state.VerifierOutput) != 0 || len(m.runTail) != 0 {
		t.Errorf("progress reached the answer: verifier=%q tail=%q", m.state.VerifierOutput, m.runTail)
	}
	if m.progress.LastOutputAt.IsZero() {
		t.Error("progress lines must count as output")
	}
}

// An answer already on screen is not printed twice but is still judged.
func TestShownAnswerIsJudgedNotReprinted(t *testing.T) {
	m := seedStage(t, model.StageVerifier)
	for _, msg := range []model.AgentOutputMsg{
		{Agent: "verifier", Line: usageMsg, Progress: true},
		{Agent: "verifier", Line: usageMsg, Shown: true},
	} {
		out, _ := m.Update(msg)
		m = out.(MainModel)
	}
	if n := countExactLog(m, usageMsg); n != 1 {
		t.Errorf("line printed %d times", n)
	}
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "verifier"})
	if cmd != nil {
		t.Error("a usage limit must pause, not start a phase")
	}
	assertUsagePaused(t, out.(MainModel), nil, "verifier")
}

// While Claude is thinking or writing a long answer, events arrive without a
// visible line: that is not a stall, but the screen still says how long it has
// been quiet.
func TestActivityPreventsStallButKeepsHeartbeat(t *testing.T) {
	m, _ := seedStallTest(t)
	m.cfg.Timeouts.StallSeconds = 60

	out, _ := m.Update(model.AgentActivityMsg{Agent: "opencode"})
	m = out.(MainModel)
	out, _ = m.Update(model.SpinnerTickMsg{})
	m = out.(MainModel)
	if m.stallActive {
		t.Error("stall reported while events are arriving")
	}
	if !strings.Contains(strings.Join(m.layout.LogPanel.Content(), "\n"), "⏳ 진행 중") {
		t.Error("heartbeat line missing")
	}

	m.progress.LastActivityAt = time.Now().Add(-2 * time.Minute)
	out, _ = m.Update(model.SpinnerTickMsg{})
	if !out.(MainModel).stallActive {
		t.Error("stall not reported after events stopped")
	}
}
