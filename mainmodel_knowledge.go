package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/knowledge"
	"github.com/selfesteem/dev-flow/internal/logger"
	"github.com/selfesteem/dev-flow/internal/workflow"
	"github.com/selfesteem/dev-flow/rag"
)

// initKnowledge는 rag.enabled일 때 지식 저장소를 열고 스택을 감지한다.
// 열기 실패는 경고 한 줄 + 에러 로그로 남기고 계속한다(파이프라인을 막지 않는다).
func (m *MainModel) initKnowledge() {
	if !m.cfg.RAG.Enabled {
		return
	}
	stores, warns := knowledge.OpenStores(m.cfg.RAG, knowledge.ProjectDBPath(), knowledge.GlobalDBPath())
	m.knowledge = stores
	m.knowledgeStack = knowledge.DetectStack(".")
	for _, w := range warns {
		m.layout.LogPanel.AppendLine(i18n.T("kb.storeWarn", w))
		logger.LogError("knowledge", w)
	}
}

// beginKnowledgeForRequirement는 새 요구사항 제출 시 지식 상태를 준비한다.
// 요구사항·끄기 상태가 같고 이미 참조가 있으면(재실행) 기존 집합을 유지하고,
// 아니면 상태를 초기화(제외 목록 포함)한 뒤 다시 검색한다.
// PLAN 작업은 HITL 제외 토글이 [기획수정] 재실행에 반영돼야 하므로(설계 §4.2.1),
// 다시 검색한 참조에 남아 있는 이전 제외 항목은 계속 제외한다(BUILD는 기존대로 초기화).
func (m *MainModel) beginKnowledgeForRequirement(req string) {
	off := m.knowledgeOffOnce
	k := &m.wf.Knowledge
	if req == m.knowledgeReq && k.Disabled == off && len(k.Refs) > 0 {
		return
	}
	var prevExcluded []string
	if m.taskMode() == workflow.ModePlan {
		prevExcluded = k.Excluded
	}
	m.wf.Knowledge = workflow.KnowledgeState{Disabled: off}
	m.knowledgeReq = req
	m.prepareKnowledgeInitial()
	for _, id := range prevExcluded {
		for _, r := range m.wf.Knowledge.Refs {
			if r.ID == id {
				m.wf.Knowledge.Excluded = append(m.wf.Knowledge.Excluded, id)
				break
			}
		}
	}
}

// knowledgeActive는 이번 작업에 지식 검색·주입이 가능한지 돌려준다.
// "이번 작업만 끄기"(alt+k, Disabled)는 참조(주입)만 끈다 — 프로젝트 적재·Curator·실패 기록은
// m.knowledge != nil 만 본다(R1).
func (m *MainModel) knowledgeActive() bool {
	return m.knowledge != nil && !m.wf.Knowledge.Disabled
}

// prepareKnowledgeInitial은 Architect 시작 시 지식을 검색해 집합에 기록하고 알린다.
func (m *MainModel) prepareKnowledgeInitial() {
	if !m.knowledgeActive() {
		return
	}
	r, err := m.knowledge.RetrieveInitialExcluding(m.wf.Requirement, m.knowledgeStack, m.attachedEntryIDs())
	if err != nil {
		m.warnKnowledgeFailure(err)
		return
	}
	m.wf.Knowledge.AddRefs(itemRefs(r.Items))
	m.announceKnowledge("architect", r)
}

// attachedEntryIDs는 첨부 기획서 자신의 plan·result 항목 ID들이다(원문이 이미 프롬프트에 들어가므로
// 중복 주입하지 않는다). 조회 실패는 경고 한 줄 + 에러 로그 후 제외 없이 검색한다.
func (m *MainModel) attachedEntryIDs() []string {
	if m.wf.Attached == nil || m.knowledge.Project == nil {
		return nil
	}
	ids, err := knowledge.PlanEntryIDs(m.knowledge.Project, knowledge.PlanKey(config.PlansDir, m.wf.Attached.Path))
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("kb.attachQueryFail", err))
		logger.LogError("knowledge", "첨부 기획서 항목 조회 실패: "+err.Error())
		return nil
	}
	return ids
}

