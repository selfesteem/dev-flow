package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/gen2brain/beeep"
	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/git"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/knowledge"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/logger"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// PLAN 모드: Markdown 기획서만 작성한다(Builder·Verifier·Curator·_RESULT.json 없음).
// 흐름: planner 실행 → 형식 검증 → HITL → 승인 시 리네임·지식 적재 → (옵션) md 하나만 커밋 → 완료 버튼.

// planTitleColor는 PLAN 모드 제목 색이다(BUILD는 기존 46).
const planTitleColor = lipgloss.Color("213")

// taskMode는 현재 작업의 모드다. 작업이 없으면(wf.Mode 빈 값) 저장된 모드를 따른다.
func (m *MainModel) taskMode() workflow.Mode {
	if m.wf.Mode != "" {
		return m.wf.Mode
	}
	return m.mode
}

// isPlanTask는 현재 작업이 PLAN 모드인지 돌려준다.
func (m *MainModel) isPlanTask() bool {
	return m.taskMode() == workflow.ModePlan
}

// toggleMode는 Idle에서 BUILD/PLAN을 바꾸고 .dev-flow/mode에 저장한다(저장 실패는 경고만).
// [기획수정]으로 돌아온 Idle에서도 바뀐 모드로 재제출되도록 남아 있는 작업 모드를 비운다.
func (m *MainModel) toggleMode() {
	if m.mode == workflow.ModePlan {
		m.mode = workflow.ModeBuild
	} else {
		m.mode = workflow.ModePlan
	}
	m.wf.Mode = ""
	if m.mode == workflow.ModePlan && m.pendingAttach != nil {
		m.pendingAttach = nil // PLAN 작업에는 첨부가 쓰이지 않는다
		m.pendingWork = ""
		m.layout.LogPanel.AppendLine(i18n.T("plan.attachDetached"))
	}
	if err := config.SaveMode(m.mode); err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("plan.modeSaveFail", err))
		logger.LogError("mode", err.Error())
	}
	if m.mode == workflow.ModePlan {
		m.layout.LogPanel.AppendLine(i18n.T("plan.modePlan"))
	} else {
		m.layout.LogPanel.AppendLine(i18n.T("plan.modeBuild"))
	}
	m.emitEvent(events.EventModeChanged, "", "", map[string]string{"mode": string(m.mode)})
	m.setIdleTitle()
}

func (m MainModel) runPlanner(sink agent.LineSink) tea.Cmd {
	return agent.RunAgentContext(context.Background(), m.activeAgent("planner"), m.plannerPrompt(), m.state.Filename, "planner", sink)
}

// handlePlannerDone은 planner 정상 종료(exit 0) 처리다. `| tee` 파이프 때문에 실패도
// exit 0으로 보이므로 형식 검증 실패 시 사용량 한도 문구를 먼저 검사한다.
func (m *MainModel) handlePlannerDone(msg model.AgentDoneMsg) tea.Cmd {
	content, readErr := os.ReadFile(m.wf.Filename)
	if readErr != nil {
		content = nil
	}
	if docErr := agent.ValidatePlanDoc(string(content)); docErr != nil {
		if line, hit := m.detectUsageLimit(msg.ErrorLog, strings.Split(string(content), "\n")); hit {
			m.enterUsageLimitPause(msg.Agent, msg.ExitCode, msg.ErrorLog, line)
			return nil
		}
		return m.planInvalidCmd(content, readErr, docErr)
	}
	doc := agent.NormalizePlanDoc(string(content))
	if doc != string(content) {
		if err := os.WriteFile(m.wf.Filename, []byte(doc), 0o644); err != nil {
			m.layout.LogPanel.AppendLine(i18n.T("plan.saveCleanedFail", err))
			logger.LogError("plan_doc_normalize", fmt.Sprintf("%s: %v", m.wf.Filename, err))
		}
	}
	if title, head := agent.PlanDocPreview(doc); title != "" {
		m.layout.LogPanel.AppendLine(i18n.T("plan.title", title))
		for _, l := range head {
			m.layout.LogPanel.AppendLine("   " + l)
		}
	}
	return m.architectPassedCmd(msg.ExitCode)
}

