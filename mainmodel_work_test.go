package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/git"
	"github.com/selfesteem/dev-flow/internal/knowledge"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/session"
	"github.com/selfesteem/dev-flow/internal/workflow"
	"github.com/selfesteem/dev-flow/rag"
)

// 업무 폴더(문서 29) — BUILD 제출 시 TEMP 폴더 생성, 1단계 확정 리네임,
// 단계 완료 기록, 중단·세션 폐기 정리.

const workPlanTwoStages = `{"title":"T","slug":"t_slug","summary":"S","tasks":[{"id":"T1"}],"next_stages":["둘째"]}`
const workPlanOneStage = `{"title":"T","slug":"t_slug","summary":"S","tasks":[{"id":"T1"}]}`

var tempStage1Re = regexp.MustCompile(`^\d{8}_[0-9a-f]{7}_TEMP$`)

// submitBuild는 BUILD Idle에서 요구사항을 제출한다.
func submitBuild(t *testing.T, m MainModel, req string) MainModel {
	t.Helper()
	m.layout.InputPanel.SetValue(req)
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return out.(MainModel)
}

// passVerifier는 현재 기획서 파일에 content를 쓰고 Verifier 통과를 주입한다.
func passVerifier(t *testing.T, m MainModel, content string) MainModel {
	t.Helper()
	writeFile(t, m.wf.Filename, content)
	m.state.Stage, m.wf.Stage = model.StageVerifier, model.StageVerifier
	m.wf.GitAutoCommit = true // 커밋 검토 경로 — 세션이 지워지지 않는다
	m.wf.BeginStep(workflow.StepVerifier)
	m.state.VerifierOutput = []string{passJSON}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	return out.(MainModel)
}

// seedLaterStage는 1단계가 끝난 확정 업무 폴더와 2단계 진행 상태를 만든다.
func seedLaterStage(t *testing.T, stage2Plan string) (MainModel, string) {
	t.Helper()
	m := setupPipelineTest(t)
	dir := filepath.Join(config.PlansDir, "20261211_t_slug")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	w := workflow.Work{Version: 1, ID: "20261211_t_slug", Title: "T", Origin: "build", Requirement: "원래 요구", Status: workflow.WorkActive,
		Stages: []workflow.WorkStage{
			{Index: 1, Title: "T", Status: workflow.StageDone, Plan: "stage1.json", Result: "stage1_RESULT.json"},
			{Index: 2, Title: "둘째", Status: workflow.StagePending},
		}}
	if err := agent.WriteWork(dir, w); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "stage1.json"), workPlanTwoStages)
	stage2 := agent.StagePlanPath(dir, 2)
	writeFile(t, stage2, stage2Plan)
	req := workflow.StageRequirement(w, w.Stages[1])
	m.wf.Mode = workflow.ModeBuild
	m.wf.Work = &workflow.WorkRef{Dir: dir, Stage: 2, StageRequirement: req}
	m.wf.Requirement, m.state.Requirement = req, req
	m.wf.Filename, m.state.Filename = stage2, stage2
	m.wf.StartTask(req)
	return m, dir
}

func TestWorkSubmitCreatesTempDir(t *testing.T) {
	m := setupPipelineTest(t)
	fake := &fakeEventSink{}
	m.events = fake
	m = submitBuild(t, m, "새 기능 구현")

	dir := filepath.Dir(m.wf.Filename)
	if filepath.Dir(dir) != config.PlansDir || !tempStage1Re.MatchString(filepath.Base(dir)) || filepath.Base(m.wf.Filename) != "stage1_TEMP.json" {
		t.Fatalf("Filename = %q, want {PlansDir}/{date}_{hash}_TEMP/stage1_TEMP.json", m.wf.Filename)
	}
	if m.wf.Work == nil || m.wf.Work.Dir != dir || m.wf.Work.Stage != 1 {
		t.Fatalf("wf.Work = %+v", m.wf.Work)
	}
	w, err := agent.ReadWork(dir)
	if err != nil {
		t.Fatalf("work.json: %v", err)
	}
	if w.Status != workflow.WorkActive || w.Origin != "build" || len(w.Stages) != 0 || w.Requirement != "새 기능 구현" {
		t.Errorf("work.json = %+v", w)
	}
	if !fake.has(events.EventWorkCreated) {
		t.Errorf("work_created 미발행: %v", fake.evs)
	}
}

func TestWorkFinalizeRenamesDirAndUpdatesSession(t *testing.T) {
	m := setupPipelineTest(t)
	m = submitBuild(t, m, "두 단계 업무")
	tempDir := m.wf.Work.Dir
	m = passVerifier(t, m, workPlanTwoStages)

	dir := filepath.Join(config.PlansDir, time.Now().Format("20060102")+"_t_slug")
	if exists(tempDir) {
		t.Errorf("TEMP 폴더가 남아 있음: %s", tempDir)
	}
	for _, f := range []string{"stage1.json", "stage1_RESULT.json", "work.json"} {
		if !exists(filepath.Join(dir, f)) {
			t.Errorf("%s 없음", f)
		}
	}
	if m.wf.Work == nil || m.wf.Work.Dir != dir || m.wf.Filename != filepath.Join(dir, "stage1.json") {
		t.Fatalf("Work=%+v Filename=%q", m.wf.Work, m.wf.Filename)
	}
	w, err := agent.ReadWork(dir)
	if err != nil {
		t.Fatal(err)
	}
	if w.Status != workflow.WorkActive || len(w.Stages) != 2 ||
		w.Stages[0].Status != workflow.StageDone || w.Stages[0].Title != "T" || w.Stages[0].Plan != "stage1.json" || w.Stages[0].Result != "stage1_RESULT.json" ||
		w.Stages[1].Status != workflow.StagePending || w.Stages[1].Title != "둘째" {
		t.Errorf("work.json = %+v", w)
	}
	if w.Title != "T" || w.ID != filepath.Base(dir) {
		t.Errorf("Title=%q ID=%q", w.Title, w.ID)
	}
	res, _ := os.ReadFile(filepath.Join(dir, "stage1_RESULT.json"))
	if !strings.Contains(string(res), `"stage": "1/2"`) {
		t.Errorf("결과 파일에 stage 1/2 없음: %s", res)
	}
	if msg := m.defaultCommitMessage(); !strings.Contains(msg, "[1/2]") {
		t.Errorf("커밋 기본 메시지에 [1/2] 없음: %q", msg)
	}

	waitSessionSaves()
	s, found, err := session.NewJSONFileRepository("").Load()
	if err != nil || !found {
		t.Fatalf("세션 로드 실패 found=%v err=%v", found, err)
	}
	if s.Filename != filepath.Join(dir, "stage1.json") || s.Work == nil || s.Work.Dir != dir {
		t.Errorf("저장된 세션 Filename=%q Work=%+v", s.Filename, s.Work)
	}
}