// prepareKnowledgeRetry는 Builder 재시도 시 추가 지식(프로젝트 failure_fix,
// 공통 build_fix)을 검색해 기존 집합에 더한다. 이미 있는 항목은 제외한다.
// 질의는 요구사항 + 판정의 이슈·수정 요청 내용만 쓴다(라벨·Verifier 원문 제외 — C2-d, I1).
func (m *MainModel) prepareKnowledgeRetry(verdict agent.Verdict) {
	if !m.knowledgeActive() {
		return
	}
	req := m.wf.BaseRequirement
	if req == "" {
		req = m.wf.Requirement
	}
	have := make([]string, 0, len(m.wf.Knowledge.Refs))
	for _, r := range m.wf.Knowledge.Refs {
		have = append(have, r.ID)
	}
	r, err := m.knowledge.RetrieveRetry(req, knowledge.RetryFeedback(verdict), m.knowledgeStack, have)
	if err != nil {
		m.warnKnowledgeFailure(err)
		return
	}
	m.wf.Knowledge.AddRefs(itemRefs(r.Items))
	m.announceKnowledge("builder", r)
}

// knowledgeSection은 단계별로 저장된 집합을 해석해 프롬프트 섹션을 만든다.
// 검색은 하지 않는다(저장된 집합 재사용). 비면 ""(프롬프트 원형).
func (m MainModel) knowledgeSection(stage string) string {
	if m.knowledge == nil || m.wf.Knowledge.Disabled {
		return ""
	}
	return m.formatKnowledgeRefs(m.wf.Knowledge.ForStage(stage))
}

// plannerKnowledgeSection은 PLAN 기획 단계용 섹션이다(architect 대상 중 HITL 제외 목록 반영).
func (m MainModel) plannerKnowledgeSection() string {
	if m.knowledge == nil || m.wf.Knowledge.Disabled {
		return ""
	}
	return m.formatKnowledgeRefs(m.wf.Knowledge.ForPlanner())
}

func (m MainModel) formatKnowledgeRefs(refs []workflow.KnowledgeRef) string {
	if len(refs) == 0 {
		return ""
	}
	section, _ := knowledge.FormatSection(m.knowledge.Resolve(refs), m.knowledge.Cfg.MaxChars)
	return section
}

func (m MainModel) plannerPrompt() string {
	return workflow.AppendKnowledge(workflow.PlannerPrompt(m.wf.Requirement), m.plannerKnowledgeSection())
}

// architectPrompt는 Architect 프롬프트다. 업무 2단계 이상이면 [진행 중 업무] 섹션을 첨부 섹션 뒤에
// 덧붙인다 — 업무가 없거나 1단계면 기존과 바이트 단위로 같다(문서 29 4.5).
func (m MainModel) architectPrompt() string {
	prompt := workflow.ArchitectPromptWithAttachment(m.wf.Requirement, m.wf.Attached)
	if section := m.workArchitectSection(); section != "" {
		prompt += "\n\n" + section
	}
	return workflow.AppendKnowledge(prompt, m.knowledgeSection("architect"))
}

func (m MainModel) verifierPrompt() string {
	return workflow.AppendKnowledge(workflow.VerifierPrompt(m.state.Filename), m.knowledgeSection("verifier"))
}

// recordStageInjection은 Builder/Verifier 실행 시 실제로 주입되는 항목을 저장소에 기록한다.
func (m *MainModel) recordStageInjection(stage string) {
	if !m.knowledgeActive() {
		return
	}
	var projectIDs, globalIDs []string
	for _, r := range m.wf.Knowledge.ForStage(stage) {
		if r.Scope == "global" {
			globalIDs = append(globalIDs, r.ID)
		} else {
			projectIDs = append(projectIDs, r.ID)
		}
	}
	m.recordInjection(stage, projectIDs, globalIDs)
}

