package main

// 업무 폴더(문서 29) — BUILD 작업을 .dev-flow/plans/{date}_{slug}/ 폴더 단위로 묶는다.
// 폴더 I/O는 internal/agent(workdir.go), 단계 모델은 internal/workflow(work.go)가 담당하고
// 여기는 MainModel 배선(생성·PLAN 확정·다음 단계 시작·단계 완료 기록·중단 정리·커밋 메시지 접미)만 한다.
// m.wf.Work가 nil이면 모든 경로가 기존 평면 기획서 흐름과 같다.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/logger"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// createWork는 요구사항 해시 기반의 TEMP 업무 폴더와 work.json(단계 목록 비어 있음)을 만든다.
// attached가 있으면 그 스냅샷을 폴더의 PLAN.md로 복사하고(원본 유지) sourcePlan·sourcePlanOrigin을
// 기록한다 — 복사 실패는 경고만 남긴다(첨부 스냅샷은 세션에 있으므로 구현은 계속 가능).
// work.json 기록에 실패하면 반쯤 만든 폴더를 지우고 에러를 돌려준다.
func (m *MainModel) createWork(requirement, origin string, status workflow.WorkStatus, attached *workflow.AttachedPlan) (string, error) {
	now := time.Now()
	dir, err := agent.NewWorkDir(requirement, now)
	if err != nil {
		return "", err
	}
	w := workflow.Work{
		Version:     1,
		ID:          filepath.Base(dir),
		CreatedAt:   now.Format(time.RFC3339),
		Origin:      origin,
		Requirement: requirement,
		Status:      status,
		Stages:      []workflow.WorkStage{},
	}
	if attached != nil {
		if err := os.WriteFile(filepath.Join(dir, planDocName), []byte(attached.Content), 0o644); err != nil {
			m.layout.LogPanel.AppendLine(i18n.T("work.attachCopyFail", err))
			logger.LogError("WORK", fmt.Sprintf("copy %s: %v", dir, err))
		} else {
			w.SourcePlan = planDocName
			w.SourcePlanOrigin = relPlanPath(attached.Path)
		}
	}
	if err := agent.WriteWork(dir, w); err != nil {
		os.RemoveAll(dir) // 방금 만든 TEMP 폴더 — 반쯤 만든 업무를 남기지 않는다
		return "", err
	}
	m.wf.Work = &workflow.WorkRef{Dir: dir, Stage: 1}
	m.emitEvent(events.EventWorkCreated, "", "", map[string]string{"work": filepath.Base(dir), "origin": origin})
	return dir, nil
}

// warnWorkCreate는 업무 폴더 생성 실패를 알린다(기존 평면 기획서 경로로 폴백).
func (m *MainModel) warnWorkCreate(err error) {
	m.wf.Work = nil
	m.layout.LogPanel.AppendLine(i18n.T("work.dirCreateFail", err))
	logger.LogError("WORK", "create: "+err.Error())
}

// beginWork는 새 BUILD 제출 시 TEMP 업무 폴더와 work.json(status active, 단계 목록 비어 있음)을
// 만들고 m.wf.Work를 1단계로 세팅한 뒤 1단계 TEMP 기획서 경로를 돌려준다.
// 첨부 기획서 구현(origin attach)이면 첨부를 폴더의 PLAN.md로 복사한다.
// 폴더 생성·기록에 실패하면 경고만 남기고 기존 평면 기획서 경로로 폴백한다(파이프라인 계속).
func (m *MainModel) beginWork(requirement string) (planPath string) {
	origin := "build"
	if m.wf.Attached != nil {
		origin = "attach"
	}
	dir, err := m.createWork(requirement, origin, workflow.WorkActive, m.wf.Attached)
	if err != nil {
		m.warnWorkCreate(err)
		return agent.GeneratePlanFilename(requirement)
	}
	return agent.StagePlanPath(dir, 1)
}

// beginPlanWork는 PLAN 제출 시 TEMP 업무 폴더와 work.json(origin plan, status planned)을 만들고
// 폴더 안 PLAN_TEMP.md 경로를 돌려준다. 실패하면 기존 평면 PLAN 기획서 경로로 폴백한다.
func (m *MainModel) beginPlanWork(requirement string) (planPath string) {
	dir, err := m.createWork(requirement, "plan", workflow.WorkPlanned, nil)
	if err != nil {
		m.warnWorkCreate(err)
		return agent.GeneratePlanDocFilename(requirement)
	}
	return agent.PlanDocPathIn(dir)
}

// discardTempWorkDir는 확정 전(TEMP) 업무 폴더를 통째로 지운다. TEMP가 아니면 아무것도 하지 않는다.
// 확정 리네임 실패로 TEMP 이름에 확정 파일(PLAN.md·stage1.json 등)이 들어 있으면 폴더는 남기고
// TEMP 기획서·raw 덤프만 지운 뒤 경고한다.
func (m *MainModel) discardTempWorkDir(dir, reason string) {
	if dir == "" || !agent.IsTempWorkDir(dir) {
		return
	}
	if !agent.TempWorkDirDisposable(dir) {
		m.discardTempFilesIn(dir)
		return
	}
	if err := os.RemoveAll(dir); err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("work.cleanupFail", err))
		logger.LogError("WORK", fmt.Sprintf("cleanup %s: %v", dir, err))
		return
	}
	if reason != "" {
		m.layout.LogPanel.AppendLine(i18n.T("work.cleanupDone", reason, filepath.Base(dir)))
	}
}