func TestWorkSingleStageDone(t *testing.T) {
	m := setupPipelineTest(t)
	fake := &fakeEventSink{}
	m.events = fake
	m = submitBuild(t, m, "한 단계 업무")
	m = passVerifier(t, m, workPlanOneStage)

	w, err := agent.ReadWork(m.wf.Work.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if w.Status != workflow.WorkDone || len(w.Stages) != 1 {
		t.Errorf("work.json = %+v", w)
	}
	if !fake.has(events.EventWorkStageCompleted) || !fake.has(events.EventWorkCompleted) {
		t.Errorf("이벤트 누락: %v", fake.evs)
	}
	if msg := m.defaultCommitMessage(); strings.Contains(msg, "[1/1]") {
		t.Errorf("단계 1개 업무인데 [1/1]: %q", msg)
	}
}

func TestWorkLaterStageIgnoresNextStages(t *testing.T) {
	m, dir := seedLaterStage(t, "")
	m = passVerifier(t, m, `{"title":"둘째 기획","summary":"s","tasks":[{"id":"T1"}],"next_stages":["셋째"]}`)

	w, err := agent.ReadWork(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Stages) != 2 || w.Stages[1].Status != workflow.StageDone || w.Status != workflow.WorkDone {
		t.Errorf("work.json = %+v", w)
	}
	if !exists(filepath.Join(dir, "stage2.json")) || !exists(filepath.Join(dir, "stage2_RESULT.json")) {
		t.Error("stage2.json / stage2_RESULT.json 없음")
	}
	if !logHas(m, "ℹ️ 이번 단계 기획서의 next_stages는 업무 단계 목록에 반영하지 않습니다") {
		t.Errorf("ℹ️ 로그 없음: %v", m.layout.LogPanel.Content())
	}
	if msg := m.defaultCommitMessage(); !strings.Contains(msg, "[2/2]") {
		t.Errorf("커밋 기본 메시지에 [2/2] 없음: %q", msg)
	}
}

func TestWorkAbortStage1RemovesTempDir(t *testing.T) {
	m := setupPipelineTest(t)
	m = submitBuild(t, m, "중단할 업무")
	dir := m.wf.Work.Dir
	writeFile(t, m.wf.Filename, workPlanOneStage)
	m.state.Stage, m.wf.Stage = model.StageHITL, model.StageHITL
	m.layout.InputPanel.ShowHITLButtons()
	m.handleButtonAction(layout.ButtonAbort)

	if exists(dir) {
		t.Errorf("1단계 중단 후 TEMP 폴더가 남아 있음: %s", dir)
	}
	if m.wf.Work != nil {
		t.Errorf("중단 후 wf.Work = %+v", m.wf.Work)
	}
}

func TestWorkAbortStage2KeepsWork(t *testing.T) {
	m, dir := seedLaterStage(t, workPlanOneStage)
	stage2 := m.wf.Filename
	m.state.Stage, m.wf.Stage = model.StageHITL, model.StageHITL
	m.layout.InputPanel.ShowHITLButtons()
	m.handleButtonAction(layout.ButtonAbort)

	if exists(stage2) {
		t.Error("stage2_TEMP.json이 남아 있음")
	}
	if !exists(filepath.Join(dir, "work.json")) || !exists(filepath.Join(dir, "stage1.json")) {
		t.Error("work.json/stage1.json이 지워짐")
	}
	w, err := agent.ReadWork(dir)
	if err != nil {
		t.Fatal(err)
	}
	if w.Status != workflow.WorkActive || w.Stages[1].Status != workflow.StagePending {
		t.Errorf("work.json = %+v", w)
	}
}

func TestWorkSessionDiscardRemovesTempDir(t *testing.T) {
	setupPipelineTest(t) // cwd·설정 준비
	dir, err := agent.NewWorkDir("복구 요구", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := agent.WriteWork(dir, workflow.Work{Version: 1, Origin: "build", Status: workflow.WorkActive}); err != nil {
		t.Fatal(err)
	}
	plan := agent.StagePlanPath(dir, 1)
	writeFile(t, plan, workPlanOneStage)
	m := NewMainModel(config.DefaultConfig(), config.SessionState{
		Stage: "hitl", Requirement: "복구 요구", Filename: plan,
		Work: &workflow.WorkRef{Dir: dir, Stage: 1},
	})
	if m.wf.Work == nil || m.wf.Work.Dir != dir {
		t.Fatalf("복구된 wf.Work = %+v", m.wf.Work)
	}
	out, _ := m.Update(model.SessionDiscardMsg{})
	m = out.(MainModel)
	if exists(dir) {
		t.Errorf("세션 폐기 후 TEMP 폴더가 남아 있음: %s", dir)
	}
	if m.wf.Work != nil {
		t.Errorf("폐기 후 wf.Work = %+v", m.wf.Work)
	}
}

func TestWorkLegacySessionWithoutWork(t *testing.T) {
	setupPipelineTest(t)
	if err := os.MkdirAll(config.PlansDir, 0o755); err != nil {
		t.Fatal(err)
	}
	plan := filepath.Join(config.PlansDir, "AI_PLAN_20261211_abc1234_TEMP.json")
	m := NewMainModel(config.DefaultConfig(), config.SessionState{
		Stage: "verifier", Requirement: "옛 요구", Filename: plan, Mode: "build",
	})
	if m.wf.Work != nil {
		t.Fatalf("Work 없는 세션인데 wf.Work = %+v", m.wf.Work)
	}
	m.wf.StartTask("옛 요구")
	m = passVerifier(t, m, workPlanOneStage)

	final := filepath.Join(config.PlansDir, "AI_PLAN_"+time.Now().Format("20060102")+"_t_slug.json")
	if m.wf.Filename != final || !exists(final) || !exists(agent.ResultFilename(final)) {
		t.Errorf("평면 경로 finalize 실패: Filename=%q", m.wf.Filename)
	}
	if exists(plan) {
		t.Error("TEMP 기획서가 남아 있음")
	}
	if msg := m.defaultCommitMessage(); strings.Contains(msg, "[") {
		t.Errorf("업무 없는 커밋 메시지에 단계 표시: %q", msg)
	}
}

// ---- PLAN 모드 업무 폴더·다음 단계 시작(Task 4) ----

// initGitRepoCmd는 cwd에 커밋 1개가 있는 git 저장소를 만들고 git 실행 함수를 돌려준다.
func initGitRepoCmd(t *testing.T) func(args ...string) string {
	t.Helper()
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
	return git
}

// seedActiveWork는 1단계 완료·2단계 대기인 확정 업무 폴더를 만든다(이전 단계 기획서·결과 포함).
func seedActiveWork(t *testing.T, name string, status workflow.WorkStatus) string {
	t.Helper()
	dir := filepath.Join(config.PlansDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	w := workflow.Work{Version: 1, ID: name, Title: "T", Origin: "build", Requirement: "원래 요구", Status: status,
		Stages: []workflow.WorkStage{
			{Index: 1, Title: "첫째", Summary: "첫 요약", Status: workflow.StageDone, Plan: "stage1.json", Result: "stage1_RESULT.json"},
			{Index: 2, Title: "둘째", Status: workflow.StagePending},
		}}
	if status == workflow.WorkDone {
		w.Stages[1].Status = workflow.StageDone
	}
	if err := agent.WriteWork(dir, w); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "stage1.json"), `{"title":"첫째 기획","summary":"엔진 구현","tasks":[{"id":"T1","title":"정리 엔진"},{"id":"T2","title":"보호 집합"}],"next_stages":["둘째"]}`)
	writeFile(t, filepath.Join(dir, "stage1_RESULT.json"), `{"passed":true,"evidence":"go test ./... 통과\n둘째 줄"}`)
	return dir
}

func TestWorkPlanSubmitAndApprove(t *testing.T) {
	m := pressAltP(setupPipelineTest(t))
	fake := &fakeEventSink{}
	m.events = fake
	m = submit(t, m, planReq)

	tempDir := filepath.Dir(m.wf.Filename)
	if filepath.Dir(tempDir) != config.PlansDir || !tempStage1Re.MatchString(filepath.Base(tempDir)) || filepath.Base(m.wf.Filename) != "PLAN_TEMP.md" {
		t.Fatalf("Filename = %q, want {PlansDir}/{date}_{hash}_TEMP/PLAN_TEMP.md", m.wf.Filename)
	}
	if m.wf.Work == nil || m.wf.Work.Dir != tempDir {
		t.Fatalf("wf.Work = %+v", m.wf.Work)
	}
	w, err := agent.ReadWork(tempDir)
	if err != nil {
		t.Fatal(err)
	}
	if w.Origin != "plan" || w.Status != workflow.WorkPlanned || w.Requirement != planReq {
		t.Errorf("work.json = %+v", w)
	}
	if !fake.has(events.EventWorkCreated) {
		t.Error("work_created 미발행")
	}

	writeFile(t, m.wf.Filename, validPlanDoc)
	m.state.Stage, m.wf.Stage = model.StageHITL, model.StageHITL
	m.wf.GitAutoCommit = false
	m.layout.InputPanel.ShowPlanHITLButtons()
	m.handleButtonAction(layout.ButtonApprove)

	dir := filepath.Join(config.PlansDir, time.Now().Format("20060102")+"_login_flow_design")
	final := filepath.Join(dir, "PLAN.md")
	if !exists(final) || exists(tempDir) {
		t.Fatalf("확정 실패: final=%v tempDir=%v", exists(final), exists(tempDir))
	}
	w, err = agent.ReadWork(dir)
	if err != nil {
		t.Fatal(err)
	}
	if w.Status != workflow.WorkPlanned || w.Title != "로그인 흐름 설계" || w.SourcePlan != "PLAN.md" || w.ID != filepath.Base(dir) || len(w.Stages) != 0 {
		t.Errorf("work.json = %+v", w)
	}
	if m.lastPlanDoc != final {
		t.Errorf("lastPlanDoc = %q, want %q", m.lastPlanDoc, final)
	}
}

func TestWorkPlanCommitTargetsMdAndWorkJSON(t *testing.T) {
	m := seedPlanStage(t, model.StageHITL, validPlanDoc)
	m.wf.GitAutoCommit = true
	git := initGitRepoCmd(t)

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
		t.Errorf("Changes = %v, want [A %s, A %s]", review.Changes, final, workJSON)
	}
	if got, want := m.defaultCommitMessage(), "docs: "+filepath.Base(filepath.Dir(final)); got != want {
		t.Errorf("기본 커밋 메시지 = %q, want %q", got, want)
	}
	out, _ := m.Update(review)
	m = out.(MainModel)
	for _, msg := range collectMsgs(m.handleButtonAction(layout.ButtonCommit)) {
		var cmd tea.Cmd
		out, cmd = m.Update(msg)
		m = out.(MainModel)
		for _, next := range collectMsgs(cmd) {
			if done, ok := next.(model.GitCommitDoneMsg); !ok || !done.Success {
				t.Fatalf("커밋 결과 = %#v", next)
			}
		}
	}
	files := strings.Fields(git("show", "--name-only", "--format=", "HEAD"))
	if len(files) != 2 || files[0] != final || files[1] != workJSON {
		t.Errorf("HEAD 커밋 파일 = %v", files)
	}
}

func TestWorkPlanContinueStartsSameWork(t *testing.T) {
	m := planDoneButtons(t)
	plan := m.lastPlanDoc
	dir := filepath.Dir(plan)
	m.handleButtonAction(layout.ButtonPlanBuild)
	if m.pendingWork != dir {
		t.Fatalf("pendingWork = %q, want %q", m.pendingWork, dir)
	}
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(MainModel)

	if want := filepath.Join(dir, "stage1_TEMP.json"); m.wf.Filename != want {
		t.Errorf("Filename = %q, want %q", m.wf.Filename, want)
	}
	if want := "첨부 기획서(PLAN.md)를 구현하라"; m.wf.Requirement != want {
		t.Errorf("Requirement = %q, want %q", m.wf.Requirement, want)
	}
	b, _ := os.ReadFile(plan)
	if m.wf.Attached == nil || m.wf.Attached.Content != string(b) {
		t.Errorf("첨부 = %+v, want PLAN.md 내용", m.wf.Attached)
	}
	if m.wf.Work == nil || m.wf.Work.Dir != dir || m.wf.Work.Stage != 1 {
		t.Errorf("wf.Work = %+v", m.wf.Work)
	}
	if m.wf.Mode != workflow.ModeBuild || m.mode != workflow.ModePlan || m.pendingWork != "" || m.oneShotBuild {
		t.Errorf("wf.Mode=%q mode=%q pendingWork=%q oneShot=%v", m.wf.Mode, m.mode, m.pendingWork, m.oneShotBuild)
	}
	msgs := collectMsgs(cmd)
	if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageArchitect}) {
		t.Errorf("cmd msgs = %#v, want Architect PhaseStart", msgs)
	}
	if dirs, _ := filepath.Glob(filepath.Join(config.PlansDir, "*_TEMP")); len(dirs) != 0 {
		t.Errorf("새 TEMP 업무 폴더가 생김: %v", dirs)
	}
}

func TestWorkStage1PromptUnchanged(t *testing.T) {
	m := planDoneButtons(t)
	m.handleButtonAction(layout.ButtonPlanBuild)
	m = press(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.wf.Work == nil || m.wf.Work.Stage != 1 {
		t.Fatalf("wf.Work = %+v", m.wf.Work)
	}
	with := m.architectPrompt()
	m.wf.Work = nil
	if without := m.architectPrompt(); with != without {
		t.Errorf("1단계 프롬프트가 업무 유무로 달라짐:\n with %q\n without %q", with, without)
	}
	if want := workflow.ArchitectPromptWithAttachment(m.wf.Requirement, m.wf.Attached); with != want {
		t.Errorf("1단계 프롬프트가 기존과 다름")
	}

	// 새 BUILD 업무의 1단계도 동일하다.
	b := submitBuild(t, setupPipelineTest(t), "새 기능")
	if b.wf.Work == nil {
		t.Fatal("BUILD 업무 없음")
	}
	if got, want := b.architectPrompt(), workflow.ArchitectPrompt("새 기능"); got != want {
		t.Errorf("BUILD 1단계 프롬프트가 바뀜")
	}
}

func TestWorkStage2PromptHasSection(t *testing.T) {
	m := setupPipelineTest(t)
	dir := seedActiveWork(t, "20261211_t_slug", workflow.WorkActive)
	cmd := m.startWorkStage(dir, "")

	if want := "T — 2단계: 둘째"; m.wf.Requirement != want || m.wf.Work == nil || m.wf.Work.StageRequirement != want {
		t.Errorf("Requirement = %q Work = %+v, want %q", m.wf.Requirement, m.wf.Work, want)
	}
	if m.wf.Filename != agent.StagePlanPath(dir, 2) || m.wf.Work.Stage != 2 || m.wf.Mode != workflow.ModeBuild {
		t.Errorf("Filename=%q Work=%+v Mode=%q", m.wf.Filename, m.wf.Work, m.wf.Mode)
	}
	p := m.architectPrompt()
	for _, sub := range []string{"[진행 중 업무 — 전체 2단계 중 2단계", "(완료) 첫째", "(이번) 둘째", "첫째 기획", "엔진 구현", "정리 엔진", "보호 집합", "go test ./... 통과"} {
		if !strings.Contains(p, sub) {
			t.Errorf("프롬프트에 %q 없음:\n%s", sub, p)
		}
	}
	if strings.Contains(p, "둘째 줄") {
		t.Error("evidence는 첫 줄만 넣어야 함")
	}
	if want := workflow.ArchitectPrompt("T — 2단계: 둘째") + "\n\n"; !strings.HasPrefix(p, want) {
		t.Error("업무 섹션은 기존 프롬프트 뒤에 붙어야 함")
	}
	msgs := collectMsgs(cmd)
	if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageArchitect}) {
		t.Errorf("cmd msgs = %#v, want Architect PhaseStart", msgs)
	}
}