func (m *MainModel) recordInjection(stage string, projectIDs, globalIDs []string) {
	if m.knowledge.Project != nil {
		if err := m.knowledge.Project.RecordInjection(m.state.SessionID, stage, projectIDs); err != nil {
			logger.LogError("knowledge", "injection 기록 실패: "+err.Error())
		}
	}
	if m.knowledge.Global != nil {
		if err := m.knowledge.Global.RecordInjection(m.state.SessionID, stage, globalIDs); err != nil {
			logger.LogError("knowledge", "injection 기록 실패: "+err.Error())
		}
	}
}

// warnEmbeddingFallback은 임베딩 차단기가 이번 작업에서 처음 열렸을 때 경고 한 줄·에러 로그·
// knowledge_embedding_fallback 이벤트를 남긴다(작업당 1회 — 차단기는 resetWorkflow 에서 닫힌다).
func (m *MainModel) warnEmbeddingFallback(stage string, cause error) {
	m.layout.LogPanel.AppendLine(i18n.T("kb.embedServerDown"))
	msg := "임베딩 실패 — 이번 작업 키워드 검색으로 대체"
	reason := ""
	if cause != nil {
		reason = cause.Error()
		msg += ": " + reason
	}
	logger.LogError("knowledge", msg)
	m.emitEvent(events.EventKnowledgeEmbeddingFallback, "", "", map[string]string{"stage": stage, "error": reason})
}

// embedKnowledgeEntries는 차단기를 존중해 항목을 임베딩한다. 실패는 에러 로그만(처음 열리면 경고 1회).
func (m *MainModel) embedKnowledgeEntries(stage string, store *rag.Store, entries []rag.Entry) {
	if m.knowledge == nil {
		return
	}
	tripped, err := m.knowledge.EmbedEntries(store, entries)
	if err != nil {
		logger.LogError("knowledge", "임베딩 실패: "+err.Error())
	}
	if tripped {
		m.warnEmbeddingFallback(stage, err)
	}
}

// announceKnowledge는 새로 검색된 항목을 로그·이벤트·injections에 남긴다.
func (m *MainModel) announceKnowledge(stage string, r knowledge.Retrieval) {
	if r.EmbedFallback {
		m.warnEmbeddingFallback(stage, r.EmbedErr)
	}
	if len(r.Items) == 0 {
		return
	}
	proj, glob := 0, 0
	var projectIDs, globalIDs, allIDs, scores []string
	for _, it := range r.Items {
		allIDs = append(allIDs, it.Ref.ID)
		scores = append(scores, strconv.FormatFloat(it.Ref.Score, 'f', 3, 64))
		if it.Ref.Scope == "global" {
			glob++
			if hasStage(it.Ref.Stages, stage) {
				globalIDs = append(globalIDs, it.Ref.ID)
			}
		} else {
			proj++
			if hasStage(it.Ref.Stages, stage) {
				projectIDs = append(projectIDs, it.Ref.ID)
			}
		}
	}
	m.layout.LogPanel.AppendLine(i18n.T("kb.referenced", len(r.Items), proj, glob, r.Mode))
	for _, it := range r.Items {
		m.layout.LogPanel.AppendLine("   - " + it.Ref.Title)
	}
	m.recordInjection(stage, projectIDs, globalIDs)
	m.emitEvent(events.EventKnowledgeInjected, "", "", map[string]string{
		"stage":  stage,
		"ids":    strings.Join(allIDs, ","),
		"scores": strings.Join(scores, ","),
		"mode":   string(r.Mode),
	})
}

func (m *MainModel) warnKnowledgeFailure(err error) {
	m.layout.LogPanel.AppendLine(i18n.T("kb.searchFail", err))
	logger.LogError("knowledge", "검색 실패: "+err.Error())
}

// toggleKnowledgeOff는 Idle에서 이번 작업만 지식 참조(주입)를 끄거나 다시 켠다.
// 끈 작업도 완료 시 프로젝트 저장소 적재·Curator 는 그대로 수행한다(R1).
func (m *MainModel) toggleKnowledgeOff() {
	m.knowledgeOffOnce = !m.knowledgeOffOnce
	if m.knowledgeOffOnce {
		m.layout.LogPanel.AppendLine(i18n.T("kb.toggleOff"))
	} else {
		m.layout.LogPanel.AppendLine(i18n.T("kb.toggleOn"))
	}
}

