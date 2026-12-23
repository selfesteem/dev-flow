package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/knowledge"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
	"github.com/selfesteem/dev-flow/rag"
)

func ruleReady(t *testing.T) (MainModel, *knowledge.Stores, rag.Entry) {
	t.Helper()
	m, s := verifierReady(t, filepath.Join(config.PlansDir, "AI_PLAN_20260101_abcdef0_TEMP.json"))
	m.wf.GitAutoCommit = false
	writeTestPlan(t, &m)
	return m, s, addRule(t, &m, s, "사용 규칙", "builder", "verifier")
}

func addRule(t *testing.T, m *MainModel, s *knowledge.Stores, title string, stages ...string) rag.Entry {
	t.Helper()
	e := addEntry(t, s.Global, rag.KindRule, title)
	m.wf.Knowledge.AddRefs([]workflow.KnowledgeRef{{ID: e.ID, Scope: "global", Kind: "rule", Title: title, Score: 1, Stages: stages}})
	return e
}

func verify(t *testing.T, m MainModel, output string) MainModel {
	t.Helper()
	m.state.Stage, m.wf.Stage = model.StageVerifier, model.StageVerifier
	m.wf.BeginStep(workflow.StepVerifier)
	m.state.VerifierOutput = []string{output}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	return out.(MainModel)
}

func wantOutcome(t *testing.T, s *knowledge.Stores, e rag.Entry, used, passed, clean int) {
	t.Helper()
	all, err := s.Global.VerificationStats()
	if err != nil {
		t.Fatal(err)
	}
	if st := all[e.ID]; st.Used != used || st.Passed != passed || st.Clean != clean {
		t.Errorf("%s = %+v, want used %d passed %d clean %d", e.Title, st, used, passed, clean)
	}
}

func TestRuleOutcomeFirstPass(t *testing.T) {
	for _, commit := range []bool{false, true} {
		m, s, e := ruleReady(t)
		m.wf.GitAutoCommit = commit
		verify(t, m, passJSON)
		wantOutcome(t, s, e, 1, 1, 1)
		if g, _, _ := s.Global.Get(e.ID); g.SuspectCount != 0 {
			t.Errorf("commit=%v suspect = %d", commit, g.SuspectCount)
		}
	}
}

func TestRuleOutcomeRetriesCountOnce(t *testing.T) {
	m, s, e := ruleReady(t)
	m = verify(t, m, failJSON)
	m = verify(t, m, failJSON)
	wantOutcome(t, s, e, 1, 0, 0)
	late := addRule(t, &m, s, "재시도 때 합류", "builder")
	verify(t, m, passJSON)
	wantOutcome(t, s, e, 1, 1, 0)
	wantOutcome(t, s, late, 1, 1, 1)
	if g, _, _ := s.Global.Get(e.ID); g.SuspectCount != 1 {
		t.Errorf("suspect = %d, want 1", g.SuspectCount)
	}
}

func TestRuleOutcomeSkipsUnusedRules(t *testing.T) {
	m, s, e := ruleReady(t)
	excluded := addRule(t, &m, s, "승인 화면에서 뺀 규칙", "builder", "verifier")
	m.wf.Knowledge.ToggleExcluded(excluded.ID)
	planOnly := addRule(t, &m, s, "기획에만 쓰인 규칙", "architect")
	capped := addEntry(t, s.Global, rag.KindRule, "글자 수 상한에 걸린 규칙")
	capped.Body = strings.Repeat("가", m.knowledge.Cfg.MaxChars)
	if err := s.Global.Update(capped); err != nil {
		t.Fatal(err)
	}
	m.wf.Knowledge.AddRefs([]workflow.KnowledgeRef{{ID: capped.ID, Scope: "global", Kind: "rule", Title: capped.Title, Score: 0.1, Stages: []string{"builder", "verifier"}}})
	verify(t, m, passJSON)
	wantOutcome(t, s, e, 1, 1, 1)
	for _, r := range []rag.Entry{excluded, planOnly, capped} {
		wantOutcome(t, s, r, 0, 0, 0)
	}
}

func TestRuleOutcomeNoResultNotCounted(t *testing.T) {
	t.Run("usage limit", func(t *testing.T) {
		m, s, e := ruleReady(t)
		m.runTail = []string{"Claude usage limit reached. Your limit will reset at 3pm"}
		m = verify(t, m, "Claude usage limit reached. Your limit will reset at 3pm")
		if kind, _ := workflow.ParsePendingDecision(m.wf.PendingDecision); kind != workflow.PendingUsageLimit {
			t.Fatalf("not paused on the usage limit: %q", m.wf.PendingDecision)
		}
		wantOutcome(t, s, e, 0, 0, 0)
		m.wf.PendingDecision = ""
		m.runTail = nil
		verify(t, m, passJSON) // the same task continues after the limit resets
		wantOutcome(t, s, e, 1, 1, 1)
	})
	t.Run("builder taken over after its limit", func(t *testing.T) {
		stubLookPath(t, true)
		m, s, e := ruleReady(t)
		m.state.Stage, m.wf.Stage = model.StageBuilder, model.StageBuilder
		m = pauseBuilder(t, m)
		wantOutcome(t, s, e, 0, 0, 0)
		if m.handleButtonAction(layout.ButtonTakeover) == nil {
			t.Fatal("takeover did not restart the Builder")
		}
		verify(t, m, passJSON)
		wantOutcome(t, s, e, 1, 1, 1)
	})
	t.Run("cancelled", func(t *testing.T) {
		m, s, e := ruleReady(t)
		m.handleButtonAction(layout.ButtonAbort)
		wantOutcome(t, s, e, 0, 0, 0)
	})
}

func TestRuleOutcomeAbandonedAfterFailure(t *testing.T) {
	m, s, e := ruleReady(t)
	m.wf.RetryCount = m.wf.MaxRetries
	m = verify(t, m, failJSON)
	if m.wf.PendingDecision == "" {
		t.Fatal("no pending decision")
	}
	m.handleButtonAction(layout.ButtonAbort)
	wantOutcome(t, s, e, 1, 0, 0)
}

// A session resumed after the pass verifies the same task again.
func TestRuleOutcomeResumedSessionCountsOnce(t *testing.T) {
	m, s, e := ruleReady(t)
	m.wf.GitAutoCommit = true
	m = verify(t, m, passJSON)
	if len(m.wf.Tasks) != 1 {
		t.Fatalf("tasks = %d", len(m.wf.Tasks))
	}
	tasks, refs := m.wf.Tasks, m.wf.Knowledge
	m2, _ := withStores(t, setupPipelineTest(t))
	m2.knowledge = s
	m2.wf.Tasks, m2.wf.Knowledge = tasks, refs
	m2.wf.GitAutoCommit = true
	m2.wf.Filename = m.wf.Filename
	verify(t, m2, passJSON)
	wantOutcome(t, s, e, 1, 1, 1)
}