func TestWorkReviseStage2KeepsSectionAddsExtra(t *testing.T) {
	m, dir := seedLaterStage(t, workPlanOneStage)
	stage2 := m.wf.Filename
	m.state.Stage, m.wf.Stage = model.StageHITL, model.StageHITL
	m.layout.InputPanel.ShowHITLButtons()
	m.handleButtonAction(layout.ButtonModify)
	m = submit(t, m, "범위 축소")

	if want := "T — 2단계: 둘째\n[추가 지시]: 범위 축소"; m.wf.Requirement != want {
		t.Errorf("Requirement = %q, want %q", m.wf.Requirement, want)
	}
	if m.wf.Work == nil || m.wf.Work.Dir != dir || m.wf.Work.Stage != 2 || m.wf.Work.StageRequirement != "T — 2단계: 둘째" || m.wf.Work.Extra != "범위 축소" {
		t.Errorf("wf.Work = %+v", m.wf.Work)
	}
	if m.wf.Filename != stage2 {
		t.Errorf("Filename = %q, want %q", m.wf.Filename, stage2)
	}
	if p := m.architectPrompt(); !strings.Contains(p, "[진행 중 업무 — 전체 2단계 중 2단계") {
		t.Errorf("섹션 없음: %s", p)
	}

	// 다시 [기획수정] — 새 입력이 이전 추가 지시를 대체한다.
	m.state.Stage, m.wf.Stage = model.StageHITL, model.StageHITL
	m.layout.InputPanel.ShowHITLButtons()
	m.handleButtonAction(layout.ButtonModify)
	m = submit(t, m, "다른 지시")
	if want := "T — 2단계: 둘째\n[추가 지시]: 다른 지시"; m.wf.Requirement != want {
		t.Errorf("재수정 Requirement = %q, want %q", m.wf.Requirement, want)
	}
}

func TestWorkAttachDoneWorkPlanCreatesNewWork(t *testing.T) {
	m := setupPipelineTest(t)
	old := seedActiveWork(t, "20261201_old_work", workflow.WorkDone)
	oldPlan := filepath.Join(old, "PLAN.md")
	writeFile(t, oldPlan, "# 옛 기획\n본문")
	if err := m.attachPlanOrWork(oldPlan); err != nil {
		t.Fatal(err)
	}
	if m.pendingWork != "" {
		t.Fatalf("done 업무인데 pendingWork = %q", m.pendingWork)
	}
	m = submitBuild(t, m, "다시 구현")

	if m.wf.Work == nil || m.wf.Work.Dir == old || !agent.IsTempWorkDir(m.wf.Work.Dir) {
		t.Fatalf("새 업무가 아님: %+v", m.wf.Work)
	}
	b, err := os.ReadFile(filepath.Join(m.wf.Work.Dir, "PLAN.md"))
	if err != nil || string(b) != "# 옛 기획\n본문" {
		t.Errorf("PLAN.md 복사 = %q, %v", b, err)
	}
	w, err := agent.ReadWork(m.wf.Work.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if w.Origin != "attach" || w.SourcePlan != "PLAN.md" || w.SourcePlanOrigin != filepath.Join(config.PlansDir, "20261201_old_work", "PLAN.md") {
		t.Errorf("work.json = %+v", w)
	}
	if !exists(oldPlan) {
		t.Error("원본 PLAN.md가 사라짐")
	}
}

func TestWorkAttachActiveWorkPlanContinues(t *testing.T) {
	m := setupPipelineTest(t)
	dir := seedActiveWork(t, "20261201_live_work", workflow.WorkActive)
	plan := filepath.Join(dir, "PLAN.md")
	writeFile(t, plan, "# 진행 기획\n본문")
	if err := m.attachPlanOrWork(plan); err != nil {
		t.Fatal(err)
	}
	if m.pendingWork != dir {
		t.Fatalf("pendingWork = %q, want %q", m.pendingWork, dir)
	}
	m = submitBuild(t, m, "테스트 보강")
	if want := "T — 2단계: 둘째\n[추가 지시]: 테스트 보강"; m.wf.Requirement != want {
		t.Errorf("Requirement = %q, want %q", m.wf.Requirement, want)
	}
	if m.wf.Filename != agent.StagePlanPath(dir, 2) || m.wf.Attached == nil || m.wf.Attached.Content != "# 진행 기획\n본문" {
		t.Errorf("Filename=%q Attached=%+v", m.wf.Filename, m.wf.Attached)
	}
	if dirs, _ := filepath.Glob(filepath.Join(config.PlansDir, "*_TEMP")); len(dirs) != 0 {
		t.Errorf("새 TEMP 업무 폴더가 생김: %v", dirs)
	}
}

// 커밋 검토 중 종료 후 복구된 PLAN 업무 세션(확정 폴더)은 다시 승인해도 리네임·적재가 없다.
func TestWorkPlanResumedFinalizedApproveKeepsName(t *testing.T) {
	setupPipelineTest(t)
	dir := filepath.Join(config.PlansDir, "20261201_login_flow_design")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := agent.WriteWork(dir, workflow.Work{Version: 1, ID: filepath.Base(dir), Title: "로그인 흐름 설계", Origin: "plan", Status: workflow.WorkPlanned, SourcePlan: "PLAN.md", Stages: []workflow.WorkStage{}}); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(dir, "PLAN.md")
	writeFile(t, final, validPlanDoc)
	cfg := config.DefaultConfig()
	cfg.GitAutoCommit = false
	m, s := withStores(t, NewMainModel(cfg, config.SessionState{
		Stage: "hitl", Requirement: planReq, Filename: final, SessionID: "sess_1", Mode: "plan",
		Work: &workflow.WorkRef{Dir: dir, Stage: 1},
	}))
	out, cmd := m.Update(model.SessionResumeMsg{})
	m = out.(MainModel)
	for _, msg := range collectMsgs(cmd) {
		out, _ = m.Update(msg)
		m = out.(MainModel)
	}
	m.handleButtonAction(layout.ButtonApprove)
	if !exists(final) || m.lastPlanDoc != final {
		t.Errorf("확정 기획서 유지 실패: exists=%v last=%q", exists(final), m.lastPlanDoc)
	}
	if es, _ := s.Project.List(rag.ListFilter{Kinds: []rag.Kind{rag.KindPlan}}); len(es) != 0 {
		t.Errorf("복구 세션 승인에서 다시 적재됨: %d", len(es))
	}
}

// 평면 PLAN을 첨부해 만든 업무의 _RESULT.json source_plan은 업무 폴더 PLAN.md 상대경로다(문서 29 4.8).
func TestWorkAttachResultSourcePlanIsWorkPlan(t *testing.T) {
	m := setupPipelineTest(t)
	paths := seedPlanDocs(t, map[string]string{"PLAN_20260101_x.md": "# x"}, []string{"PLAN_20260101_x.md"})
	if err := m.attachPlanOrWork(paths[0]); err != nil {
		t.Fatal(err)
	}
	m = submitBuild(t, m, "구현")
	if m.wf.Attached == nil || m.wf.Attached.Path != paths[0] {
		t.Fatalf("첨부 헤더 경로가 바뀜: %+v", m.wf.Attached)
	}
	m = passVerifier(t, m, workPlanOneStage)

	dir := filepath.Join(config.PlansDir, time.Now().Format("20060102")+"_t_slug")
	b, err := os.ReadFile(filepath.Join(dir, "stage1_RESULT.json"))
	if err != nil {
		t.Fatal(err)
	}
	if want := `"source_plan": "` + filepath.Join(dir, "PLAN.md") + `"`; !strings.Contains(string(b), want) {
		t.Errorf("source_plan이 업무 PLAN.md가 아님(want %s): %s", want, b)
	}
	w, _ := agent.ReadWork(dir)
	if w.SourcePlanOrigin != paths[0] {
		t.Errorf("sourcePlanOrigin = %q, want %q", w.SourcePlanOrigin, paths[0])
	}
}

// 업무 단계 커밋 본문의 plan: 줄은 지식 키와 같은 "{폴더}/stage1" 형식이고 평면은 그대로다.
func TestPlanKeyCommitMessage(t *testing.T) {
	work := filepath.Join(config.PlansDir, "20261211_a", "stage1.json")
	if got := planKeyCommitMessage(workflow.CommitMessage(work, "제목"), work); got != "feat: 제목\n\nplan: 20261211_a/stage1" {
		t.Errorf("업무 = %q", got)
	}
	if got := planKeyCommitMessage(workflow.CommitMessage(work, ""), work); got != "feat: 20261211_a/stage1" {
		t.Errorf("업무(제목 없음) = %q", got)
	}
	flat := filepath.Join(config.PlansDir, "AI_PLAN_20261211_x.json")
	if want := workflow.CommitMessage(flat, "제목"); planKeyCommitMessage(want, flat) != want {
		t.Errorf("평면 메시지가 바뀜")
	}
}

// 첨부 목록: 업무 PLAN.md는 "{업무 제목} ({done}/{total})"(기획만 된 업무는 "(기획)"), 평면은 파일명.
func TestAttachLabel(t *testing.T) {
	setupPipelineTest(t)
	mk := func(name string, w workflow.Work) string {
		dir := filepath.Join(config.PlansDir, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := agent.WriteWork(dir, w); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, "PLAN.md")
		writeFile(t, p, "# x\n")
		return p
	}
	planned := mk("20261211_p", workflow.Work{Title: "결제 개편", Status: workflow.WorkPlanned})
	active := mk("20261211_a", workflow.Work{Title: "로그 정리", Status: workflow.WorkActive, Stages: []workflow.WorkStage{
		{Index: 1, Status: workflow.StageDone}, {Index: 2, Status: workflow.StagePending}, {Index: 3, Status: workflow.StagePending}}})
	if got := attachLabel(planned); got != "결제 개편 (기획)" {
		t.Errorf("planned = %q", got)
	}
	if got := attachLabel(active); got != "로그 정리 (1/3)" {
		t.Errorf("active = %q", got)
	}
	if got := attachLabel(filepath.Join(config.PlansDir, "PLAN_20261211_x.md")); got != "PLAN_20261211_x.md" {
		t.Errorf("flat = %q", got)
	}
	if got := attachLabel(filepath.Join(config.PlansDir, "20261211_nowork", "PLAN.md")); got != "20261211_nowork/PLAN.md" {
		t.Errorf("work.json 없음 = %q", got)
	}
}

// 첨부한 업무 PLAN.md의 자기 plan 항목은 업무 폴더 키로 찾아 제외한다(다른 업무의 PLAN.md는 남는다).
func TestAttachedEntryIDsWorkPlanKey(t *testing.T) {
	m, s := withStores(t, setupPipelineTest(t))
	a := filepath.Join(config.PlansDir, "20261211_a", "PLAN.md")
	b := filepath.Join(config.PlansDir, "20261211_b", "PLAN.md")
	ea, err := knowledge.IngestPlanDoc(s.Project, knowledge.PlanDocTask{PlanPath: a, Content: "# 같은 제목\n본문"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := knowledge.IngestPlanDoc(s.Project, knowledge.PlanDocTask{PlanPath: b, Content: "# 같은 제목\n본문"}); err != nil {
		t.Fatal(err)
	}
	m.wf.Attached = &workflow.AttachedPlan{Path: a, Content: "# 같은 제목"}
	ids := m.attachedEntryIDs()
	if len(ids) != 1 || ids[0] != ea[0].ID {
		t.Fatalf("ids = %v, want [%s]", ids, ea[0].ID)
	}
}

// 확정 리네임 실패로 TEMP 이름에 승인된 PLAN.md가 남은 폴더는 1단계 [이어서 구현] 작업을
// 중단해도 지우지 않는다(TEMP 기획서만 정리).
func TestWorkAbortStage1KeepsFinalFilesInTempDir(t *testing.T) {
	m := setupPipelineTest(t)
	m = submitBuild(t, m, "확정 실패 업무")
	dir := m.wf.Work.Dir
	writeFile(t, filepath.Join(dir, "PLAN.md"), "# 승인된 기획\n")
	writeFile(t, m.wf.Filename, workPlanOneStage)
	stage1 := m.wf.Filename
	m.state.Stage, m.wf.Stage = model.StageHITL, model.StageHITL
	m.layout.InputPanel.ShowHITLButtons()
	m.handleButtonAction(layout.ButtonAbort)

	if !exists(filepath.Join(dir, "PLAN.md")) {
		t.Fatal("승인된 PLAN.md가 지워짐")
	}
	if exists(stage1) {
		t.Error("stage1_TEMP.json이 남아 있음")
	}
	if !logHas(m, "확정 파일이 든 TEMP 업무 폴더") {
		t.Errorf("경고 로그 없음: %v", m.layout.LogPanel.Content())
	}
}

// 여러 단계 업무의 단계 통과 적재 제목은 "{업무 제목} — K단계: {단계 제목}"이다.
func TestWorkStageIngestTitle(t *testing.T) {
	m, _ := seedLaterStage(t, workPlanOneStage)
	m, s := withStores(t, m)
	m = passVerifier(t, m, workPlanOneStage)
	es, err := s.Project.List(rag.ListFilter{Kinds: []rag.Kind{rag.KindPlan}})
	if err != nil || len(es) != 1 {
		t.Fatalf("plan 항목 = %v err=%v", es, err)
	}
	if es[0].Title != "T — 2단계: 둘째" {
		t.Errorf("Title = %q", es[0].Title)
	}
	if es[0].Sources[0].Plan != "20261211_t_slug/stage2.json" {
		t.Errorf("Sources = %+v", es[0].Sources)
	}
}

// 다음 단계 이어가기 UX(문서 29 4.4) — 완료 버튼·/next·alt+n·업무 선택 목록·Idle 표시.

var altN = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}, Alt: true}
var keyX = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}}