// printKnowledgeList는 HITL 화면에 주입 지식 목록을 출력한다(참조가 없으면 생략).
func (m *MainModel) printKnowledgeList() {
	for _, l := range knowledge.FormatHITLList(m.wf.Knowledge) {
		m.layout.LogPanel.AppendLine(l)
	}
}

// toggleKnowledgeExclusion은 HITL에서 '1'~'9'(1~9번), 'a'~'z'(10번~)로 해당 번호 항목의
// Builder/Verifier 전달 제외를 토글한다. 번호는 Refs 순서다(knowledge.HITLKeyIndex).
// 범위 밖 키는 조용히 무시한다.
func (m *MainModel) toggleKnowledgeExclusion(r rune) {
	i, ok := knowledge.HITLKeyIndex(r)
	if !ok || i >= len(m.wf.Knowledge.Refs) {
		return
	}
	m.wf.Knowledge.ToggleExcluded(m.wf.Knowledge.Refs[i].ID)
	m.printKnowledgeList()
	m.saveSessionState("hitl", false)
}

func itemRefs(items []knowledge.Item) []workflow.KnowledgeRef {
	refs := make([]workflow.KnowledgeRef, 0, len(items))
	for _, it := range items {
		refs = append(refs, it.Ref)
	}
	return refs
}

func hasStage(stages []string, s string) bool {
	for _, v := range stages {
		if v == s {
			return true
		}
	}
	return false
}

// recordVerifierFailure는 Verifier 실패 한 번을 지식 상태에 반영한다: 피드백을 Failures에
// 보관하고, 이번 작업에서 Builder·Verifier에 주입된 공통 항목의 suspect_count를
// 항목당 1회만 올린다(SuspectMarked로 중복 방지). 반드시 재시도 지식 추가 전에 호출한다.
func (m *MainModel) recordVerifierFailure(feedback string) {
	if m.knowledge == nil { // 참조를 끈 작업도 Failures 는 적재·Curator 용으로 기록(R1)
		return
	}
	m.wf.Knowledge.RecordFailure(feedback)
	m.recordRuleOutcome(false)
	if m.knowledge.Global == nil {
		return
	}
	targets := knowledge.SuspectTargets(m.wf.Knowledge)
	if len(targets) == 0 {
		return
	}
	if err := m.knowledge.Global.IncrementSuspect(targets); err != nil {
		logger.LogError("knowledge", "suspect 증가 실패: "+err.Error())
		return
	}
	m.wf.Knowledge.SuspectMarked = append(m.wf.Knowledge.SuspectMarked, targets...)
}

// usedRuleIDs returns the shared entries that actually reach the Builder or
// Verifier prompt of the current task: entries the user excluded on the plan
// approval screen and entries dropped by the prompt size cap are not used.
func (m MainModel) usedRuleIDs() []string {
	if !m.knowledgeActive() {
		return nil
	}
	seen := map[string]bool{}
	var ids []string
	for _, stage := range []string{"builder", "verifier"} {
		_, used := knowledge.FormatSection(m.knowledge.Resolve(m.wf.Knowledge.ForStage(stage)), m.knowledge.Cfg.MaxChars)
		for _, it := range used {
			if it.Ref.Scope == "global" && !seen[it.Ref.ID] {
				seen[it.Ref.ID] = true
				ids = append(ids, it.Ref.ID)
			}
		}
	}
	return ids
}

// recordRuleOutcome stores the verification result of the current task for
// the shared entries it used. The store keys results by task, so retries and
// a resumed session never count the same task twice, and a task that stops
// before any result (cancelled, usage limit) is not counted at all.
func (m *MainModel) recordRuleOutcome(passed bool) {
	if m.knowledge == nil || m.knowledge.Global == nil {
		return
	}
	workID := m.state.SessionID // sessions saved without task history
	if n := len(m.wf.Tasks); n > 0 {
		workID = m.wf.Tasks[n-1].ID
	}
	if err := m.knowledge.Global.RecordOutcome(workID, m.usedRuleIDs(), passed); err != nil {
		logger.LogError("knowledge", "검증 결과 기록 실패: "+err.Error())
	}
}

