package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/knowledge"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
	"github.com/selfesteem/dev-flow/rag"
)

// TestMain은 NewMainModel이 실제 ~/.config의 공통 지식 DB를 열지 않도록
// 전역 설정 홈을 임시 디렉터리로 돌린다.
// repoDir은 테스트 시작 시점의 패키지(저장소) 디렉터리다 — 상대 경로 리소스 참조용.
var repoDir string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "devflow-xdg-")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_CONFIG_HOME", dir)
	// 프로젝트 지식 DB(.dev-flow/knowledge.db)가 저장소에 생기지 않도록 임시 작업 디렉터리에서 실행
	wd, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	repoDir = wd
	if err := os.Chdir(dir); err != nil {
		panic(err)
	}
	code := m.Run()
	os.Chdir(wd)
	os.RemoveAll(dir)
	os.Exit(code)
}

const kReq = "로그인 세션 만료 처리"

// withStores는 임시 DB 저장소를 모델에 주입한다(MinScore 0).
func withStores(t *testing.T, m MainModel) (MainModel, *knowledge.Stores) {
	t.Helper()
	cfg := config.DefaultConfig().RAG
	cfg.MinScore = 0
	s, warns := knowledge.OpenStores(cfg, filepath.Join(t.TempDir(), "p.db"), filepath.Join(t.TempDir(), "g.db"))
	if len(warns) != 0 {
		t.Fatalf("open: %v", warns)
	}
	t.Cleanup(s.Close)
	m.knowledge = s
	return m, s
}

func addEntry(t *testing.T, st *rag.Store, k rag.Kind, title string) rag.Entry {
	t.Helper()
	e, _, err := st.Add(rag.Entry{Kind: k, Status: rag.StatusApproved, Title: title, Body: kReq + " 본문 " + title})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func logHas(m MainModel, sub string) bool {
	for _, l := range m.layout.LogPanel.Content() {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

func submit(t *testing.T, m MainModel, req string) MainModel {
	t.Helper()
	m.layout.InputPanel.SetValue(req)
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return out.(MainModel)
}

func removeProjectDB(t *testing.T) {
	t.Helper()
	for _, suf := range []string{"", "-wal", "-shm"} {
		if err := os.RemoveAll(knowledge.ProjectDBPath() + suf); err != nil {
			t.Fatal(err)
		}
	}
}

func TestArchitectPromptIncludesKnowledge(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	addEntry(t, s.Global, rag.KindRule, "세션 규칙")
	fake := &fakeEventSink{}
	m.events = fake

	m = submit(t, m, kReq)

	p := m.architectPrompt()
	if !strings.Contains(p, "[참고: 과거 지식") {
		t.Fatalf("지식 섹션 없음: %q", p)
	}
	if !strings.Contains(p, "세션 규칙") {
		t.Errorf("항목 본문 누락: %q", p)
	}
	if len(m.wf.Knowledge.Refs) != 1 {
		t.Fatalf("Refs = %d, want 1", len(m.wf.Knowledge.Refs))
	}
	st := m.wf.Knowledge.Refs[0].Stages
	if !hasStage(st, "architect") || !hasStage(st, "builder") {
		t.Errorf("Stages = %v", st)
	}
	if !logHas(m, "📚 과거 지식 1건 참조 (프로젝트 0, 공통 1, keyword)") || !logHas(m, "   - 세션 규칙") {
		t.Errorf("주입 로그 누락: %v", m.layout.LogPanel.Content())
	}
	if !fake.has(events.EventKnowledgeInjected) {
		t.Error("knowledge_injected 이벤트 누락")
	}
}

func TestNoKnowledgeKeepsPrompt(t *testing.T) {
	m, _ := withStores(t, setupPipelineTest(t))
	m = submit(t, m, kReq)
	if got, want := m.architectPrompt(), workflow.ArchitectPrompt(m.wf.Requirement); got != want {
		t.Errorf("prompt 달라짐: %q", got)
	}
	if got, want := m.verifierPrompt(), workflow.VerifierPrompt(m.state.Filename); got != want {
		t.Error("verifier prompt 달라짐")
	}
	if logHas(m, "📚") {
		t.Error("0건인데 지식 로그 출력")
	}
}

func TestBuilderUsesSavedSetAfterResume(t *testing.T) {
	base := setupPipelineTest(t)
	m, s := withStores(t, base)
	saved := addEntry(t, s.Global, rag.KindRule, "저장된 규칙")
	other := addEntry(t, s.Project, rag.KindPlan, "저장된 기획")
	state := config.SessionState{
		Requirement: kReq, Filename: "plans/x_TEMP.json", SessionID: "s1", Stage: "builder",
		Knowledge: &workflow.KnowledgeState{Refs: []workflow.KnowledgeRef{
			{ID: saved.ID, Scope: "global", Kind: "rule", Title: "저장된 규칙", Stages: []string{"architect", "builder"}},
			{ID: other.ID, Scope: "project", Kind: "plan", Title: "저장된 기획", Stages: []string{"architect", "builder"}},
		}},
	}
	m2 := NewMainModel(config.DefaultConfig(), state)
	m2.knowledge = m.knowledge
	// 복구 후 새로 매치되는 승인 항목이 생겨도 재검색하지 않는다.
	addEntry(t, s.Global, rag.KindRule, "새로 생긴 규칙")

	out, _ := m2.Update(model.SessionResumeMsg{})
	m2 = out.(MainModel)

	if len(m2.wf.Knowledge.Refs) != 2 || m2.wf.Knowledge.Refs[0].ID != saved.ID || m2.wf.Knowledge.Refs[1].ID != other.ID {
		t.Fatalf("Refs 변경됨: %+v", m2.wf.Knowledge.Refs)
	}
	p := m2.builderPrompt()
	if !strings.Contains(p, "저장된 규칙") || !strings.Contains(p, "저장된 기획") {
		t.Errorf("저장 집합 누락: %q", p)
	}
	if strings.Contains(p, "새로 생긴 규칙") {
		t.Error("재검색이 일어남")
	}
}

func TestModifyRequirementResetsKnowledge(t *testing.T) {
	m, s := withStores(t, seedHITLWithPlan(t, "AI_PLAN_20261111_abc1234_TEMP.json"))
	old := addEntry(t, s.Global, rag.KindRule, "이전 규칙")
	m.wf.Knowledge = workflow.KnowledgeState{
		Refs:     []workflow.KnowledgeRef{{ID: old.ID, Scope: "global", Kind: "rule", Title: "이전 규칙", Stages: []string{"architect", "builder"}}},
		Excluded: []string{old.ID},
	}
	m.knowledgeReq = "이전 요구"
	newE := addEntry(t, s.Project, rag.KindPlan, "신규 기획")

	m = modifyAndResubmit(t, m, kReq)

	if len(m.wf.Knowledge.Excluded) != 0 {
		t.Errorf("Excluded 미초기화: %v", m.wf.Knowledge.Excluded)
	}
	ids := map[string]bool{}
	for _, r := range m.wf.Knowledge.Refs {
		ids[r.ID] = true
	}
	if !ids[newE.ID] || !ids[old.ID] {
		t.Errorf("재검색 결과 없음: %+v", m.wf.Knowledge.Refs)
	}
}

func TestSameRequirementResubmitKeepsSet(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	first := addEntry(t, s.Global, rag.KindRule, "첫 규칙")
	m = submit(t, m, kReq)
	m.wf.Knowledge.ToggleExcluded(first.ID)
	addEntry(t, s.Global, rag.KindRule, "나중 규칙")
	m.state.Stage, m.wf.Stage = model.StageIdle, model.StageIdle

	m = submit(t, m, kReq)

	if len(m.wf.Knowledge.Refs) != 1 || len(m.wf.Knowledge.Excluded) != 1 {
		t.Errorf("같은 요구사항인데 재검색/초기화됨: %+v", m.wf.Knowledge)
	}
}

func TestRAGDisabled(t *testing.T) {
	setupPipelineTest(t) // cwd 격리
	removeProjectDB(t)   // setupPipelineTest의 모델이 연 DB 제거
	cfg := config.DefaultConfig()
	cfg.RAG.Enabled = false
	m := NewMainModel(cfg, config.SessionState{})
	if m.knowledge != nil {
		t.Fatal("rag.enabled=false인데 저장소를 열었음")
	}
	if _, err := os.Stat(knowledge.ProjectDBPath()); err == nil {
		t.Error("DB 파일이 생성됨")
	}
	m = submit(t, m, kReq)
	if m.architectPrompt() != workflow.ArchitectPrompt(m.wf.Requirement) {
		t.Error("프롬프트 원형이 아님")
	}
}

func TestKnowledgeOffOnce(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	addEntry(t, s.Global, rag.KindRule, "세션 규칙")

	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}, Alt: true})
	m = out.(MainModel)
	if !m.knowledgeOffOnce || !logHas(m, "📚 이번 작업 지식 참조: 끔") {
		t.Fatalf("끄기 토글 실패: off=%v", m.knowledgeOffOnce)
	}
	m = submit(t, m, kReq)
	if !m.wf.Knowledge.Disabled || len(m.wf.Knowledge.Refs) != 0 {
		t.Errorf("Disabled/Refs: %+v", m.wf.Knowledge)
	}
	if m.architectPrompt() != workflow.ArchitectPrompt(m.wf.Requirement) {
		t.Error("끈 작업인데 프롬프트에 지식 포함")
	}
	if m.layout.InputPanel.Value() != "" {
		t.Error("alt+k가 입력창에 글자를 남김")
	}

	// 작업 종료(리셋) 후 다시 켜짐
	m.resetWorkflow()
	if m.knowledgeOffOnce || m.wf.Knowledge.Disabled {
		t.Error("리셋 후에도 꺼져 있음")
	}
}