// passVerifierNoGit은 gitAutoCommit=false로 Verifier 통과를 주입한다(Idle 복귀 경로).
func passVerifierNoGit(t *testing.T, m MainModel, content string) MainModel {
	t.Helper()
	writeFile(t, m.wf.Filename, content)
	m.state.Stage, m.wf.Stage = model.StageVerifier, model.StageVerifier
	m.wf.GitAutoCommit = false
	m.cfg.GitAutoCommit = false
	m.wf.BeginStep(workflow.StepVerifier)
	m.state.VerifierOutput = []string{passJSON}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	return out.(MainModel)
}

// seedPlannedWork는 기획만 된(planned) 확정 업무 폴더를 만든다.
func seedPlannedWork(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(config.PlansDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	w := workflow.Work{Version: 1, ID: name, Title: "P", Origin: "plan", Requirement: "기획 요구", Status: workflow.WorkPlanned, Stages: []workflow.WorkStage{}}
	if err := agent.WriteWork(dir, w); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestWorkDoneShowsNextButton(t *testing.T) {
	m := setupPipelineTest(t)
	m = submitBuild(t, m, "두 단계 업무")
	m = passVerifierNoGit(t, m, workPlanTwoStages)

	if m.state.Stage != model.StageIdle || !m.layout.InputPanel.ButtonsVisible() {
		t.Fatalf("Stage=%v buttons=%v", m.state.Stage, m.layout.InputPanel.ButtonsVisible())
	}
	if v := m.layout.InputPanel.View(); !strings.Contains(v, "다음 단계 진행 (2/2)") || !strings.Contains(v, "나중에") || !strings.Contains(v, "업무 완료 처리") {
		t.Errorf("버튼 화면 = %q", v)
	}
	if k := m.layout.InputPanel.GetFocusedButtonKind(); k != layout.ButtonWorkNext {
		t.Errorf("기본 포커스 = %v, want ButtonWorkNext", k)
	}
	if !logHas(m, "✅ 1/2단계 완료: T") || !logHas(m, "다음: 2단계 — 둘째") {
		t.Errorf("완료 로그 없음: %v", m.layout.LogPanel.Content())
	}
	if m.wf.Work != nil {
		t.Errorf("Idle 복귀 후 wf.Work = %+v", m.wf.Work)
	}
}

func TestWorkSingleStageNoNextButton(t *testing.T) {
	m := setupPipelineTest(t)
	m = submitBuild(t, m, "한 단계 업무")
	m = passVerifierNoGit(t, m, workPlanOneStage)

	if m.layout.InputPanel.ButtonsVisible() {
		t.Errorf("단계 1개 업무인데 버튼 표시: %q", m.layout.InputPanel.View())
	}
	if !logHas(m, "💬 다음 요구사항을 입력하세요.") {
		t.Errorf("안내 로그 없음: %v", m.layout.LogPanel.Content())
	}
}

func TestWorkNextButtonStartsStage(t *testing.T) {
	m := setupPipelineTest(t)
	m = submitBuild(t, m, "두 단계 업무")
	m = passVerifierNoGit(t, m, workPlanTwoStages)
	dirs, _ := filepath.Glob(filepath.Join(config.PlansDir, "*_t_slug"))
	if len(dirs) != 1 {
		t.Fatalf("확정 업무 폴더 = %v", dirs)
	}

	cmd := m.handleButtonAction(layout.ButtonWorkNext)
	msgs := collectMsgs(cmd)
	if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageArchitect}) {
		t.Errorf("cmd msgs = %#v, want Architect PhaseStart", msgs)
	}
	if want := filepath.Join(dirs[0], "stage2_TEMP.json"); m.wf.Filename != want {
		t.Errorf("Filename = %q, want %q", m.wf.Filename, want)
	}
	if m.layout.InputPanel.ButtonsVisible() {
		t.Error("버튼이 남아 있음")
	}
}

func TestWorkFinishButtonKeepsActive(t *testing.T) {
	m := setupPipelineTest(t)
	m = submitBuild(t, m, "두 단계 업무")
	m = passVerifierNoGit(t, m, workPlanTwoStages)
	if cmd := m.handleButtonAction(layout.ButtonWorkFinish); cmd != nil {
		t.Errorf("[완료] cmd = %v", cmd)
	}
	if m.layout.InputPanel.ButtonsVisible() || !logHas(m, "💬 다음 요구사항을 입력하세요.") {
		t.Errorf("버튼=%v 로그=%v", m.layout.InputPanel.ButtonsVisible(), m.layout.LogPanel.Content())
	}
	if !logHas(m, "📌 진행 중 업무: T (1/2 완료) — /next 또는 alt+n으로 2단계") {
		t.Errorf("📌 표시 없음: %v", m.layout.LogPanel.Content())
	}
}

func TestNextCommandSingleActive(t *testing.T) {
	m := setupPipelineTest(t)
	dir := seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	m, cmd := submitInput(m, "/next")

	msgs := collectMsgs(cmd)
	if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageArchitect}) {
		t.Errorf("cmd msgs = %#v, want Architect PhaseStart", msgs)
	}
	if m.wf.Work == nil || m.wf.Work.Dir != dir || m.wf.Work.Stage != 2 {
		t.Errorf("wf.Work = %+v", m.wf.Work)
	}
	if m.picker != nil {
		t.Error("picker가 열림")
	}
}

func TestNextCommandNone(t *testing.T) {
	m := setupPipelineTest(t)
	m, cmd := submitInput(m, "/next")
	if cmd != nil {
		t.Errorf("cmd = %v, want nil", cmd)
	}
	if !logHas(m, "ℹ️ 진행 중인 업무가 없습니다") {
		t.Errorf("안내 없음: %v", m.layout.LogPanel.Content())
	}
	if m.state.Stage != model.StageIdle || m.wf.Work != nil || m.picker != nil {
		t.Errorf("Stage=%v Work=%+v picker=%v", m.state.Stage, m.wf.Work, m.picker)
	}
}

func TestNextCommandPickerWithPlanned(t *testing.T) {
	m := setupPipelineTest(t)
	active := seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	planned := seedPlannedWork(t, "20261211_p_work")
	seedActiveWork(t, "20261211_d_work", workflow.WorkDone) // 끝난 업무는 목록에 없음
	m, cmd := submitInput(m, "/next")
	if cmd != nil {
		t.Errorf("picker를 열어야 하는데 cmd = %v", cmd)
	}
	if m.picker == nil || m.pickerKind != pickerWork {
		t.Fatalf("업무 picker가 열리지 않음 (kind=%q)", m.pickerKind)
	}
	if want := []string{active, "", planned}; strings.Join(m.pickerItems, "|") != strings.Join(want, "|") {
		t.Fatalf("pickerItems = %v, want %v", m.pickerItems, want)
	}
	if v := m.picker.View(80); !strings.Contains(v, "── 기획만 된 업무 ──") || !strings.Contains(v, "T (1/2 완료)") || !strings.Contains(v, "P (기획)") {
		t.Errorf("picker 화면 = %q", v)
	}
	// 구분선은 선택되지 않는다 — Down 한 번에 planned로 건너뛴다.
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = out.(MainModel)
	if m.picker.Index() != 2 {
		t.Errorf("Down 후 index = %d, want 2", m.picker.Index())
	}
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = out.(MainModel)
	if m.picker.Index() != 0 {
		t.Errorf("Up 후 index = %d, want 0", m.picker.Index())
	}
	out, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(MainModel)
	if m.picker != nil || m.wf.Work == nil || m.wf.Work.Dir != active {
		t.Errorf("Enter 후 picker=%v wf.Work=%+v", m.picker, m.wf.Work)
	}
	if msgs := collectMsgs(cmd); len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageArchitect}) {
		t.Errorf("cmd msgs = %#v", msgs)
	}
}

func TestNextPickerSeparatorEnterIgnored(t *testing.T) {
	m := setupPipelineTest(t)
	seedPlannedWork(t, "20261211_p_work")
	m, _ = submitInput(m, "/next")
	if m.picker == nil {
		t.Fatal("planned만 있어도 picker가 열려야 한다")
	}
	if m.pickerItems[0] != "" || m.picker.Index() != 1 {
		t.Fatalf("items=%v index=%d — 구분선을 건너뛰어야 한다", m.pickerItems, m.picker.Index())
	}
	m.picker.Up() // 구분선 위로 갈 수 없다
	if m.picker.Index() != 1 {
		t.Errorf("Up 후 index = %d, want 1", m.picker.Index())
	}
	if m.wf.Work != nil {
		t.Errorf("planned는 자동 시작하지 않아야 한다: %+v", m.wf.Work)
	}
}

