package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/knowledge"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
	"github.com/selfesteem/dev-flow/rag"
)

// PLAN 모드 — 모드 전환·기획서 작성·HITL 승인 후 저장/적재/커밋/완료 버튼 테스트.

const planReq = "로그인 흐름 설계"

var altP = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}, Alt: true}

func pressAltP(m MainModel) MainModel {
	out, _ := m.Update(altP)
	return out.(MainModel)
}

func readModeFile(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(config.ModeFile)
	if err != nil {
		t.Fatalf("모드 파일 읽기: %v", err)
	}
	return string(b)
}

// seedPlanStage는 PLAN 작업이 stage 단계에 있는 상태를 만든다 — 제출과 같이 TEMP 업무 폴더를
// 만들고 그 안의 PLAN_TEMP.md에 content를 기록한다.
func seedPlanStage(t *testing.T, stage model.Stage, content string) MainModel {
	t.Helper()
	m := setupPipelineTest(t)
	if err := os.MkdirAll(config.PlansDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := m.beginPlanWork(planReq)
	if m.wf.Work == nil || filepath.Base(path) != "PLAN_TEMP.md" {
		t.Fatalf("업무 폴더 생성 실패: %q", path)
	}
	writeFile(t, path, content)
	m.mode = workflow.ModePlan
	m.wf.Mode = workflow.ModePlan
	m.state.Stage, m.wf.Stage = stage, stage
	m.state.Requirement, m.wf.Requirement = planReq, planReq
	m.state.Filename, m.wf.Filename = path, path
	m.wf.StartTask(planReq)
	m.wf.GitAutoCommit = false
	if stage == model.StageHITL {
		m.layout.InputPanel.ShowHITLButtons()
	}
	return m
}

const validPlanDoc = "# 로그인 흐름 설계\n<!-- slug: login_flow_design -->\n\n## 배경\n본문"

// finalPlanPath는 validPlanDoc 승인 후 확정되는 업무 폴더의 PLAN.md 경로다.
func finalPlanPath() string {
	return filepath.Join(config.PlansDir, time.Now().Format("20060102")+"_login_flow_design", "PLAN.md")
}

// legacyFinalPlanPath는 업무 폴더 이전(Work 없는 세션)의 평면 확정 경로다.
func legacyFinalPlanPath() string {
	return filepath.Join(config.PlansDir, "PLAN_"+time.Now().Format("20060102")+"_login_flow_design.md")
}

// collectMsgs는 cmd(배치 포함)를 실행해 나온 메시지들을 모은다. 에이전트를 기동하는 cmd가
// 섞이지 않는 경로에서만 쓴다.
func collectMsgs(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range b {
			out = append(out, collectMsgs(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

func hasBuilderStart(msgs []tea.Msg) bool {
	for _, msg := range msgs {
		if p, ok := msg.(model.PhaseStartMsg); ok && p.Phase == model.StageBuilder {
			return true
		}
	}
	return false
}

func TestModeToggleSavesAndShowsTitle(t *testing.T) {
	m := setupPipelineTest(t)
	fake := &fakeEventSink{}
	m.events = fake

	m = pressAltP(m)
	if m.mode != workflow.ModePlan {
		t.Fatalf("mode = %q, want plan", m.mode)
	}
	if got := readModeFile(t); got != "plan" {
		t.Errorf("모드 파일 = %q, want plan", got)
	}
	if got := m.layout.LogPanel.Title(); !strings.HasPrefix(got, "[PLAN]") {
		t.Errorf("제목 = %q, want [PLAN] 접두", got)
	}
	if !logHas(m, "🔁 모드: PLAN (기획서만 작성)") {
		t.Error("모드 전환 로그 없음")
	}
	if !fake.has("mode_changed") {
		t.Error("mode_changed 이벤트 없음")
	}

	m = pressAltP(m)
	if m.mode != workflow.ModeBuild {
		t.Fatalf("mode = %q, want build", m.mode)
	}
	if got := readModeFile(t); got != "build" {
		t.Errorf("모드 파일 = %q, want build", got)
	}
	if got := m.layout.LogPanel.Title(); !strings.HasPrefix(got, "[BUILD]") {
		t.Errorf("제목 = %q, want [BUILD] 접두", got)
	}
	if !logHas(m, "🔁 모드: BUILD") {
		t.Error("BUILD 전환 로그 없음")
	}
}

func TestModeToggleIgnoredWhileButtonsVisible(t *testing.T) {
	m := seedPlanStage(t, model.StageHITL, validPlanDoc)
	m.mode = workflow.ModeBuild
	m = pressAltP(m)
	if m.mode != workflow.ModeBuild {
		t.Errorf("HITL에서 모드가 바뀜: %q", m.mode)
	}
	if exists(config.ModeFile) {
		t.Error("HITL에서 모드 파일이 생김")
	}

	// Idle이라도 버튼(세션 재개 등)이 떠 있으면 무시한다.
	m.state.Stage, m.wf.Stage = model.StageIdle, model.StageIdle
	m.layout.InputPanel.ShowResumeButtons()
	m = pressAltP(m)
	if m.mode != workflow.ModeBuild || exists(config.ModeFile) {
		t.Errorf("버튼 표시 중 모드 전환됨: mode=%q file=%v", m.mode, exists(config.ModeFile))
	}
}

func TestModePersistsAcrossNewMainModel(t *testing.T) {
	setupPipelineTest(t)
	if err := config.SaveMode(workflow.ModePlan); err != nil {
		t.Fatal(err)
	}
	m := NewMainModel(config.DefaultConfig(), config.SessionState{})
	if m.mode != workflow.ModePlan {
		t.Errorf("mode = %q, want plan", m.mode)
	}
	if got := m.layout.LogPanel.Title(); !strings.HasPrefix(got, "[PLAN]") {
		t.Errorf("제목 = %q, want [PLAN] 접두", got)
	}
}

func TestPlanSubmitUsesPlanDocFilename(t *testing.T) {
	m := pressAltP(setupPipelineTest(t))
	m.layout.InputPanel.SetValue(planReq)
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(MainModel)

	if filepath.Base(m.wf.Filename) != "PLAN_TEMP.md" || !agent.IsTempWorkDir(filepath.Dir(m.wf.Filename)) {
		t.Errorf("Filename = %q, want {date}_{hash}_TEMP/PLAN_TEMP.md", m.wf.Filename)
	}
	if m.wf.Mode != workflow.ModePlan {
		t.Errorf("wf.Mode = %q, want plan", m.wf.Mode)
	}
	msgs := collectMsgs(cmd)
	if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageArchitect}) {
		t.Errorf("cmd msgs = %#v, want Architect PhaseStart", msgs)
	}
}

func TestPlanDoneValidGoesToHITL(t *testing.T) {
	m := seedPlanStage(t, model.StageArchitect, "\r\n# 제목\r\n본문 줄\r\n")
	out, cmd := m.Update(model.AgentDoneMsg{Agent: "planner", ExitCode: 0})
	m = out.(MainModel)

	msgs := collectMsgs(cmd)
	if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageHITL}) {
		t.Fatalf("cmd msgs = %#v, want HITL PhaseStart", msgs)
	}
	b, err := os.ReadFile(m.wf.Filename)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "# 제목\n본문 줄" {
		t.Errorf("정규화 결과 = %q", b)
	}
	if !logHas(m, "📋 기획서: 제목") || !logHas(m, "본문 줄") {
		t.Errorf("미리보기 로그 없음: %v", m.layout.LogPanel.Content())
	}
}

func TestPlanDoneInvalidPreservesRaw(t *testing.T) {
	m := seedPlanStage(t, model.StageArchitect, "## 만")
	out, cmd := m.Update(model.AgentDoneMsg{Agent: "planner", ExitCode: 0})
	m = out.(MainModel)

	raw, err := os.ReadFile(m.wf.Filename + ".raw.txt")
	if err != nil || string(raw) != "## 만" {
		t.Fatalf("원문 보존 = %q, %v", raw, err)
	}
	msgs := collectMsgs(cmd)
	if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageArchitect}) {
		t.Errorf("cmd msgs = %#v, want Architect 재시도", msgs)
	}
	if m.wf.RetryCount != 1 {
		t.Errorf("RetryCount = %d, want 1", m.wf.RetryCount)
	}
}