func TestKnowledgeToggleBackOn(t *testing.T) {
	m, _ := withStores(t, setupPipelineTest(t))
	key := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}, Alt: true}
	out, _ := m.Update(key)
	out, _ = out.(MainModel).Update(key)
	m = out.(MainModel)
	if m.knowledgeOffOnce || !logHas(m, "📚 이번 작업 지식 참조: 켬") {
		t.Error("다시 켜기 실패")
	}
}

func TestStoreOpenFailureWarns(t *testing.T) {
	setupPipelineTest(t)
	removeProjectDB(t)
	if err := os.MkdirAll(knowledge.ProjectDBPath(), 0o755); err != nil { // 파일 대신 디렉터리
		t.Fatal(err)
	}
	m := NewMainModel(config.DefaultConfig(), config.SessionState{})
	if !logHas(m, "⚠️ 지식 저장소") {
		t.Fatalf("경고 없음: %v", m.layout.LogPanel.Content())
	}
	m = submit(t, m, kReq) // 파이프라인은 진행
	if m.state.Stage != model.StageArchitect && m.wf.Stage != model.StageArchitect {
		t.Errorf("Stage = %v", m.state.Stage)
	}
	if m.architectPrompt() != workflow.ArchitectPrompt(m.wf.Requirement) {
		t.Error("프롬프트 원형이 아님")
	}
}

func TestRetrievalErrorWarnsAndContinues(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	s.Project.Close() // 이후 검색은 오류
	m = submit(t, m, kReq)
	if !logHas(m, "⚠️ 지식 검색 실패 — 이번 단계는 참조 없이 진행:") {
		t.Errorf("경고 없음: %v", m.layout.LogPanel.Content())
	}
	if len(m.wf.Knowledge.Refs) != 0 || m.state.Filename == "" {
		t.Error("파이프라인이 막힘")
	}
}