// discardTempFilesIn은 확정 파일이 든 TEMP 업무 폴더에서 TEMP 기획서·raw 덤프만 지운다
// (work.json과 확정 파일은 보존 — 사용자가 직접 확인·정리하도록 경고를 남긴다).
func (m *MainModel) discardTempFilesIn(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("work.cleanupFail", err))
		logger.LogError("WORK", fmt.Sprintf("cleanup %s: %v", dir, err))
		return
	}
	for _, e := range ents {
		name := e.Name()
		if !e.Type().IsRegular() || !(agent.IsTempPlanFile(name) || strings.HasSuffix(name, ".raw.txt")) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			logger.LogError("WORK", fmt.Sprintf("cleanup %s/%s: %v", dir, name, err))
		}
	}
	m.layout.LogPanel.AppendLine(i18n.T("work.cleanupKeepFinal", filepath.Base(dir)))
	logger.LogError("WORK", fmt.Sprintf("cleanup %s: 확정 파일이 있어 폴더 보존", dir))
}

// planStageFirst는 1단계 기획서 본문에서 업무의 첫 단계(title/summary)를 만든다.
func planStageFirst(planContent, fallbackTitle string) workflow.WorkStage {
	title, summary, _ := agent.PlanPreview(planContent)
	if title == "" {
		title = fallbackTitle
	}
	return workflow.WorkStage{Index: 1, Title: title, Summary: summary, Status: workflow.StagePending}
}

// workStagesFor는 이번 단계 완료 후의 단계 목록 길이를 미리 계산한다(결과 파일의 "K/N"용).
// 1단계이고 목록이 아직 없으면 1 + next_stages 개수다.
func (m *MainModel) workStagesFor(w workflow.Work, planContent string) int {
	if len(w.Stages) > 0 {
		return len(w.Stages)
	}
	next, _ := workflow.ParseNextStages(planContent)
	return 1 + len(next)
}

// resultWork는 결과 파일에 남길 업무 소속 정보다. 업무가 없거나 work.json을 못 읽으면 nil.
func (m *MainModel) resultWork(planContent string) *agent.ResultWork {
	ref := m.wf.Work
	if ref == nil {
		return nil
	}
	w, err := agent.ReadWork(ref.Dir)
	if err != nil {
		return nil // completeWorkStage가 같은 오류를 표면화한다
	}
	return &agent.ResultWork{Dir: ref.Dir, Stage: ref.Stage, Total: m.workStagesFor(w, planContent)}
}

// completeWorkStage는 finalizePlan 끝에서 이번 단계를 work.json에 완료로 기록한다.
// 1단계면 단계 목록을 고정(첫 단계 = 기획서 title/summary, 나머지 = next_stages)하고,
// 2단계 이상에서는 기획서의 next_stages를 목록에 반영하지 않는다(문서 29 반목표 1).
// 실패는 경고·에러 로그만 남기고 완료 흐름을 막지 않는다.
func (m *MainModel) completeWorkStage(final, resultPath, planContent string) {
	ref := m.wf.Work
	if ref == nil {
		return
	}
	w, err := agent.ReadWork(ref.Dir)
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("work.stateReadFail", err))
		logger.LogError("WORK", fmt.Sprintf("stage %s: %v", ref.Dir, err))
		return
	}
	next, warns := workflow.ParseNextStages(planContent)
	if ref.Stage == 1 {
		for _, wn := range warns {
			m.layout.LogPanel.AppendLine("⚠️ " + wn)
		}
		first := planStageFirst(planContent, w.Requirement)
		if w.Title == "" {
			w.Title = first.Title
		}
		w.ID = filepath.Base(ref.Dir) // 확정 리네임 후 폴더명
		w.FixStages(first, next)
	} else if len(next) > 0 {
		m.layout.LogPanel.AppendLine(i18n.T("work.nextStagesIgnored"))
	}
	result := ""
	if resultPath != "" {
		result = filepath.Base(resultPath)
	}
	w.CompleteStage(ref.Stage, filepath.Base(final), result, time.Now())
	if err := agent.WriteWork(ref.Dir, w); err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("work.stateSaveFail", err))
		logger.LogError("WORK", fmt.Sprintf("stage %s: %v", ref.Dir, err))
		return
	}
	_, total := w.Progress()
	m.emitEvent(events.EventWorkStageCompleted, "", "", map[string]string{
		"work": filepath.Base(ref.Dir), "stage": strconv.Itoa(ref.Stage), "total": strconv.Itoa(total),
	})
	if w.Status == workflow.WorkDone {
		m.emitEvent(events.EventWorkCompleted, "", "", map[string]string{"work": filepath.Base(ref.Dir), "total": strconv.Itoa(total)})
	}
}

// workSuffix는 BUILD 커밋 메시지 기본값(제목 줄)에 붙일 " [K/N]"이다.
// 업무가 없거나 단계가 1개뿐이면(또는 work.json을 못 읽으면) 빈 문자열이다.
func (m *MainModel) workSuffix() string {
	ref := m.wf.Work
	if ref == nil {
		return ""
	}
	w, err := agent.ReadWork(ref.Dir)
	if err != nil || len(w.Stages) < 2 {
		return ""
	}
	return fmt.Sprintf(" [%d/%d]", ref.Stage, len(w.Stages))
}

// planDocName은 업무 폴더 안의 확정 PLAN 기획서 이름이다.
const planDocName = agent.WorkPlanDocName

// planWorkOf는 path가 업무 폴더의 PLAN.md이면 그 폴더와 work.json을 돌려준다.
func planWorkOf(path string) (string, workflow.Work, bool) {
	if filepath.Base(path) != planDocName {
		return "", workflow.Work{}, false
	}
	dir := filepath.Dir(path)
	w, err := agent.ReadWork(dir)
	if err != nil {
		return "", workflow.Work{}, false
	}
	return dir, w, true
}