func TestPlanUsageLimitPauses(t *testing.T) {
	m := seedPlanStage(t, model.StageArchitect, "Claude AI usage limit reached")
	out, cmd := m.Update(model.AgentDoneMsg{Agent: "planner", ExitCode: 0})
	m = out.(MainModel)

	if cmd != nil {
		t.Errorf("일시 정지인데 cmd 반환: %#v", collectMsgs(cmd))
	}
	if m.wf.PendingDecision != "usage:architect" {
		t.Errorf("PendingDecision = %q, want usage:architect", m.wf.PendingDecision)
	}
	if exists(m.wf.Filename + ".raw.txt") {
		t.Error("사용량 한도인데 .raw.txt가 생김")
	}
	if !logHas(m, "기획서 작성") {
		t.Errorf("로그에 단계명 '기획서 작성' 없음: %v", m.layout.LogPanel.Content())
	}
	s := waitPending(t)
	if string(s.Stage) != "architect" || s.Mode != "plan" {
		t.Errorf("세션 = stage %q mode %q, want architect/plan", s.Stage, s.Mode)
	}
}

func TestPlanApproveSavesWithoutBuilder(t *testing.T) {
	m := seedPlanStage(t, model.StageHITL, validPlanDoc)
	temp := m.wf.Filename
	fake := &fakeEventSink{}
	m.events = fake

	cmd := m.handleButtonAction(layout.ButtonApprove)
	if hasBuilderStart(collectMsgs(cmd)) {
		t.Fatal("PLAN 승인인데 Builder로 진행")
	}
	final := finalPlanPath()
	if !exists(final) {
		t.Fatalf("최종 기획서 없음: %s", final)
	}
	if exists(temp) {
		t.Error("TEMP 기획서가 남아 있음")
	}
	if res, _ := filepath.Glob(filepath.Join(config.PlansDir, "*_RESULT.json")); len(res) != 0 {
		t.Errorf("_RESULT.json이 생김: %v", res)
	}
	if !m.layout.InputPanel.ButtonsVisible() || m.layout.InputPanel.FocusedButton() != layout.ButtonPlanFinish {
		t.Error("PLAN 완료 버튼이 보이지 않음")
	}
	if m.mode != workflow.ModePlan {
		t.Errorf("mode = %q, want plan 유지", m.mode)
	}
	if m.lastPlanDoc != final {
		t.Errorf("lastPlanDoc = %q, want %q", m.lastPlanDoc, final)
	}
	if m.state.Stage != model.StageIdle || m.wf.Mode != "" || m.wf.Filename != "" {
		t.Errorf("완료 후 리셋 안 됨: stage=%v mode=%q file=%q", m.state.Stage, m.wf.Mode, m.wf.Filename)
	}
	if !fake.has("plan_doc_saved") {
		t.Error("plan_doc_saved 이벤트 없음")
	}

	// [완료] → 버튼 숨김 + 안내
	m.handleButtonAction(layout.ButtonPlanFinish)
	if m.layout.InputPanel.ButtonsVisible() {
		t.Error("[완료] 후에도 버튼이 보임")
	}
	if !logHas(m, "💬 다음 요구사항을 입력하세요.") {
		t.Error("[완료] 안내 로그 없음")
	}
}