func TestVerifierRetryAddsRetryKnowledge(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	m.wf.Requirement, m.state.Requirement = kReq, kReq
	m.wf.Filename, m.state.Filename = "plans/AI_PLAN_T_TEMP.json", "plans/AI_PLAN_T_TEMP.json"
	fix := addEntry(t, s.Global, rag.KindBuildFix, "만료 해결")
	m.state.Stage, m.wf.Stage = model.StageVerifier, model.StageVerifier
	m.wf.StartTask(kReq)
	m.wf.BeginStep(workflow.StepVerifier)
	m.state.VerifierOutput = []string{`{"passed": false, "issues": ["세션 만료 처리 누락"], "fix_requests": ["만료 처리 추가"], "evidence": ""}`}

	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m = out.(MainModel)
	if cmd == nil {
		t.Fatal("cmd 없음")
	}
	var found *workflow.KnowledgeRef
	for i, r := range m.wf.Knowledge.Refs {
		if r.ID == fix.ID {
			found = &m.wf.Knowledge.Refs[i]
		}
	}
	if found == nil || !hasStage(found.Stages, "builder") {
		t.Fatalf("재시도 지식 미추가: %+v", m.wf.Knowledge.Refs)
	}
	if !strings.Contains(m.builderPrompt(), "만료 해결") {
		t.Error("builder 프롬프트에 재시도 지식 없음")
	}
	if strings.Contains(m.verifierPrompt(), "만료 해결") {
		t.Error("verifier에 build_fix가 주입됨")
	}
}

func TestSessionSnapshotIncludesKnowledge(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	addEntry(t, s.Global, rag.KindRule, "세션 규칙")
	m = submit(t, m, kReq)
	waitSessionSaves()
	st, found, err := config.LoadState()
	if err != nil || !found || st.Knowledge == nil || len(st.Knowledge.Refs) != 1 {
		t.Fatalf("저장된 Knowledge 없음: found=%v err=%v st=%+v", found, err, st.Knowledge)
	}
}

// hitlWithRefs는 HITL 대기 모델에 참조 2건(둘 다 builder/verifier 대상)을 심는다.
func hitlWithRefs(t *testing.T) (MainModel, [2]string) {
	t.Helper()
	m, s := withStores(t, seedHITLWithPlan(t, "AI_PLAN_20261111_abc1234_TEMP.json"))
	a := addEntry(t, s.Global, rag.KindRule, "규칙가나다")
	b := addEntry(t, s.Project, rag.KindPlan, "기획라마바")
	m.wf.Knowledge = workflow.KnowledgeState{Refs: []workflow.KnowledgeRef{
		{ID: a.ID, Scope: "global", Kind: "rule", Title: "규칙가나다", Stages: []string{"architect", "builder", "verifier"}},
		{ID: b.ID, Scope: "project", Kind: "plan", Title: "기획라마바", Stages: []string{"architect", "builder", "verifier"}},
	}}
	return m, [2]string{a.ID, b.ID}
}

func pressDigit(m MainModel, r rune) MainModel {
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	return out.(MainModel)
}

func TestHITLShowsKnowledgeList(t *testing.T) {
	m, _ := hitlWithRefs(t)
	out, _ := m.Update(model.PhaseStartMsg{Phase: model.StageHITL})
	m = out.(MainModel)
	for _, want := range []string{"📚 이번 작업에 참조할 과거 지식", "[1] ✓", "[2] ✓", "규칙가나다", "기획라마바"} {
		if !logHas(m, want) {
			t.Errorf("로그에 %q 없음", want)
		}
	}
}

func TestHITLNoListWhenNoRefs(t *testing.T) {
	m := seedHITLWithPlan(t, "AI_PLAN_20261111_abc1234_TEMP.json")
	out, _ := m.Update(model.PhaseStartMsg{Phase: model.StageHITL})
	if logHas(out.(MainModel), "📚") {
		t.Error("Refs 없는데 목록 출력")
	}
}

func TestHITLDigitTogglesExclusion(t *testing.T) {
	m, ids := hitlWithRefs(t)
	focus := m.layout.InputPanel.GetFocusedButtonKind()
	m = pressDigit(m, '1')
	if len(m.wf.Knowledge.Excluded) != 1 || m.wf.Knowledge.Excluded[0] != ids[0] {
		t.Fatalf("Excluded=%v", m.wf.Knowledge.Excluded)
	}
	if !logHas(m, "[1] ✗") {
		t.Error("재출력에 ✗ 없음")
	}
	if m.layout.InputPanel.GetFocusedButtonKind() != focus || m.state.Stage != model.StageHITL {
		t.Error("버튼 포커스/단계 변경됨")
	}
	m = pressDigit(m, '1')
	if len(m.wf.Knowledge.Excluded) != 0 {
		t.Fatalf("해제 안 됨: %v", m.wf.Knowledge.Excluded)
	}
	n := len(m.layout.LogPanel.Content())
	m = pressDigit(m, '9')
	m = pressDigit(m, '3')
	if len(m.wf.Knowledge.Excluded) != 0 || len(m.layout.LogPanel.Content()) != n {
		t.Error("범위 밖 숫자가 처리됨")
	}
}

func TestDigitIgnoredOutsideHITL(t *testing.T) {
	m, _ := hitlWithRefs(t)
	m.state.Stage, m.wf.Stage = model.StageIdle, model.StageIdle
	m.layout.InputPanel.HideButtons()
	m = pressDigit(m, '1')
	if len(m.wf.Knowledge.Excluded) != 0 {
		t.Error("HITL 밖에서 토글됨")
	}
}