// ingestCompletedKnowledge는 검증을 통과한 작업을 프로젝트 저장소에 적재한다.
// 실패는 경고 한 줄 + 에러 로그로만 남기고 파이프라인을 막지 않는다.
// 임베딩 실패는 에러 로그만 남긴다(벡터 없는 항목은 reindex 대상).
func (m *MainModel) ingestCompletedKnowledge(t knowledge.CompletedTask) {
	if m.knowledge == nil || m.knowledge.Project == nil { // 참조를 끈 작업도 적재(R1)
		return
	}
	t.Failures = m.wf.Knowledge.Failures
	// Curator가 failure_fix를 맡는 경우(활성 + 호출 조건 충족)는 폴백 적재를 건너뛴다.
	// Failures가 비면 빈 본문 항목이 되므로 폴백도 만들지 않는다.
	withFailureFix := t.Attempts > 1 && len(t.Failures) > 0 &&
		!(m.curatorEnabled() && knowledge.NeedsCurator(t.Attempts, t.Verdict))
	entries, err := knowledge.IngestCompleted(m.knowledge.Project, t, withFailureFix)
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("kb.saveFail", err))
		logger.LogError("knowledge", "적재 실패: "+err.Error())
		return
	}
	m.embedKnowledgeEntries("ingest", m.knowledge.Project, entries)
	m.layout.LogPanel.AppendLine(i18n.T("kb.savedCount", len(entries)))
}

// CuratorDoneMsg는 백그라운드 Curator 실행 결과다. 어느 Stage에서 도착해도 처리한다.
// (internal/model 에 두면 knowledge → agent → model 순환이 생겨 루트 패키지에 정의한다.)
type CuratorDoneMsg struct {
	Output   string
	Stderr   string
	ExitCode int
	Err      error
	Input    knowledge.CuratorInput
	LogPath  string // 원문 저장 경로(저장 실패 시 "")
}

// curatorTimeout은 Curator 1회 실행 제한이다(설계 판단: 5분). 테스트에서 줄인다.
var curatorTimeout = 5 * time.Minute

var curatorInputDir = filepath.Join(config.LogsDir, "curator")

// curatorEnabled는 지식 저장소가 열려 있고 curator 에이전트가 설정된 경우만 true 다.
// 이번 작업 참조 끄기(Disabled)와 무관하다(R1).
func (m MainModel) curatorEnabled() bool {
	return m.knowledge != nil && m.cfg.Agents["curator"].Cmd != ""
}

// maybeStartCurator는 Verifier 통과 직후 호출한다. 호출 조건(NeedsCurator)이면 입력을 값으로
// 확정·저장하고 백그라운드 Cmd 를 돌려준다. 아니면 nil.
func (m *MainModel) maybeStartCurator(verdict agent.Verdict) tea.Cmd {
	attempts := m.passAttempts()
	if !m.curatorEnabled() || !knowledge.NeedsCurator(attempts, verdict) || m.wf.Filename == "" {
		return nil
	}
	requirement := m.wf.BaseRequirement
	if requirement == "" {
		requirement = m.wf.Requirement
	}
	in := knowledge.CuratorInput{
		Requirement: requirement, PlanPath: m.wf.Filename, Project: absProjectDir(),
		Failures: append([]string(nil), m.wf.Knowledge.Failures...),
		Final:    verdict, Stack: append([]string(nil), m.knowledgeStack...), Attempts: attempts,
	}
	if content, err := os.ReadFile(m.wf.Filename); err == nil {
		in.PlanTitle, in.PlanSummary, _ = agent.PlanPreview(string(content))
	}
	if _, err := knowledge.SaveCuratorInput(curatorInputDir, in); err != nil {
		logger.LogError("curator", "입력 저장 실패: "+err.Error())
	}
	m.layout.LogPanel.AppendLine(i18n.T("kb.curatorRunning"))
	ctx, cancel := context.WithTimeout(context.Background(), curatorTimeout)
	if m.curatorCancels == nil {
		m.curatorCancels = map[string]context.CancelFunc{}
	}
	if prev, ok := m.curatorCancels[in.PlanPath]; ok {
		prev() // 같은 기획서로 다시 시작하면 이전 실행은 끊는다
	}
	m.curatorCancels[in.PlanPath] = cancel
	return runCuratorCmd(ctx, cancel, m.cfg.Agents["curator"], in)
}