func TestNextPickerAbandon(t *testing.T) {
	m := setupPipelineTest(t)
	fake := &fakeEventSink{}
	m.events = fake
	a := seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	b := seedActiveWork(t, "20261211_b_work", workflow.WorkActive)
	m, _ = submitInput(m, "/next")
	if m.picker == nil {
		t.Fatal("active 2개면 picker가 열려야 한다")
	}
	target := m.pickerItems[0]
	other := a
	if target == a {
		other = b
	}

	out, _ := m.Update(keyX)
	m = out.(MainModel)
	if w, _ := agent.ReadWork(target); w.Status != workflow.WorkActive {
		t.Fatalf("x 한 번에 종료됨: %v", w.Status)
	}
	if !logHas(m, "x를 한 번 더") {
		t.Errorf("확인 안내 없음: %v", m.layout.LogPanel.Content())
	}
	out, _ = m.Update(keyX)
	m = out.(MainModel)
	if w, _ := agent.ReadWork(target); w.Status != workflow.WorkAbandoned {
		t.Errorf("status = %v, want abandoned", w.Status)
	}
	if !fake.has(events.EventWorkAbandoned) {
		t.Errorf("work_abandoned 이벤트 없음: %v", fake.evs)
	}
	if m.picker == nil || len(m.pickerItems) != 1 || m.pickerItems[0] != other {
		t.Errorf("종료 후 목록 = %v, want [%s]", m.pickerItems, other)
	}

	// 다른 키를 누르면 확인이 풀린다.
	out, _ = m.Update(keyX)
	m = out.(MainModel)
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = out.(MainModel)
	out, _ = m.Update(keyX)
	m = out.(MainModel)
	if w, _ := agent.ReadWork(other); w.Status != workflow.WorkActive {
		t.Errorf("다른 키 뒤 x 한 번에 종료됨: %v", w.Status)
	}
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(MainModel)
	if m.picker != nil {
		t.Error("Esc 후 picker가 열려 있음")
	}
}

func TestAltNMatchesNext(t *testing.T) {
	m := setupPipelineTest(t)
	dir := seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	m.layout.InputPanel.SetValue("테스트도 추가")
	out, cmd := m.Update(altN)
	m = out.(MainModel)
	if msgs := collectMsgs(cmd); len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageArchitect}) {
		t.Errorf("cmd msgs = %#v", msgs)
	}
	if m.wf.Work == nil || m.wf.Work.Dir != dir || m.wf.Work.Extra != "테스트도 추가" {
		t.Errorf("wf.Work = %+v", m.wf.Work)
	}
	if !strings.Contains(m.wf.Requirement, "[추가 지시]: 테스트도 추가") {
		t.Errorf("Requirement = %q", m.wf.Requirement)
	}
}

// ── 수동 완료 처리(외부에서 끝낸 업무) — /works·picker d d·[업무 완료 처리] ──────

var keyD = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}}

// /works는 유일한 active 업무가 있어도 자동 시작하지 않고 항상 목록을 연다.
func TestWorksCommandAlwaysOpensPicker(t *testing.T) {
	m := setupPipelineTest(t)
	seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	m, cmd := submitInput(m, "/works")
	if cmd != nil {
		t.Errorf("cmd = %v, want nil", cmd)
	}
	if m.picker == nil || m.pickerKind != pickerWork || len(m.pickerItems) != 1 {
		t.Fatalf("picker 미열림: kind=%q items=%v", m.pickerKind, m.pickerItems)
	}
	if m.wf.Work != nil {
		t.Errorf("자동 시작하면 안 됨: %+v", m.wf.Work)
	}
	if v := m.picker.View(80); !strings.Contains(v, "d 두 번 완료 처리") {
		t.Errorf("picker 타이틀 힌트 없음: %q", v)
	}

	// 업무가 없으면 안내만 한다.
	m2 := setupPipelineTest(t)
	m2, cmd = submitInput(m2, "/works")
	if cmd != nil || m2.picker != nil {
		t.Fatalf("picker=%v cmd=%v", m2.picker, cmd)
	}
	if !logHas(m2, "ℹ️ 진행 중인 업무가 없습니다") {
		t.Errorf("안내 없음: %v", m2.layout.LogPanel.Content())
	}
}

// picker에서 d 두 번으로 외부에서 끝낸 업무를 완료 처리한다 — pending은 skipped, 업무는 done.
func TestWorkPickerCompleteManually(t *testing.T) {
	m := setupPipelineTest(t)
	fake := &fakeEventSink{}
	m.events = fake
	seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	seedActiveWork(t, "20261211_b_work", workflow.WorkActive)
	m, _ = submitInput(m, "/works")
	target := m.pickerItems[0]
	other := m.pickerItems[1]

	// d 한 번은 확인 안내만 — 상태가 바뀌지 않는다.
	out, _ := m.Update(keyD)
	m = out.(MainModel)
	if w, _ := agent.ReadWork(target); w.Status != workflow.WorkActive {
		t.Fatalf("d 한 번에 완료됨: %v", w.Status)
	}
	if !logHas(m, "d를 한 번 더") {
		t.Errorf("확인 안내 없음: %v", m.layout.LogPanel.Content())
	}

	out, _ = m.Update(keyD)
	m = out.(MainModel)
	w, err := agent.ReadWork(target)
	if err != nil {
		t.Fatal(err)
	}
	if w.Status != workflow.WorkDone {
		t.Errorf("status = %q, want done", w.Status)
	}
	if w.Stages[0].Status != workflow.StageDone || w.Stages[1].Status != workflow.StageSkipped {
		t.Errorf("단계 상태 = [%s, %s], want [done, skipped]", w.Stages[0].Status, w.Stages[1].Status)
	}
	if !logHas(m, "✅ 업무 완료 처리: "+filepath.Base(target)+" (건너뛴 단계 1개)") {
		t.Errorf("완료 로그 없음: %v", m.layout.LogPanel.Content())
	}
	// work_completed 이벤트 — manual=true·skipped=1·total=2.
	found := false
	for _, e := range fake.evs {
		if e.Type != events.EventWorkCompleted {
			continue
		}
		found = true
		if e.Payload["work"] != filepath.Base(target) || e.Payload["manual"] != "true" ||
			e.Payload["skipped"] != "1" || e.Payload["total"] != "2" {
			t.Errorf("이벤트 payload = %v", e.Payload)
		}
	}
	if !found {
		t.Errorf("work_completed 이벤트 없음: %v", fake.evs)
	}
	// 목록이 다시 그려져 남은 업무만 보인다.
	if m.picker == nil || len(m.pickerItems) != 1 || m.pickerItems[0] != other {
		t.Errorf("완료 후 목록 = %v, want [%s]", m.pickerItems, other)
	}

	// 다른 키를 누르면 d 확인이 풀린다 — 다른 항목으로 이동한 뒤 d 한 번으로는 완료되지 않는다.
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = out.(MainModel)
	out, _ = m.Update(keyD)
	m = out.(MainModel)
	if w, _ := agent.ReadWork(other); w.Status != workflow.WorkActive {
		t.Errorf("다른 키 뒤 d 한 번에 완료됨: %v", w.Status)
	}
}

// d·x 확인 상태는 상호 배제다 — 한쪽을 누르면 다른 쪽 확인이 풀린다.
func TestWorkPickerDAndXConfirmExclusive(t *testing.T) {
	m := setupPipelineTest(t)
	dir := seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	m, _ = submitInput(m, "/works")

	out, _ := m.Update(keyD)
	m = out.(MainModel)
	if m.workCompleteDir != dir {
		t.Fatalf("d 확인 상태 = %q, want %q", m.workCompleteDir, dir)
	}
	out, _ = m.Update(keyX)
	m = out.(MainModel)
	if m.workCompleteDir != "" || m.workAbandonDir != dir {
		t.Errorf("d→x 전환 실패: complete=%q abandon=%q", m.workCompleteDir, m.workAbandonDir)
	}
	out, _ = m.Update(keyD)
	m = out.(MainModel)
	if m.workCompleteDir != dir || m.workAbandonDir != "" {
		t.Errorf("x→d 전환 실패: complete=%q abandon=%q", m.workCompleteDir, m.workAbandonDir)
	}
	// Esc로 닫으면 확인 상태도 지워진다.
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = out.(MainModel)
	if m.workCompleteDir != "" {
		t.Errorf("Esc 후 d 확인 상태 = %q", m.workCompleteDir)
	}
}

// 마지막 남은 업무를 완료 처리하면 목록이 닫힌다.
func TestWorkPickerCompleteClosesWhenEmpty(t *testing.T) {
	m := setupPipelineTest(t)
	seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	m, _ = submitInput(m, "/works")
	out, _ := m.Update(keyD)
	m = out.(MainModel)
	out, _ = m.Update(keyD)
	m = out.(MainModel)
	if m.picker != nil {
		t.Error("picker가 열려 있음")
	}
	if !logHas(m, "ℹ️ 진행 중인 업무가 없습니다") {
		t.Errorf("안내 없음: %v", m.layout.LogPanel.Content())
	}
}

// 단계 완료 화면의 [업무 완료 처리] 버튼도 같은 수동 완료 처리를 한다.
// 완료 후에는 다른 열린 업무가 있어도 picker를 열지 않고 입력창 포커스를 복구한다.
func TestWorkCompleteButtonCompletesWork(t *testing.T) {
	m := setupPipelineTest(t)
	fake := &fakeEventSink{}
	m.events = fake
	seedActiveWork(t, "20261211_a_work", workflow.WorkActive) // 남은 열린 업무 — picker 미오픈 확인용
	m = submitBuild(t, m, "두 단계 업무")
	m = passVerifierNoGit(t, m, workPlanTwoStages)
	dirs, _ := filepath.Glob(filepath.Join(config.PlansDir, "*_t_slug"))
	if len(dirs) != 1 {
		t.Fatalf("확정 업무 폴더 = %v", dirs)
	}
	if v := m.layout.InputPanel.View(); !strings.Contains(v, "나중에") || !strings.Contains(v, "업무 완료 처리") {
		t.Errorf("버튼 화면 = %q", v)
	}
	if m.layout.InputPanel.InputFocused() {
		t.Error("버튼 표시 중 입력창이 포커스됨")
	}
	if cmd := m.handleButtonAction(layout.ButtonWorkComplete); cmd != nil {
		t.Errorf("cmd = %v, want nil", cmd)
	}
	w, err := agent.ReadWork(dirs[0])
	if err != nil {
		t.Fatal(err)
	}
	if w.Status != workflow.WorkDone || w.Stages[0].Status != workflow.StageDone || w.Stages[1].Status != workflow.StageSkipped {
		t.Errorf("work = status %q stages %+v", w.Status, w.Stages)
	}
	if !fake.has(events.EventWorkCompleted) {
		t.Errorf("work_completed 이벤트 없음: %v", fake.evs)
	}
	if !logHas(m, "✅ 업무 완료 처리: "+filepath.Base(dirs[0])+" (건너뛴 단계 1개)") {
		t.Errorf("완료 로그 없음: %v", m.layout.LogPanel.Content())
	}
	if m.layout.InputPanel.ButtonsVisible() {
		t.Error("버튼이 남아 있음")
	}
	// 완료 후 Idle 복귀 — picker 없이 입력창 포커스 복구.
	if m.picker != nil || m.pickerKind == pickerWork {
		t.Errorf("완료 후 picker가 열림: kind=%q items=%v", m.pickerKind, m.pickerItems)
	}
	if !m.layout.InputPanel.InputFocused() {
		t.Error("완료 후 입력창 포커스 없음")
	}
	if !logHas(m, "💬 다음 요구사항을 입력하세요.") {
		t.Errorf("Idle 안내 없음: %v", m.layout.LogPanel.Content())
	}
	if !logHas(m, "📌 진행 중 업무: T (1/2 완료)") {
		t.Errorf("남은 업무 📌 표시 없음: %v", m.layout.LogPanel.Content())
	}
}