func TestExcludedNotInBuilderPrompt(t *testing.T) {
	m, _ := hitlWithRefs(t)
	m = pressDigit(m, '1')
	if p := m.builderPrompt(); strings.Contains(p, "규칙가나다") || !strings.Contains(p, "기획라마바") {
		t.Errorf("builder 프롬프트: %q", p)
	}
	if p := m.verifierPrompt(); strings.Contains(p, "규칙가나다") {
		t.Errorf("verifier 프롬프트에 제외 항목: %q", p)
	}
	if len(m.wf.Knowledge.Refs) != 2 {
		t.Error("architect 기록(Refs)이 변경됨")
	}
}

func TestExclusionPersistsInSession(t *testing.T) {
	m, ids := hitlWithRefs(t)
	m = pressDigit(m, '2')
	waitSessionSaves()
	st, found, err := config.LoadState()
	if err != nil || !found || st.Knowledge == nil || len(st.Knowledge.Excluded) != 1 || st.Knowledge.Excluded[0] != ids[1] {
		t.Fatalf("저장 안 됨: found=%v err=%v k=%+v", found, err, st.Knowledge)
	}
}

const failJSON = `{"passed": false, "issues": ["세션 만료 처리 누락"], "fix_requests": ["만료 처리 추가"], "evidence": ""}`

// verifierReady는 Verifier 단계 직전 상태의 모델을 만든다.
func verifierReady(t *testing.T, plan string) (MainModel, *knowledge.Stores) {
	t.Helper()
	m, s := withStores(t, setupPipelineTest(t))
	m.wf.Requirement, m.state.Requirement = kReq, kReq
	m.wf.BaseRequirement = kReq
	m.wf.Filename, m.state.Filename = plan, plan
	m.state.Stage, m.wf.Stage = model.StageVerifier, model.StageVerifier
	m.wf.StartTask(kReq)
	m.wf.BeginStep(workflow.StepVerifier)
	return m, s
}

func TestVerifierFailIncrementsSuspectOnce(t *testing.T) {
	m, s := verifierReady(t, "plans/AI_PLAN_T_TEMP.json")
	g := addEntry(t, s.Global, rag.KindBuildFix, "만료 해결")
	other := addEntry(t, s.Global, rag.KindRule, "아키텍트 전용")
	m.wf.Knowledge.AddRefs([]workflow.KnowledgeRef{
		{ID: g.ID, Scope: "global", Kind: "build_fix", Title: g.Title, Stages: []string{"builder", "verifier"}},
		{ID: other.ID, Scope: "global", Kind: "rule", Title: other.Title, Stages: []string{"architect"}},
	})
	for i := 0; i < 2; i++ {
		m.state.VerifierOutput = []string{failJSON}
		m.wf.BeginStep(workflow.StepVerifier)
		out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
		m = out.(MainModel)
	}
	got, _, _ := s.Global.Get(g.ID)
	if got.SuspectCount != 1 {
		t.Errorf("SuspectCount = %d, want 1", got.SuspectCount)
	}
	if o, _, _ := s.Global.Get(other.ID); o.SuspectCount != 0 {
		t.Errorf("architect-only 항목 suspect = %d", o.SuspectCount)
	}
	if n := len(m.wf.Knowledge.Failures); n != 2 {
		t.Errorf("Failures = %d, want 2", n)
	}
	if len(m.wf.Knowledge.SuspectMarked) != 1 {
		t.Errorf("SuspectMarked = %v", m.wf.Knowledge.SuspectMarked)
	}
}

func TestVerifierBudgetExhaustedRecordsFailure(t *testing.T) {
	m, s := verifierReady(t, "plans/AI_PLAN_T_TEMP.json")
	g := addEntry(t, s.Global, rag.KindBuildFix, "만료 해결")
	m.wf.Knowledge.AddRefs([]workflow.KnowledgeRef{{ID: g.ID, Scope: "global", Kind: "build_fix", Title: g.Title, Stages: []string{"builder"}}})
	m.wf.RetryCount = 3
	m.state.VerifierOutput = []string{failJSON}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m = out.(MainModel)
	if m.wf.PendingDecision == "" {
		t.Fatal("pending decision 없음")
	}
	if got, _, _ := s.Global.Get(g.ID); got.SuspectCount != 1 || len(m.wf.Knowledge.Failures) != 1 {
		t.Errorf("suspect=%d failures=%d", got.SuspectCount, len(m.wf.Knowledge.Failures))
	}
	if n, _ := s.Project.Count(rag.ListFilter{}); n != 0 {
		t.Errorf("중단 대기에서 적재됨: %d", n)
	}
}