func TestPlanApproveIngestsKnowledge(t *testing.T) {
	m, s := withStores(t, seedPlanStage(t, model.StageHITL, validPlanDoc))
	m.handleButtonAction(layout.ButtonApprove)
	es, err := s.Project.List(rag.ListFilter{Kinds: []rag.Kind{rag.KindPlan}})
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 1 {
		t.Fatalf("plan 항목 = %d, want 1", len(es))
	}
	if es[0].Title != "로그인 흐름 설계" {
		t.Errorf("Title = %q", es[0].Title)
	}
	if len(es[0].Sources) == 0 || es[0].Sources[0].Plan != time.Now().Format("20060102")+"_login_flow_design/PLAN.md" { // 업무 폴더 키
		t.Errorf("Sources = %+v", es[0].Sources)
	}
}

func TestPlanCommitOnlyDocument(t *testing.T) {
	m := seedPlanStage(t, model.StageHITL, validPlanDoc)
	m.wf.GitAutoCommit = true
	for k, v := range map[string]string{
		"GIT_AUTHOR_NAME": "test", "GIT_AUTHOR_EMAIL": "test@test",
		"GIT_COMMITTER_NAME": "test", "GIT_COMMITTER_EMAIL": "test@test",
	} {
		t.Setenv(k, v)
	}
	git := func(args ...string) string {
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("init", "-b", "main")
	writeFile(t, "x.go", "package x\n")
	git("add", "x.go")
	git("commit", "-m", "init")
	writeFile(t, "x.go", "package x // 수정\n")

	// 승인 → 커밋 검토
	msgs := collectMsgs(m.handleButtonAction(layout.ButtonApprove))
	if len(msgs) != 1 {
		t.Fatalf("승인 cmd msgs = %#v", msgs)
	}
	review, ok := msgs[0].(model.CommitReviewMsg)
	if !ok {
		t.Fatalf("msg = %#v, want CommitReviewMsg", msgs[0])
	}
	final := finalPlanPath()
	workJSON := filepath.Join(filepath.Dir(final), "work.json")
	if len(review.Changes) != 2 || review.Changes[0] != "A "+final || review.Changes[1] != "A "+workJSON {
		t.Errorf("Changes = %v", review.Changes)
	}
	out, _ := m.Update(review)
	m = out.(MainModel)
	if m.state.Stage != model.StageConfirmCommit {
		t.Fatalf("Stage = %v, want ConfirmCommit", m.state.Stage)
	}
	if !logHas(m, "⏭️ 커밋에 포함되지 않음: x.go") {
		t.Errorf("제외 경고 없음: %v", m.layout.LogPanel.Content())
	}

	// [커밋 진행]
	for _, msg := range collectMsgs(m.handleButtonAction(layout.ButtonCommit)) {
		var cmd tea.Cmd
		out, cmd = m.Update(msg)
		m = out.(MainModel)
		for _, next := range collectMsgs(cmd) {
			done, ok := next.(model.GitCommitDoneMsg)
			if !ok || !done.Success {
				t.Fatalf("커밋 결과 = %#v", next)
			}
			out, _ = m.Update(done)
			m = out.(MainModel)
		}
	}
	files := strings.Fields(git("show", "--name-only", "--format=", "HEAD"))
	if len(files) != 2 || files[0] != final || files[1] != workJSON {
		t.Errorf("HEAD 커밋 파일 = %v, want [%s %s]", files, final, workJSON)
	}
	if subj := strings.TrimSpace(git("log", "-1", "--format=%s")); subj != "docs: "+filepath.Base(filepath.Dir(final)) {
		t.Errorf("커밋 메시지 = %q", subj)
	}
	if st := git("status", "--porcelain", "x.go"); !strings.Contains(st, "x.go") {
		t.Error("x.go 수정분이 함께 커밋됨")
	}

	// Push 건너뜀 → PLAN 완료 버튼
	out, _ = m.Update(model.PushSkippedMsg{})
	m = out.(MainModel)
	if !m.layout.InputPanel.ButtonsVisible() || m.layout.InputPanel.FocusedButton() != layout.ButtonPlanFinish {
		t.Error("Push 건너뜀 후 PLAN 완료 버튼이 보이지 않음")
	}
	if m.lastPlanDoc != final {
		t.Errorf("lastPlanDoc = %q, want %q", m.lastPlanDoc, final)
	}
}

func TestPlanCommitSkipShowsPlanDone(t *testing.T) {
	m := seedPlanStage(t, model.StageConfirmCommit, validPlanDoc)
	final := m.wf.Filename
	out, _ := m.Update(model.CommitSkippedMsg{})
	m = out.(MainModel)
	if m.lastPlanDoc != final || !m.layout.InputPanel.ButtonsVisible() {
		t.Errorf("커밋 생략 후 PLAN 완료 버튼 없음: last=%q visible=%v", m.lastPlanDoc, m.layout.InputPanel.ButtonsVisible())
	}
	if m.state.Stage != model.StageIdle || m.wf.Mode != "" {
		t.Errorf("리셋 안 됨: stage=%v mode=%q", m.state.Stage, m.wf.Mode)
	}
}

// 커밋 검토 수집 실패(GitCommitDoneMsg{false})로 버튼만 복구돼도 [커밋 생략]으로 빠져나올 수 있다.
func TestPlanCommitReviewFailureCanSkip(t *testing.T) {
	m := seedPlanStage(t, model.StageHITL, validPlanDoc)
	m.wf.GitAutoCommit = true
	if cmd := m.handleButtonAction(layout.ButtonApprove); cmd == nil {
		t.Fatal("gitAutoCommit인데 커밋 검토 cmd 없음")
	}
	if m.state.Stage != model.StageConfirmCommit || m.wf.Stage != model.StageConfirmCommit {
		t.Fatalf("승인 후 Stage = %v/%v, want ConfirmCommit", m.state.Stage, m.wf.Stage)
	}
	out, _ := m.Update(model.GitCommitDoneMsg{Success: false, Error: "not a git repository"})
	m = out.(MainModel)
	if !m.layout.InputPanel.ButtonsVisible() {
		t.Fatal("실패 후 검토 버튼이 복구되지 않음")
	}
	msgs := collectMsgs(m.handleButtonAction(layout.ButtonCommitSkip))
	if len(msgs) != 1 || msgs[0] != (model.CommitSkippedMsg{}) {
		t.Fatalf("[커밋 생략] msgs = %#v, want CommitSkippedMsg", msgs)
	}
	out, _ = m.Update(msgs[0])
	m = out.(MainModel)
	if m.lastPlanDoc != finalPlanPath() || m.layout.InputPanel.FocusedButton() != layout.ButtonPlanFinish {
		t.Errorf("생략 후 PLAN 완료 버튼 없음: last=%q", m.lastPlanDoc)
	}
}

func TestBuildModeArchitectPromptUnchanged(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	addEntry(t, s.Global, rag.KindRule, "세션 규칙")
	m = submit(t, m, kReq)
	if m.wf.Mode != workflow.ModeBuild {
		t.Fatalf("wf.Mode = %q, want build", m.wf.Mode)
	}
	section := m.knowledgeSection("architect")
	if section == "" {
		t.Fatal("지식 섹션이 비어 비교가 무의미함")
	}
	if got, want := m.architectPrompt(), workflow.AppendKnowledge(workflow.ArchitectPrompt(kReq), section); got != want {
		t.Errorf("BUILD Architect 프롬프트가 바뀜:\n got %q\nwant %q", got, want)
	}
}

func TestPlannerPromptUsesPlannerKnowledge(t *testing.T) {
	m, s := withStores(t, pressAltP(setupPipelineTest(t)))
	addEntry(t, s.Global, rag.KindRule, "세션 규칙")
	m = submit(t, m, kReq)
	p := m.plannerPrompt()
	if !strings.HasPrefix(p, workflow.PlannerPrompt(kReq)) || !strings.Contains(p, "세션 규칙") {
		t.Errorf("planner 프롬프트 = %q", p)
	}
	m.wf.Knowledge.ToggleExcluded(m.wf.Knowledge.Refs[0].ID)
	if got := m.plannerPrompt(); got != workflow.PlannerPrompt(kReq) {
		t.Errorf("제외 항목이 주입됨: %q", got)
	}
	m.wf.Knowledge.ToggleExcluded(m.wf.Knowledge.Refs[0].ID)
	m.wf.Knowledge.Disabled = true
	if got := m.plannerPrompt(); got != workflow.PlannerPrompt(kReq) {
		t.Errorf("지식 끄기인데 주입됨: %q", got)
	}
}

func TestSessionResumePlanMode(t *testing.T) {
	setupPipelineTest(t)
	if err := os.MkdirAll(config.PlansDir, 0o755); err != nil {
		t.Fatal(err)
	}
	temp := agent.GeneratePlanDocFilename(planReq)
	writeFile(t, temp, validPlanDoc)
	cfg := config.DefaultConfig()
	cfg.GitAutoCommit = false
	m := NewMainModel(cfg, config.SessionState{
		Stage: "hitl", Requirement: planReq, Filename: temp, SessionID: "sess_1", Mode: "plan",
	})
	if m.wf.Mode != workflow.ModePlan {
		t.Fatalf("복구 wf.Mode = %q, want plan", m.wf.Mode)
	}
	if m.mode != workflow.ModeBuild {
		t.Fatalf("저장된 모드(m.mode) = %q, want build(파일 없음)", m.mode)
	}

	out, cmd := m.Update(model.SessionResumeMsg{})
	m = out.(MainModel)
	for _, msg := range collectMsgs(cmd) {
		out, _ = m.Update(msg)
		m = out.(MainModel)
	}
	if m.state.Stage != model.StageHITL {
		t.Fatalf("Stage = %v, want HITL", m.state.Stage)
	}
	if hasBuilderStart(collectMsgs(m.handleButtonAction(layout.ButtonApprove))) {
		t.Fatal("복구된 PLAN 세션 승인이 Builder로 진행")
	}
	// 업무 폴더 이전 세션(Work 없음)은 기존 평면 경로로 확정한다.
	if !exists(legacyFinalPlanPath()) || exists(temp) {
		t.Errorf("PLAN 저장 흐름이 아님: final=%v temp=%v", exists(legacyFinalPlanPath()), exists(temp))
	}
}

func TestSessionWithoutModeIsBuild(t *testing.T) {
	setupPipelineTest(t)
	m := NewMainModel(config.DefaultConfig(), config.SessionState{Stage: "hitl", Requirement: "r", Filename: "f.json"})
	if m.wf.Mode != workflow.ModeBuild {
		t.Errorf("mode 없는 세션 wf.Mode = %q, want build", m.wf.Mode)
	}
}

// ---- 기획서 첨부(alt+o)·이어서 구현·source_plan ----

var altO = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}, Alt: true}