// finalizePlanWork는 PLAN 승인 시 TEMP 업무 폴더를 확정(md slug 규칙)하고 PLAN_TEMP.md를
// PLAN.md로 바꾼 뒤 work.json에 제목·sourcePlan을 기록한다(status planned 유지).
// 실패는 경고·에러 로그만 남기고, 실제로 남은 기획서 경로를 돌려준다.
func (m *MainModel) finalizePlanWork(src, content string) string {
	ref := m.wf.Work
	dir, err := agent.FinalizeWorkDir(ref.Dir, content, time.Now())
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("work.finalizeFail", err))
		logger.LogError("WORK", fmt.Sprintf("finalize %s: %v", ref.Dir, err))
		dir = ref.Dir
	}
	ref.Dir = dir
	src = filepath.Join(dir, filepath.Base(src))
	final := filepath.Join(dir, planDocName)
	if err := os.Rename(src, final); err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("work.renameFail", err))
		logger.LogError("WORK", fmt.Sprintf("plan rename %s -> %s: %v", src, final, err))
		final = src
	}
	w, err := agent.ReadWork(dir)
	if err == nil {
		if title, _ := agent.PlanDocPreview(content); title != "" {
			w.Title = title
		}
		w.ID = filepath.Base(dir)
		w.SourcePlan = filepath.Base(final)
		err = agent.WriteWork(dir, w)
	}
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("work.stateUpdateFail", err))
		logger.LogError("WORK", fmt.Sprintf("plan %s: %v", dir, err))
	}
	return final
}

// planCommitPaths는 PLAN 커밋 대상이다 — 업무 폴더면 PLAN.md와 work.json, 아니면 기획서 md 하나.
func (m MainModel) planCommitPaths() []string {
	paths := []string{m.wf.Filename}
	if m.wf.Work != nil {
		paths = append(paths, filepath.Join(m.wf.Work.Dir, "work.json"))
	}
	return paths
}

// attachPlanOrWork는 첨부 선택 처리다. 진행 중(active)·기획만 된(planned) 업무 폴더의 PLAN.md면
// 그 업무를 이어가도록 pendingWork를 세운다(입력은 [추가 지시]). done·abandoned 업무나 평면
// PLAN_*.md는 기존 첨부와 같고, 제출 시 새 업무(origin attach)로 복사된다.
func (m *MainModel) attachPlanOrWork(path string) error {
	if err := m.attachPlan(path); err != nil {
		return err
	}
	m.pendingWork = ""
	if dir, w, ok := planWorkOf(path); ok && !agent.IsTempWorkDir(dir) &&
		(w.Status == workflow.WorkActive || w.Status == workflow.WorkPlanned) {
		m.pendingWork = dir
		m.layout.LogPanel.AppendLine(i18n.T("work.resumeLink", filepath.Base(dir)))
	}
	return nil
}

// continuingWorkDir는 이번 Idle 제출이 업무 이어가기이면 그 폴더를 돌려준다:
// ① [이어서 구현]·업무 PLAN.md 첨부로 대기 중인 업무, ② 이어가기로 시작한 단계(2단계 이상 또는
// startWorkStage로 시작한 단계)에서 [기획수정]으로 돌아온 업무(다음 제출이 BUILD일 때만).
func (m *MainModel) continuingWorkDir() string {
	if m.layout.InputPanel.ButtonsVisible() {
		return ""
	}
	if m.pendingWork != "" {
		return m.pendingWork
	}
	ref := m.wf.Work
	if ref == nil || (ref.Stage < 2 && ref.StageRequirement == "") {
		return ""
	}
	if m.oneShotBuild || m.pendingAttach != nil || m.taskMode() == workflow.ModeBuild {
		return ref.Dir
	}
	return ""
}