// 재시도 대기 중단(crash:architect) 시 2단계 이상의 stage{K}_TEMP.json과 .raw.txt만 지운다.
// 확정 파일·work.json은 그대로 두고 업무는 active로 남는다.
func TestAbortCrashArchitectDiscardsStageTemp(t *testing.T) {
	m, dir := seedLaterStage(t, workPlanOneStage)
	writeFile(t, m.wf.Filename+".raw.txt", "raw dump")
	stage2 := m.wf.Filename
	m.wf.PendingDecision = "crash:architect"

	m.abortPipeline(true)

	if exists(stage2) || exists(stage2+".raw.txt") {
		t.Errorf("stage2 TEMP·raw가 남음: %v", dirEntries(dir))
	}
	if !exists(filepath.Join(dir, "work.json")) || !exists(filepath.Join(dir, "stage1.json")) {
		t.Errorf("확정 파일이 지워짐: %v", dirEntries(dir))
	}
	if w, _ := agent.ReadWork(dir); w.Status != workflow.WorkActive || w.Stages[1].Status != workflow.StagePending {
		t.Errorf("work = %+v", w)
	}
}

// 사용량 초과 중단도 crash와 같은 정리를 한다(usage:architect).
func TestAbortUsageArchitectDiscardsStageTemp(t *testing.T) {
	m, dir := seedLaterStage(t, workPlanOneStage)
	stage2 := m.wf.Filename
	m.wf.PendingDecision = "usage:architect"

	m.abortPipeline(true)

	if exists(stage2) {
		t.Errorf("stage2 TEMP가 남음: %v", dirEntries(dir))
	}
}

// Builder 중단(usage:builder)이나 조건이 아니면 기존대로 기획서를 보존한다.
func TestAbortOtherDecisionsKeepStageTemp(t *testing.T) {
	m, dir := seedLaterStage(t, workPlanOneStage)
	stage2 := m.wf.Filename
	m.wf.PendingDecision = "usage:builder"
	m.abortPipeline(true)
	if !exists(stage2) {
		t.Errorf("builder 중단인데 stage2 TEMP가 지워짐: %v", dirEntries(dir))
	}

	m2, dir2 := seedLaterStage(t, workPlanOneStage)
	stage2b := m2.wf.Filename
	m2.wf.PendingDecision = "crash:architect"
	m2.wf.Work.Stage = 1 // 1단계 조건은 폴더 정리 대상이 아니다(보존 유지)
	m2.abortPipeline(true)
	if !exists(stage2b) {
		t.Errorf("1단계 조건인데 TEMP가 지워짐: %v", dirEntries(dir2))
	}
}

// --- 중단 TEMP 업무 재개 기록(문서 29 — Task 2) ---

// seedStage1TempWait는 승인된 1단계 기획서가 남은 TEMP 업무 폴더와 대기 상태를
// 만든다(20261215 사고와 같은 상태).
func seedStage1TempWait(t *testing.T, pending string) (MainModel, string) {
	t.Helper()
	m := setupPipelineTest(t)
	dir := filepath.Join(config.PlansDir, "20261211_1a2b3c4_TEMP")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	w := workflow.Work{Version: 1, ID: "20261211_1a2b3c4", Title: "T", Origin: "build", Requirement: "원래 요구", Status: workflow.WorkActive}
	if err := agent.WriteWork(dir, w); err != nil {
		t.Fatal(err)
	}
	stage1 := agent.StagePlanPath(dir, 1)
	writeFile(t, stage1, workPlanOneStage)
	m.wf.Mode = workflow.ModeBuild
	m.wf.Work = &workflow.WorkRef{Dir: dir, Stage: 1}
	m.wf.Requirement, m.state.Requirement = "원래 요구", "원래 요구"
	m.wf.Filename, m.state.Filename = stage1, stage1
	m.wf.StartTask("원래 요구") // CompleteTask 기록 대상
	m.wf.PendingDecision = pending
	return m, dir
}

// seedRollbackState는 Builder 실행 이력과 실제 체크포인트를 만들어
// [작업 롤백]/[변경 유지] 선택 대기의 조건을 갖춘다.
func seedRollbackState(t *testing.T, m MainModel) {
	t.Helper()
	initGitRepo(t)
	writeFile(t, "base.txt", "v1")
	gitRun(t, "add", "-A")
	gitRun(t, "commit", "-m", "baseline")
	m.wf.RecordExecution(workflow.StepBuilder, "opencode", time.Now())
	cp, err := git.CreateCheckpoint(m.wf.Tasks[0].ID)
	if err != nil {
		t.Fatalf("CreateCheckpoint 실패: %v", err)
	}
	m.wf.Checkpoint = &cp
	writeFile(t, "base.txt", "builder-change")
}

// assertInterruptedTempWork는 interruptedAt 기록·재개 판정·안내 줄을 검증한다.
func assertInterruptedTempWork(t *testing.T, m MainModel, dir string) {
	t.Helper()
	if _, ok := agent.ResumableTempWork(dir); !ok {
		t.Errorf("ResumableTempWork 판정 실패: %v", dirEntries(dir))
	}
	w, err := agent.ReadWork(dir)
	if err != nil {
		t.Fatalf("work.json 읽기: %v", err)
	}
	if _, err := time.Parse(time.RFC3339, w.InterruptedAt); err != nil {
		t.Errorf("interruptedAt = %q, want RFC3339", w.InterruptedAt)
	}
	if !logHas(m, "📌 승인된 기획서를 보존했습니다") {
		t.Errorf("재개 안내 로그 없음: %v", m.layout.LogPanel.Content())
	}
}

// 사용량 초과 대기 [중단] — 1단계 TEMP 업무에 interruptedAt을 기록하고 재개 안내를
// 남기며 pipeline_aborted에 resumable=true가 실린다(20261215 사고 재현).
func TestAbortDuringUsageWaitRecordsInterruptedTempWork(t *testing.T) {
	m, dir := seedStage1TempWait(t, "usage:builder")
	fake := &fakeEventSink{}
	m.events = fake

	out, _ := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonAbort})
	m = out.(MainModel)

	if m.state.Stage != model.StageIdle {
		t.Errorf("Stage = %v, want IDLE", m.state.Stage)
	}
	if !exists(agent.StagePlanPath(dir, 1)) {
		t.Errorf("stage1_TEMP.json 삭제됨: %v", dirEntries(dir))
	}
	assertInterruptedTempWork(t, m, dir)
	// 재개 안내는 중단 안내 바로 다음 줄에 온다.
	abortIdx, noticeIdx := -1, -1
	for i, l := range m.layout.LogPanel.Content() {
		if abortIdx < 0 && strings.Contains(l, "⚠️ 작업이 중단되었습니다") {
			abortIdx = i
		}
		if noticeIdx < 0 && strings.Contains(l, "📌 승인된 기획서") {
			noticeIdx = i
		}
	}
	if abortIdx < 0 || noticeIdx != abortIdx+1 {
		t.Errorf("재개 안내가 중단 안내 바로 뒤에 와야 함(abort=%d notice=%d)", abortIdx, noticeIdx)
	}
	aborted := false
	for _, e := range fake.evs {
		if e.Type == events.EventPipelineAborted {
			aborted = true
			if e.Payload["resumable"] != "true" {
				t.Errorf("pipeline_aborted payload = %v, want resumable=true", e.Payload)
			}
		}
	}
	if !aborted {
		t.Error("pipeline_aborted 이벤트 미발행")
	}
}

// [변경 유지] — 롤백 선택에서 변경을 남기고 중단해도 같은 기록·안내가 남는다.
func TestKeepChangesRecordsInterruptedTempWork(t *testing.T) {
	m, dir := seedStage1TempWait(t, workflow.PendingRollback)
	seedRollbackState(t, m)
	fake := &fakeEventSink{}
	m.events = fake

	out, _ := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonKeepChanges})
	m = out.(MainModel)

	assertInterruptedTempWork(t, m, dir)
	for _, e := range fake.evs {
		if e.Type == events.EventPipelineAborted && e.Payload["resumable"] != "true" {
			t.Errorf("pipeline_aborted payload = %v, want resumable=true", e.Payload)
		}
	}
}

// [작업 롤백] — 시작 시점으로 되돌려도 기획서는 남으므로 재개 대상으로 기록된다.
func TestRollbackRecordsInterruptedTempWork(t *testing.T) {
	m, dir := seedStage1TempWait(t, workflow.PendingRollback)
	seedRollbackState(t, m)

	out, _ := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonRollback})
	m = out.(MainModel)

	if got, _ := os.ReadFile("base.txt"); string(got) != "v1" {
		t.Errorf("base.txt = %q, want v1 (롤백 미적용)", got)
	}
	assertInterruptedTempWork(t, m, dir)
}

// 정책 거부 즉시 중단(fatal) — 기획서를 보존하는 경로에서도 기록·안내·payload가 남는다.
func TestFatalAbortRecordsInterruptedTempWork(t *testing.T) {
	m, dir := seedStage1TempWait(t, "")
	fake := &fakeEventSink{}
	m.events = fake

	m.abortPipelineFatal("정책 위반")

	assertInterruptedTempWork(t, m, dir)
	for _, e := range fake.evs {
		if e.Type == events.EventPipelineAborted {
			if e.Payload["reason"] != "policy_rejected" || e.Payload["resumable"] != "true" {
				t.Errorf("pipeline_aborted payload = %v", e.Payload)
			}
		}
	}
}

// 종료 경로의 [변경 유지] — quit으로 이어져도 기록은 남는다.
func TestKeepChangesFromQuitRecordsInterruptedTempWork(t *testing.T) {
	m, dir := seedStage1TempWait(t, workflow.PendingRollback)
	seedRollbackState(t, m)
	m.rollbackFromQuit = true

	out, cmd := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonKeepChanges})
	m = out.(MainModel)

	if cmd == nil {
		t.Error("종료 cmd가 반환되어야 함")
	}
	w, err := agent.ReadWork(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := time.Parse(time.RFC3339, w.InterruptedAt); err != nil {
		t.Errorf("interruptedAt = %q, want RFC3339", w.InterruptedAt)
	}
}