func press(m MainModel, k tea.KeyMsg) MainModel {
	out, _ := m.Update(k)
	return out.(MainModel)
}

// seedPlanDocs는 확정 PLAN 기획서들을 만든다. 앞 항목일수록 오래된 파일이다.
func seedPlanDocs(t *testing.T, contents map[string]string, order []string) []string {
	t.Helper()
	if err := os.MkdirAll(config.PlansDir, 0o755); err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	var paths []string
	for i, name := range order {
		p := filepath.Join(config.PlansDir, name)
		writeFile(t, p, contents[name])
		at := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	return paths
}

func TestAltOOpensPickerInBuildOnly(t *testing.T) {
	m := setupPipelineTest(t)
	seedPlanDocs(t, map[string]string{"PLAN_20260101_a.md": "# a"}, []string{"PLAN_20260101_a.md"})
	m = press(m, altO)
	if m.picker == nil || !m.layout.PickerActive() {
		t.Fatal("BUILD에서 alt+o로 피커가 열리지 않음")
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.picker != nil || m.layout.PickerActive() {
		t.Fatal("Esc로 피커가 닫히지 않음")
	}

	m = pressAltP(m)
	m = press(m, altO)
	if m.picker != nil {
		t.Error("PLAN에서 피커가 열림")
	}
}

func TestAltOEmptyListLogs(t *testing.T) {
	m := setupPipelineTest(t)
	m = press(m, altO)
	if m.picker != nil || !logHas(m, "📂 첨부할 PLAN 기획서가 없습니다.") {
		t.Errorf("빈 목록 처리: picker=%v", m.picker)
	}
}

func TestPickerEnterAttaches(t *testing.T) {
	m := setupPipelineTest(t)
	fake := &fakeEventSink{}
	m.events = fake
	paths := seedPlanDocs(t, map[string]string{"PLAN_20260101_old.md": "# old", "PLAN_20260102_new.md": "# new"},
		[]string{"PLAN_20260101_old.md", "PLAN_20260102_new.md"})
	m = press(m, altO)
	m = press(m, tea.KeyMsg{Type: tea.KeyDown})
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.picker != nil {
		t.Fatal("Enter 후 피커가 닫히지 않음")
	}
	if m.pendingAttach == nil || m.pendingAttach.Path != paths[0] || m.pendingAttach.Content != "# old" {
		t.Fatalf("pendingAttach = %+v, want %s", m.pendingAttach, paths[0])
	}
	if !logHas(m, "📎 첨부: PLAN_20260101_old.md") || !fake.has("plan_attached") {
		t.Error("첨부 로그/이벤트 없음")
	}
	if m.state.Stage != model.StageIdle || m.layout.InputPanel.Value() != "" {
		t.Errorf("피커 Enter가 제출/입력으로 새어 나감: stage=%v value=%q", m.state.Stage, m.layout.InputPanel.Value())
	}

	// 첨부가 있으면 첫 항목 (첨부 해제)로 해제할 수 있다.
	m = press(m, altO)
	if m.pickerItems[0] != "" {
		t.Fatalf("첫 항목이 첨부 해제가 아님: %v", m.pickerItems)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.pendingAttach != nil {
		t.Error("(첨부 해제)로 해제되지 않음")
	}
}

func TestAttachRejectsOversizedPlan(t *testing.T) {
	m := setupPipelineTest(t)
	seedPlanDocs(t, map[string]string{"PLAN_20260101_big.md": strings.Repeat("a", maxAttachBytes+1)}, []string{"PLAN_20260101_big.md"})
	m = press(m, altO)
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.pendingAttach != nil {
		t.Fatal("크기 초과 기획서가 첨부됨")
	}
	if !logHas(m, "크기 초과") || !logHas(m, "100001") {
		t.Errorf("크기 초과 사유 로그 없음: %v", m.layout.LogPanel.Content())
	}
}

func TestAttachSnapshotSurvivesFileChange(t *testing.T) {
	m := setupPipelineTest(t)
	content := "# 원본 기획\n\n## 설계\n" + strings.Repeat("내용 ", 50)
	paths := seedPlanDocs(t, map[string]string{"PLAN_20260101_snap.md": content}, []string{"PLAN_20260101_snap.md"})
	if err := m.attachPlan(paths[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(paths[0]); err != nil {
		t.Fatal(err)
	}
	m = submit(t, m, "구현해줘")
	if p := m.architectPrompt(); !strings.Contains(p, content) {
		t.Errorf("Architect 프롬프트에 첨부 원문 없음: %q", p)
	}
	if m.pendingAttach != nil || m.wf.Attached == nil {
		t.Errorf("제출 후 pendingAttach=%v wf.Attached=%v", m.pendingAttach, m.wf.Attached)
	}
}

func TestEmptyRequirementWithAttachmentSubmits(t *testing.T) {
	m := setupPipelineTest(t)
	paths := seedPlanDocs(t, map[string]string{"PLAN_20260101_x.md": "# x"}, []string{"PLAN_20260101_x.md"})
	if err := m.attachPlan(paths[0]); err != nil {
		t.Fatal(err)
	}
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(MainModel)
	if want := "첨부 기획서(PLAN_20260101_x.md)를 구현하라"; m.wf.Requirement != want {
		t.Fatalf("Requirement = %q, want %q", m.wf.Requirement, want)
	}
	found := false
	for _, msg := range collectMsgs(cmd) {
		if p, ok := msg.(model.PhaseStartMsg); ok && p.Phase == model.StageArchitect {
			found = true
		}
	}
	if !found {
		t.Error("Architect PhaseStart 없음")
	}
}

func TestEmptyRequirementWithoutAttachmentIgnored(t *testing.T) {
	m := setupPipelineTest(t)
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.state.Stage != model.StageIdle || m.wf.Requirement != "" {
		t.Errorf("빈 입력이 제출됨: stage=%v", m.state.Stage)
	}
}

// planDoneButtons는 PLAN 완료 버튼이 떠 있는 Idle 상태를 만든다.
func planDoneButtons(t *testing.T) MainModel {
	t.Helper()
	m := seedPlanStage(t, model.StageHITL, validPlanDoc)
	if err := os.MkdirAll(config.PlansDir, 0o755); err != nil {
		t.Fatal(err)
	}
	m.handleButtonAction(layout.ButtonApprove)
	if m.lastPlanDoc == "" || !m.layout.InputPanel.ButtonsVisible() {
		t.Fatal("PLAN 완료 버튼 상태가 아님")
	}
	return m
}

func TestPlanBuildButtonOneShot(t *testing.T) {
	m := planDoneButtons(t)
	name := filepath.Base(m.lastPlanDoc)
	m.handleButtonAction(layout.ButtonPlanBuild)
	if !m.oneShotBuild || m.pendingAttach == nil || m.layout.InputPanel.ButtonsVisible() {
		t.Fatalf("oneShot=%v attach=%v buttons=%v", m.oneShotBuild, m.pendingAttach, m.layout.InputPanel.ButtonsVisible())
	}
	if got, want := m.layout.LogPanel.Title(), "[BUILD · 이번 작업만] 📎 첨부: "+name; !strings.HasPrefix(got, want) {
		t.Errorf("제목 = %q, want 접두 %q", got, want)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.wf.Mode != workflow.ModeBuild || m.mode != workflow.ModePlan {
		t.Fatalf("wf.Mode=%q m.mode=%q", m.wf.Mode, m.mode)
	}
	if m.oneShotBuild || m.pendingAttach != nil || m.wf.Attached == nil {
		t.Errorf("제출 후 oneShot=%v pending=%v attached=%v", m.oneShotBuild, m.pendingAttach, m.wf.Attached)
	}
	// [이어서 구현]은 방금 확정한 PLAN 업무 폴더의 1단계로 시작한다(새 업무를 만들지 않음).
	if filepath.Base(m.wf.Filename) != "stage1_TEMP.json" || m.wf.Work == nil || m.wf.Work.Dir != filepath.Dir(m.lastPlanDoc) {
		t.Errorf("PLAN 업무의 1단계 경로가 아님: %q work=%+v", m.wf.Filename, m.wf.Work)
	} else if w, err := agent.ReadWork(m.wf.Work.Dir); err != nil || w.Origin != "plan" {
		t.Errorf("work.json origin = %q err=%v, want plan", w.Origin, err)
	}
	m.abortPipeline(false)
	if got := m.layout.LogPanel.Title(); !strings.HasPrefix(got, "[PLAN]") {
		t.Errorf("중단 후 제목 = %q, want [PLAN]", got)
	}
}

func TestOneShotCancelWithAltP(t *testing.T) {
	m := planDoneButtons(t)
	if err := config.SaveMode(workflow.ModePlan); err != nil {
		t.Fatal(err)
	}
	m.handleButtonAction(layout.ButtonPlanBuild)
	m = pressAltP(m)
	if m.oneShotBuild || m.pendingAttach != nil || m.mode != workflow.ModePlan {
		t.Fatalf("oneShot=%v attach=%v mode=%q", m.oneShotBuild, m.pendingAttach, m.mode)
	}
	if got := readModeFile(t); got != "plan" {
		t.Errorf("모드 파일 = %q, want plan", got)
	}
	if !logHas(m, "↩️ 이어서 구현을 취소했습니다.") {
		t.Error("취소 로그 없음")
	}
	if got := m.layout.LogPanel.Title(); !strings.HasPrefix(got, "[PLAN]") {
		t.Errorf("제목 = %q, want [PLAN]", got)
	}
}

func TestOneShotCancelWithEsc(t *testing.T) {
	m := planDoneButtons(t)
	m.handleButtonAction(layout.ButtonPlanBuild)
	m = press(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.oneShotBuild || m.pendingAttach != nil || !logHas(m, "↩️ 이어서 구현을 취소했습니다.") {
		t.Errorf("Esc 취소 실패: oneShot=%v attach=%v", m.oneShotBuild, m.pendingAttach)
	}
}

func TestAttachedRetrievalExcludesOwnEntry(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	name := "PLAN_20260101_login_session.md"
	content := "# " + kReq + "\n\n## 설계\n" + kReq + " 본문"
	paths := seedPlanDocs(t, map[string]string{name: content}, []string{name})
	own, err := knowledge.IngestPlanDoc(s.Project, knowledge.PlanDocTask{PlanPath: paths[0], Content: content, Requirement: kReq, At: time.Now()})
	if err != nil || len(own) != 1 {
		t.Fatalf("ingest: %v %v", own, err)
	}
	other := addEntry(t, s.Global, rag.KindRule, "세션 규칙")
	// 대조: 제외 없이 검색하면 자기 항목이 걸린다.
	r, err := s.RetrieveInitial(kReq, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !refsHave(itemRefs(r.Items), own[0].ID) {
		t.Fatal("대조 검색에 자기 항목이 없어 비교가 무의미함")
	}
	if err := m.attachPlan(paths[0]); err != nil {
		t.Fatal(err)
	}
	m = submit(t, m, kReq)
	if refsHave(m.wf.Knowledge.Refs, own[0].ID) {
		t.Errorf("첨부 기획서 자신의 항목이 주입됨: %v", m.wf.Knowledge.Refs)
	}
	if !refsHave(m.wf.Knowledge.Refs, other.ID) {
		t.Errorf("다른 항목까지 빠짐: %v", m.wf.Knowledge.Refs)
	}
}

func refsHave(refs []workflow.KnowledgeRef, id string) bool {
	for _, r := range refs {
		if r.ID == id {
			return true
		}
	}
	return false
}

func TestResultHasSourcePlan(t *testing.T) {
	m, _ := verifierReady(t, filepath.Join(config.PlansDir, "AI_PLAN_20260101_abcdef0_TEMP.json"))
	m.wf.GitAutoCommit = false
	writeTestPlan(t, &m)
	src := filepath.Join(config.PlansDir, "PLAN_20260101_x.md")
	m.wf.Attached = &workflow.AttachedPlan{Path: src, Content: "# x"}
	m.state.VerifierOutput = []string{"VERIFICATION_PASSED"}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m = out.(MainModel)
	results, _ := filepath.Glob(filepath.Join(config.PlansDir, "*_RESULT.json"))
	if len(results) != 1 {
		t.Fatalf("RESULT 파일 = %v", results)
	}
	b, err := os.ReadFile(results[0])
	if err != nil {
		t.Fatal(err)
	}
	if want := `"source_plan": ".dev-flow/plans/PLAN_20260101_x.md"`; !strings.Contains(string(b), want) {
		t.Errorf("source_plan 누락: %s", b)
	}
}

func TestSessionRestoresAttachment(t *testing.T) {
	setupPipelineTest(t)
	content := "# 복원 기획\n\n## 설계\n복원 본문"
	att := &workflow.AttachedPlan{Path: filepath.Join(config.PlansDir, "PLAN_20260101_gone.md"), Content: content}
	m := NewMainModel(config.DefaultConfig(), config.SessionState{
		Stage: "hitl", Requirement: "구현", Filename: "f.json", SessionID: "sess_1", Mode: "build", AttachedPlan: att,
	})
	if m.wf.Attached == nil || m.wf.Attached.Content != content {
		t.Fatalf("wf.Attached = %+v", m.wf.Attached)
	}
	if exists(att.Path) {
		t.Fatal("원본 파일이 있으면 안 됨")
	}
	if p := m.architectPrompt(); !strings.Contains(p, content) {
		t.Errorf("복원 세션 Architect 프롬프트에 첨부 없음: %q", p)
	}
}

// [기획수정]으로 돌아와 재제출해도 같은 첨부·1회성 BUILD가 유지된다.
func TestReviseKeepsAttachment(t *testing.T) {
	m := planDoneButtons(t)
	m.handleButtonAction(layout.ButtonPlanBuild)
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	att := m.wf.Attached
	m.state.Stage, m.wf.Stage = model.StageHITL, model.StageHITL
	m.layout.InputPanel.ShowHITLButtons()
	m.handleButtonAction(layout.ButtonModify)
	if m.pendingAttach != att || !m.oneShotBuild {
		t.Fatalf("기획수정 후 pending=%v oneShot=%v", m.pendingAttach, m.oneShotBuild)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.wf.Attached != att || m.wf.Mode != workflow.ModeBuild || m.mode != workflow.ModePlan {
		t.Errorf("재제출: attached=%v wf.Mode=%q m.mode=%q", m.wf.Attached, m.wf.Mode, m.mode)
	}
}

// ---- 최종 리뷰 수정 ----

const nonASCIIPlanDoc = "# 로그인 흐름 설계\n\n## 배경\n본문"

// 커밋 검토 중 종료 → 복구(hitl)된 세션은 이미 확정된 기획서를 가리킨다. 다시 승인해도
// 리네임(비ASCII 제목은 PLAN_{date}_plan.md로 바뀌던 문제)·지식 중복 적재가 없어야 한다.
func TestResumedFinalPlanDocApproveKeepsName(t *testing.T) {
	setupPipelineTest(t)
	if err := os.MkdirAll(config.PlansDir, 0o755); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(config.PlansDir, "PLAN_20260101_ab12cd34.md")
	writeFile(t, final, nonASCIIPlanDoc)
	cfg := config.DefaultConfig()
	cfg.GitAutoCommit = false
	m, s := withStores(t, NewMainModel(cfg, config.SessionState{
		Stage: "hitl", Requirement: planReq, Filename: final, SessionID: "sess_1", Mode: "plan",
	}))
	// 첫 승인 때 적재된 항목
	if _, err := knowledge.IngestPlanDoc(s.Project, knowledge.PlanDocTask{PlanPath: final, Content: nonASCIIPlanDoc, Requirement: planReq, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	out, cmd := m.Update(model.SessionResumeMsg{})
	m = out.(MainModel)
	for _, msg := range collectMsgs(cmd) {
		out, _ = m.Update(msg)
		m = out.(MainModel)
	}
	if m.state.Stage != model.StageHITL {
		t.Fatalf("Stage = %v, want HITL", m.state.Stage)
	}
	m.handleButtonAction(layout.ButtonApprove)
	if !exists(final) {
		t.Fatalf("확정 기획서가 사라짐: %s", final)
	}
	if renamed, _ := filepath.Glob(filepath.Join(config.PlansDir, "PLAN_*_plan.md")); len(renamed) != 0 {
		t.Errorf("다시 리네임됨: %v", renamed)
	}
	if m.lastPlanDoc != final {
		t.Errorf("lastPlanDoc = %q, want %q", m.lastPlanDoc, final)
	}
	es, err := s.Project.List(rag.ListFilter{Kinds: []rag.Kind{rag.KindPlan}})
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 1 {
		t.Errorf("plan 항목 = %d, want 1(중복 적재 없음)", len(es))
	}
}

// [작업중단]은 TEMP 기획서만 지운다 — 복구된 확정 기획서는 보존한다.
func TestAbortKeepsFinalPlanDoc(t *testing.T) {
	m := seedPlanStage(t, model.StageHITL, nonASCIIPlanDoc)
	// 복구된 확정 세션: 업무 폴더와 PLAN.md가 이미 확정된 상태
	dir := filepath.Join(config.PlansDir, "20260101_ab12cd34")
	if err := os.Rename(m.wf.Work.Dir, dir); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(dir, "PLAN.md")
	if err := os.Rename(filepath.Join(dir, "PLAN_TEMP.md"), final); err != nil {
		t.Fatal(err)
	}
	m.wf.Work.Dir = dir
	m.state.Filename, m.wf.Filename = final, final
	m.handleButtonAction(layout.ButtonAbort)
	if !exists(final) {
		t.Fatal("[작업중단]이 확정 기획서를 지움")
	}

	m2 := seedPlanStage(t, model.StageHITL, nonASCIIPlanDoc)
	temp := m2.wf.Filename
	m2.handleButtonAction(layout.ButtonAbort)
	if exists(temp) {
		t.Error("[작업중단] 후 TEMP 기획서가 남음(기존 동작)")
	}
}

// PLAN: HITL 제외 토글은 [기획수정] 후 다른 요구사항으로 재제출해도 다시 검색된 항목에 유지된다.
func TestPlanReviseKeepsKnowledgeExclusion(t *testing.T) {
	m, s := withStores(t, pressAltP(setupPipelineTest(t)))
	addEntry(t, s.Global, rag.KindRule, "세션 규칙")
	m = submit(t, m, kReq)
	if len(m.wf.Knowledge.Refs) == 0 {
		t.Fatal("지식 참조 없음")
	}
	id := m.wf.Knowledge.Refs[0].ID
	m.state.Stage, m.wf.Stage = model.StageHITL, model.StageHITL
	m.layout.InputPanel.ShowPlanHITLButtons()
	m.wf.Knowledge.ToggleExcluded(id)
	m.handleButtonAction(layout.ButtonModify)

	req2 := kReq + " 보강"
	m = submit(t, m, req2)
	if m.wf.Requirement != req2 || !refsHave(m.wf.Knowledge.Refs, id) {
		t.Fatalf("재검색 안 됨: req=%q refs=%+v", m.wf.Requirement, m.wf.Knowledge.Refs)
	}
	if len(m.wf.Knowledge.Excluded) != 1 || m.wf.Knowledge.Excluded[0] != id {
		t.Errorf("Excluded = %v, want [%s]", m.wf.Knowledge.Excluded, id)
	}
	if got := m.plannerPrompt(); got != workflow.PlannerPrompt(req2) {
		t.Errorf("제외 항목이 주입됨: %q", got)
	}
}

// BUILD는 기존대로 다른 요구사항 재제출 시 제외 목록을 초기화한다.
func TestBuildReviseResetsKnowledgeExclusion(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	addEntry(t, s.Global, rag.KindRule, "세션 규칙")
	m = submit(t, m, kReq)
	id := m.wf.Knowledge.Refs[0].ID
	m.state.Stage, m.wf.Stage = model.StageHITL, model.StageHITL
	m.layout.InputPanel.ShowHITLButtons()
	m.wf.Knowledge.ToggleExcluded(id)
	m.handleButtonAction(layout.ButtonModify)
	m = submit(t, m, kReq+" 보강")
	if len(m.wf.Knowledge.Excluded) != 0 {
		t.Errorf("BUILD Excluded = %v, want 비어 있음", m.wf.Knowledge.Excluded)
	}
}

// [이어서 구현] 대기에서 (첨부 해제)를 고르면 1회성 BUILD도 취소된다.
func TestPickerDetachCancelsOneShot(t *testing.T) {
	m := planDoneButtons(t)
	m.handleButtonAction(layout.ButtonPlanBuild)
	m = press(m, altO)
	if m.picker == nil || m.pickerItems[0] != "" {
		t.Fatalf("피커/첨부 해제 항목 없음: %v", m.pickerItems)
	}
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.oneShotBuild || m.pendingAttach != nil {
		t.Fatalf("oneShot=%v attach=%v", m.oneShotBuild, m.pendingAttach)
	}
	if got := m.layout.LogPanel.Title(); !strings.HasPrefix(got, "[PLAN]") {
		t.Errorf("제목 = %q, want [PLAN]", got)
	}
}

// [이어서 구현] 첨부가 실패(크기 초과)하면 PLAN 완료 버튼과 상태를 그대로 둔다.
func TestPlanBuildAttachFailureKeepsButtons(t *testing.T) {
	m := planDoneButtons(t)
	writeFile(t, m.lastPlanDoc, strings.Repeat("a", maxAttachBytes+1))
	m.handleButtonAction(layout.ButtonPlanBuild)
	if !m.layout.InputPanel.ButtonsVisible() || m.layout.InputPanel.FocusedButton() != layout.ButtonPlanFinish {
		t.Fatal("첨부 실패 후 PLAN 완료 버튼이 사라짐")
	}
	if m.oneShotBuild || m.pendingAttach != nil {
		t.Errorf("상태가 바뀜: oneShot=%v attach=%v", m.oneShotBuild, m.pendingAttach)
	}
	if !logHas(m, "크기 초과") {
		t.Error("첨부 실패 사유 로그 없음")
	}
}

// PLAN HITL 진입 시 승인 버튼 라벨은 [승인], BUILD는 [실행/승인].
func TestPlanHITLShowsApproveLabel(t *testing.T) {
	m := seedPlanStage(t, model.StageArchitect, validPlanDoc)
	out, _ := m.Update(model.PhaseStartMsg{Phase: model.StageHITL})
	m = out.(MainModel)
	v := m.layout.InputPanel.View()
	if !strings.Contains(v, "승인") || strings.Contains(v, "실행/승인") {
		t.Errorf("PLAN HITL 버튼 렌더 = %q", v)
	}
	m.wf.Mode = workflow.ModeBuild
	out, _ = m.Update(model.PhaseStartMsg{Phase: model.StageHITL})
	m = out.(MainModel)
	if !strings.Contains(m.layout.InputPanel.View(), "실행/승인") {
		t.Error("BUILD HITL 라벨이 바뀜")
	}
}