// startWorkStage는 업무 폴더의 다음 미완료 단계 Architect를 시작한다(이번 작업만 BUILD).
// 단계 목록이 없는(planned) 업무는 1단계를 기존 [이어서 구현] 문구로, 그 밖에는
// "{업무 제목} — {K}단계: {단계 제목}"을 Requirement로 쓰고 extra가 있으면 [추가 지시]로 붙인다.
// PLAN.md가 있으면 첨부 스냅샷으로 넣는다(대기 중인 같은 첨부 스냅샷이 있으면 그대로 쓴다).
// 시작할 수 없으면 경고만 남기고 이어가기 대기를 풀어(같은 Enter가 계속 실패하지 않게) nil을 돌려준다.
func (m *MainModel) startWorkStage(dir string, extra string) tea.Cmd {
	w, err := agent.ReadWork(dir)
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("work.resumeFail", err))
		logger.LogError("WORK", fmt.Sprintf("start %s: %v", dir, err))
		m.dropContinuingWork(dir)
		return nil
	}
	if w.Status == workflow.WorkDone || w.Status == workflow.WorkAbandoned {
		m.layout.LogPanel.AppendLine(i18n.T("work.alreadyDone", filepath.Base(dir)))
		m.dropContinuingWork(dir)
		return nil
	}
	planDoc := filepath.Join(dir, planDocName)
	att := m.pendingAttach
	if att == nil || filepath.Clean(att.Path) != filepath.Clean(planDoc) {
		att = nil
		if _, statErr := os.Stat(planDoc); statErr == nil {
			if att, err = loadAttachment(planDoc); err != nil {
				m.layout.LogPanel.AppendLine(i18n.T("plan.attachFail", err.Error()))
				logger.LogError("WORK", fmt.Sprintf("start %s: %v", dir, err))
				m.dropContinuingWork(dir)
				return nil
			}
		}
	}
	k, stageReq := 1, w.Requirement
	if len(w.Stages) == 0 {
		if att != nil {
			stageReq = workflow.AttachmentRequirement(att.Name())
		}
	} else {
		s, ok := w.NextPendingStage()
		if !ok {
			m.layout.LogPanel.AppendLine(i18n.T("work.noRemainingStages", filepath.Base(dir)))
			m.dropContinuingWork(dir)
			return nil
		}
		k, stageReq = s.Index, workflow.StageRequirement(w, s)
	}
	requirement := stageReq
	if extra != "" {
		requirement += workflow.ExtraInstructionPrefix() + extra
	}

	prevPlan := m.state.Filename // [기획수정]으로 돌아온 경우 이전 TEMP 기획서
	prevWork := m.wf.Work        // [기획수정]으로 돌아온 다른 업무의 1단계(TEMP 폴더)
	filename := agent.StagePlanPath(dir, k)
	m.pendingWork = ""
	m.pendingAttach = nil
	m.oneShotBuild = false
	m.wf.Mode = workflow.ModeBuild // 업무 구현은 항상 BUILD(저장된 모드는 그대로 — 1회성)
	m.wf.Attached = att
	m.wf.Work = &workflow.WorkRef{Dir: dir, Stage: k, StageRequirement: stageReq, Extra: extra}
	if prevWork != nil && filepath.Clean(prevWork.Dir) != filepath.Clean(dir) {
		m.discardTempWorkDir(prevWork.Dir, i18n.T("work.discardReasonPlanEdit")) // TEMP가 아니면 no-op
	}
	m.discardRevisedPlan(prevPlan, filename)
	m.layout.InputPanel.Clear()
	m.layout.InputPanel.Blur()
	if _, total := w.Progress(); total > 0 {
		m.layout.LogPanel.AppendLine(i18n.T("work.resumeStartK", filepath.Base(dir), k, total))
	} else {
		m.layout.LogPanel.AppendLine(i18n.T("work.resumeStart1", filepath.Base(dir)))
	}
	return m.startArchitectTask(requirement, filename)
}

// resumeInterruptedWork는 중단(재개 가능) TEMP 업무를 Architect 재실행 없이 이어간다 —
// 보존된 1단계 기획서(stage1_TEMP.json)로 HITL 승인 단계부터 다시 시작한다. 새 task를
// 시작하고 상태는 Architect 완료 직후와 같게 맞춘다. extra는 [추가 지시]로 붙고, 이후
// [실행/승인]→Builder(새 체크포인트)→Verifier→확정 리네임은 기존 흐름과 같다.
// 시작할 수 없으면 경고만 남기고 nil을 돌려준다(startWorkStage과 같은 실패 처리).
func (m *MainModel) resumeInterruptedWork(dir string, extra string) tea.Cmd {
	w, err := agent.ReadWork(dir)
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("work.resumeFail", err))
		logger.LogError("WORK", fmt.Sprintf("resume %s: %v", dir, err))
		m.dropContinuingWork(dir)
		return nil
	}
	stageReq := w.Requirement
	requirement := stageReq
	if extra != "" {
		requirement += workflow.ExtraInstructionPrefix() + extra
	}

	prevPlan := m.state.Filename // [기획수정]으로 돌아온 경우 이전 TEMP 기획서
	prevWork := m.wf.Work        // [기획수정]으로 돌아온 다른 업무의 1단계(TEMP 폴더)
	filename := agent.StagePlanPath(dir, 1)
	m.pendingWork = ""
	m.pendingAttach = nil
	m.oneShotBuild = false
	m.wf.Mode = workflow.ModeBuild // 업무 구현은 항상 BUILD(저장된 모드는 그대로 — 1회성)
	m.wf.Attached = nil            // PLAN.md는 없다 — 기획서는 보존된 stage1_TEMP.json 그대로
	m.wf.Work = &workflow.WorkRef{Dir: dir, Stage: 1, StageRequirement: stageReq, Extra: extra}
	if prevWork != nil && filepath.Clean(prevWork.Dir) != filepath.Clean(dir) {
		m.discardTempWorkDir(prevWork.Dir, i18n.T("work.discardReasonPlanEdit")) // TEMP가 아니면 no-op
	}
	m.discardRevisedPlan(prevPlan, filename)
	m.layout.InputPanel.Clear()
	m.layout.InputPanel.Blur()

	// startArchitectTask와 같은 상태 세팅 — 단 Architect를 돌리지 않고 HITL로 곧바로 간다.
	m.state.Requirement = requirement
	m.state.Filename = filename
	m.state.SessionID = fmt.Sprintf("sess_%d", time.Now().Unix())
	m.state.RetryCount = 0
	m.wf.Stage = model.StageHITL
	m.wf.Requirement = requirement
	m.wf.Filename = filename
	m.wf.RetryCount = 0
	m.wf.StartTask(requirement)
	m.emitEvent(events.EventTaskStarted, "", "", nil)
	m.beginKnowledgeForRequirement(requirement)
	m.saveSessionState("hitl", false)

	m.layout.LogPanel.AppendLine(i18n.T("work.resumeLog"))
	return func() tea.Msg {
		return model.PhaseStartMsg{Phase: model.StageHITL}
	}
}

// dropContinuingWork는 업무 이어가기를 시작하지 못했을 때 그 업무로의 대기를 푼다.
// 다음 제출은 일반 경로(대기 중인 첨부가 있으면 새 업무)로 간다.
func (m *MainModel) dropContinuingWork(dir string) {
	if m.pendingWork == dir {
		m.pendingWork = ""
	}
	if m.wf.Work != nil && m.wf.Work.Dir == dir && m.state.Stage == model.StageIdle {
		m.wf.Work = nil
	}
}