// work.json 기록 실패 — 경고 한 줄만 남고 중단 흐름은 계속된다.
func TestAbortRecordFailureKeepsAbortFlow(t *testing.T) {
	m, dir := seedStage1TempWait(t, "usage:builder")
	writeFile(t, filepath.Join(dir, "work.json"), "not json") // ReadWork 실패 유도
	fake := &fakeEventSink{}
	m.events = fake

	out, _ := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonAbort})
	m = out.(MainModel)

	if m.state.Stage != model.StageIdle {
		t.Errorf("Stage = %v, want IDLE (중단 흐름 계속)", m.state.Stage)
	}
	if logHas(m, "📌 승인된 기획서를 보존했습니다") {
		t.Errorf("기록 실패인데 재개 안내가 출력됨: %v", m.layout.LogPanel.Content())
	}
	if !logHas(m, "⚠️ 중단 업무 기록 실패") {
		t.Errorf("기록 실패 경고 없음: %v", m.layout.LogPanel.Content())
	}
	for _, e := range fake.evs {
		if e.Type == events.EventPipelineAborted && e.Payload["resumable"] == "true" {
			t.Errorf("기록 실패인데 resumable=true: %v", e.Payload)
		}
	}
}

// --- 중단 업무 이어가기 — 배너·picker·HITL 재진입(문서 29 — Task 3) ---

// seedResumableWork는 중단(재개 가능) TEMP 업무 폴더를 만든다 — work.json과 스키마
// 검증을 통과하는 stage1_TEMP.json을 갖춘다. legacy면 interruptedAt 없이 만든다
// (20261215_5adb70c_TEMP 사고 폴더와 같은 형태 — 데이터 수정 없이 인식되어야 한다).
func seedResumableWork(t *testing.T, name string, legacy bool) string {
	t.Helper()
	dir := filepath.Join(config.PlansDir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	w := workflow.Work{Version: 1, ID: strings.TrimSuffix(name, "_TEMP"), Title: "T", Origin: "build", Requirement: "원래 요구", Status: workflow.WorkActive}
	if !legacy {
		w.InterruptedAt = time.Now().Format(time.RFC3339)
	}
	if err := agent.WriteWork(dir, w); err != nil {
		t.Fatal(err)
	}
	writeFile(t, agent.StagePlanPath(dir, 1), workPlanOneStage)
	return dir
}

// Idle 배너 — 중단 업무 한 줄. 레거시(interruptedAt 없음) 폴더도 표시된다.
func TestWorkBannerShowsInterruptedWork(t *testing.T) {
	m := setupPipelineTest(t)
	seedResumableWork(t, "20261211_1a2b3c4_TEMP", true)
	m.showWorkBanner()
	if !logHas(m, "📌 중단된 업무: T (1단계 승인됨) — /works로 이어서 진행") {
		t.Errorf("중단 업무 배너 없음: %v", m.layout.LogPanel.Content())
	}
}

// Idle 배너 — active와 중단이 함께면 두 줄, 중단이 여러 개면 (외 N건).
func TestWorkBannerInterruptedMoreCount(t *testing.T) {
	m := setupPipelineTest(t)
	seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	seedResumableWork(t, "20261211_1a2b3c4_TEMP", false)
	seedResumableWork(t, "20261211_2b3c4d5_TEMP", false)
	m.showWorkBanner()
	if !logHas(m, "📌 진행 중 업무: T (1/2 완료) — /next 또는 alt+n으로 2단계") {
		t.Errorf("active 배너 없음: %v", m.layout.LogPanel.Content())
	}
	if !logHas(m, "📌 중단된 업무: T (1단계 승인됨) — /works로 이어서 진행 (외 1건)") {
		t.Errorf("중단 업무 (외 N건) 배너 없음: %v", m.layout.LogPanel.Content())
	}
}

// /works picker — active 다음 '── 중단된 업무 ──' 구분선과 '(중단됨)' 항목, 그다음 planned.
func TestWorksPickerShowsInterruptedWork(t *testing.T) {
	m := setupPipelineTest(t)
	active := seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	interrupted := seedResumableWork(t, "20261211_1a2b3c4_TEMP", false)
	planned := seedPlannedWork(t, "20261211_p_work")
	m, _ = submitInput(m, "/works")
	if m.picker == nil || m.pickerKind != pickerWork {
		t.Fatalf("업무 picker가 열리지 않음 (kind=%q)", m.pickerKind)
	}
	want := []string{active, "", interrupted, "", planned}
	if got := strings.Join(m.pickerItems, "|"); got != strings.Join(want, "|") {
		t.Fatalf("pickerItems = %v, want %v", m.pickerItems, want)
	}
	v := m.picker.View(80)
	if !strings.Contains(v, "── 중단된 업무 ──") || !strings.Contains(v, "T (중단됨)") {
		t.Errorf("picker 화면 = %q", v)
	}
	// 중단 구분선은 선택되지 않는다 — Down 한 번에 중단 항목으로 건너뛴다.
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = out.(MainModel)
	if m.picker.Index() != 2 {
		t.Errorf("Down 후 index = %d, want 2(중단 항목)", m.picker.Index())
	}
}

// /next — 중단 업무만 있으면 안내 대신 picker를 연다.
func TestNextCommandInterruptedOnlyOpensPicker(t *testing.T) {
	m := setupPipelineTest(t)
	dir := seedResumableWork(t, "20261211_1a2b3c4_TEMP", false)
	m, cmd := submitInput(m, "/next")
	if cmd != nil {
		t.Errorf("picker를 열어야 하는데 cmd = %v", cmd)
	}
	if m.picker == nil || m.pickerKind != pickerWork {
		t.Fatalf("picker가 열리지 않음: %v", m.picker)
	}
	if m.wf.Work != nil {
		t.Errorf("중단 업무를 자동 시작하면 안 됨: %+v", m.wf.Work)
	}
	if m.pickerItems[m.picker.Index()] != dir {
		t.Errorf("선택 항목 = %q, want %q", m.pickerItems[m.picker.Index()], dir)
	}
}

// /next — 자동 시작 조건(active 1·planned 0)에 중단 업무가 있으면 자동 시작 대신 picker.
func TestNextCommandAutoStartSkippedWhenInterrupted(t *testing.T) {
	m := setupPipelineTest(t)
	seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	seedResumableWork(t, "20261211_1a2b3c4_TEMP", false)
	m, cmd := submitInput(m, "/next")
	if cmd != nil {
		t.Errorf("picker를 열어야 하는데 cmd = %v", cmd)
	}
	if m.picker == nil {
		t.Fatal("picker가 열리지 않음")
	}
	if m.wf.Work != nil {
		t.Errorf("active 업무가 자동 시작됨: %+v", m.wf.Work)
	}
}

// Enter — Architect 재실행 없이 HITL 승인 화면으로 재개한다.
func TestWorkPickerEnterResumesInterruptedWork(t *testing.T) {
	m := setupPipelineTest(t)
	dir := seedResumableWork(t, "20261211_1a2b3c4_TEMP", false)
	m, _ = submitInput(m, "/works")

	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(MainModel)

	if m.picker != nil {
		t.Error("Enter 후 picker가 닫히지 않음")
	}
	if m.state.Filename != agent.StagePlanPath(dir, 1) {
		t.Errorf("state.Filename = %q, want stage1_TEMP.json", m.state.Filename)
	}
	if m.wf.Filename != agent.StagePlanPath(dir, 1) {
		t.Errorf("wf.Filename = %q", m.wf.Filename)
	}
	if m.wf.Work == nil || m.wf.Work.Dir != dir || m.wf.Work.Stage != 1 {
		t.Errorf("wf.Work = %+v, want dir=%s stage=1", m.wf.Work, dir)
	}
	if m.wf.Mode != workflow.ModeBuild {
		t.Errorf("wf.Mode = %v, want BUILD(저장 모드와 무관한 1회성)", m.wf.Mode)
	}
	if m.state.Requirement != "원래 요구" {
		t.Errorf("Requirement = %q, want work.json의 requirement", m.state.Requirement)
	}
	if !logHas(m, "🔁 중단된 업무 재개 — 보존된 기획서로 승인 단계부터") {
		t.Errorf("재개 로그 없음: %v", m.layout.LogPanel.Content())
	}
	msgs := collectMsgs(cmd)
	if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageHITL}) {
		t.Fatalf("cmd msgs = %#v, want HITL PhaseStart", msgs)
	}
	if _, ok := m.wf.StepByKind(workflow.StepArchitect); ok {
		t.Error("Architect 단계가 기록됨 — 재개는 Architect 없이 시작해야 함")
	}

	// HITL 진입 — 승인 화면·버튼은 Architect 완료 직후와 같다.
	out, _ = m.Update(msgs[0])
	m = out.(MainModel)
	if m.state.Stage != model.StageHITL || m.wf.Stage != model.StageHITL {
		t.Errorf("Stage = %v/%v, want HITL", m.state.Stage, m.wf.Stage)
	}
	if !m.layout.InputPanel.ButtonsVisible() {
		t.Error("HITL 버튼이 뜨지 않음")
	}
	if !logHas(m, "✅ 기획서 생성 완료. 검토 후 버튼을 선택하세요.") {
		t.Errorf("HITL 안내 없음: %v", m.layout.LogPanel.Content())
	}
	if _, ok := m.wf.StepByKind(workflow.StepHITL); !ok {
		t.Error("HITL 단계 미기록")
	}
}

// 재개 시 입력창 내용은 [추가 지시]로 붙는다.
func TestWorkPickerResumeExtraInstruction(t *testing.T) {
	m := setupPipelineTest(t)
	seedResumableWork(t, "20261211_1a2b3c4_TEMP", false)
	m, _ = submitInput(m, "/works")
	m.layout.InputPanel.SetValue("테스트도 추가")
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(MainModel)
	if want := "원래 요구\n[추가 지시]: 테스트도 추가"; m.wf.Requirement != want {
		t.Errorf("Requirement = %q, want %q", m.wf.Requirement, want)
	}
	if m.wf.Work == nil || m.wf.Work.Extra != "테스트도 추가" {
		t.Errorf("wf.Work = %+v", m.wf.Work)
	}
}

// 재개 뒤 [실행/승인]은 일반 파이프라인처럼 Builder로 넘어간다
// (체크포인트·Verifier·확정 리네임은 기존 흐름 그대로).
func TestResumeApproveStartsBuilder(t *testing.T) {
	m := setupPipelineTest(t)
	dir := seedResumableWork(t, "20261211_1a2b3c4_TEMP", false)
	m, _ = submitInput(m, "/works")
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(MainModel)
	msgs := collectMsgs(cmd)
	if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageHITL}) {
		t.Fatalf("cmd msgs = %#v, want HITL PhaseStart", msgs)
	}
	out, _ = m.Update(msgs[0])
	m = out.(MainModel)

	out, cmd = m.Update(layout.ButtonClickMsg{Kind: layout.ButtonApprove})
	m = out.(MainModel)
	msgs = collectMsgs(cmd)
	if len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageBuilder}) {
		t.Fatalf("cmd msgs = %#v, want Builder PhaseStart", msgs)
	}
	if m.wf.Work == nil || m.wf.Work.Dir != dir {
		t.Errorf("승인 후 wf.Work = %+v, want dir=%s", m.wf.Work, dir)
	}
}