func TestPassIngestsProject(t *testing.T) {
	m, s := verifierReady(t, filepath.Join(config.PlansDir, "AI_PLAN_20260101_abcdef0_TEMP.json"))
	m.wf.GitAutoCommit = false
	if err := os.MkdirAll(config.PlansDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.wf.Filename, []byte(`{"title":"세션 만료 처리","summary":"요약","slug":"session_expiry","tasks":[{"title":"작업1"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m.state.VerifierOutput = []string{"VERIFICATION_PASSED"}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m = out.(MainModel)
	es, err := s.Project.List(rag.ListFilter{})
	if err != nil || len(es) != 2 {
		t.Fatalf("entries = %d err=%v", len(es), err)
	}
	if !logHas(m, "📚 프로젝트 지식 저장 2건") {
		t.Errorf("로그 누락: %v", m.layout.LogPanel.Content())
	}
	if !strings.HasPrefix(es[0].Sources[0].Plan, "AI_PLAN_") || strings.Contains(es[0].Sources[0].Plan, "TEMP") {
		t.Errorf("source plan = %q", es[0].Sources[0].Plan)
	}
}

// R1: 이번 작업 참조 끄기는 주입만 끈다 — 완료 작업은 그대로 프로젝트 저장소에 적재된다.
func TestPassWithKnowledgeDisabledStillIngests(t *testing.T) {
	m, s := verifierReady(t, filepath.Join(config.PlansDir, "AI_PLAN_20260101_abcdef0_TEMP.json"))
	m.wf.GitAutoCommit = false
	m.wf.Knowledge.Disabled = true
	os.MkdirAll(config.PlansDir, 0o755)
	os.WriteFile(m.wf.Filename, []byte(`{"title":"t","tasks":["a"]}`), 0o644)
	m.state.VerifierOutput = []string{"VERIFICATION_PASSED"}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m = out.(MainModel)
	if n, _ := s.Project.Count(rag.ListFilter{}); n != 2 || !logHas(m, "📚 프로젝트 지식 저장 2건") {
		t.Errorf("참조 끈 작업도 적재되어야 함: %d", n)
	}
}

func TestAbortDoesNotIngest(t *testing.T) {
	m, s := verifierReady(t, "plans/AI_PLAN_T_TEMP.json")
	m.wf.RetryCount = 3
	m.state.VerifierOutput = []string{failJSON}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m = out.(MainModel)
	m.handleButtonAction(layout.ButtonAbort)
	if n, _ := s.Project.Count(rag.ListFilter{}); n != 0 {
		t.Errorf("중단 후 적재됨: %d", n)
	}
}

// ---- Task 8: Curator ----

const passJSON = `{"passed": true, "issues": [], "fix_requests": [], "evidence": "ok"}`
const curatorJSON = `{"candidates":[{"kind":"rule","title":"세션 만료 규칙","body":"만료 시 토큰 폐기","tags":["go"],"evidence":"e"}],"project_fix":{"title":"만료 수정","body":"증상 → 원인 → 해결"}}`

func writeTestPlan(t *testing.T, m *MainModel) {
	t.Helper()
	if err := os.MkdirAll(config.PlansDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.wf.Filename, []byte(`{"title":"세션 만료 처리","summary":"요약","slug":"session_expiry","tasks":[{"title":"작업1"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func curatorCfg(out string) config.AgentConfig {
	return config.AgentConfig{Cmd: "printf", Args: []string{"%s", out}}
}

func passAfterRetry(t *testing.T, gitCommit bool) (MainModel, *knowledge.Stores, tea.Cmd) {
	t.Helper()
	m, s := verifierReady(t, filepath.Join(config.PlansDir, "AI_PLAN_20260101_abcdef0_TEMP.json"))
	m.wf.GitAutoCommit = gitCommit
	writeTestPlan(t, &m)
	m.cfg.Agents = map[string]config.AgentConfig{"curator": curatorCfg(curatorJSON)}
	m.state.VerifierOutput = []string{failJSON}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m = out.(MainModel)
	m.wf.BeginStep(workflow.StepVerifier)
	m.state.VerifierOutput = []string{passJSON}
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	return out.(MainModel), s, cmd
}

// runCuratorFrom은 (Batch일 수 있는) Cmd 에서 CuratorDoneMsg 를 만드는 Cmd 를 실행해 결과를 돌려준다.
func runCuratorFrom(t *testing.T, cmd tea.Cmd) (CuratorDoneMsg, bool) {
	t.Helper()
	if cmd == nil {
		return CuratorDoneMsg{}, false
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, c := range b {
			if c == nil {
				continue
			}
			if r, ok := c().(CuratorDoneMsg); ok {
				return r, true
			}
		}
		return CuratorDoneMsg{}, false
	}
	r, ok := msg.(CuratorDoneMsg)
	return r, ok
}

func TestCuratorRunsInBackground(t *testing.T) {
	for _, commit := range []bool{true, false} {
		m, s, cmd := passAfterRetry(t, commit)
		if commit && m.state.Stage != model.StageConfirmCommit {
			t.Errorf("Stage = %v, want ConfirmCommit", m.state.Stage)
		}
		done, ok := runCuratorFrom(t, cmd)
		if !ok {
			t.Fatalf("commit=%v: Curator Cmd 없음", commit)
		}
		if done.Err != nil || done.LogPath == "" || done.Input.Attempts != 2 || len(done.Input.Failures) != 1 {
			t.Fatalf("done = %+v", done)
		}
		if _, err := os.Stat(done.LogPath); err != nil {
			t.Errorf("원문 로그 없음: %v", err)
		}
		if _, err := os.Stat(filepath.Join(config.LogsDir, "curator", strings.TrimSuffix(filepath.Base(m.wf.Filename), ".json")+".input.json")); commit && err != nil {
			t.Errorf("입력 파일 없음: %v", err)
		}
		stage := m.state.Stage
		out, _ := m.Update(done)
		m = out.(MainModel)
		if m.state.Stage != stage || m.wf.PendingDecision != "" {
			t.Errorf("상태 변화")
		}
		if !logHas(m, "📚 지식 후보 1건 추가 — dev-flow knowledge review 로 검토") {
			t.Errorf("로그 누락: %v", m.layout.LogPanel.Content())
		}
		pend, _ := s.Global.List(rag.ListFilter{Statuses: []rag.Status{rag.StatusPending}})
		if len(pend) != 1 || pend[0].Sources[0].ExecLog != done.LogPath || pend[0].Sources[0].Project == "" {
			t.Errorf("global pending = %+v", pend)
		}
		fixes, _ := s.Project.List(rag.ListFilter{Kinds: []rag.Kind{rag.KindFailureFix}})
		if len(fixes) != 1 || fixes[0].Title != "만료 수정" {
			t.Errorf("project failure_fix = %+v", fixes)
		}
	}
}

func TestCuratorFailureContinues(t *testing.T) {
	m, s, _ := passAfterRetry(t, false)
	// resetWorkflow 후이므로 입력은 메시지에 실려 온다.
	in := knowledge.CuratorInput{Requirement: kReq, PlanPath: filepath.Join(config.PlansDir, "AI_PLAN_x.json"), Attempts: 2, Failures: []string{"깨짐 피드백"}, Project: "/p"}
	stage := m.state.Stage
	out, _ := m.Update(CuratorDoneMsg{Err: errors.New("boom"), Input: in})
	m = out.(MainModel)
	want := "⚠️ Curator 실패 — 후보 생략 (재추출: dev-flow knowledge extract " + in.PlanPath + ")"
	if !logHas(m, want) || logHas(m, "사용량 한도") {
		t.Errorf("경고 누락: %v", m.layout.LogPanel.Content())
	}
	if m.state.Stage != stage {
		t.Error("Stage 변화")
	}
	fixes, _ := s.Project.List(rag.ListFilter{Kinds: []rag.Kind{rag.KindFailureFix}})
	found := false
	for _, f := range fixes {
		if strings.Contains(f.Body, "깨짐 피드백") {
			found = true
		}
	}
	if !found {
		t.Errorf("대체 failure_fix 없음: %+v", fixes)
	}
}

func TestCuratorFailureNoFailuresSkipsFallback(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	in := knowledge.CuratorInput{PlanPath: "plans/x.json", Attempts: 2}
	out, _ := m.Update(CuratorDoneMsg{Err: errors.New("boom"), Input: in})
	_ = out
	if n, _ := s.Project.Count(rag.ListFilter{}); n != 0 {
		t.Errorf("빈 Failures 인데 적재됨: %d", n)
	}
}

func TestCuratorNullProjectFixFallsBack(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	in := knowledge.CuratorInput{Requirement: kReq, PlanPath: "plans/x.json", Attempts: 2, Failures: []string{"실패본문"}}
	out, _ := m.Update(CuratorDoneMsg{Output: `{"candidates":[],"project_fix":null}`, Input: in})
	m = out.(MainModel)
	if logHas(m, "Curator 실패") {
		t.Error("실패 경고가 나오면 안 됨")
	}
	if n, _ := s.Project.Count(rag.ListFilter{Kinds: []rag.Kind{rag.KindFailureFix}}); n != 1 {
		t.Errorf("대체 failure_fix = %d", n)
	}
}

func TestCuratorUsageLimitNoPause(t *testing.T) {
	m, _ := withStores(t, setupPipelineTest(t))
	in := knowledge.CuratorInput{PlanPath: "plans/x.json", Attempts: 2}
	out, _ := m.Update(CuratorDoneMsg{Output: "You've hit your usage limit", ExitCode: 1, Input: in})
	m = out.(MainModel)
	if !logHas(m, "(사용량 한도)") {
		t.Errorf("한도 표기 누락: %v", m.layout.LogPanel.Content())
	}
	if m.wf.PendingDecision != "" {
		t.Errorf("PendingDecision = %q", m.wf.PendingDecision)
	}
}

func TestCleanPassSkipsCurator(t *testing.T) {
	m, _ := verifierReady(t, filepath.Join(config.PlansDir, "AI_PLAN_20260101_abcdef0_TEMP.json"))
	m.wf.GitAutoCommit = false
	writeTestPlan(t, &m)
	m.cfg.Agents = map[string]config.AgentConfig{"curator": curatorCfg(curatorJSON)}
	m.state.VerifierOutput = []string{passJSON}
	_, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	if _, ok := runCuratorFrom(t, cmd); ok {
		t.Error("깨끗한 통과인데 Curator 실행")
	}
}

// R1: 참조를 끈 작업도 Curator 는 실행된다.
func TestCuratorRunsWhenKnowledgeDisabled(t *testing.T) {
	m, _ := verifierReady(t, filepath.Join(config.PlansDir, "AI_PLAN_20260101_abcdef0_TEMP.json"))
	m.wf.GitAutoCommit = false
	m.wf.Knowledge.Disabled = true
	writeTestPlan(t, &m)
	m.cfg.Agents = map[string]config.AgentConfig{"curator": curatorCfg(curatorJSON)}
	m.wf.RetryCount = 1
	m.state.RetryCount = 1
	m.state.VerifierOutput = []string{passJSON}
	_, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	if _, ok := runCuratorFrom(t, cmd); !ok {
		t.Error("참조를 끈 작업도 Curator 가 실행되어야 함")
	}
}

func TestCuratorFailureEmitsEvent(t *testing.T) {
	cases := []struct {
		name   string
		msg    CuratorDoneMsg
		reason string
	}{
		{"error", CuratorDoneMsg{Err: errors.New("boom")}, "error"},
		{"exit", CuratorDoneMsg{ExitCode: 2, Output: "x"}, "exit_code"},
		{"parse", CuratorDoneMsg{Output: "죄송합니다"}, "parse"},
		{"usage", CuratorDoneMsg{Output: "usage limit reached", ExitCode: 1}, "usage_limit"},
	}
	for _, c := range cases {
		m, _ := withStores(t, setupPipelineTest(t))
		fake := &fakeEventSink{}
		m.events = fake
		m.wf.StartTask("다른 작업") // 현재 작업이 있어도 TaskID 는 비어야 한다
		c.msg.Input = knowledge.CuratorInput{PlanPath: "plans/AI_PLAN_20260101_x.json", Attempts: 1}
		c.msg.LogPath = ".dev-flow/logs/executions/curator_1.log"
		m.Update(c.msg)
		var got *events.Event
		for i := range fake.evs {
			if fake.evs[i].Type == events.EventKnowledgeCuratorFailed {
				got = &fake.evs[i]
			}
		}
		if got == nil {
			t.Fatalf("%s: 이벤트 없음", c.name)
		}
		if got.TaskID != "" {
			t.Errorf("%s: TaskID = %q, want empty", c.name, got.TaskID)
		}
		p := got.Payload
		if p["plan"] != "AI_PLAN_20260101_x.json" || p["reason"] != c.reason || p["log_path"] != c.msg.LogPath {
			t.Errorf("%s: payload = %v", c.name, p)
		}
	}
}

func TestIdleTitleShowsPendingCount(t *testing.T) {
	t.Chdir(t.TempDir())
	m := NewMainModel(config.DefaultConfig(), config.SessionState{})
	m, s := withStores(t, m)
	if got := m.idleTitle(); got != "💬 대기 중..." {
		t.Fatalf("empty title = %q", got)
	}
	for i, st := range []rag.Status{rag.StatusPending, rag.StatusPending, rag.StatusDeferred, rag.StatusApproved, rag.StatusRejected} {
		if _, _, err := s.Global.Add(rag.Entry{Kind: rag.KindRule, Status: st, Title: fmt.Sprintf("규칙 %d", i), Body: "본문"}); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := m.idleTitle(), "💬 대기 중... · 📚 검토 대기 3건"; got != want {
		t.Fatalf("title = %q, want %q", got, want)
	}
	m.knowledge = nil
	if got := m.idleTitle(); got != "💬 대기 중..." {
		t.Errorf("nil store title = %q", got)
	}
}

func TestAbortPipelineUsesIdleTitle(t *testing.T) {
	t.Chdir(t.TempDir())
	m := NewMainModel(config.DefaultConfig(), config.SessionState{})
	m, s := withStores(t, m)
	if _, _, err := s.Global.Add(rag.Entry{Kind: rag.KindRule, Status: rag.StatusPending, Title: "t", Body: "b"}); err != nil {
		t.Fatal(err)
	}
	m.abortPipeline(true)
	if got := m.layout.LogPanel.Title(); !strings.Contains(got, "검토 대기 1건") {
		t.Errorf("log title = %q", got)
	}
}

// C1: 첫 실행 위자드가 저장하는 로컬 설정은 RAG 를 0 값으로 덮어쓰지 않는다 —
// 위자드 필드만 바꾸고 나머지(RAG·에이전트)는 현재(기본+전역 병합) 설정을 그대로 쓴다.
func TestWizardKeepsRAGConfig(t *testing.T) {
	m := setupPipelineTest(t)
	m.cfg.RAG.MinScore = 0.42 // 전역에서 바뀐 값이라고 가정
	m.state.Stage = model.StageConfigWizard
	m.state.WizardStep = model.WizardStepConfirm
	m.state.WizardAnswers = map[string]string{"maxRetries": "5", "gitAutoCommit": "false"}
	m.layout.InputPanel.Clear()
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("no cmd")
	}
	var done model.WizardDoneMsg
	found := false
	var walk func(tea.Msg)
	walk = func(msg tea.Msg) {
		switch v := msg.(type) {
		case model.WizardDoneMsg:
			done, found = v, true
		case tea.BatchMsg:
			for _, c := range v {
				if c != nil {
					walk(c())
				}
			}
		}
	}
	walk(cmd())
	if !found {
		t.Fatal("WizardDoneMsg not produced")
	}
	cfg := done.Config.(config.Config)
	if cfg.MaxRetries != 5 || cfg.GitAutoCommit {
		t.Fatalf("wizard fields: %+v", cfg)
	}
	want := m.cfg.RAG
	if cfg.RAG != want {
		t.Fatalf("RAG overwritten: %+v want %+v", cfg.RAG, want)
	}
	// 저장·재로드해도 RAG 가 켜져 있고 수치가 유지된다.
	if err := config.WriteLocalConfig(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.RAG.Enabled || loaded.RAG.MinScore != 0.42 || loaded.RAG.MaxChars != 4000 || loaded.RAG.Embedding.TimeoutMs != 3000 {
		t.Fatalf("reloaded RAG: %+v", loaded.RAG)
	}
}

// downEmb는 항상 실패하는 임베더다(호출 수를 센다).
type downEmb struct{ calls *int }

func (d downEmb) Model() string { return "down" }
func (d downEmb) Embed(context.Context, []string) ([][]float32, error) {
	*d.calls++
	return nil, errors.New("connection refused")
}

func countLog(m MainModel, sub string) int {
	n := 0
	for _, l := range m.layout.LogPanel.Content() {
		if strings.Contains(l, sub) {
			n++
		}
	}
	return n
}

// I2: 임베딩 장애는 작업당 한 번만 시도·경고하고(이벤트 1건) 이후 검색·적재는 키워드로 진행한다.
// 작업이 끝나면(resetWorkflow) 차단기가 닫혀 다음 작업에서 다시 시도한다.
func TestEmbeddingOutageBreakerPerTask(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	addEntry(t, s.Global, rag.KindRule, "세션 규칙")
	calls := 0
	s.Embedder = downEmb{calls: &calls}
	fake := &fakeEventSink{}
	m.events = fake
	m = submit(t, m, kReq)
	if calls != 1 || countLog(m, "임베딩 서버 응답 없음") != 1 || len(m.wf.Knowledge.Refs) == 0 {
		t.Fatalf("initial: calls=%d warn=%d refs=%d", calls, countLog(m, "임베딩 서버 응답 없음"), len(m.wf.Knowledge.Refs))
	}
	// 같은 작업의 재시도 검색 — 임베더 호출·경고 없음
	m.prepareKnowledgeRetry(agent.Verdict{Issues: []string{"세션 만료 누락"}})
	if calls != 1 || countLog(m, "임베딩 서버 응답 없음") != 1 {
		t.Fatalf("retry: calls=%d warn=%d", calls, countLog(m, "임베딩 서버 응답 없음"))
	}
	n := 0
	for _, e := range fake.evs {
		if e.Type == events.EventKnowledgeEmbeddingFallback {
			n++
			if e.Payload["stage"] != "architect" || !strings.Contains(e.Payload["error"], "connection refused") {
				t.Errorf("payload = %v", e.Payload)
			}
		}
	}
	if n != 1 {
		t.Fatalf("fallback events = %d", n)
	}
	m.resetWorkflow()
	if s.EmbeddingDown() {
		t.Fatal("breaker must reset at task end")
	}
}

// M3: knowledge_injected 이벤트에 ids 와 같은 순서의 scores(소수 3자리)를 싣는다.
func TestKnowledgeInjectedEventHasScores(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	a := addEntry(t, s.Project, rag.KindPlan, "세션 기획")
	fake := &fakeEventSink{}
	m.events = fake
	m = submit(t, m, kReq)
	var got *events.Event
	for i := range fake.evs {
		if fake.evs[i].Type == events.EventKnowledgeInjected {
			got = &fake.evs[i]
		}
	}
	if got == nil {
		t.Fatal("이벤트 없음")
	}
	ids := strings.Split(got.Payload["ids"], ",")
	scores := strings.Split(got.Payload["scores"], ",")
	if len(ids) != len(scores) || ids[0] != a.ID {
		t.Fatalf("payload = %v", got.Payload)
	}
	for i, sc := range scores {
		want := fmt.Sprintf("%.3f", m.wf.Knowledge.Refs[i].Score)
		if sc != want {
			t.Errorf("score[%d] = %s want %s", i, sc, want)
		}
	}
}

// M2: 10번째 이후 항목은 영문 키(a, b, …)로 토글한다.
func TestHITLLetterKeysToggleBeyondNine(t *testing.T) {
	m, ids := hitlWithRefs(t)
	for i := 0; i < 11; i++ {
		m.wf.Knowledge.Refs = append(m.wf.Knowledge.Refs, workflow.KnowledgeRef{ID: fmt.Sprint("x", i), Scope: "project", Kind: "plan", Title: fmt.Sprint("T", i), Stages: []string{"builder"}})
	}
	_ = ids
	m = pressDigit(m, 'c') // 12번째 항목 (Refs[11])
	if len(m.wf.Knowledge.Excluded) != 1 || m.wf.Knowledge.Excluded[0] != m.wf.Knowledge.Refs[11].ID {
		t.Fatalf("Excluded=%v", m.wf.Knowledge.Excluded)
	}
	if !logHas(m, "[c] ✗") || !logHas(m, "숫자·영문 키로") {
		t.Errorf("목록 표시: %v", m.layout.LogPanel.Content())
	}
	m = pressDigit(m, 'z') // 범위 밖
	if len(m.wf.Knowledge.Excluded) != 1 {
		t.Fatal("범위 밖 영문 키가 처리됨")
	}
}

// M1: 예산 소진 후 [다시 시도]로 Builder 에 재진입할 때도 같은 질의(요구사항+이슈)로 재시도 지식을 더한다.
func TestExtendedRetryAddsRetryKnowledge(t *testing.T) {
	m, s := verifierReady(t, "plans/AI_PLAN_T_TEMP.json")
	fix := addEntry(t, s.Global, rag.KindBuildFix, "만료 해결")
	m.wf.RetryCount, m.state.RetryCount = 3, 3
	m.state.VerifierOutput = []string{failJSON}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m = out.(MainModel)
	if m.wf.PendingDecision != "retry:builder" {
		t.Fatalf("pending = %q", m.wf.PendingDecision)
	}
	for _, r := range m.wf.Knowledge.Refs {
		if r.ID == fix.ID {
			t.Fatal("선택 전에 재시도 지식이 추가됨")
		}
	}
	cmd := m.handleButtonAction(layout.ButtonRetry)
	if cmd == nil {
		t.Fatal("재시도 cmd 없음")
	}
	found := false
	for _, r := range m.wf.Knowledge.Refs {
		if r.ID == fix.ID && hasStage(r.Stages, "builder") {
			found = true
		}
	}
	if !found {
		t.Fatalf("연장 재시도 지식 미추가: %+v", m.wf.Knowledge.Refs)
	}
}

// M4: Curator 가 만든 프로젝트 failure_fix 도 임베딩된다.
func TestCuratorProjectFixEmbedded(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	s.Embedder = okEmb{}
	in := knowledge.CuratorInput{Requirement: kReq, PlanPath: "plans/AI_PLAN_x.json", Attempts: 2, Failures: []string{"f"}}
	out, _ := m.Update(CuratorDoneMsg{Output: `{"candidates":[],"project_fix":{"title":"만료 수정","body":"만료 시 재로그인"}}`, Input: in})
	_ = out
	fixes, _ := s.Project.List(rag.ListFilter{Kinds: []rag.Kind{rag.KindFailureFix}})
	if len(fixes) != 1 {
		t.Fatalf("fixes = %d", len(fixes))
	}
	vecs, _ := s.Project.Embeddings("ok")
	if _, ok := vecs[fixes[0].ID]; !ok {
		t.Fatal("Curator project_fix 미임베딩")
	}
}

type okEmb struct{}

func (okEmb) Model() string { return "ok" }
func (okEmb) Embed(_ context.Context, in []string) ([][]float32, error) {
	out := make([][]float32, len(in))
	for i := range in {
		out[i] = []float32{1, 0}
	}
	return out, nil
}

// M5: 앱 종료(ctrl+c) 시 실행 중인 Curator 의 context 를 취소한다.
func TestQuitCancelsCurator(t *testing.T) {
	m, _, cmd := passAfterRetry(t, true)
	if len(m.curatorCancels) != 1 {
		t.Fatalf("curator cancel not tracked: %d", len(m.curatorCancels))
	}
	_ = cmd // Curator Cmd 는 실행하지 않는다
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m = out.(MainModel)
	if len(m.curatorCancels) != 0 {
		t.Fatal("quit must cancel and clear curators")
	}
	// 완료 메시지는 추적을 지운다
	m2, _, _ := passAfterRetry(t, true)
	plan := ""
	for p := range m2.curatorCancels {
		plan = p
	}
	out, _ = m2.Update(CuratorDoneMsg{Err: errors.New("x"), Input: knowledge.CuratorInput{PlanPath: plan}})
	if len(out.(MainModel).curatorCancels) != 0 {
		t.Fatal("done must clear tracked cancel")
	}
}