// workPlanLabel은 로그에 쓸 기획서 이름이다 — 업무 폴더 안 파일이면 "{폴더}/{파일}".
func (m MainModel) workPlanLabel(path string) string {
	if m.wf.Work != nil && filepath.Dir(path) == filepath.Clean(m.wf.Work.Dir) {
		return filepath.Base(m.wf.Work.Dir) + "/" + filepath.Base(path)
	}
	return filepath.Base(path)
}

// workArchitectSection은 2단계 이상 Architect 프롬프트에 덧붙일 [진행 중 업무] 섹션이다.
// 업무가 없거나 1단계(planned 업무의 1단계 포함)면 ""(프롬프트 원형 유지).
// work.json을 읽지 못하면 에러 로그만 남기고 섹션 없이 진행한다.
func (m MainModel) workArchitectSection() string {
	ref := m.wf.Work
	if ref == nil || ref.Stage < 2 {
		return ""
	}
	w, err := agent.ReadWork(ref.Dir)
	if err != nil {
		logger.LogError("WORK", fmt.Sprintf("section %s: %v", ref.Dir, err))
		return ""
	}
	prev := map[int]string{}
	for _, s := range w.Stages {
		if s.Index < ref.Stage && s.Status == workflow.StageDone {
			prev[s.Index] = stagePrevSummary(ref.Dir, s)
		}
	}
	return workflow.ArchitectWorkSection(w, ref.Stage, prev)
}