// d 두 번 — 중단 업무는 완료 처리할 단계가 없어 동작하지 않고 안내 한 줄만 낸다.
func TestWorkPickerDOnInterruptedWork(t *testing.T) {
	m := setupPipelineTest(t)
	dir := seedResumableWork(t, "20261211_1a2b3c4_TEMP", false)
	m, _ = submitInput(m, "/works")

	out, _ := m.Update(keyD)
	m = out.(MainModel)
	out, _ = m.Update(keyD)
	m = out.(MainModel)

	if w, _ := agent.ReadWork(dir); w.Status != workflow.WorkActive {
		t.Errorf("완료 처리됨: status = %v", w.Status)
	}
	if !logHas(m, "중단된 업무는 완료 처리할 단계가 없습니다") {
		t.Errorf("안내 없음: %v", m.layout.LogPanel.Content())
	}
	if m.picker == nil {
		t.Error("picker가 닫힘 — 목록은 유지되어야 함")
	}
}

// x 두 번 — 중단 업무를 abandoned로 저장해 housekeeping 대상으로 만든다.
func TestWorkPickerXAbandonsInterruptedWork(t *testing.T) {
	m := setupPipelineTest(t)
	fake := &fakeEventSink{}
	m.events = fake
	dir := seedResumableWork(t, "20261211_1a2b3c4_TEMP", false)
	m, _ = submitInput(m, "/works")

	out, _ := m.Update(keyX)
	m = out.(MainModel)
	if w, _ := agent.ReadWork(dir); w.Status != workflow.WorkActive {
		t.Fatalf("x 한 번에 종료됨: %v", w.Status)
	}
	out, _ = m.Update(keyX)
	m = out.(MainModel)

	if w, _ := agent.ReadWork(dir); w.Status != workflow.WorkAbandoned {
		t.Errorf("status = %v, want abandoned", w.Status)
	}
	if !fake.has(events.EventWorkAbandoned) {
		t.Errorf("work_abandoned 이벤트 없음: %v", fake.evs)
	}
	if _, ok := agent.ResumableTempWork(dir); ok {
		t.Error("abandoned 뒤에도 재개 대상 — housekeeping이 정리하지 못함")
	}
	if m.picker != nil {
		t.Error("남은 업무가 없는데 picker가 열려 있음")
	}
	if !logHas(m, "ℹ️ 진행 중인 업무가 없습니다") {
		t.Errorf("안내 없음: %v", m.layout.LogPanel.Content())
	}
}

func TestAltNInPlanModeRunsOneShotBuild(t *testing.T) {
	m := pressAltP(setupPipelineTest(t))
	seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	out, _ := m.Update(altN)
	m = out.(MainModel)
	if m.wf.Mode != workflow.ModeBuild || m.mode != workflow.ModePlan {
		t.Errorf("wf.Mode=%q mode=%q", m.wf.Mode, m.mode)
	}
}

func TestIdleBannerCountsActiveOnly(t *testing.T) {
	m := setupPipelineTest(t)
	seedPlannedWork(t, "20261211_p1")
	seedPlannedWork(t, "20261211_p2")
	seedPlannedWork(t, "20261211_p3")
	m.showWorkBanner()
	if logHas(m, "📌") {
		t.Errorf("planned만 있는데 배너: %v", m.layout.LogPanel.Content())
	}
	seedActiveWork(t, "20261211_a1", workflow.WorkActive)
	seedActiveWork(t, "20261211_a2", workflow.WorkActive)
	m.showWorkBanner()
	if !logHas(m, "📌 진행 중 업무: T (1/2 완료) — /next 또는 alt+n으로 2단계 (외 1건)") {
		t.Errorf("배너 없음: %v", m.layout.LogPanel.Content())
	}
	// 시작 시에도 표시된다.
	m2 := NewMainModel(config.DefaultConfig(), config.SessionState{})
	if !logHas(m2, "📌 진행 중 업무:") {
		t.Errorf("시작 시 배너 없음: %v", m2.layout.LogPanel.Content())
	}
}

// ── 최종 리뷰 반영 ────────────────────────────────────────────────────────────

// submitAttachBuild는 평면 PLAN 기획서를 첨부해 BUILD 1단계(origin attach)를 시작한다.
func submitAttachBuild(t *testing.T, m MainModel, req string) MainModel {
	t.Helper()
	paths := seedPlanDocs(t, map[string]string{"PLAN_20260101_x.md": "# x"}, []string{"PLAN_20260101_x.md"})
	if err := m.attachPlanOrWork(paths[0]); err != nil {
		t.Fatal(err)
	}
	return submitBuild(t, m, req)
}

// 첨부로 만든 업무의 1단계를 HITL에서 중단하면 복사한 PLAN.md까지 폴더째 지운다(원본은 유지).
func TestWorkAbortAttachStage1RemovesTempDir(t *testing.T) {
	m := setupPipelineTest(t)
	m = submitAttachBuild(t, m, "첨부 구현")
	dir := m.wf.Work.Dir
	if !exists(filepath.Join(dir, "PLAN.md")) {
		t.Fatalf("PLAN.md 복사 안 됨")
	}
	writeFile(t, m.wf.Filename, workPlanOneStage)
	m.state.Stage, m.wf.Stage = model.StageHITL, model.StageHITL
	m.layout.InputPanel.ShowHITLButtons()
	m.handleButtonAction(layout.ButtonAbort)

	if exists(dir) {
		t.Errorf("첨부 업무 1단계 중단 후 TEMP 폴더가 남아 있음: %v", dirEntries(dir))
	}
	if logHas(m, "확정 파일이 든 TEMP 업무 폴더") {
		t.Errorf("경고가 나오면 안 됨: %v", m.layout.LogPanel.Content())
	}
	if !exists(filepath.Join(config.PlansDir, "PLAN_20260101_x.md")) {
		t.Error("원본 기획서가 사라짐")
	}
}

// dirEntries는 진단용 폴더 항목 이름 목록이다.
func dirEntries(dir string) []string {
	ents, _ := os.ReadDir(dir)
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

// reviseStage1은 새 BUILD 1단계를 제출하고 HITL에서 [기획수정]으로 Idle에 돌아온다.
func reviseStage1(t *testing.T, m MainModel, req string) (MainModel, string) {
	t.Helper()
	m = submitBuild(t, m, req)
	dir := m.wf.Work.Dir
	writeFile(t, m.wf.Filename, workPlanOneStage)
	m.state.Stage, m.wf.Stage = model.StageHITL, model.StageHITL
	m.layout.InputPanel.ShowHITLButtons()
	m.handleButtonAction(layout.ButtonModify)
	if m.wf.Work == nil || m.wf.Work.Dir != dir {
		t.Fatalf("[기획수정] 후 wf.Work = %+v", m.wf.Work)
	}
	return m, dir
}

// [기획수정]으로 돌아온 Idle에서 /next로 다른 업무를 이어가면 이전 1단계 TEMP 폴더를 정리한다.
func TestWorkStartStageFromReviseDiscardsPrevTempDir(t *testing.T) {
	m := setupPipelineTest(t)
	m, old := reviseStage1(t, m, "버릴 요구")
	active := seedActiveWork(t, "20261211_a_work", workflow.WorkActive)
	m, cmd := submitInput(m, "/next")
	if msgs := collectMsgs(cmd); len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageArchitect}) {
		t.Fatalf("cmd msgs = %#v", msgs)
	}
	if m.wf.Work == nil || m.wf.Work.Dir != active {
		t.Fatalf("wf.Work = %+v", m.wf.Work)
	}
	if exists(old) {
		t.Errorf("이전 TEMP 업무 폴더가 남음: %v", dirEntries(old))
	}
}

// 새 BUILD 1단계 → [기획수정] → 다른 요구사항이면 이전 TEMP 폴더를 지우고, 같은 요구사항이면 유지한다.
func TestWorkReviseStage1DifferentRequirementRemovesTempDir(t *testing.T) {
	m := setupPipelineTest(t)
	m, old := reviseStage1(t, m, "첫 요구")
	m = submitBuild(t, m, "다른 요구")
	if exists(old) {
		t.Errorf("다른 요구사항 제출 후 이전 TEMP 폴더가 남음: %v", dirEntries(old))
	}
	if m.wf.Work == nil || m.wf.Work.Dir == old || !exists(m.wf.Work.Dir) {
		t.Errorf("새 업무 = %+v", m.wf.Work)
	}

	m2 := setupPipelineTest(t)
	m2, same := reviseStage1(t, m2, "같은 요구")
	m2 = submitBuild(t, m2, "같은 요구")
	if !exists(same) || m2.wf.Work == nil || m2.wf.Work.Dir != same {
		t.Errorf("같은 요구사항인데 폴더가 바뀜/사라짐: exists=%v work=%+v", exists(same), m2.wf.Work)
	}
}

// 확정 폴더의 stage 2를 [기획수정]으로 놔둔 채 /next로 다른 업무를 이어가면, 확정 폴더는
// TEMP가 아니므로 폴더·work.json·확정 파일을 그대로 두고 버려진 stage2_TEMP.json과
// raw 덤프만 정리한다(과제3 ③ — 폴더 정리가 확정 업무를 침범하지 않는다는 회귀).
func TestWorkReviseStage2ThenNextOtherKeepsFinalDir(t *testing.T) {
	m := setupPipelineTest(t)
	a := seedActiveWork(t, "20261211_a_work", workflow.WorkActive) // [기획수정] 중인 확정 업무
	b := seedActiveWork(t, "20261211_b_work", workflow.WorkActive) // 이어갈 다른 업무
	stage2 := agent.StagePlanPath(a, 2)
	writeFile(t, stage2, workPlanOneStage)      // 버려진 stage2 TEMP 기획서
	writeFile(t, stage2+".raw.txt", "raw dump") // 스키마 실패 원문
	m.wf.Mode = workflow.ModeBuild
	m.wf.Work = &workflow.WorkRef{Dir: a, Stage: 2}
	m.state.Filename, m.wf.Filename = stage2, stage2

	m, cmd := submitInput(m, "/next")
	if cmd != nil {
		t.Fatalf("active 2개면 picker를 열어야 함: %v", cmd)
	}
	if m.picker == nil || m.pickerKind != pickerWork {
		t.Fatalf("업무 picker 미열림 (kind=%q)", m.pickerKind)
	}
	idx := slices.Index(m.pickerItems, b)
	if idx < 0 {
		t.Fatalf("pickerItems에 b 없음: %v", m.pickerItems)
	}
	for i := 0; i < idx; i++ {
		out, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = out.(MainModel)
	}
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(MainModel)

	if m.wf.Work == nil || m.wf.Work.Dir != b {
		t.Fatalf("Enter 후 wf.Work = %+v, want dir=%s", m.wf.Work, b)
	}
	if msgs := collectMsgs(cmd); len(msgs) != 1 || msgs[0] != (model.PhaseStartMsg{Phase: model.StageArchitect}) {
		t.Fatalf("cmd msgs = %#v", msgs)
	}
	if !exists(a) || !exists(filepath.Join(a, "work.json")) || !exists(filepath.Join(a, "stage1.json")) {
		t.Errorf("확정 업무 폴더·work.json·stage1.json이 유지되지 않음: %v", dirEntries(a))
	}
	if exists(stage2) || exists(stage2+".raw.txt") {
		t.Errorf("버려진 stage2 TEMP 기획서·raw가 남음: %v", dirEntries(a))
	}
	if !logHas(m, "기획수정 — 이전 기획서 정리") {
		t.Errorf("정리 로그 없음: %v", m.layout.LogPanel.Content())
	}
}