// completePlanDoc은 PLAN HITL 승인 처리다: 최종 이름으로 리네임(업무 폴더면 폴더 확정 +
// PLAN_TEMP.md→PLAN.md + work.json 갱신) → 프로젝트 지식 적재 → 이벤트 →
// gitAutoCommit이면 기획서(업무 폴더면 PLAN.md·work.json)만 커밋 검토, 아니면 바로 완료 버튼.
func (m *MainModel) completePlanDoc() tea.Cmd {
	src := m.wf.Filename
	content, err := os.ReadFile(src)
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("plan.readFailSkip", err))
		logger.LogError("plan_doc_finalize", fmt.Sprintf("%s: %v", src, err))
		m.abortPipeline(true) // 저장할 기획서가 없다 — 완료 버튼 없이 Idle로
		return nil
	}
	// 커밋 검토 중 종료 후 복구된 세션은 이미 확정된(TEMP가 아닌) 기획서로 HITL에 돌아온다.
	// 이때는 다시 리네임하거나 지식을 중복 적재하지 않는다.
	finalized := !agent.IsTempPlanFile(src)
	final := src
	switch {
	case finalized:
	case m.wf.Work != nil:
		final = m.finalizePlanWork(src, string(content))
	default: // 업무 폴더 이전 세션(Work 없음) — 기존 평면 이름으로 확정
		final = agent.UniquePlanPath(src, agent.SummarizePlanDocFilename(src, string(content)))
		if err := os.Rename(src, final); err != nil {
			m.layout.LogPanel.AppendLine(i18n.T("work.renameFail", err))
			logger.LogError("plan_doc_finalize", fmt.Sprintf("rename %s -> %s: %v", src, final, err))
			final = src
		}
	}
	m.wf.Filename = final
	m.state.Filename = final
	m.layout.LogPanel.AppendLine(i18n.T("plan.saved", m.workPlanLabel(final)))
	m.emitEvent(events.EventPlanDocSaved, "", "", map[string]string{"plan": knowledge.PlanKey(config.PlansDir, final)})

	requirement := m.wf.BaseRequirement
	if requirement == "" {
		requirement = m.wf.Requirement
	}
	if !finalized {
		m.ingestPlanDoc(knowledge.PlanDocTask{PlanPath: final, Content: string(content), Requirement: requirement, At: time.Now()})
	}

	if m.wf.GitAutoCommit {
		// 커밋 검토 중 종료돼도 복구 시 최종 이름의 기획서로 다시 승인할 수 있게 저장한다.
		m.saveSessionState(config.StageHITL, false)
		// BUILD(syncWorkflow)와 같이 커밋 검토 단계로 먼저 옮긴다 — 검토 수집이 실패해
		// GitCommitDoneMsg{false}로 버튼만 복구돼도 [커밋 생략]이 동작해야 한다.
		m.wf.Stage = model.StageConfirmCommit
		m.state.Stage = model.StageConfirmCommit
		return m.runPlanCommitReview()
	}
	m.wf.CompleteTask(workflow.TaskCompleted)
	beeep.Notify(i18n.T("log.notifyDoneTitle"), i18n.T("plan.notifySavedBody", final), "")
	m.showPlanDone(final)
	return nil
}

// ingestPlanDoc은 확정된 기획서를 프로젝트 저장소에 적재한다. 실패는 경고 한 줄 + 에러 로그.
func (m *MainModel) ingestPlanDoc(t knowledge.PlanDocTask) {
	if m.knowledge == nil || m.knowledge.Project == nil { // 참조를 끈 작업도 적재(R1)
		return
	}
	entries, err := knowledge.IngestPlanDoc(m.knowledge.Project, t)
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("kb.saveFail", err))
		logger.LogError("knowledge", "기획서 적재 실패: "+err.Error())
		return
	}
	m.embedKnowledgeEntries("ingest", m.knowledge.Project, entries)
	m.layout.LogPanel.AppendLine(i18n.T("kb.savedCount", len(entries)))
}

// showPlanDone은 PLAN 작업을 정리하고 Idle에서 [완료]/[이어서 구현] 버튼을 띄운다.
func (m *MainModel) showPlanDone(final string) {
	m.clearSessionState()
	m.resetWorkflow()
	m.state.Stage = model.StageIdle
	m.state.Requirement = ""
	m.state.Filename = ""
	m.state.RetryCount = 0
	m.state.SpinnerActive = false
	m.lastPlanDoc = final
	m.layout.InputPanel.Reset()
	m.layout.InputPanel.Blur()
	m.layout.LogPanel.AppendLine(i18n.T("plan.done", filepath.Base(final)))
	m.layout.InputPanel.ShowPlanDoneButtons()
	m.setIdleTitle()
}