// stagePrevSummary는 완료 단계의 요약 한 줄이다 — 기획서(stage{i}.json)의 title·summary·tasks 제목과
// 결과(stage{i}_RESULT.json) evidence 첫 줄. 기획서 전문은 넣지 않는다(토큰 절감, 문서 27).
// 길이 상한(단계당 1,500자)은 ArchitectWorkSection이 적용한다.
func stagePrevSummary(dir string, s workflow.WorkStage) string {
	planName := s.Plan
	if planName == "" {
		planName = fmt.Sprintf("stage%d.json", s.Index)
	}
	resultName := s.Result
	if resultName == "" {
		resultName = fmt.Sprintf("stage%d_RESULT.json", s.Index)
	}
	var parts []string
	if b, err := os.ReadFile(filepath.Join(dir, planName)); err == nil {
		var plan struct {
			Title   string            `json:"title"`
			Summary string            `json:"summary"`
			Tasks   []json.RawMessage `json:"tasks"`
		}
		if json.Unmarshal([]byte(stripCodeFence(string(b))), &plan) == nil {
			head := strings.TrimSpace(plan.Title)
			if sum := strings.TrimSpace(plan.Summary); sum != "" {
				head = strings.TrimSpace(head + " — " + sum)
			}
			if head != "" {
				parts = append(parts, head)
			}
			var titles []string
			for _, raw := range plan.Tasks {
				if t := taskTitle(raw); t != "" {
					titles = append(titles, t)
				}
			}
			if len(titles) > 0 {
				parts = append(parts, "작업: "+strings.Join(titles, ", "))
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, resultName)); err == nil {
		var res struct {
			Evidence string `json:"evidence"`
		}
		if json.Unmarshal(b, &res) == nil {
			for _, line := range strings.Split(res.Evidence, "\n") {
				if line = strings.TrimSpace(line); line != "" {
					parts = append(parts, "검증: "+line)
					break
				}
			}
		}
	}
	// 섹션은 줄 단위 목록이므로 요약 안의 줄바꿈은 공백으로 접는다.
	return strings.Join(strings.Fields(strings.Join(parts, " / ")), " ")
}

// taskTitle은 tasks 항목(문자열 또는 {title|name|id} 객체)의 제목이다.
func taskTitle(raw json.RawMessage) string {
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return strings.TrimSpace(str)
	}
	var obj map[string]interface{}
	if json.Unmarshal(raw, &obj) != nil {
		return ""
	}
	for _, key := range []string{"title", "name", "id"} {
		if v, ok := obj[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// stripCodeFence는 본문 전체를 감싼 마크다운 코드펜스를 벗긴다.
func stripCodeFence(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	if nl := strings.Index(s, "\n"); nl >= 0 {
		s = s[nl+1:]
	}
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "```"))
}

// fileExists는 path에 파일(또는 디렉터리)이 있는지 돌려준다.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ── 다음 단계 이어가기 UX(문서 29 4.4) ─────────────────────────────────────────

// pickerWork는 업무 선택 목록(/next·alt+n)의 pickerKind 값이다("" = 기획서 첨부 목록).
const pickerWork = "work"

// finishBuildToIdle은 BUILD 작업 완료(커밋 생략·push 완료/실패/건너뜀·gitAutoCommit=false)의
// 공용 Idle 복귀다. 리셋 전에 완료한 업무 폴더를 기억해 두고, 남은 단계가 있으면
// [다음 단계 진행 (K/N)]·[완료] 버튼을 띄운다. 없으면 기존처럼 입력 대기로 돌아간다.
func (m *MainModel) finishBuildToIdle() {
	var dir string
	stage := 0
	if ref := m.wf.Work; ref != nil {
		dir, stage = ref.Dir, ref.Stage
	}
	m.clearSessionState()
	m.resetWorkflow()
	m.state.Stage = model.StageIdle
	m.state.Requirement = ""
	m.state.Filename = ""
	m.layout.InputPanel.Reset()
	m.layout.InputPanel.Focus()
	if !m.showWorkNext(dir, stage) {
		m.layout.LogPanel.AppendLine(i18n.T("log.nextRequirementPrompt"))
		m.showWorkBanner()
	}
	m.setIdleTitle()
}

// showWorkNext는 완료한 업무에 남은 단계가 있으면 완료·다음 단계 로그와 버튼을 띄우고 true를 돌려준다.
func (m *MainModel) showWorkNext(dir string, stage int) bool {
	if dir == "" {
		return false
	}
	w, err := agent.ReadWork(dir)
	if err != nil {
		logger.LogError("WORK", fmt.Sprintf("next %s: %v", dir, err))
		return false
	}
	next, ok := w.NextPendingStage()
	if w.Status != workflow.WorkActive || !ok {
		return false
	}
	total := len(w.Stages)
	doneTitle := ""
	for _, s := range w.Stages {
		if s.Index == stage {
			doneTitle = s.Title
		}
	}
	m.layout.LogPanel.AppendLine(i18n.T("work.stageDone", stage, total, doneTitle))
	m.layout.LogPanel.AppendLine(i18n.T("work.nextStage", next.Index, next.Title))
	m.workNextDir = dir
	m.layout.InputPanel.Blur()
	m.layout.InputPanel.ShowWorkNextButtons(next.Index, total)
	return true
}

// handleWorkNextButton은 업무 단계 완료 후 버튼 처리다 — [다음 단계 진행]은 같은 업무의
// 다음 단계를 시작하고, [나중에]는 업무를 active로 둔 채 입력 대기로 돌아가며(나중에 /next로
// 이어감), [업무 완료 처리]는 외부에서 끝낸 업무를 남은 단계 skipped로 완료 처리한다.
// 완료 처리 후에는 선택 목록을 다시 열지 않고 입력창 포커스를 복구해 Idle로 돌아간다.
func (m *MainModel) handleWorkNextButton(kind layout.ButtonKind) tea.Cmd {
	dir := m.workNextDir
	m.workNextDir = ""
	m.layout.InputPanel.HideButtons()
	if kind == layout.ButtonWorkNext && dir != "" {
		return m.startWorkStage(dir, "")
	}
	if kind == layout.ButtonWorkComplete && dir != "" && !m.completeWorkManually(dir) {
		m.layout.InputPanel.Focus() // 실패 — 경고 로그만 남았으므로 포커스만 복구한다
		return nil
	}
	m.layout.InputPanel.Focus()
	m.layout.LogPanel.AppendLine(i18n.T("log.nextRequirementPrompt"))
	m.showWorkBanner()
	return nil
}

// listOpenWorks는 진행 중(active)·기획만 된(planned)·중단(interrupted, 재개 가능 TEMP)
// 업무를 각각 최신순으로 돌려준다. 업무 폴더 루트가 아직 없으면 빈 목록이다.
// interrupted 항목의 work.json status는 여전히 active이므로 status 분기보다 먼저
// Resumable으로 걸러내야 active 목록에 섞이지 않는다. exclude는 현재 작업 대상
// ([기획수정] 대기 중인 wf.Work) 폴더다 — 중단 목록에서 제외한다.
func listOpenWorks(exclude string) (active, planned, interrupted []agent.WorkEntry, err error) {
	works, err := agent.ListWorks(config.PlansDir, agent.ListWorksOptions{IncludeResumableTemp: true})
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, nil, nil
		}
		return nil, nil, nil, err
	}
	for _, e := range works {
		if e.Resumable {
			if exclude != "" && filepath.Clean(e.Dir) == filepath.Clean(exclude) {
				continue // [기획수정] 대기 중인 현재 업무 — 중단 업무가 아니다
			}
			interrupted = append(interrupted, e)
			continue
		}
		switch e.Work.Status {
		case workflow.WorkActive:
			active = append(active, e)
		case workflow.WorkPlanned:
			planned = append(planned, e)
		}
	}
	return active, planned, interrupted, nil
}

// currentWorkDir은 현재 작업 대상 업무 폴더를 돌려준다 — Idle에서 wf.Work가 남아 있는
// [기획수정] 대기 상태다(usage:builder 등 재시도 대기 포함). 이 업무는 새 요구사항
// 제출·대기 버튼으로 이어가는 진행 중 대상이지 '중단된 업무'가 아니므로 listOpenWorks의
// 중단 목록에서 제외한다.
func (m *MainModel) currentWorkDir() string {
	if m.state.Stage == model.StageIdle && m.wf.Work != nil {
		return m.wf.Work.Dir
	}
	return ""
}

// workTitle은 업무 표시 이름이다(제목이 없으면 폴더명).
func workTitle(e agent.WorkEntry) string {
	if t := strings.TrimSpace(e.Work.Title); t != "" {
		return t
	}
	return filepath.Base(e.Dir)
}

// workBanner는 Idle 표시 한 줄이다 — 가장 최근 active 업무와 나머지 active 개수.
// planned 업무는 세지 않는다(문서 29 4.4 사용자 결정). active가 없으면 "".
func workBanner(active []agent.WorkEntry) string {
	if len(active) == 0 {
		return ""
	}
	e := active[0]
	done, total := e.Work.Progress()
	k := done + 1
	if s, ok := e.Work.NextPendingStage(); ok {
		k = s.Index
	}
	b := i18n.T("work.bannerActive", workTitle(e), done, total, k)
	if len(active) > 1 {
		b += i18n.T("work.bannerInterruptedMore", len(active)-1)
	}
	b += i18n.T("work.bannerFinishHint")
	return b
}