// cancelCurators는 실행 중인 모든 Curator 를 취소한다(앱 종료 시 고아 프로세스 방지 — M5).
func (m *MainModel) cancelCurators() {
	for plan, cancel := range m.curatorCancels {
		cancel()
		delete(m.curatorCancels, plan)
	}
}

func absProjectDir() string {
	wd, _ := os.Getwd()
	return wd
}

// runCuratorCmd는 Curator 를 캡처 모드로 실행하고 원문을 실행 로그에 남긴 뒤 CuratorDoneMsg 를 돌려준다.
// ctx 는 호출부(MainModel)가 취소 함수를 보관해 종료 시 끊을 수 있게 만든 것이다.
func runCuratorCmd(ctx context.Context, cancel context.CancelFunc, cfg config.AgentConfig, in knowledge.CuratorInput) tea.Cmd {
	return func() tea.Msg {
		defer cancel()
		res, err := agent.RunCapture(ctx, cfg, knowledge.CuratorPrompt(in))
		msg := CuratorDoneMsg{Output: res.Stdout, Stderr: res.Stderr, ExitCode: res.ExitCode, Err: err, Input: in}
		msg.LogPath = knowledge.SaveCuratorLog(filepath.Join(config.LogsDir, "executions"), res, err)
		if msg.LogPath == "" {
			logger.LogError("curator", "실행 로그 저장 실패")
		}
		return msg
	}
}

// handleCuratorDone은 Curator 결과를 적재한다. 상태 전이는 하지 않고 실패는 경고 한 줄로 끝낸다.
// 성공 문구의 n 은 새로 추가된 후보 수(added)다 — 전부 병합·억제되면 0건이라 줄을 생략한다.
func (m *MainModel) handleCuratorDone(msg CuratorDoneMsg) {
	delete(m.curatorCancels, msg.Input.PlanPath) // 끝난 Curator 의 cancel 은 자기 goroutine 이 이미 호출했다
	if m.knowledge == nil {
		return
	}
	in := msg.Input
	var parseErr error
	var out knowledge.CuratorOutput
	reason := "parse"
	switch {
	case msg.Err != nil:
		parseErr, reason = msg.Err, "error"
	case msg.ExitCode != 0:
		parseErr, reason = fmt.Errorf("curator 종료 코드 %d", msg.ExitCode), "exit_code"
	default:
		out, parseErr = knowledge.ParseCuratorOutput(msg.Output)
	}
	if parseErr != nil {
		m.curatorFailed(msg, parseErr, reason)
		m.curatorFallback(msg)
		return
	}
	src := rag.Source{Project: in.Project, Plan: knowledge.PlanKey(config.PlansDir, in.PlanPath), ExecLog: msg.LogPath, At: time.Now()}
	added, _, _, pf, err := knowledge.ApplyCuratorOutput(m.knowledge.Global, m.knowledge.Project, out, src)
	if err != nil {
		m.curatorFailed(msg, err, "apply")
		m.curatorFallback(msg)
		return
	}
	if pf != nil { // Curator 가 만든 프로젝트 failure_fix 도 임베딩(차단기 존중 — M4)
		m.embedKnowledgeEntries("curator", m.knowledge.Project, []rag.Entry{*pf})
	}
	if added > 0 {
		m.layout.LogPanel.AppendLine(i18n.T("kb.curatorAdded", added))
	}
	if out.ProjectFix == nil {
		m.curatorFallback(msg)
	}
}