// runPlanCommitReview는 PLAN 커밋 검토 데이터다 — 기획서 md(업무 폴더면 PLAN.md·work.json)만
// 커밋 대상이고, 그 밖의 변경은 커밋에 포함되지 않음을 알린다. 변경 요약은 같은 대상 경로
// 기준으로 계산한다(문서 18 결정 1·3).
// 대상 경로에 변경이 없으면(복구된 세션에서 이미 커밋된 기획서를 다시 승인하는 경우)
// CommitNothingMsg로 push/완료로 직행한다.
func (m MainModel) runPlanCommitReview() tea.Cmd {
	paths := m.planCommitPaths()
	return func() tea.Msg {
		if targets, err := git.PathTargets(paths); err == nil && len(targets) == 0 {
			ahead, aheadErr := git.AheadOfUpstream()
			if aheadErr != nil {
				return model.CommitNothingMsg{Ahead: ahead, AheadErr: aheadErr.Error()}
			}
			return model.CommitNothingMsg{Ahead: ahead}
		}
		others, err := git.OtherChanges(paths)
		if err != nil {
			return model.GitCommitDoneMsg{Success: false, Error: err.Error()}
		}
		changes := make([]string, 0, len(paths))
		for _, p := range paths {
			changes = append(changes, "A "+p)
		}
		msg := model.CommitReviewMsg{Changes: changes, Excluded: others}
		if targets, err := git.PathTargets(paths); err != nil {
			msg.StatErr = err.Error()
		} else if lines, err := git.DiffStat(targets); err != nil {
			msg.StatErr = err.Error()
		} else {
			msg.Stat = git.FormatStat(lines)
		}
		return msg
	}
}

// runPlanCommitExecute는 기획서 md 경로(업무 폴더면 PLAN.md·work.json)만 커밋한다. 메시지는
// 사용자가 수정했으면 그 값을 쓰고(문서 18 결정 6), 아니면 기본 "docs: {파일명 또는 폴더명}"이다.
func (m MainModel) runPlanCommitExecute() tea.Cmd {
	paths := m.planCommitPaths()
	message := m.commitMessage()
	return func() tea.Msg {
		_, outcome, detail := git.ExecuteCommitPaths(message, paths)
		if outcome == git.CommitOK {
			return model.GitCommitDoneMsg{Success: true}
		}
		return model.GitCommitDoneMsg{Success: false, Error: detail}
	}
}

// maxAttachBytes는 첨부 기획서 크기 상한이다. 프롬프트는 환경변수(DEV_FLOW_PROMPT, sh -c)로
// 전달되고 Linux는 환경 문자열 하나를 128KiB로 제한하므로 여유를 두고 첨부 시점에 거절한다.
const maxAttachBytes = 100_000

// attachPlan은 기획서를 읽어 크기를 검사한 뒤 내용 스냅샷을 pendingAttach에 담는다.
// 이후 원본이 바뀌거나 지워져도 첨부 내용은 그대로다. 실패하면 첨부를 바꾸지 않고 에러를 돌려준다.
func (m *MainModel) attachPlan(path string) error {
	att, err := loadAttachment(path)
	if err != nil {
		return err
	}
	m.pendingAttach = att
	m.layout.LogPanel.AppendLine(i18n.T("plan.attachLog", m.pendingAttach.Name()))
	m.emitEvent(events.EventPlanAttached, "", "", map[string]string{"plan": m.pendingAttach.Name(), "bytes": fmt.Sprint(len(att.Content))})
	return nil
}

// loadAttachment는 기획서를 읽어 크기를 검사한 첨부 스냅샷을 만든다(attachPlan·startWorkStage 공용).
func loadAttachment(path string) (*workflow.AttachedPlan, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("plan.attachReadErr"), err)
	}
	if len(b) > maxAttachBytes {
		return nil, fmt.Errorf("%s", i18n.T("plan.attachOversizeErr", filepath.Base(path), len(b), maxAttachBytes))
	}
	return &workflow.AttachedPlan{Path: path, Content: string(b)}, nil
}

// attachLabel은 첨부 목록의 표시 이름이다. 업무 폴더의 PLAN.md는 "{업무 제목} ({done}/{total})"
// (기획만 된 업무는 "(기획)"), 평면 기획서는 파일명이다. work.json을 읽지 못하거나 제목이 없으면
// "{폴더}/PLAN.md"로 표시한다.
func attachLabel(path string) string {
	if filepath.Base(path) != planDocName {
		return filepath.Base(path)
	}
	dir := filepath.Dir(path)
	w, err := agent.ReadWork(dir)
	if err != nil || strings.TrimSpace(w.Title) == "" {
		return filepath.Base(dir) + "/" + planDocName
	}
	if w.Status == workflow.WorkPlanned {
		return i18n.T("work.labelPlanned", w.Title)
	}
	done, total := w.Progress()
	return fmt.Sprintf("%s (%d/%d)", w.Title, done, total)
}