// showWorkBanner는 진행 중 업무가 있으면 Idle 로그에 📌 한 줄을 남긴다(시작 시·Idle 복귀 시).
// 중단(재개 가능) 업무도 별도 한 줄로 남긴다. 목록을 읽지 못하면 에러 로그만 남긴다.
func (m *MainModel) showWorkBanner() {
	active, _, interrupted, err := listOpenWorks(m.currentWorkDir())
	if err != nil {
		logger.LogError("WORK", "list: "+err.Error())
		return
	}
	if b := workBanner(active); b != "" {
		m.layout.LogPanel.AppendLine(b)
	}
	if b := m.interruptedWorkBanner(interrupted); b != "" {
		m.layout.LogPanel.AppendLine(b)
	}
}

// interruptedWorkBanner는 중단(재개 가능) TEMP 업무의 Idle 표시 한 줄이다 — 가장 최근
// 것과 나머지 개수. 중단 업무가 없으면 "".
func (m *MainModel) interruptedWorkBanner(interrupted []agent.WorkEntry) string {
	if len(interrupted) == 0 {
		return ""
	}
	b := fmt.Sprintf(i18n.T("work.bannerInterrupted"), interruptedTitle(interrupted[0]))
	if s, ok := m.loadSuspended(interrupted[0].Dir); ok {
		b = i18n.T("resume.banner", interruptedTitle(interrupted[0]), stageLabel(s.Stage))
	}
	if len(interrupted) > 1 {
		b += fmt.Sprintf(i18n.T("work.bannerInterruptedMore"), len(interrupted)-1)
	}
	return b
}

// interruptedTitle은 중단 업무 표시 이름이다 — work.json title이 비어 있으면 ListWorks가
// 기획서 title로 보완한 DisplayTitle, 그래도 없으면 폴더명.
func interruptedTitle(e agent.WorkEntry) string {
	if t := strings.TrimSpace(e.DisplayTitle); t != "" {
		return t
	}
	return workTitle(e)
}

// nextWork는 /next·alt+n 처리다. active 1개·planned 0개·중단 0개면 바로 다음 단계를
// 시작하고(extra는 [추가 지시]), 업무가 없으면 안내만 한다. 그 밖에는 업무 선택 목록을
// 연다 — planned 업무는 자동으로 시작하지 않고, 중단 업무는 승인 단계 재진입을 사용자가
// 골라야 하므로 자동 시작 조건에서 제외한다. 업무 구현은 저장된 모드와 무관하게 이번 작업만 BUILD다.
func (m *MainModel) nextWork(extra string) tea.Cmd {
	active, planned, interrupted, err := listOpenWorks(m.currentWorkDir())
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("work.listReadFail", err))
		logger.LogError("WORK", "list: "+err.Error())
		return nil
	}
	switch {
	case len(active) == 0 && len(planned) == 0 && len(interrupted) == 0:
		m.layout.LogPanel.AppendLine(i18n.T("work.noneActive"))
		return nil
	case len(active) == 1 && len(planned) == 0 && len(interrupted) == 0:
		if cmd, ok := m.resumeSuspended(active[0].Dir, extra); ok {
			return cmd
		}
		return m.startWorkStage(active[0].Dir, extra)
	}
	m.openWorkPicker(active, interrupted, planned)
	return nil
}

// openWorksPicker는 /works 처리다 — 업무 목록을 항상 연다(nextWork와 달리 유일한
// active 업무도 자동으로 시작하지 않는다). 업무가 없으면 안내만 남긴다.
func (m *MainModel) openWorksPicker() {
	active, planned, interrupted, err := listOpenWorks(m.currentWorkDir())
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("work.listReadFail", err))
		logger.LogError("WORK", "list: "+err.Error())
		return
	}
	if len(active) == 0 && len(planned) == 0 && len(interrupted) == 0 {
		m.layout.LogPanel.AppendLine(i18n.T("work.noneActive"))
		return
	}
	m.openWorkPicker(active, interrupted, planned)
}

// openWorkPicker는 업무 선택 목록을 연다 — active(최신순), 중단 구분 항목, 중단 업무(최신순),
// 기획만 된 구분 항목, planned(최신순).
func (m *MainModel) openWorkPicker(active, interrupted, planned []agent.WorkEntry) {
	var labels, dirs []string
	for _, e := range active {
		done, total := e.Work.Progress()
		labels = append(labels, i18n.T("work.pickerItemProgress", workTitle(e), done, total))
		dirs = append(dirs, e.Dir)
	}
	var seps []int
	if len(interrupted) > 0 {
		seps = append(seps, len(labels))
		labels, dirs = append(labels, i18n.T("work.pickerInterruptedSep")), append(dirs, "")
		for _, e := range interrupted {
			labels = append(labels, i18n.T("work.pickerItemInterrupted", interruptedTitle(e)))
			dirs = append(dirs, e.Dir)
		}
	}
	if len(planned) > 0 {
		seps = append(seps, len(labels))
		labels, dirs = append(labels, i18n.T("work.pickerPlannedSep")), append(dirs, "")
		for _, e := range planned {
			labels = append(labels, i18n.T("work.labelPlanned", workTitle(e)))
			dirs = append(dirs, e.Dir)
		}
	}
	m.picker = layout.NewPicker(i18n.T("work.pickerTitle"), labels)
	for _, i := range seps {
		m.picker.SetSeparator(i)
	}
	m.pickerItems = dirs
	m.pickerKind = pickerWork
	m.workAbandonDir = ""
	m.workCompleteDir = ""
	m.layout.SetPicker(m.picker)
}