func (m *MainModel) curatorFailed(msg CuratorDoneMsg, cause error, reason string) {
	lines := strings.Split(msg.Output, "\n")
	lines = append(lines, strings.Split(msg.Stderr, "\n")...)
	if msg.Err != nil {
		lines = append(lines, msg.Err.Error())
	}
	suffix := ""
	if _, hit := workflow.DetectUsageLimit(lines); hit {
		suffix = i18n.T("kb.curatorUsageLimitSuffix")
		reason = "usage_limit"
	}
	m.layout.LogPanel.AppendLine(i18n.T("kb.curatorFail", relPlanPath(msg.Input.PlanPath), suffix))
	logger.LogError("curator", fmt.Sprintf("실패: %v (원문: %s)", cause, msg.LogPath))
	// 늦게 도착한 메시지일 수 있으므로 식별 정보는 현재 작업이 아닌 메시지 입력에서 가져온다.
	// emitEvent 는 현재 작업의 TaskID 를 붙이므로 쓰지 않고 TaskID 를 비워 직접 발행한다.
	if m.events != nil {
		_ = m.events.Emit(events.Event{
			Ts: time.Now(), Type: events.EventKnowledgeCuratorFailed,
			Payload: map[string]string{"plan": knowledge.PlanKey(config.PlansDir, msg.Input.PlanPath), "reason": reason, "log_path": msg.LogPath},
		})
	}
}

// curatorFallback은 Curator 가 project_fix 를 주지 못했을 때 기존 방식의 failure_fix 를 적재한다.
func (m *MainModel) curatorFallback(msg CuratorDoneMsg) {
	if m.knowledge.Project == nil {
		return
	}
	e, err := knowledge.IngestFallbackFailureFix(m.knowledge.Project, msg.Input, msg.LogPath, time.Now())
	if err != nil {
		logger.LogError("knowledge", "대체 failure_fix 적재 실패: "+err.Error())
		return
	}
	if e == nil {
		return
	}
	m.embedKnowledgeEntries("curator", m.knowledge.Project, []rag.Entry{*e})
}

func relPlanPath(p string) string {
	if wd, err := os.Getwd(); err == nil && filepath.IsAbs(p) {
		if r, err := filepath.Rel(wd, p); err == nil {
			return r
		}
	}
	return p
}

// idleTitle은 Idle 로그 제목을 돌려준다. 공통 저장소에 검토 대기(pending+deferred)
// 후보가 있으면 건수를 덧붙이고, 시작 확인에서 새 버전이 있으면 업데이트 배지를
// 붙인다(T4). 저장소가 없거나 조회 실패면 기본 제목.
func (m MainModel) idleTitle() string {
	title := i18n.T("idle.title")
	if m.knowledge != nil && m.knowledge.Global != nil {
		if n, err := m.knowledge.Global.Count(rag.ListFilter{Statuses: []rag.Status{rag.StatusPending, rag.StatusDeferred}}); err == nil && n > 0 {
			title = i18n.T("idle.reviewCount", i18n.T("idle.title"), n)
		}
	}
	if m.updateAvailable {
		title += i18n.T("idle.updateSuffix")
	}
	return title
}

// setIdleTitle은 Idle 로그 제목을 모드 접두와 함께 갱신한다(PLAN: [PLAN]·213, BUILD: [BUILD]·46).
// 첨부 대기 중이면 첨부 파일명을, [이어서 구현] 대기면 1회성 BUILD 표시를 붙인다.
func (m *MainModel) setIdleTitle() {
	if m.oneShotBuild {
		m.layout.SetLogTitle(i18n.T("idle.badgeOneShotAttach")+m.pendingAttach.Name()+" · "+m.idleTitle(), lipgloss.Color("46"))
		return
	}
	if m.isPlanTask() {
		m.layout.SetLogTitle(i18n.T("idle.badgePlan")+m.idleTitle(), planTitleColor)
		return
	}
	prefix := i18n.T("idle.badgeBuild")
	if m.pendingAttach != nil {
		prefix += i18n.T("idle.badgeAttach") + m.pendingAttach.Name() + " · "
	}
	m.layout.SetLogTitle(prefix+m.idleTitle(), lipgloss.Color("46"))
}