// openAttachPicker는 BUILD Idle에서 확정 PLAN 기획서 선택 목록을 연다(최신순).
// 첨부가 있으면 첫 항목으로 (첨부 해제)를 둔다.
func (m *MainModel) openAttachPicker() {
	if m.mode != workflow.ModeBuild && !m.oneShotBuild {
		return
	}
	docs, err := agent.ListPlanDocs(config.PlansDir)
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("plan.listReadFail", err))
		logger.LogError("plan_attach", err.Error())
		return
	}
	var labels, paths []string
	if m.pendingAttach != nil {
		labels, paths = append(labels, i18n.T("plan.attachDetachItem")), append(paths, "")
	}
	for _, d := range docs {
		labels, paths = append(labels, attachLabel(d)), append(paths, d)
	}
	if len(docs) == 0 && m.pendingAttach == nil {
		m.layout.LogPanel.AppendLine(i18n.T("plan.attachNone"))
		return
	}
	m.picker = layout.NewPicker(i18n.T("plan.attachPickerTitle"), labels)
	m.pickerItems = paths
	m.layout.SetPicker(m.picker)
}

// handlePickerKey는 첨부 선택 목록이 열려 있을 때의 키 처리다. 그 밖의 키는 무시한다.
func (m *MainModel) handlePickerKey(msg tea.KeyMsg) {
	switch msg.Type {
	case tea.KeyUp:
		m.picker.Up()
	case tea.KeyDown:
		m.picker.Down()
	case tea.KeyEsc:
		m.closePicker()
	case tea.KeyEnter:
		path := m.pickerItems[m.picker.Index()]
		m.closePicker()
		if path == "" && m.oneShotBuild {
			m.cancelOneShot() // [이어서 구현] 대기의 첨부 해제는 1회성 BUILD도 취소한다
		} else if path == "" {
			m.pendingAttach = nil
			m.pendingWork = ""
			m.layout.LogPanel.AppendLine(i18n.T("plan.attachDetached"))
		} else if err := m.attachPlanOrWork(path); err != nil {
			m.layout.LogPanel.AppendLine(i18n.T("plan.attachFail", err.Error()))
			logger.LogError("plan_attach", err.Error())
		}
		m.setIdleTitle()
	}
}

func (m *MainModel) closePicker() {
	m.picker = nil
	m.pickerItems = nil
	m.pickerKind = ""
	m.workAbandonDir = ""
	m.workCompleteDir = ""
	m.layout.SetPicker(nil)
}

// startPlanBuild는 PLAN 완료 버튼 [이어서 구현] 처리다: 방금 저장한 기획서를 첨부하고
// 저장된 모드(PLAN)는 그대로 둔 채 이번 작업 하나만 BUILD로 받는다. 기획서가 업무 폴더의
// PLAN.md면 제출 시 같은 업무의 1단계로 시작한다(pendingWork → startWorkStage).
// 첨부에 실패하면(크기 초과·읽기 실패) 버튼과 상태를 그대로 둔다.
func (m *MainModel) startPlanBuild() {
	if err := m.attachPlan(m.lastPlanDoc); err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("plan.attachFail", err.Error()))
		logger.LogError("plan_attach", err.Error())
		return
	}
	if dir, _, ok := planWorkOf(m.lastPlanDoc); ok {
		m.pendingWork = dir
	}
	m.layout.InputPanel.HideButtons()
	m.layout.InputPanel.Focus()
	m.oneShotBuild = true
	m.layout.LogPanel.AppendLine(i18n.T("plan.oneShotBuild"))
	m.setIdleTitle()
}

// cancelOneShot은 [이어서 구현] 대기를 취소하고 저장된 모드(PLAN)로 돌아간다.
func (m *MainModel) cancelOneShot() {
	m.oneShotBuild = false
	m.pendingAttach = nil
	m.pendingWork = ""
	m.wf.Mode = "" // [기획수정]으로 돌아온 BUILD 작업 모드도 비워 저장된 모드를 따르게 한다
	m.layout.LogPanel.AppendLine(i18n.T("plan.oneShotCancelled"))
	m.setIdleTitle()
}

// restoreAttachmentForRevise는 [기획수정]으로 Idle에 돌아올 때 작업의 첨부를 다시 대기 상태로
// 올린다 — 재제출에서도 같은 첨부로 Architect를 실행한다. 1회성 BUILD였다면 그 대기도 복원한다.
func (m *MainModel) restoreAttachmentForRevise() {
	if m.wf.Attached == nil {
		return
	}
	m.pendingAttach = m.wf.Attached
	m.oneShotBuild = m.mode == workflow.ModePlan && m.wf.Mode == workflow.ModeBuild
	m.setIdleTitle()
}