// handleWorkPickerKey는 업무 선택 목록의 키 처리다. x는 같은 항목에서 두 번 눌러야
// 업무를 종료(abandoned)하고, d는 같은 항목에서 두 번 눌러야 수동 완료 처리한다 —
// 그 사이 다른 키를 누르면 확인이 풀린다. 중단 업무에서 d는 단계 목록이 없어 완료
// 처리를 할 수 없으므로 안내 한 줄만 남긴다.
func (m *MainModel) handleWorkPickerKey(msg tea.KeyMsg) tea.Cmd {
	dir := m.pickerItems[m.picker.Index()]
	if msg.Type == tea.KeyRunes && string(msg.Runes) == "x" && !msg.Alt {
		m.workCompleteDir = ""
		if dir == "" {
			return nil
		}
		if m.workAbandonDir != dir {
			m.workAbandonDir = dir
			m.layout.LogPanel.AppendLine(i18n.T("work.finishConfirm", filepath.Base(dir)))
			return nil
		}
		m.workAbandonDir = ""
		m.abandonWork(dir)
		return nil
	}
	if msg.Type == tea.KeyRunes && string(msg.Runes) == "d" && !msg.Alt {
		m.workAbandonDir = ""
		if dir == "" {
			return nil // 구분 항목
		}
		if _, ok := agent.ResumableTempWork(dir); ok {
			// 중단 업무는 완료 처리할 단계가 없다 — 확인 대기 없이 안내만 남긴다.
			m.workCompleteDir = ""
			m.layout.LogPanel.AppendLine(i18n.T("work.completeNotStages"))
			return nil
		}
		if m.workCompleteDir != dir {
			m.workCompleteDir = dir
			m.layout.LogPanel.AppendLine(i18n.T("work.markDoneConfirm", filepath.Base(dir)))
			return nil
		}
		m.workCompleteDir = ""
		if m.completeWorkManually(dir) {
			m.refreshWorkPicker()
		}
		return nil
	}
	m.workAbandonDir = ""
	m.workCompleteDir = ""
	switch msg.Type {
	case tea.KeyUp:
		m.picker.Up()
	case tea.KeyDown:
		m.picker.Down()
	case tea.KeyEsc:
		m.closePicker()
	case tea.KeyEnter:
		if dir == "" {
			return nil // 구분 항목
		}
		extra := strings.TrimSpace(m.layout.InputPanel.Value())
		m.closePicker()
		if cmd, ok := m.resumeSuspended(dir, extra); ok {
			return cmd
		}
		if _, ok := agent.ResumableTempWork(dir); ok {
			return m.resumeInterruptedWork(dir, extra)
		}
		return m.startWorkStage(dir, extra)
	}
	return nil
}

// abandonWork는 업무를 종료(abandoned)로 기록하고 선택 목록을 다시 그린다.
// 남은 업무가 없으면 목록을 닫는다. 실패는 경고·에러 로그만 남긴다.
func (m *MainModel) abandonWork(dir string) {
	w, err := agent.ReadWork(dir)
	if err == nil {
		w.Status = workflow.WorkAbandoned
		err = agent.WriteWork(dir, w)
	}
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("work.finishFail", err))
		logger.LogError("WORK", fmt.Sprintf("abandon %s: %v", dir, err))
		return
	}
	m.dropSuspended(dir)
	m.emitEvent(events.EventWorkAbandoned, "", "", map[string]string{"work": filepath.Base(dir)})
	m.layout.LogPanel.AppendLine(i18n.T("work.finishDone", filepath.Base(dir)))
	m.refreshWorkPicker()
}

// refreshWorkPicker는 업무 종료·완료 처리 뒤 선택 목록을 다시 그린다 — 남은 업무가
// 없으면 목록을 닫고 안내만 남긴다.
func (m *MainModel) refreshWorkPicker() {
	active, planned, interrupted, err := listOpenWorks(m.currentWorkDir())
	if err != nil {
		logger.LogError("WORK", "list: "+err.Error())
	}
	if len(active) == 0 && len(planned) == 0 && len(interrupted) == 0 {
		m.closePicker()
		m.layout.LogPanel.AppendLine(i18n.T("work.noneActive"))
		return
	}
	m.openWorkPicker(active, interrupted, planned)
}

// completeWorkManually는 외부에서 다 끝낸 업무를 완료 처리한다 — 남은 pending 단계를
// skipped로 기록하고 work.json을 WorkDone으로 저장한다(완료된 단계는 그대로 유지).
// 성공 시 work_completed 이벤트와 로그를 남기고 true를 돌려준다. 실패는 경고·에러 로그만
// 남긴다. 완료 뒤의 화면 복귀는 호출 경로가 정한다 — picker(d 두 번)는 refreshWorkPicker로
// 목록을 다시 그리고, 단계 완료 버튼(handleWorkNextButton)은 입력창으로 돌아간다.
func (m *MainModel) completeWorkManually(dir string) bool {
	w, err := agent.ReadWork(dir)
	if err == nil {
		w = w.CompleteManually(time.Now())
		err = agent.WriteWork(dir, w)
	}
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("work.markDoneFail", err))
		logger.LogError("WORK", fmt.Sprintf("manual complete %s: %v", dir, err))
		return false
	}
	m.dropSuspended(dir)
	_, total := w.Progress()
	m.emitEvent(events.EventWorkCompleted, "", "", map[string]string{
		"work": filepath.Base(dir), "total": strconv.Itoa(total),
		"manual": "true", "skipped": strconv.Itoa(w.Skipped()),
	})
	m.layout.LogPanel.AppendLine(i18n.T("work.markDoneDone", filepath.Base(dir), w.Skipped()))
	return true
}
