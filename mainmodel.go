package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/gen2brain/beeep"
	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/git"
	"github.com/selfesteem/dev-flow/internal/housekeeping"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/knowledge"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/logger"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/session"
	"github.com/selfesteem/dev-flow/internal/version"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

type MainModel struct {
	cfg             config.Config
	session         config.SessionState
	state           model.ModelState
	layout          layout.Layout
	spinnerIdx      int
	spinner         []string
	mouseSelectMode bool
	wf              *workflow.Engine // 파이프라인 단일 출처(Stage3)
	// fallbackRerun/fallbackNotice: 대체 에이전트 전환 재실행 표시와 PhaseStart가 출력할 안내(mainmodel_fallback.go).
	fallbackRerun    bool
	fallbackNotice   string
	sessions         session.Repository // 세션 저장소(Stage3)
	events           events.Sink        // 구조화 이벤트 로그(Stage4)
	currentExecID    string             // 실행 중 Execution ID(AgentDone 종료 기록용)
	currentLogFile   string             // 실행 중 로그 파일 경로(피드백 첨부용)
	progress         model.Progress     // 실행 중 단계의 경과·무출력 추적(진행 상태 표시)
	runTail          []string           // 현재 실행 출력의 꼬리(사용량 초과 감지용, beginAgentRun에서 리셋)
	preVerifying     bool               // P2-1: Builder 완료 후 로컬 사전 검증 실행 중(StageBuilder 하위 상태)
	currentAgentName string             // 현재 실행 중 에이전트 논리 이름(planner 구분용, P2-2)
	stallActive      bool               // P2-2: 무응답 선택 대기(세션에 저장하지 않는 일시 상태)
	stallStage       string             // 무응답이 감지된 단계
	timedOutStage    string             // P2-2: 제한시간/강제 종료 flag — 다음 AgentDoneMsg를 timeout으로 해석
	timedOutSeconds  int
	ocWatch          *openCodeWatch // opencode session watch for the running execution (design doc 31)
	openCodeDBPath   string         // opencode.db path override (empty: usage.DefaultOpenCodeDB, tests inject)

	knowledge        *knowledge.Stores             // 과거 지식 저장소(rag.enabled=false 또는 열기 실패 시 nil/부분 nil)
	knowledgeStack   []string                      // 감지된 프로젝트 스택 태그
	knowledgeOffOnce bool                          // 이번 작업만 지식 참조 끄기(Idle에서 alt+k 토글)
	knowledgeReq     string                        // 현재 지식 집합을 검색한 요구사항(재실행 시 재검색 방지)
	curatorCancels   map[string]context.CancelFunc // 실행 중인 Curator 취소 함수(기획서 경로별, 종료 시 호출)
	retryVerdict     agent.Verdict                 // 재시도 예산 소진 시점의 판정(연장 재시도 지식 질의용)

	mode        workflow.Mode // 저장된 실행 모드(.dev-flow/mode, Idle에서 alt+p로 전환)
	lastPlanDoc string        // 직전에 완료한 PLAN 기획서 경로([이어서 구현]용)

	pendingAttach   *workflow.AttachedPlan // 제출 전 Idle에서 첨부한 기획서(alt+o 또는 [이어서 구현])
	oneShotBuild    bool                   // [이어서 구현]으로 들어온 1회성 BUILD 대기(저장된 모드는 PLAN 유지)
	pendingWork     string                 // 제출 시 이어갈 업무 폴더([이어서 구현]·업무 PLAN.md 첨부, 세션 저장 안 함)
	picker          *layout.Picker         // 열려 있는 기획서 첨부 선택 목록(nil이면 닫힘)
	pickerItems     []string               // picker 항목별 기획서 경로("" = 첨부 해제) 또는 업무 폴더("" = 구분 항목)
	pickerKind      string                 // 열린 picker 종류("" = 기획서 첨부, pickerWork = 업무 선택)
	workNextDir     string                 // [다음 단계 진행] 버튼이 이어갈 업무 폴더(세션 저장 안 함)
	workAbandonDir  string                 // 업무 선택 목록에서 x 한 번으로 종료 확인 대기 중인 업무 폴더
	workCompleteDir string                 // 업무 선택 목록에서 d 한 번으로 수동 완료 확인 대기 중인 업무 폴더

	agentsPicker *layout.Picker // 열려 있는 역할별 CLI 선택 목록(nil이면 닫힘, mainmodel_agents.go)
	agentsRole   string         // CLI 단계에서 고른 역할("" = 역할 단계)

	rollbackFromQuit bool // [작업 롤백] 선택이 ctrl+c 중단에서 왔는가([변경 유지] 시 종료로 이어짐)

	rollbackStage  config.Stage // stage that stopped before the rollback question ("" while it still runs)
	builderResumed bool         // the Builder prompt says that an earlier run stopped midway
	suspendedOffer string       // work folder of the stopped task offered at startup

	updateAvailable bool // T4: 시작 확인에서 새 버전이 있다는 결과(Idle 제목 배지·재표시용)

	commitDiffView        bool     // 문서 18: 로그 패널이 diff 화면으로 교체된 상태
	commitLogBackup       []string // diff 화면 진입 전의 원래 로그
	commitDiffSeq         int      // diff 계산 요청 시퀀스(늦은 비동기 결과 폐기용)
	commitDiffPending     bool     // diff 계산 Cmd 진행 중(중복 토글 방지)
	commitEditing         bool     // 커밋 메시지 편집 중
	commitMessageOverride string   // 사용자가 수정한 커밋 메시지(빈 값 = 기본 메시지)
}

// runTailMax는 runTail에 보관하는 최대 라인 수다.
const runTailMax = 50

// absPath는 생성 시점 cwd 기준 절대 경로를 돌려준다(실패 시 원래 경로).
// 비동기 기록이 이후 cwd 변경을 따라가지 않도록 경로를 고정하는 용도다.
func absPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

func NewMainModel(cfg config.Config, sessionState config.SessionState) MainModel {
	m := MainModel{
		cfg:      cfg,
		session:  sessionState,
		layout:   layout.NewLayout(),
		spinner:  []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"},
		wf:       &workflow.Engine{Stage: model.StageIdle, MaxRetries: cfg.MaxRetries, GitAutoCommit: cfg.GitAutoCommit, MaxFeedbackBytes: cfg.MaxFeedbackBytes},
		sessions: session.NewJSONFileRepository(""),
		events:   events.NewJSONLFileSink(absPath(filepath.Join(config.LogsDir, "events.jsonl")), 10<<20), // 10MB 회전
	}
	m.mode = config.LoadMode()
	// 프롬프트 언어 반영(promptLanguage) — main.go의 서브커맨드 분기 전 설정과
	// 같은 규칙(명시적 en만 영문, 그 밖은 ko). 직접 MainModel을 만드는 경로에서도
	// 설정이 반영되도록 초기화 시 적용한다.
	if cfg.PromptLanguage == config.PromptLanguageEn {
		workflow.SetPromptLang(workflow.PromptEn)
	} else {
		workflow.SetPromptLang(workflow.PromptKo)
	}
	m.initKnowledge()
	m.setIdleTitle()
	if sessionState.Requirement == "" {
		m.showWorkBanner() // 진행 중 업무 📌 표시(세션 복구 확인 중에는 생략)
	}

	if sessionState.Requirement != "" {
		// 세션 복구 시 즉시 재실행하지 않는다(중복 실행 방지).
		// Idle로 진입해 재개 확인 버튼으로 사용자 결정을 기다린다.
		m.restoreSession(sessionState)
		m.setIdleTitle()

		m.layout.LogPanel.AppendLine(i18n.T("log.sessionPrevFound"))
		m.layout.LogPanel.AppendLine(i18n.T("log.sessionPrevRequirement", sessionState.Requirement))
		m.layout.LogPanel.AppendLine(i18n.T("log.sessionPrevStage", sessionState.Stage, sessionState.RetryCount))
		if session.PreviousAlive(session.Session{LastPid: sessionState.LastPid, LastAgent: sessionState.LastAgent}) {
			m.layout.LogPanel.AppendLine(i18n.T("log.sessionPrevAlive", sessionState.LastPid))
		}
		m.layout.InputPanel.Blur()
		if sessionState.PendingDecision != "" {
			// 재시도 초과/사용량 초과로 선택 대기 중이던 세션 — 선택 UI 복구(Stage4)
			if kind, stage := workflow.ParsePendingDecision(sessionState.PendingDecision); kind == workflow.PendingUsageLimit {
				m.layout.LogPanel.AppendLine(i18n.T("log.sessionPrevUsageLimit", stage))
				m.showUsageLimitChoice(stage)
				return m
			} else if kind == workflow.PendingCrash {
				m.layout.LogPanel.AppendLine(i18n.T("log.sessionPrevCrashed", stage))
			} else if kind == workflow.PendingRollback {
				// 작업 중단 후 롤백 선택 대기 중이던 세션(P1-2) — 롤백 버튼 복구.
				m.layout.LogPanel.AppendLine(i18n.T("log.sessionPrevRollbackWait"))
				if m.wf.Checkpoint == nil {
					m.layout.LogPanel.AppendLine(i18n.T("log.sessionPrevNoCheckpoint"))
				}
				m.rollbackStage = restoredRollbackStage(sessionState.Stage)
				m.layout.LogPanel.AppendLine(i18n.T("resume.rollbackHint", stageLabel(m.rollbackStage)))
				m.layout.InputPanel.ShowRestoredRollbackButtons()
				return m
			} else {
				m.layout.LogPanel.AppendLine(i18n.T("log.sessionPrevRetryWait"))
			}
			m.layout.InputPanel.ShowRetryButtons()
		} else {
			m.layout.InputPanel.ShowResumeButtons()
		}
		return m
	}

	if !config.LocalConfigExists() {
		m.state.Stage = model.StageConfigWizard
		m.state.WizardStep = model.WizardStepMaxRetries
		m.state.WizardAnswers = make(map[string]string)
		return m
	}

	m.state.Stage = model.StageIdle
	m.offerSuspended()
	return m
}

func (m MainModel) Init() tea.Cmd {
	cmds := []tea.Cmd{m.spinnerTickCmd()}

	if m.state.Stage == model.StageConfigWizard {
		cmds = append(cmds, func() tea.Msg { return model.WizardPromptMsg{} })
	}

	// 세션 복구 시 즉시 PhaseStartMsg를 재발행하지 않는다.
	// NewMainModel이 재개 확인 버튼을 표시하고, 사용자의 선택
	// (SessionResumeMsg/SessionDiscardMsg)으로만 실행을 시작한다.

	return tea.Batch(cmds...)
}

func (m *MainModel) displayWizardPrompt() {
	m.layout.LogPanel.Clear()

	switch m.state.WizardStep {
	case model.WizardStepMaxRetries:
		m.layout.LogPanel.AppendLine(i18n.T("log.wizardQMaxRetries"))
		m.layout.InputPanel.SetPlaceholder(i18n.T("input.wizardConfirmHint"))
	case model.WizardStepGitAutoCommit:
		m.layout.LogPanel.AppendLine(i18n.T("log.wizardQGitAutoCommit"))
		m.layout.InputPanel.SetPlaceholder(i18n.T("input.wizardConfirmHint"))
	case model.WizardStepGitAutoPush:
		m.layout.LogPanel.AppendLine(i18n.T("log.wizardQGitAutoPush"))
		m.layout.InputPanel.SetPlaceholder(i18n.T("input.wizardConfirmHint"))
	case model.WizardStepIncludeGitContext:
		m.layout.LogPanel.AppendLine(i18n.T("log.wizardQIncludeGitContext"))
		m.layout.InputPanel.SetPlaceholder(i18n.T("input.wizardConfirmHint"))
	case model.WizardStepConfirm:
		maxRetries := "3"
		if mr, ok := m.state.WizardAnswers["maxRetries"]; ok && mr != "" {
			maxRetries = mr
		}
		gitAutoCommit := "false"
		if m.state.WizardAnswers["gitAutoCommit"] == "true" {
			gitAutoCommit = "true"
		}
		gitAutoPush := "false"
		if m.state.WizardAnswers["gitAutoPush"] == "true" {
			gitAutoPush = "true"
		}
		includeGitContext := "false"
		if m.state.WizardAnswers["includeGitContext"] == "true" {
			includeGitContext = "true"
		}

		m.layout.LogPanel.AppendLine(i18n.T("log.wizardSummary", maxRetries, gitAutoCommit, gitAutoPush, includeGitContext))
		m.layout.InputPanel.SetPlaceholder(i18n.T("input.wizardSaveHint"))
	}

	m.layout.InputPanel.Focus()
}

func (m *MainModel) handleButtonAction(kind layout.ButtonKind) tea.Cmd {
	// [작업 롤백]/[변경 유지] 선택 대기(P1-2) — 다른 어떤 분기보다 먼저.
	if m.wf.PendingDecision == workflow.PendingRollback {
		switch kind {
		case layout.ButtonRollback, layout.ButtonKeepChanges:
			return m.handleRollbackChoice(kind)
		case layout.ButtonResume: // only after a restart
			return m.resumeAt(m.stoppedStage())
		}
		return nil
	}

	// 재시도 초과 선택 대기(Stage4): 어떤 단계든 pendingDecision 우선 처리.
	// 무응답 선택 대기(P2-2) — 프로세스는 아직 살아 있고 버튼만 표시된 상태다.
	if m.stallActive {
		switch kind {
		case layout.ButtonStallWait:
			m.handleStallWait()
		case layout.ButtonStallKill:
			return m.handleStallKill()
		}
		return nil
	}

	if m.wf.PendingDecision != "" {
		switch kind {
		case layout.ButtonRetry:
			pendingKind, stage := workflow.ParsePendingDecision(m.wf.PendingDecision)
			if stage == "" {
				return nil
			}
			m.wf.PendingDecision = ""
			m.layout.InputPanel.HideButtons()
			if pendingKind == workflow.PendingUsageLimit {
				// 사용량 초과는 예산과 무관 — 연장 없이 같은 단계를 재실행한다.
				m.layout.LogPanel.AppendLine(i18n.T("log.resumeUsageLimit", stage))
				// 기다린 사이 한도가 풀렸을 수 있으므로 그 역할은 원래 설정부터 다시 시도한다.
				m.wf.Fallback.ResetRole(m.pendingStageRole(stage))
				m.builderResumed = stage == "builder"
			} else if pendingKind == workflow.PendingCrash {
				// 비정상 종료도 예산을 소진하지 않았으므로 연장 없이 같은 단계를 재실행한다.
				m.layout.LogPanel.AppendLine(i18n.T("log.resumeCrashed", stage))
			} else {
				// Pre-flight Ruling 4: 예산은 초기값만큼 연장(반복 허용), RetryCount 유지.
				m.wf.MaxRetries += m.cfg.MaxRetries
				m.layout.LogPanel.AppendLine(i18n.T("log.resumeRetryExtended", m.wf.MaxRetries, stage))
				if stage == "builder" {
					// 연장 재시도도 일반 재시도와 같은 질의로 추가 지식을 찾는다(M1). 세션 복구 후라
					// 판정이 없으면 요구사항만으로 검색한다.
					m.prepareKnowledgeRetry(m.retryVerdict)
				}
			}
			m.retryVerdict = agent.Verdict{}
			m.syncWorkflow()
			m.emitEvent(events.EventRetryScheduled, "", "", map[string]string{"stage": stage, "resumed": "user_choice", "pending": pendingKind, "max_retries": strconv.Itoa(m.wf.MaxRetries)})
			m.saveSessionState(pipelineStageName(m.wf.Stage), false) // 연장·대기 해제 저장(I4)
			var phase model.Stage
			switch stage {
			case "architect":
				phase = model.StageArchitect
			case "builder":
				phase = model.StageBuilder
			case "verifier":
				phase = model.StageVerifier
			case "hitl":
				phase = model.StageHITL
			default:
				m.layout.LogPanel.AppendLine(i18n.T("log.resumeUnknownPending", stage))
				m.wf.PendingDecision = ""
				m.layout.InputPanel.HideButtons()
				return nil
			}
			return func() tea.Msg { return model.PhaseStartMsg{Phase: phase} }
		case layout.ButtonTakeover:
			return m.takeOverBuilder()
		case layout.ButtonAbort:
			// Builder 실행 이력이 있으면 즉시 중단 대신 롤백 선택을 제안한다(P1-2).
			if m.offerRollback(false) {
				return nil
			}
			m.abortPipeline(true) // 재시도 대기 중단 — 기획서 보존(I6)
			return nil
		}
		return nil
	}

	if m.state.Stage == model.StageHITL {
		switch kind {
		case layout.ButtonApprove:
			m.layout.InputPanel.HideButtons()
			// 승인 기록(Stage4): Builder 크래시 조건부 재시도의 근거가 된다.
			m.wf.ApproveStep(workflow.StepHITL)
			m.wf.FinishStep(workflow.StepHITL, workflow.StepPassed)
			m.emitEvent(events.EventApprovalGiven, "", "", map[string]string{"stage": "hitl"})
			if m.isPlanTask() {
				return m.completePlanDoc() // PLAN: Builder 없이 기획서 저장으로 끝낸다
			}
			m.saveSessionState(config.StageBuilder, false) // 승인 기록 즉시 저장(I4)
			return func() tea.Msg { return model.PhaseStartMsg{Phase: model.StageBuilder} }
		case layout.ButtonModify:
			m.layout.InputPanel.Reset()
			m.layout.InputPanel.Focus()
			m.state.Stage = model.StageIdle
			m.wf.Stage = model.StageIdle // Engine 동기화(M2)
			m.restoreAttachmentForRevise()
		case layout.ButtonAbort:
			m.abortPipeline(false) // HITL 중단 — 기존 동작(기획서 삭제) 유지
		}
	} else if m.state.Stage == model.StageIdle && m.layout.InputPanel.ButtonsVisible() {
		// 세션 재개 확인 버튼(복구 세션 존재 시 Idle에서 표시)
		if dir := m.suspendedOffer; dir != "" {
			m.suspendedOffer = ""
			if kind == layout.ButtonResume {
				if cmd, ok := m.resumeSuspended(dir, ""); ok {
					return cmd
				}
			}
			m.declineSuspended(dir)
			return nil
		}
		switch kind {
		case layout.ButtonResume:
			m.layout.InputPanel.HideButtons()
			return func() tea.Msg { return model.SessionResumeMsg{} }
		case layout.ButtonDiscard:
			m.layout.InputPanel.HideButtons()
			return func() tea.Msg { return model.SessionDiscardMsg{} }
		case layout.ButtonPlanFinish:
			m.layout.InputPanel.HideButtons()
			m.layout.InputPanel.Focus()
			m.layout.LogPanel.AppendLine(i18n.T("log.nextRequirementPrompt"))
		case layout.ButtonPlanBuild:
			m.startPlanBuild()
		case layout.ButtonWorkNext, layout.ButtonWorkFinish, layout.ButtonWorkComplete:
			return m.handleWorkNextButton(kind)
		}
	} else if m.state.Stage == model.StageConfirmCommit {
		switch kind {
		case layout.ButtonCommit:
			m.layout.InputPanel.HideButtons()
			return func() tea.Msg { return model.CommitConfirmedMsg{} }
		case layout.ButtonCommitEdit:
			m.startCommitEdit() // 문서 18 — [메시지 수정]
			return nil
		case layout.ButtonCommitSkip:
			m.layout.InputPanel.HideButtons()
			return func() tea.Msg { return model.CommitSkippedMsg{} }
		}
	} else if m.state.Stage == model.StageConfirmPush {
		switch kind {
		case layout.ButtonPush:
			m.layout.InputPanel.HideButtons()
			return m.runGitPush()
		case layout.ButtonSkip:
			m.layout.InputPanel.HideButtons()
			return func() tea.Msg { return model.PushSkippedMsg{} }
		}
	}
	return nil
}

func (m MainModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	if m.state.Quitting {
		// The run killed by quitting must not count as a crash of the stage that
		// was saved, nor start another one before the program ends.
		switch msg.(type) {
		case model.AgentDoneMsg, model.PreVerifyDoneMsg, model.PhaseStartMsg:
			return m, nil
		}
	}

	switch msg := msg.(type) {
	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			// 실행 중인 Builder 작업이면 종료 전 롤백 선택을 먼저 제안한다(P1-2).
			// 선택 대기 중(다시 ctrl+c)이거나 제안 대상이 아니면 그대로 종료한다.
			if m.wf.PendingDecision == "" && m.state.SpinnerActive && m.offerRollback(true) {
				return m, nil
			}
			return m, m.quit()
		}

		if msg.Type == tea.KeyCtrlBackslash {
			m.mouseSelectMode = !m.mouseSelectMode
			if m.mouseSelectMode {
				return m, func() tea.Msg { return tea.DisableMouse() }
			}
			return m, func() tea.Msg { return tea.EnableMouseCellMotion() }
		}

		// 단축키 안내 패널 — 모든 단계에서 단계 분기보다 먼저 처리해 입력창·HITL 토글로 새지 않게 한다.
		if msg.String() == "alt+h" {
			m.layout.ToggleHelp()
			return m, nil
		}

		// 커밋 검토 전용 키(diff 토글·메시지 편집, 문서 18) — 단계 분기 전에 가로채
		// 편집 중 키가 버튼 블록의 Tab/Enter로 새지 않게 한다.
		if handled, cmd := m.handleCommitKey(msg); handled {
			return m, cmd
		}

		if m.state.Stage == model.StageConfigWizard {
			switch msg.Type {
			case tea.KeyEnter:
				value := m.layout.InputPanel.Value()
				m.layout.InputPanel.Clear()
				if v := strings.ToLower(strings.TrimSpace(value)); v == "/exit" || v == "/quit" {
					return m, m.quit()
				}

				if m.state.WizardStep == model.WizardStepConfirm {
					// 확인 단계: Enter로 저장(파싱 정책은 workflow가 담당)
					if value == "" {
						maxRetries := 3
						if mr, ok := m.state.WizardAnswers["maxRetries"]; ok && mr != "" {
							if val, err := strconv.Atoi(mr); err == nil {
								maxRetries = val
							}
						}

						// 현재 설정(기본+전역 병합)을 복사해 위자드 필드만 바꾼다 — RAG 등
						// 위자드가 묻지 않는 필드를 0 값으로 저장하면 명시값으로 병합된다(C1).
						newCfg := m.cfg
						newCfg.MaxRetries = maxRetries
						newCfg.GitAutoCommit = m.state.WizardAnswers["gitAutoCommit"] == "true"
						newCfg.GitAutoPush = m.state.WizardAnswers["gitAutoPush"] == "true"
						newCfg.IncludeGitContext = m.state.WizardAnswers["includeGitContext"] == "true"

						cmds = append(cmds, func() tea.Msg {
							return model.WizardDoneMsg{Config: newCfg}
						})
					}
				} else {
					// 답변 파싱·검증·다음 단계 판정은 workflow가 담당(Stage3 위임)
					next, warning := workflow.ParseWizardAnswer(m.state.WizardStep, value, m.state.WizardAnswers)
					if warning != "" {
						m.layout.LogPanel.AppendLine(warning)
					}
					m.state.WizardStep = next
					m.displayWizardPrompt()
				}

				return m, tea.Batch(cmds...)

			default:
				var layoutCmd tea.Cmd
				m.layout.InputPanel, layoutCmd = m.layout.InputPanel.Update(msg)
				if layoutCmd != nil {
					cmds = append(cmds, layoutCmd)
				}
			}
			return m, tea.Batch(cmds...)
		}

		if m.state.Stage == model.StageIdle {
			if m.picker != nil {
				// 첨부·업무 선택 목록이 열려 있으면 모든 키를 목록이 먼저 받는다(입력창으로 새지 않게).
				if m.pickerKind == pickerWork {
					return m, m.handleWorkPickerKey(msg)
				}
				m.handlePickerKey(msg)
				return m, nil
			}
			if m.agentsPicker != nil {
				// 역할별 CLI 선택 목록도 동일하게 모달로 동작한다(입력창으로 새지 않게).
				m.handleAgentsPickerKey(msg)
				return m, nil
			}
			if msg.String() == "alt+k" && !m.layout.InputPanel.ButtonsVisible() {
				m.toggleKnowledgeOff()
				return m, nil
			}
			if msg.String() == "alt+p" && !m.layout.InputPanel.ButtonsVisible() {
				if m.oneShotBuild {
					m.cancelOneShot() // 1회성 대기 취소 — 저장된 모드는 바꾸지 않는다
				} else {
					m.toggleMode()
				}
				return m, nil
			}
			if msg.String() == "alt+o" && !m.layout.InputPanel.ButtonsVisible() {
				m.openAttachPicker()
				return m, nil
			}
			if msg.String() == "alt+n" && !m.layout.InputPanel.ButtonsVisible() {
				// 다음 단계 진행 — 입력창 내용은 [추가 지시]로 붙는다(문서 29 4.4·4.5).
				return m, m.nextWork(strings.TrimSpace(m.layout.InputPanel.Value()))
			}
			if msg.String() == "alt+a" && !m.layout.InputPanel.ButtonsVisible() {
				m.openAgentsPicker()
				return m, nil
			}
			if msg.Type == tea.KeyEsc && m.oneShotBuild && !m.layout.InputPanel.ButtonsVisible() {
				m.cancelOneShot()
				return m, nil
			}
			switch msg.Type {
			case tea.KeyEnter:
				value := m.layout.InputPanel.Value()
				if !m.layout.InputPanel.ButtonsVisible() {
					if handled, cmd := m.handleSlashCommand(value); handled {
						m.layout.InputPanel.Clear()
						return m, cmd
					}
				}
				if dir := m.continuingWorkDir(); dir != "" {
					// 업무 이어가기([이어서 구현]·업무 PLAN.md 첨부·이어가기 단계의 [기획수정]) —
					// 입력은 단계 Requirement를 대체하지 않고 [추가 지시]로 붙는다(빈 입력 허용).
					if m.pendingWork != "" { // a new start, not [기획수정]
						if cmd, ok := m.resumeSuspended(dir, strings.TrimSpace(value)); ok {
							cmds = append(cmds, cmd)
							break
						}
					}
					if cmd := m.startWorkStage(dir, value); cmd != nil {
						cmds = append(cmds, cmd)
					}
					break
				}
				if value == "" && m.pendingAttach != nil {
					value = workflow.AttachmentRequirement(m.pendingAttach.Name())
				}
				if value != "" {
					m.state.Requirement = value
					m.layout.InputPanel.Clear()
					m.layout.InputPanel.Blur()
					prevPlan := m.state.Filename // [기획수정]으로 돌아온 경우 이전 TEMP 기획서
					m.wf.Mode = m.taskMode()
					if m.oneShotBuild || m.pendingAttach != nil {
						m.wf.Mode = workflow.ModeBuild // 첨부 기획서 구현은 항상 BUILD
					}
					m.wf.Attached = m.pendingAttach
					m.pendingAttach = nil
					m.oneShotBuild = false
					prevWork := m.wf.Work // [기획수정]으로 돌아온 1단계 업무(TEMP 폴더)
					m.wf.Work = nil
					if m.wf.Mode == workflow.ModePlan {
						m.state.Filename = m.beginPlanWork(m.state.Requirement)
					} else {
						m.state.Filename = m.beginWork(m.state.Requirement)
					}
					if prevWork != nil && (m.wf.Work == nil || prevWork.Dir != m.wf.Work.Dir) {
						// 같은 요구사항이면 같은 TEMP 폴더를 다시 쓰므로 지우지 않는다.
						m.discardTempWorkDir(prevWork.Dir, i18n.T("work.discardReasonPlanEdit"))
					}
					m.discardRevisedPlan(prevPlan, m.state.Filename)
					cmds = append(cmds, m.startArchitectTask(m.state.Requirement, m.state.Filename))
				}
			default:
				var layoutCmd tea.Cmd
				m.layout.InputPanel, layoutCmd = m.layout.InputPanel.Update(msg)
				if layoutCmd != nil {
					cmds = append(cmds, layoutCmd)
				}
			}
		}

		if m.state.Stage == model.StageHITL || m.state.Stage == model.StageConfirmCommit || m.state.Stage == model.StageConfirmPush ||
			(m.state.Stage == model.StageIdle && m.layout.InputPanel.ButtonsVisible()) ||
			m.wf.PendingDecision != "" || m.stallActive { // 재시도·무응답 선택 대기 — 어떤 단계든 입력 허용(C3, P2-2)
			switch msg.Type {
			case tea.KeyRunes:
				// HITL 지식 항목 제외 토글(1~9) — 버튼 포커스는 건드리지 않는다.
				if m.state.Stage == model.StageHITL && len(msg.Runes) == 1 {
					m.toggleKnowledgeExclusion(msg.Runes[0])
				}
			case tea.KeyTab:
				m.layout.InputPanel.FocusNextButton()
			case tea.KeyShiftTab:
				m.layout.InputPanel.FocusPrevButton()
			case tea.KeyEnter:
				selected := m.layout.InputPanel.GetFocusedButtonKind()
				if cmd := m.handleButtonAction(selected); cmd != nil {
					cmds = append(cmds, cmd)
				}
				if m.state.Quitting {
					return m, tea.Quit
				}
			}
		}

	case layout.ButtonClickMsg:
		if cmd := m.handleButtonAction(msg.Kind); cmd != nil {
			cmds = append(cmds, cmd)
		}
		if m.state.Quitting {
			return m, tea.Quit
		}

	case tea.MouseMsg:
		if m.mouseSelectMode {
			break
		}
		// LogPanel은 모든 스테이지에서 마우스 스크롤 지원
		var logCmd tea.Cmd
		m.layout.LogPanel, logCmd = m.layout.LogPanel.Update(msg)
		if logCmd != nil {
			cmds = append(cmds, logCmd)
		}
		// InputPanel 버튼 클릭은 HITL/ConfirmCommit/ConfirmPush/재개 확인(Idle)에서만
		if m.state.Stage == model.StageHITL || m.state.Stage == model.StageConfirmCommit || m.state.Stage == model.StageConfirmPush ||
			(m.state.Stage == model.StageIdle && m.layout.InputPanel.ButtonsVisible()) ||
			m.wf.PendingDecision != "" || m.stallActive { // 재시도·무응답 선택 대기 — 마우스도 동일 게이트(C3, P2-2)
			var layoutCmd tea.Cmd
			m.layout.InputPanel, layoutCmd = m.layout.InputPanel.Update(msg)
			if layoutCmd != nil {
				cmds = append(cmds, layoutCmd)
			}
		}

	case model.WizardPromptMsg:
		(&m).displayWizardPrompt()

	case tea.WindowSizeMsg:
		m.layout.SetSize(msg.Width, msg.Height)

	case model.PhaseStartMsg:
		m.state.Stage = msg.Phase
		m.wf.Stage = msg.Phase // Engine 단일 출처 동기화(Stage3)
		switch msg.Phase {
		case model.StageArchitect:
			agentName := "claude"
			m.layout.LogPanel.Clear()
			if m.isPlanTask() {
				agentName = "planner"
				m.beginFallbackStage("planner")
				m.layout.SetLogTitle(i18n.T("plan.logTitlePlanner", m.fallbackTitle("planner", "Claude")), planTitleColor)
				m.layout.LogPanel.AppendLine(i18n.T("plan.startLogPlanner"))
			} else {
				m.beginFallbackStage("architect")
				m.layout.SetLogTitle("🧠 Phase 1: Architect ("+m.fallbackTitle("architect", "Claude")+")", lipgloss.Color("46"))
				m.layout.LogPanel.AppendLine(i18n.T("log.architectStart"))
			}
			m.state.SpinnerActive = true
			m.progress.Start(time.Now())
			m.saveSessionState(config.StageArchitect, true) // 재실행 단계 기록(I4 — 재시도 재진입 포함)
			cmds = append(cmds, m.beginAgentRun(workflow.StepArchitect, agentName))

		case model.StageBuilder:
			m.layout.LogPanel.AppendLine("─────────────────────────────────────────")
			m.beginFallbackStage("builder")
			title, startLog, titleColor := m.builderStageMessages()
			m.layout.SetLogTitle(title, titleColor)
			m.layout.LogPanel.AppendLine(startLog)
			m.state.SpinnerActive = true
			m.progress.Start(time.Now())
			m.ensureCheckpoint()                          // Builder 첫 시작 시 1회(P1-2) — 재시도 재진입은 기존 유지
			m.saveSessionState(config.StageBuilder, true) // 재실행 단계 기록(I4)
			cmds = append(cmds, m.beginAgentRun(workflow.StepBuilder, "opencode"))

		case model.StageVerifier:
			m.layout.LogPanel.AppendLine("─────────────────────────────────────────")
			m.beginFallbackStage("verifier")
			m.layout.SetLogTitle("🔍 Phase 3: Verifier ("+m.fallbackTitle("verifier", "Claude")+")", lipgloss.Color("220"))
			m.layout.LogPanel.AppendLine(i18n.T("log.verifierStart"))
			m.state.VerifierOutput = nil
			m.state.SpinnerActive = true
			m.progress.Start(time.Now())
			m.saveSessionState("verifier", true)
			cmds = append(cmds, m.beginAgentRun(workflow.StepVerifier, "verifier"))

		case model.StageHITL:
			m.wf.BeginStep(workflow.StepHITL) // 논리 단계 기록(Stage4)
			m.state.SpinnerActive = false
			m.layout.InputPanel.Blur()
			approveLabel := i18n.T("button.approveRun")
			if m.isPlanTask() {
				approveLabel = i18n.T("button.approve") // PLAN은 실행(Builder) 없이 기획서 저장만 한다
				m.layout.InputPanel.ShowPlanHITLButtons()
			} else {
				m.layout.InputPanel.ShowHITLButtons()
			}
			if msg.PlanInvalid {
				// 스키마 검증 실패 후 진입 — [실행/승인] 기본 포커스를 피해
				// 무효 기획서로 Builder가 진행되는 사고를 막는다(리뷰 I3).
				m.layout.LogPanel.AppendLine(i18n.T("plan.schemaFailedHITL", approveLabel))
				m.layout.InputPanel.FocusButton(layout.ButtonModify)
			} else {
				m.layout.LogPanel.AppendLine(i18n.T("plan.createdDone"))
			}
			m.printKnowledgeList()
			m.saveSessionState("hitl", false)

		case model.StageConfirmPush:
			m.state.SpinnerActive = false
			m.layout.LogPanel.AppendLine(i18n.T("commit.pushChoice"))
			m.layout.InputPanel.Blur()
			m.layout.InputPanel.ShowPushButtons()
		}

	case model.SpinnerTickMsg:
		m.spinnerIdx = (m.spinnerIdx + 1) % len(m.spinner)
		cmds = append(cmds, m.spinnerTickCmd())
		now := time.Now()
		// 장시간 무출력 시 생존 근거를 로그에 남긴다(빈 화면 방지).
		if m.state.SpinnerActive && m.progress.HeartbeatDue(now, model.HeartbeatInterval) {
			m.layout.LogPanel.AppendLine(m.heartbeatLine(now))
		}
		m.checkStall(now)
		m.checkStageTimeout(now)
		if c := m.checkOpenCodeWatch(now); c != nil {
			cmds = append(cmds, c)
		}

	case model.OpenCodeWatchMsg:
		m.handleOpenCodeWatch(msg)

	case model.AgentOutputMsg:
		m.progress.MarkOutput(time.Now())
		if !msg.Shown {
			m.layout.LogPanel.AppendLine(msg.Line)
		}
		if msg.Progress {
			break // what the agent is doing, not what it answered
		}
		m.runTail = append(m.runTail, msg.Line)
		if len(m.runTail) > runTailMax {
			m.runTail = m.runTail[len(m.runTail)-runTailMax:]
		}
		switch msg.Agent {
		case "claude":
			m.state.ClaudeOutput = append(m.state.ClaudeOutput, msg.Line)
		case "opencode":
			m.state.OpenCodeOutput = append(m.state.OpenCodeOutput, msg.Line)
		case "verifier":
			m.state.VerifierOutput = append(m.state.VerifierOutput, msg.Line)
		}

	case model.AgentActivityMsg:
		m.progress.MarkActivity(time.Now())

	case model.AgentDoneMsg:
		m.state.SpinnerActive = false
		m.progress.Stop()

		// 대용량 프롬프트 자동 폴백 등 사용자 안내 한 줄(P0-2).
		if msg.Notice != "" {
			m.layout.LogPanel.AppendLine(msg.Notice)
		}

		// 실행 종료 기록(Stage4): EndedAt/ExitCode/LogFile 반영 + 피드백 첨부용 경로.
		if m.currentExecID != "" {
			m.wf.FinishExecution(m.currentExecID, time.Now(), msg.ExitCode, "", m.currentLogFile)
			m.wf.LastLogPath = m.currentLogFile
			m.emitEvent(events.EventExecutionFinished, "", m.currentExecID, map[string]string{"exit": strconv.Itoa(msg.ExitCode)})
			m.currentExecID = ""
		}
		m.currentAgentName = ""

		// A run killed by the opencode session watch carries the provider failure
		// into the usual fallback/usage-limit detection (design doc 31).
		if line := m.takeOpenCodeWatchFailure(); line != "" {
			msg.ErrorLog = strings.TrimSpace(msg.ErrorLog + "\n" + line)
			if msg.ExitCode == 0 { // killed run is never a success, even if opencode exits 0 on SIGTERM
				msg.ExitCode = -1
			}
			m.timedOutStage, m.timedOutSeconds = "", 0
			m.stallActive, m.stallStage = false, ""
		}

		// 단계 제한시간/Stall 강제 종료로 끝난 실행은 exit code와 무관하게 timeout 경로로 해석한다(P2-2).
		if timeoutStage, timeoutSeconds := m.timedOutStage, m.timedOutSeconds; timeoutStage != "" {
			m.timedOutStage, m.timedOutSeconds = "", 0
			if cmd := m.handleAgentTimeout(timeoutStage, timeoutSeconds, msg); cmd != nil {
				cmds = append(cmds, cmd)
			}
			break
		}

		// 에이전트 대체(fallbacks): 한도·혼잡으로 결과 없이 끝났으면 다음 대체 항목으로
		// 같은 단계를 다시 실행한다. 설정이 없거나 남은 항목이 없으면 기존 처리로.
		if cmd, handled := m.maybeAgentFallback(msg); handled {
			cmds = append(cmds, cmd)
			break
		}

		// 사용량 한도 초과 감지(출력 꼬리 + stderr). 자동 재시도는 같은 오류를
		// 반복할 뿐이므로 예산을 소진하지 않고 세션을 보존한 채 일시 정지한다.
		usageLine, usageHit := m.detectUsageLimit(msg.ErrorLog, nil)
		if msg.ExitCode != 0 && usageHit {
			m.enterUsageLimitPause(msg.Agent, msg.ExitCode, msg.ErrorLog, usageLine)
			break
		}

		if msg.ExitCode == 0 {
			switch msg.Agent {
			case "claude":
				// Stage5 출력 계약: HITL 진입 전 기획서 최소 스키마 검증.
				// 파싱 실패 시 원문을 반드시 보존한다(사용자 데이터 보호 제약).
				planContent, readErr := os.ReadFile(m.wf.Filename)
				if readErr != nil {
					planContent = nil
				}
				if planErr := agent.ValidatePlan(string(planContent)); planErr != nil {
					// `| tee` 파이프 때문에 claude 실패도 exit 0으로 보인다 — 기획서
					// 파일에 사용량 초과 문구만 남은 경우 스키마 재시도 대신 일시 정지.
					if line, hit := m.detectUsageLimit(msg.ErrorLog, strings.Split(string(planContent), "\n")); hit {
						m.enterUsageLimitPause(msg.Agent, msg.ExitCode, msg.ErrorLog, line)
						break
					}
					if cmd := m.planInvalidCmd(planContent, readErr, planErr); cmd != nil {
						cmds = append(cmds, cmd)
					}
					break
				}
				// 유효한 기획서 — 미리보기 표시 후 기존 HITL 흐름
				if title, summary, perr := agent.PlanPreview(string(planContent)); perr == nil && title != "" {
					m.layout.LogPanel.AppendLine(i18n.T("plan.previewTitle", title))
					if summary != "" {
						m.layout.LogPanel.AppendLine(i18n.T("plan.previewSummary", summary))
					}
				}
				if cmd := m.architectPassedCmd(msg.ExitCode); cmd != nil {
					cmds = append(cmds, cmd)
				}

			case "planner":
				// PLAN 모드: Markdown 기획서 형식 검증 후 HITL(사용량 한도·원문 보존은 claude와 동일)
				if cmd := m.handlePlannerDone(msg); cmd != nil {
					cmds = append(cmds, cmd)
				}

			case "opencode":
				// Builder 완료 → (설정 시) 로컬 사전 검증 → Phase 3 검증 (전이 동기화)
				m.wf.FinishStep(workflow.StepBuilder, workflow.StepPassed)
				m.emitEvent(events.EventStepCompleted, "", "", map[string]string{"stage": "builder"})
				if m.preVerifyEnabled() {
					m.startPreVerify(&cmds)
				} else {
					m.enterVerifierPhase(&cmds)
				}

			case "verifier":
				// Stage5: 구조화 판정(JSON 우선, 문자열 폴백 — 구형 CLI 호환).
				// JSON 판정 시 피드백 본문은 구조화 항목으로 대체한다.
				verdict := agent.ParseVerdict(m.state.VerifierOutput)
				if !verdict.Passed && verdict.FoundBy != agent.VerdictFoundJSON && usageHit {
					// 판정 없이 사용량 초과 문구로 끝난 실행 — Builder 재시도 대신 일시 정지.
					// (JSON 판정이 있으면 실제 검증 실패이므로 기존 재시도 경로 유지)
					m.enterUsageLimitPause(msg.Agent, msg.ExitCode, msg.ErrorLog, usageLine)
					break
				}
				verdictBody := strings.Join(m.state.VerifierOutput, "\n")
				if verdict.FoundBy == agent.VerdictFoundJSON {
					verdictBody = verdict.FeedbackBody()
				}
				if !verdict.Passed && verdict.FoundBy == agent.VerdictFoundJSON {
					// 재시도 이력 요약은 판정 이슈를 우선 쓴다(없으면 출력 마지막 줄).
					m.wf.NoteVerdictIssues(verdict.Issues, verdict.FixRequests)
				}
				d := m.wf.OnVerifierDone(msg.ExitCode, verdict.Passed, verdictBody)
				m.syncWorkflow()

				if d.Abort {
					if d.PolicyRejected {
						// 정책 거부(UserCancel/ConfigError) — 즉시 중단, 재시도 제공 금지(I1)
						m.abortPipelineFatal(i18n.T("log.fatalVerifierConfig"))
					} else {
						// 최대 초과 → 자동 중단 대신 사용자 선택 대기(Stage4 behavior_change_3)
						m.recordVerifierFailure(verdictBody)
						m.retryVerdict = verdict // [다시 시도]로 Builder 재진입 시 재시도 지식 질의에 사용(M1)
						m.enterPendingDecision("builder", i18n.T("log.pendingVerifierRepeated"))
					}
				} else if d.Retry {
					// 검증 실패 → 버그 피드백과 함께 Builder 재시도 (직전 결과만 재구성)
					m.emitEvent(events.EventStepFailed, "", "", map[string]string{"stage": "verifier", "reason": "verification"})
					m.emitEvent(events.EventRetryScheduled, "", "", map[string]string{"to": "builder", "attempt": strconv.Itoa(m.state.RetryCount)})
					m.layout.LogPanel.AppendLine(i18n.T("log.verifierRetryBugfix", m.state.RetryCount, m.wf.MaxRetries))
					m.warnIdenticalFailures()
					m.recordVerifierFailure(verdictBody)
					m.prepareKnowledgeRetry(verdict)
					m.saveSessionState(config.StageBuilder, false) // 추가된 지식 집합 즉시 저장
					cmds = append(cmds, func() tea.Msg {
						return model.PhaseStartMsg{Phase: model.StageBuilder}
					})
				} else if d.Next == model.StageConfirmCommit {
					// 검증 성공
					m.wf.FinishStep(workflow.StepVerifier, workflow.StepPassed)
					m.emitEvent(events.EventStepCompleted, "", "", map[string]string{"stage": "verifier"})
					m.layout.LogPanel.AppendLine(i18n.T("log.verifierDone"))
					m.recordRuleOutcome(true)
					m.dropCheckpoint()      // 작업 완료 — 체크포인트 ref 정리(P1-2)
					m.finalizePlan(verdict) // 커밋 메시지·검토가 최종 이름을 쓰도록 먼저 실행
					// Verified: closing the window from here on goes back to the commit
					// review, not to another verification.
					m.saveSessionState(config.StageCommit, false)
					curatorCmd := m.maybeStartCurator(verdict)
					cmds = append(cmds, m.runCommitReview())
					if curatorCmd != nil {
						cmds = append(cmds, curatorCmd)
					}
				} else {
					// 검증 성공 + gitAutoCommit=false → Idle 복귀(기존 리셋)
					m.wf.FinishStep(workflow.StepVerifier, workflow.StepPassed)
					m.wf.CompleteTask(workflow.TaskCompleted)
					m.emitEvent(events.EventStepCompleted, "", "", map[string]string{"stage": "verifier"})
					m.dropCheckpoint() // 작업 완료 — 체크포인트 ref 정리(P1-2)
					// 완료를 표면화한다 — 메시지 없이 Idle로 돌아가면 "멈춤"으로 오인된다.
					m.layout.LogPanel.AppendLine(i18n.T("log.verifierDone"))
					m.recordRuleOutcome(true)
					m.finalizePlan(verdict)
					// resetWorkflow가 지식 상태를 비우므로 Curator 입력은 그 전에 값으로 확정한다.
					if curatorCmd := m.maybeStartCurator(verdict); curatorCmd != nil {
						cmds = append(cmds, curatorCmd)
					}
					m.layout.LogPanel.AppendLine(i18n.T("log.pipelineDoneNoGit", filepath.Base(m.state.Filename)))
					beeep.Notify(i18n.T("log.notifyDoneTitle"), i18n.T("log.notifyDoneBody", m.state.Filename), "")
					m.finishBuildToIdle() // 남은 업무 단계가 있으면 [다음 단계 진행] 버튼
				}
			}
		} else {
			logger.LogError(msg.Agent, fmt.Sprintf("agent failed with exit code %d: %s", msg.ExitCode, msg.ErrorLog))

			switch msg.Agent {
			case "claude", "planner":
				// Architect/Planner 비정상 종료 — 화면이 멈추지 않도록 선택 대기 또는 즉시 중단.
				m.handleArchitectCrash(msg)

			case "opencode":
				// behavior_change_1: 기획서 존재 여부를 호출부가 전달(파일 I/O).
				_, statErr := os.Stat(m.wf.Filename)
				planExists := statErr == nil
				d := m.wf.OnBuilderCrash(msg.ErrorLog, planExists)
				m.syncWorkflow()
				if d.Retry {
					// Engine 판정(d.Next)을 따른다 — 승인+기획서 존재 시 Builder만 재시도
					// (behavior_change_1, C1 수정: 하드코딩 Architect 제거)
					retryTo := pipelineStageName(d.Next)
					m.emitEvent(events.EventStepFailed, "", "", map[string]string{"stage": "builder", "reason": "crash"})
					m.emitEvent(events.EventRetryScheduled, "", "", map[string]string{"to": string(retryTo), "attempt": strconv.Itoa(m.state.RetryCount)})
					m.layout.LogPanel.AppendLine(i18n.T("log.verifierRetryFeedback", m.state.RetryCount, m.wf.MaxRetries))
					m.warnIdenticalFailures()
					cmds = append(cmds, func() tea.Msg {
						return model.PhaseStartMsg{Phase: d.Next}
					})
				} else if d.PolicyRejected {
					// 정책 거부(ConfigError 등) — 재시도 제공 없이 즉시 중단(I1)
					m.abortPipelineFatal(i18n.T("log.fatalBuilderConfig"))
				} else {
					target := "architect"
					if planExists {
						if s, ok := m.wf.StepByKind(workflow.StepHITL); ok && s.Approved {
							target = "builder"
						}
					}
					m.enterPendingDecision(target, i18n.T("log.pendingBuilderRepeated"))
				}

			case "verifier":
				// 크래시 → 피드백과 함께 Builder 재시도 (Engine 판정 위임)
				d := m.wf.OnVerifierDone(msg.ExitCode, false, msg.ErrorLog)
				m.syncWorkflow()
				if d.Retry {
					retryTo := pipelineStageName(d.Next)
					m.emitEvent(events.EventStepFailed, "", "", map[string]string{"stage": "verifier", "reason": "crash"})
					m.emitEvent(events.EventRetryScheduled, "", "", map[string]string{"to": string(retryTo), "attempt": strconv.Itoa(m.state.RetryCount)})
					m.layout.LogPanel.AppendLine(i18n.T("log.verifierRetryFix", m.state.RetryCount, m.wf.MaxRetries))
					m.warnIdenticalFailures()
					cmds = append(cmds, func() tea.Msg {
						return model.PhaseStartMsg{Phase: d.Next}
					})
				} else if d.PolicyRejected {
					m.abortPipelineFatal(i18n.T("log.fatalVerifierConfig"))
				} else {
					m.enterPendingDecision("builder", i18n.T("log.pendingVerifierRun"))
				}
			}
		}

	case model.PreVerifyDoneMsg:
		m.preVerifying = false
		m.state.SpinnerActive = false
		m.progress.Stop()
		m.preservePreVerifyOutput(msg) // 원문은 실행 로그에 그대로 보존

		for _, c := range msg.Result.Commands {
			status := "✅"
			typ := events.EventPreVerifyPassed
			if c.ExitCode != 0 || c.TimedOut {
				status = "❌"
				typ = events.EventPreVerifyFailed
			}
			if c.TimedOut {
				m.layout.LogPanel.AppendLine(i18n.T("log.preverifyItemTimeout", status, model.FormatElapsed(c.Duration), c.Command))
			} else {
				m.layout.LogPanel.AppendLine(fmt.Sprintf("   %s exit %d · %s · %s", status, c.ExitCode, model.FormatElapsed(c.Duration), c.Command))
			}
			m.emitEvent(typ, "", "", map[string]string{
				"command": c.Command, "exit": strconv.Itoa(c.ExitCode),
				"duration_ms": strconv.FormatInt(c.Duration.Milliseconds(), 10),
			})
		}

		if msg.Result.Passed() {
			m.emitEvent(events.EventPreVerifyPassed, "", "", map[string]string{"commands": strconv.Itoa(len(msg.Result.Commands))})
			m.layout.LogPanel.AppendLine(i18n.T("log.preverifyPassed"))
			m.enterVerifierPhase(&cmds)
			break
		}

		failed, _ := msg.Result.Failed()
		feedback := preVerifyFeedback(failed, m.cfg.PreVerify.MaxFeedbackBytes)
		d := m.wf.OnPreVerifyFailed(feedback)
		m.syncWorkflow()
		m.layout.LogPanel.AppendLine(i18n.T("log.preverifyFailed", failed.Command))
		m.emitEvent(events.EventStepFailed, "", "", map[string]string{"stage": "preverify", "reason": "local_check"})
		m.warnIdenticalFailures()
		if d.Abort {
			if d.PolicyRejected {
				m.abortPipelineFatal(i18n.T("log.fatalPreVerify"))
			} else {
				m.recordVerifierFailure(feedback)
				m.enterPendingDecision("builder", i18n.T("log.pendingPreVerify"))
			}
		} else if d.Retry {
			m.emitEvent(events.EventRetryScheduled, "", "", map[string]string{"to": "builder", "attempt": strconv.Itoa(m.state.RetryCount)})
			m.layout.LogPanel.AppendLine(i18n.T("log.preverifyRetry", m.state.RetryCount, m.wf.MaxRetries))
			m.saveSessionState(config.StageBuilder, false)
			cmds = append(cmds, func() tea.Msg {
				return model.PhaseStartMsg{Phase: model.StageBuilder}
			})
		}

	case model.CommitReviewMsg:
		m.state.SpinnerActive = false
		m.commitDiffSeq++ // 이전 검토 라운드의 diff 결과 폐기
		m.commitDiffPending = false
		m.layout.LogPanel.AppendLine(i18n.T("commit.reviewHeader"))
		for _, line := range msg.Changes {
			m.layout.LogPanel.AppendLine("   " + line)
		}
		if len(msg.Sensitive) > 0 {
			for _, s := range msg.Sensitive {
				m.layout.LogPanel.AppendLine(i18n.T("commit.sensitiveDetected", s))
			}
		}
		if line := runtimeSummaryLine(msg.Runtime); line != "" {
			m.layout.LogPanel.AppendLine(line)
		}
		for _, e := range msg.Excluded {
			m.layout.LogPanel.AppendLine(i18n.T("commit.excludedFromCommit", e))
		}
		// 변경 요약(--stat, 문서 18 결정 3) — 계산 실패는 경고 한 줄만 남기고 검토를 계속한다.
		if msg.StatErr != "" {
			m.layout.LogPanel.AppendLine(i18n.T("commit.statErr", msg.StatErr))
		} else {
			for _, line := range msg.Stat {
				m.layout.LogPanel.AppendLine(line)
			}
		}
		m.layout.SetLogTitle(i18n.T("commit.reviewTitle"), lipgloss.Color("220"))
		m.state.Stage = model.StageConfirmCommit
		m.wf.BeginStep(workflow.StepGit) // 커밋/푸시 논리 단계(Stage4)
		m.layout.InputPanel.Blur()
		m.layout.InputPanel.ShowCommitReviewButtons()

	case model.CommitDiffMsg:
		// alt+d diff 화면(문서 18 결정 4) — 늦게 도착했거나 단계·화면이 바뀐 결과는 폐기한다.
		m.commitDiffPending = false
		if m.commitDiffMsgStale(msg) {
			break
		}
		// 실패는 화면 전환 없이 경고만 남긴다.
		if msg.Err != "" {
			m.layout.LogPanel.AppendLine(i18n.T("commit.diffErr", msg.Err))
			break
		}
		m.applyCommitDiff(msg.Text)

	case model.CommitConfirmedMsg:
		m.restoreCommitLog() // diff 화면이면 원래 로그로 복원(결과가 묻히지 않게)
		if m.isPlanTask() {
			cmds = append(cmds, m.runPlanCommitExecute()) // PLAN: 기획서 md 하나만 커밋
		} else {
			cmds = append(cmds, m.runCommitExecute())
		}

	case model.CommitSkippedMsg:
		m.restoreCommitLog()
		// GitAutoCommit=false 경로와 동일한 생략 처리
		m.layout.LogPanel.AppendLine(i18n.T("commit.skipped"))
		m.finishGitSkipped()

	case model.CommitNothingMsg:
		// 커밋 대상 0건 — 검토 화면(StageConfirmCommit) 대신 push/완료로 직행한다.
		m.state.SpinnerActive = false
		// BeginStep(StepGit)은 CommitReviewMsg 경로에서만 호출되므로 여기서 직접
		// 시작해 아래 분기들의 FinishStep과 단계 기록이 짝을 이루게 한다.
		m.wf.BeginStep(workflow.StepGit)
		m.layout.LogPanel.AppendLine(i18n.T("commit.nothingToCommit"))
		m.emitEvent(events.EventStepCompleted, "", "", map[string]string{"stage": "git", "reason": "nothing_to_commit"})
		if msg.AheadErr == "" && msg.Ahead > 0 {
			// 업스트림보다 앞선 커밋이 있으면 기존 push 정책을 그대로 따른다.
			m.layout.LogPanel.AppendLine(i18n.T("commit.pushWaiting", msg.Ahead))
			if m.cfg.GitAutoPush {
				// GitPushDoneMsg가 FinishStep/CompleteTask/Idle 복귀를 마무리한다.
				cmds = append(cmds, m.runGitPush())
			} else {
				cmds = append(cmds, func() tea.Msg {
					return model.PhaseStartMsg{Phase: model.StageConfirmPush}
				})
			}
			break
		}
		if msg.AheadErr != "" {
			// 앞선 커밋 수 확인 실패 — 경고만 남기고 push 없이 완료로 간다(멈추지 않는다).
			logger.LogError("GIT", msg.AheadErr)
			m.layout.LogPanel.AppendLine(i18n.T("commit.pushSkipErr", msg.AheadErr))
		}
		m.finishGitSkipped()

	case model.SessionResumeMsg:
		// 재개는 이전 실행의 이어가기가 아니라 해당 단계의 새 실행이다.
		if cmd := m.resumeAt(m.session.Stage); cmd != nil {
			cmds = append(cmds, cmd)
		}

	case model.SessionDiscardMsg:
		// 세션 폐기 후 완전 초기화
		m.emitEvent(events.EventSessionDiscarded, "", "", nil)
		if w := m.session.Work; w != nil {
			m.discardTempWorkDir(w.Dir, i18n.T("work.discardReasonSessionInit")) // 확정 전 TEMP 업무 폴더만
			m.dropSuspended(w.Dir)
		}
		m.dropCheckpoint() // the ref only; changed files stay
		m.clearSessionState()
		m.session = config.SessionState{}
		m.state.Stage = model.StageIdle
		m.state.Requirement = ""
		m.state.Filename = ""
		m.state.RetryCount = 0
		m.state.SessionID = ""
		m.resetWorkflow()
		m.layout.LogPanel.AppendLine(i18n.T("log.sessionDiscarded"))
		m.layout.InputPanel.Reset()
		m.layout.InputPanel.Focus()
		m.setIdleTitle()

	case model.GitCommitDoneMsg:
		if msg.Success {
			m.emitEvent(events.EventGitCommitted, "", "", nil)
			m.layout.LogPanel.AppendLine(i18n.T("commit.gitCommitDone"))
			if m.cfg.GitAutoPush {
				cmds = append(cmds, m.runGitPush())
			} else {
				cmds = append(cmds, func() tea.Msg {
					return model.PhaseStartMsg{Phase: model.StageConfirmPush}
				})
			}
		} else {
			m.emitEvent(events.EventStepFailed, "", "", map[string]string{"stage": "git", "reason": "commit"})
			m.layout.LogPanel.AppendLine(i18n.T("commit.gitCommitFail", msg.Error))
			logger.LogError("GIT", msg.Error)
			beeep.Notify(i18n.T("log.notifyFailTitle"), i18n.T("log.notifyGitCommitFailBody"), "")
			m.clearSessionState()
			// 검토 화면을 복구해 [커밋 재시도]/[커밋 생략] 탈출구를 보장한다(I4).
			m.layout.InputPanel.ShowCommitReviewButtons()
		}

	case model.GitPushDoneMsg:
		if msg.Success {
			m.wf.FinishStep(workflow.StepGit, workflow.StepPassed)
			m.wf.CompleteTask(workflow.TaskCompleted)
			m.emitEvent(events.EventGitPushed, "", "", nil)
			m.layout.LogPanel.AppendLine(i18n.T("commit.gitPushDone"))
		} else {
			// 푸시 실패도 기록은 정확히 — 완료로 위장하지 않는다(I2).
			m.wf.FinishStep(workflow.StepGit, workflow.StepFailed)
			m.wf.CompleteTask(workflow.TaskFailed)
			m.emitEvent(events.EventStepFailed, "", "", map[string]string{"stage": "git", "reason": "push"})
			m.layout.LogPanel.AppendLine(i18n.T("commit.gitPushFail", msg.Error))
			logger.LogError("GIT", msg.Error)
		}
		beeep.Notify(i18n.T("log.notifyDoneTitle"), i18n.T("log.notifyDoneBody", m.state.Filename), "")
		if m.isPlanTask() {
			m.showPlanDone(m.wf.Filename)
			break
		}
		m.finishBuildToIdle()

	case model.PushSkippedMsg:
		m.layout.LogPanel.AppendLine(i18n.T("commit.gitPushSkipped"))
		m.wf.FinishStep(workflow.StepGit, workflow.StepPassed)
		m.wf.CompleteTask(workflow.TaskCompleted)
		beeep.Notify(i18n.T("log.notifyDoneTitle"), i18n.T("log.notifyDoneBody", m.state.Filename), "")
		if m.isPlanTask() {
			m.showPlanDone(m.wf.Filename)
			break
		}
		m.finishBuildToIdle()

	case CuratorDoneMsg:
		m.handleCuratorDone(msg) // Stage·PendingDecision은 건드리지 않는다

	case model.WizardDoneMsg:
		cfg, ok := msg.Config.(config.Config)
		if !ok {
			m.layout.LogPanel.AppendLine(i18n.T("log.configCastFail"))
			logger.LogError("MAIN", "Failed to cast WizardDoneMsg.Config to config.Config")
		} else if err := config.WriteLocalConfig(cfg); err != nil {
			m.layout.LogPanel.AppendLine(i18n.T("log.configSaveFail", err))
			logger.LogError("MAIN", err.Error())
		} else {
			m.layout.LogPanel.AppendLine(i18n.T("log.configSaved"))
			m.layout.LogPanel.AppendLine(i18n.T("log.configSetupDone"))
		}
		m.state.Stage = model.StageIdle
		m.wf.Stage = model.StageIdle // Engine 동기화(M2)
		m.layout.InputPanel.Focus()
		m.setIdleTitle()

	case model.UpdateAvailableMsg:
		// T4: 시작 시 백그라운드 버전 확인 결과 — 이벤트 기록 후 안내.
		// 실행 중인 단계에서는 로그 한 줄만 남기고 흐름을 바꾸지 않는다.
		m.emitEvent(events.EventUpdateCheck, "", "", map[string]string{
			"current":   msg.Current,
			"latest":    msg.Latest,
			"available": strconv.FormatBool(msg.UpdateAvailable),
			"source":    msg.Source,
		})
		if !msg.UpdateAvailable {
			break
		}
		m.layout.LogPanel.AppendLine(i18n.T("log.updateBanner", version.ShortCommit(msg.Current), version.ShortCommit(msg.Latest)))
		if m.state.Stage == model.StageIdle {
			m.updateAvailable = true
			m.setIdleTitle()
		}

	case model.CleanupDoneMsg:
		// T4: 시작 시 백그라운드 정리 결과 — 이벤트 기록 후 안내 한 줄.
		// 실행 흐름을 바꾸지 않는다(업데이트 확인과 같은 원칙).
		m.emitEvent(events.EventCleanupApplied, "", "", map[string]string{
			"files":   strconv.Itoa(msg.ExecCount + msg.TempCount),
			"bytes":   strconv.FormatInt(msg.Bytes, 10),
			"trigger": msg.Trigger,
			"rotated": strconv.FormatBool(msg.Rotated),
		})
		var parts []string
		if msg.ExecCount > 0 {
			parts = append(parts, i18n.T("log.cleanupExecLogs", msg.ExecCount))
		}
		if msg.TempCount > 0 {
			parts = append(parts, i18n.T("log.cleanupTempPlans", msg.TempCount))
		}
		line := i18n.T("log.cleanupLine", strings.Join(parts, "·"), housekeeping.FormatBytes(msg.Bytes))
		if msg.Rotated {
			line += i18n.T("log.cleanupRotated")
		}
		m.layout.LogPanel.AppendLine(line)
	}

	return m, tea.Batch(cmds...)
}

func (m MainModel) View() string {
	if m.state.Quitting {
		return ""
	}

	switch m.state.Stage {
	case model.StageConfigWizard:
		stepNum := 1
		totalSteps := 4
		switch m.state.WizardStep {
		case model.WizardStepMaxRetries:
			stepNum = 1
			totalSteps = 4
		case model.WizardStepGitAutoCommit:
			stepNum = 2
			totalSteps = 4
		case model.WizardStepGitAutoPush:
			stepNum = 3
			totalSteps = 4
		case model.WizardStepIncludeGitContext:
			stepNum = 4
			totalSteps = 4
		case model.WizardStepConfirm:
			stepNum = 5
			totalSteps = 5
		}
		m.layout.SetLabel(i18n.T("log.labelConfigWizard", stepNum, totalSteps))

	case model.StageIdle:
		m.layout.SetLabel(i18n.T("log.labelIdle"))
	case model.StageArchitect:
		if m.state.SpinnerActive {
			m.layout.SetLabel(i18n.T("log.labelArchitectRunning", m.spinner[m.spinnerIdx], m.progressSuffix(time.Now())))
		} else {
			m.layout.SetLabel(i18n.T("log.labelArchitectStop"))
		}
	case model.StageHITL:
		m.layout.SetLabel(i18n.T("log.labelHITL"))
	case model.StageBuilder:
		m.setBuilderStageLabel() // 첫 구현/재시도 문구 판정은 m.wf 상태로(하단 라벨)
	case model.StageVerifier:
		if m.state.SpinnerActive {
			m.layout.SetLabel(i18n.T("log.labelVerifierRunning", m.spinner[m.spinnerIdx], m.progressSuffix(time.Now())))
		} else {
			m.layout.SetLabel(i18n.T("log.labelVerifierStop"))
		}
	case model.StageConfirmCommit:
		if m.commitEditing {
			m.layout.SetLabel(i18n.T("log.labelCommitEdit"))
		} else {
			m.layout.SetLabel(i18n.T("log.labelCommitReview"))
		}
	case model.StageConfirmPush:
		m.layout.SetLabel(i18n.T("log.labelConfirmPush"))
	}

	if m.mouseSelectMode {
		currentLabel := m.layout.InputPanel.GetLabel()
		m.layout.SetLabel(i18n.T("log.labelMouseSelect", currentLabel))
	}

	m.layout.SetHelpEntries(m.helpEntries())
	return m.layout.View()
}

// builderStageMessages는 Builder 진입 문구(제목·시작 로그·제목 색)를 고른다.
// 재시도 재진입(AttemptHistory가 비어 있지 않음)이면 마지막 실패 유형과 회차로
// 문구를 만들고, 첫 구현은 기존 문구·색(51)을 그대로 쓴다.
func (m *MainModel) builderStageMessages() (title, startLog string, titleColor lipgloss.Color) {
	info := m.wf.BuilderRetryContext()
	if !info.Retry {
		return i18n.T("builder.title", m.fallbackTitle("builder", "OpenCode")),
			i18n.T("builder.startLog"),
			lipgloss.Color("51")
	}
	reason := builderRetryReason(info.Kind)
	agent := m.fallbackTitle("builder", "OpenCode")
	if info.Extra {
		// 예산 소진 뒤 [다시 시도]로 재진입 — 상한 없는 추가 재시도로 표시.
		return i18n.T("builder.retryTitleExtra", info.Attempt, reason, agent),
			i18n.T("builder.retryStartLogExtra", reason, info.Attempt),
			lipgloss.Color("208")
	}
	return i18n.T("builder.retryTitle", info.Attempt, info.Max, reason, agent),
		i18n.T("builder.retryStartLog", reason, info.Attempt, info.Max),
		lipgloss.Color("208")
}

// builderRetryReason은 재시도 이유 라벨을 고른다. 알 수 없는 Kind는 일반 재시도.
func builderRetryReason(kind string) string {
	switch kind {
	case workflow.AttemptKindVerify:
		return i18n.T("builder.reasonVerify")
	case workflow.AttemptKindPreVerify:
		return i18n.T("builder.reasonPreVerify")
	case workflow.AttemptKindCrash:
		return i18n.T("builder.reasonCrash")
	case workflow.AttemptKindTimeout:
		return i18n.T("builder.reasonTimeout")
	}
	return i18n.T("builder.reasonUnknown")
}

// setBuilderStageLabel은 Builder 단계의 하단 라벨을 갱신한다. PhaseStartMsg 진입
// 문구와 같은 판정(BuilderRetryContext)을 쓴다 — 재시도면 이유와 회차를 붙이고
// preVerifying 하위 상태(P2-1)는 기존 문구를 유지한다.
func (m *MainModel) setBuilderStageLabel() {
	if m.preVerifying {
		// 별도 Stage 없이 Builder 단계의 하위 상태로 표시(P2-1).
		m.layout.SetLabel(i18n.T("log.labelPreverifyRunning", m.spinner[m.spinnerIdx], m.progressSuffix(time.Now())))
		return
	}
	info := m.wf.BuilderRetryContext()
	if !info.Retry {
		if m.state.SpinnerActive {
			m.layout.SetLabel(i18n.T("builder.progressLabel", m.spinner[m.spinnerIdx], m.progressSuffix(time.Now())))
		} else {
			m.layout.SetLabel(i18n.T("builder.stopLabel"))
		}
		return
	}
	reason := builderRetryReason(info.Kind)
	if m.state.SpinnerActive {
		if info.Extra {
			m.layout.SetLabel(i18n.T("builder.retryProgressExtra", m.spinner[m.spinnerIdx], reason, info.Attempt, m.progressSuffix(time.Now())))
		} else {
			m.layout.SetLabel(i18n.T("builder.retryProgressLabel", m.spinner[m.spinnerIdx], reason, info.Attempt, info.Max, m.progressSuffix(time.Now())))
		}
		return
	}
	if info.Extra {
		m.layout.SetLabel(i18n.T("builder.retryStopLabelExtra", reason, info.Attempt))
	} else {
		m.layout.SetLabel(i18n.T("builder.retryStopLabel", reason, info.Attempt, info.Max))
	}
}

// progressSuffix는 실행 중 라벨 뒤에 붙는 진행 상태(경과·마지막 출력·PID)다.
func (m MainModel) progressSuffix(now time.Time) string {
	status := m.progress.Status(now)
	if status == "" {
		return ""
	}
	s := "  " + status
	if pid, alive := agent.ActiveStatus(); pid != 0 {
		if alive {
			s += fmt.Sprintf(" · PID %d", pid)
		} else {
			s += i18n.T("progress.pidExitedAwait", pid)
		}
	}
	return s
}

// heartbeatLine은 무출력 구간에 로그 패널에 남기는 진행 상태 한 줄이다.
func (m MainModel) heartbeatLine(now time.Time) string {
	status := m.progress.Status(now)
	pid, alive := agent.ActiveStatus()
	switch {
	case pid == 0:
		return i18n.T("progress.heartbeatRunning", status)
	case alive:
		return i18n.T("progress.heartbeatRunningPid", status, pid)
	default:
		return i18n.T("progress.heartbeatExitedAwait", pid, status)
	}
}

// timeoutFeedbackBytes는 시간 초과 피드백에 첨부할 출력 상한이다.
const timeoutFeedbackBytes = 8000

// timeoutStageKey는 step 실행 중인 에이전트를 config.timeouts.stages 키로 바꾼다.
func (m MainModel) timeoutStageKey() string {
	switch m.currentAgentName {
	case "claude":
		return "architect"
	case "planner":
		return "planner"
	case "opencode":
		return "builder"
	case "verifier":
		return "verifier"
	}
	return string(pipelineStageName(m.wf.Stage))
}

// checkStall은 설정된 무응답 임계값을 넘으면 [계속 대기]/[강제 종료 후 재시도]
// 버튼을 띄운다. 프로세스는 이 시점에도 계속 실행된다(사용자 선택 후에만 종료).
func (m *MainModel) checkStall(now time.Time) {
	if m.stallActive || !m.state.SpinnerActive || m.preVerifying || m.timedOutStage != "" || m.wf.PendingDecision != "" || m.openCodeWatchDetected() {
		return
	}
	threshold := time.Duration(m.cfg.Timeouts.StallSeconds) * time.Second
	if threshold <= 0 || !m.progress.StallDue(now, threshold) {
		return
	}
	m.stallActive = true
	m.stallStage = m.timeoutStageKey()
	m.layout.LogPanel.AppendLine(i18n.T("log.stallDetected", m.cfg.Timeouts.StallSeconds))
	m.layout.SetLogTitle(i18n.T("log.stallTitle"), lipgloss.Color("208"))
	m.layout.InputPanel.Blur()
	m.layout.InputPanel.ShowStallButtons()
	m.emitEvent(events.EventStallDetected, "", "", map[string]string{"stage": m.stallStage, "seconds": strconv.Itoa(m.cfg.Timeouts.StallSeconds)})
}

// [계속 대기] — 버튼만 닫고 무응답 기준 시각을 지금으로 갱신한다(프로세스 유지).
func (m *MainModel) handleStallWait() {
	m.stallActive = false
	m.stallStage = ""
	m.progress.ResetStall(time.Now())
	m.layout.InputPanel.HideButtons()
	m.layout.LogPanel.AppendLine(i18n.T("log.stallWaitChosen"))
}

// [강제 종료 후 재시도] — 프로세스 그룹을 종료하고 다음 AgentDoneMsg를 timeout으로 해석한다.
func (m *MainModel) handleStallKill() tea.Cmd {
	stage := m.stallStage
	if stage == "" {
		stage = m.timeoutStageKey()
	}
	m.stallActive = false
	m.stallStage = ""
	m.layout.InputPanel.HideButtons()
	m.timedOutStage = stage
	m.timedOutSeconds = m.cfg.Timeouts.StallSeconds
	m.layout.LogPanel.AppendLine(i18n.T("log.stallForceKilled", stage))
	m.emitEvent(events.EventStageTimeout, "", "", map[string]string{"stage": stage, "reason": "stall_kill", "seconds": strconv.Itoa(m.timedOutSeconds)})
	agent.KillActiveProcess()
	return nil
}

// checkStageTimeout은 단계별 제한시간 초과 시 확인 없이 프로세스를 종료한다.
func (m *MainModel) checkStageTimeout(now time.Time) {
	if m.timedOutStage != "" || !m.state.SpinnerActive || m.openCodeWatchDetected() {
		return
	}
	stage := m.timeoutStageKey()
	seconds := m.cfg.Timeouts.Stages[stage]
	if !m.progress.Exceeded(now, time.Duration(seconds)*time.Second) {
		return
	}
	m.timedOutStage = stage
	m.timedOutSeconds = seconds
	m.layout.LogPanel.AppendLine(i18n.T("log.stageTimeoutKill", stage, seconds))
	m.emitEvent(events.EventStageTimeout, "", "", map[string]string{"stage": stage, "reason": "limit", "seconds": strconv.Itoa(seconds)})
	agent.KillActiveProcess()
}

// handleAgentTimeout은 KillActiveProcess 후 도착한 AgentDoneMsg를 timeout 판정으로
// 처리한다. Architect/Planner는 crash 경로를, Builder/Verifier는 OnTimeout 재시도
// 경로를 따른다(P2-2).
func (m *MainModel) handleAgentTimeout(stage string, seconds int, msg model.AgentDoneMsg) tea.Cmd {
	// Stall 대기 중 제한시간이 걸려 자동 종료된 경우 선택 UI를 정리한다.
	if m.stallActive {
		m.stallActive = false
		m.stallStage = ""
		m.layout.InputPanel.HideButtons()
	}
	output := strings.TrimSpace(strings.Join(m.runTail, "\n") + "\n" + msg.ErrorLog)
	// feedbackLine intentionally stays Korean: it feeds logger.LogError, the
	// crash-path ErrorLog (prompt feedback) and recordVerifierFailure — those
	// are data/prompt contracts deferred to stage 3. The screen line below is
	// the only user-facing copy.
	feedbackLine := fmt.Sprintf("[실행 시간 초과 — %s %d초]", stage, seconds)
	m.layout.LogPanel.AppendLine(i18n.T("log.stageTimeout", stage, seconds))
	if tail := feedbackTail(output, timeoutFeedbackBytes); tail != "" {
		for _, line := range strings.Split(tail, "\n") {
			m.layout.LogPanel.AppendLine("   " + line)
		}
	}
	m.emitEvent(events.EventStepFailed, "", "", map[string]string{"stage": stage, "reason": "timeout", "seconds": strconv.Itoa(seconds)})
	logger.LogError(stage, feedbackLine+": "+output)

	if stage == "architect" || stage == "planner" {
		// 기존 비정상 종료 경로(crash:architect) 재사용 — 예산 소진 없이 [다시 시도]/[중단].
		msg.ErrorLog = feedbackLine + "\n" + output + "\n" + msg.ErrorLog
		m.handleArchitectCrash(msg)
		return nil
	}

	kind := workflow.StepBuilder
	if stage == "verifier" {
		kind = workflow.StepVerifier
	}
	m.wf.FinishStep(kind, workflow.StepFailed)
	d := m.wf.OnTimeout(stage, seconds, output)
	m.syncWorkflow()

	if d.Abort {
		if d.PolicyRejected {
			m.abortPipelineFatal(i18n.T("log.fatalTimeout"))
			return nil
		}
		m.recordVerifierFailure(feedbackLine + "\n" + output)
		m.enterPendingDecision("builder", i18n.T("log.pendingTimeoutBudget"))
		return nil
	}
	if d.Retry {
		retryTo := string(pipelineStageName(d.Next))
		m.emitEvent(events.EventRetryScheduled, "", "", map[string]string{"to": retryTo, "attempt": strconv.Itoa(m.state.RetryCount), "reason": "timeout"})
		m.layout.LogPanel.AppendLine(i18n.T("log.stageTimeoutRetry", stage, m.state.RetryCount, m.wf.MaxRetries))
		m.warnIdenticalFailures()
		m.saveSessionState(config.StageBuilder, false)
		return func() tea.Msg { return model.PhaseStartMsg{Phase: d.Next} }
	}
	return nil
}

func (m MainModel) runArchitect(sink agent.LineSink) tea.Cmd {
	return agent.RunAgentContext(context.Background(), m.activeAgent("architect"), m.architectPrompt(), m.state.Filename, "claude", sink)
}

func (m MainModel) runBuilder(sink agent.LineSink) tea.Cmd {
	return agent.RunAgentContext(context.Background(), m.activeAgent("builder"), m.builderPrompt(), m.state.Filename, "opencode", sink)
}

// builderPrompt는 Builder 프롬프트에 현재 요구사항/피드백(wf.Requirement)을
// 반영한다(Stage5 리뷰 I1 — 검증 피드백이 Builder에 전달되어야 루프가 닫힌다).
// builder CLI args에 {filename}이 없는(-f 없는 CLI) 경우 기획서 경로 안내를
// 요구사항 바로 뒤에 붙인다(지식 섹션보다 앞). 기본(opencode) 설정은 힌트가
// 없어 기존 프롬프트와 바이트 단위로 같다.
func (m MainModel) builderPrompt() string {
	req := workflow.BuilderPrompt(m.wf.Requirement)
	if !builderHasFilenameArg(m.activeAgent("builder")) {
		req += workflow.BuilderPlanFileHint(m.state.Filename)
	}
	if m.wf.Fallback.Index("builder") == workflow.TakeoverIndex {
		req += workflow.BuilderTakeoverNote()
	} else if m.builderResumed {
		req += workflow.BuilderResumeNote()
	}
	return workflow.AppendKnowledge(req, m.knowledgeSection("builder"))
}

// builderHasFilenameArg는 builder args 중 {filename}을 포함하는 인자가 있는지
// 반환한다(-f {filename} 등 프롬프트가 파일 경로로 기획서를 받는 CLI 판별).
func builderHasFilenameArg(ac config.AgentConfig) bool {
	for _, a := range ac.Args {
		if strings.Contains(a, "{filename}") {
			return true
		}
	}
	return false
}

func (m MainModel) runVerifier(sink agent.LineSink) tea.Cmd {
	return agent.RunAgentContext(context.Background(), m.activeAgent("verifier"), m.verifierPrompt(), m.state.Filename, "verifier", sink)
}

// preVerifyEnabled는 로컬 사전 검증 게이트가 켜져 있고 실행할 명령이 있는지 반환한다(P2-1).
func (m MainModel) preVerifyEnabled() bool {
	return m.cfg.PreVerify.Enabled && len(m.cfg.PreVerify.Commands) > 0
}

// enterVerifierPhase는 Builder 완료 후의 기존 Phase 3 진입 경로다.
func (m *MainModel) enterVerifierPhase(cmds *[]tea.Cmd) {
	m.builderResumed = false
	m.wf.Stage = model.StageVerifier
	m.state.Stage = model.StageVerifier
	// 기획서 최종 리네임은 검증 통과 후(finalizePlan)로 미룬다 — 검증 실패·중단된
	// 작업이 완료 이름을 갖지 않도록 재시도 동안 TEMP 이름을 유지한다.
	*cmds = append(*cmds, func() tea.Msg {
		return model.PhaseStartMsg{Phase: model.StageVerifier}
	})
}

// startPreVerify는 Verifier LLM 호출 전 로컬 툴체인 검증을 tea.Cmd로 시작한다.
// Stage는 Builder로 유지하고 m.preVerifying 하위 상태만 켠다(P2-1).
func (m *MainModel) startPreVerify(cmds *[]tea.Cmd) {
	m.preVerifying = true
	m.builderResumed = false
	m.saveSessionState(config.StagePreVerify, false) // the Builder is done: do not repeat it after a restart
	m.state.SpinnerActive = true
	m.progress.Start(time.Now())
	m.layout.SetLogTitle(i18n.T("log.preverifyTitle"), lipgloss.Color("51"))
	m.layout.LogPanel.AppendLine("─────────────────────────────────────────")
	cfg := m.cfg.PreVerify
	for i, command := range cfg.Commands {
		m.layout.LogPanel.AppendLine(i18n.T("log.preverifyCommand", i+1, len(cfg.Commands), command))
	}
	m.emitEvent(events.EventPreVerifyStarted, "", "", map[string]string{"commands": strconv.Itoa(len(cfg.Commands))})
	logFile := m.currentLogFile // Builder 실행 로그에 사전 검증 원문을 이어 붙인다.
	*cmds = append(*cmds, func() tea.Msg {
		return model.PreVerifyDoneMsg{
			Result:  agent.RunPreVerify(context.Background(), cfg),
			LogFile: logFile,
		}
	})
}

// preservePreVerifyOutput는 사전 검증 명령의 원문 출력을 실행 로그에 보존한다(P2-1).
func (m MainModel) preservePreVerifyOutput(msg model.PreVerifyDoneMsg) {
	if msg.LogFile == "" {
		return
	}
	sink := events.NewLineFileSink(msg.LogFile)
	for _, c := range msg.Result.Commands {
		sink.RawLine("$ " + c.Command)
		for _, line := range strings.Split(strings.TrimRight(c.Output, "\n"), "\n") {
			if line == "" {
				continue
			}
			sink.RawLine(line)
			sink.DisplayLine(line)
		}
		if c.TimedOut {
			sink.RawLine("(시간 초과)")
			sink.DisplayLine(i18n.T("log.preverifyTimeoutNote"))
		}
	}
}

// preVerifyFeedback은 사전 검증 실패 피드백 본문(명령·exit/시간 초과·출력 꼬리)을 만든다.
func preVerifyFeedback(c model.PreVerifyCommandResult, maxBytes int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "명령: %s\n", c.Command)
	if c.TimedOut {
		fmt.Fprintf(&b, "결과: 시간 초과 %s", model.FormatElapsed(c.Duration))
	} else {
		fmt.Fprintf(&b, "결과: exit %d", c.ExitCode)
	}
	if out := strings.TrimSpace(c.Output); out != "" {
		b.WriteString("\n출력 꼬리:\n")
		b.WriteString(feedbackTail(out, maxBytes))
	}
	return b.String()
}

// feedbackTail은 최대 바이트를 넘는 출력에서 뒤쪽 라인만 남긴다(라인 경계에서 자름).
// 사전 검증·단계 제한시간 피드백이 공통으로 사용한다.
func feedbackTail(output string, maxBytes int) string {
	if maxBytes <= 0 || len(output) <= maxBytes {
		return output
	}
	cut := strings.ToValidUTF8(output[len(output)-maxBytes:], "")
	if i := strings.IndexByte(cut, '\n'); i >= 0 {
		cut = cut[i+1:]
	}
	return "...(생략)\n" + cut
}

// beginAgentRun은 에이전트 단계 시작의 공통 배선이다(Stage4):
// Step/Execution 기록 → 실행 로그 싱크 생성(raw/display 분리) → 이벤트 발행 → 실행.
func (m *MainModel) beginAgentRun(kind workflow.StepKind, agentName string) tea.Cmd {
	m.wf.BeginStep(kind)
	m.runTail = nil
	m.currentAgentName = agentName // P2-2: planner/ archtect 구분·단계 제한시간 키용
	ex := m.wf.RecordExecution(kind, agentName, time.Now())
	m.wf.SetExecutionCmd(ex.ID, m.activeAgent(runRole(kind, agentName)).Cmd) // 역할별 사용량 집계용(대체 전환 반영)
	m.currentExecID = ex.ID
	m.startOpenCodeWatch(ex.ID, m.activeAgent(runRole(kind, agentName)).Cmd, time.Now())
	m.currentLogFile = filepath.Join(config.LogsDir, "executions", ex.ID+".log")
	m.emitEvent(events.EventStepStarted, ex.StepID, "", map[string]string{"stage": string(kind)})
	m.emitEvent(events.EventExecutionStarted, ex.StepID, ex.ID, map[string]string{"agent": agentName})
	sink := events.NewLineFileSink(m.currentLogFile)
	switch kind {
	case workflow.StepBuilder, workflow.StepVerifier:
		m.recordStageInjection(string(kind))
	}
	switch kind {
	case workflow.StepArchitect:
		if agentName == "planner" {
			return m.runPlanner(sink)
		}
		return m.runArchitect(sink)
	case workflow.StepBuilder:
		return m.runBuilder(sink)
	case workflow.StepVerifier:
		return m.runVerifier(sink)
	}
	return nil
}

// emitEvent는 전환점 이벤트를 구조화 로그에 발행한다. 화면 로그와 완전 분리되며
// Payload에 prompt/env 등 민감 키를 넣지 않는다(제약 — 싱크에서도 이중 방어).
func (m *MainModel) emitEvent(typ string, stepID string, execID string, payload map[string]string) {
	if m.events == nil {
		return
	}
	taskID := ""
	if len(m.wf.Tasks) > 0 {
		taskID = m.wf.Tasks[len(m.wf.Tasks)-1].ID
	}
	_ = m.events.Emit(events.Event{
		Ts:          time.Now(),
		Type:        typ,
		TaskID:      taskID,
		StepID:      stepID,
		ExecutionID: execID,
		Payload:     payload,
	})
}

// warnIdenticalFailures는 동일 실패 반복 시 조기 중단 근거를 화면 로그로 남긴다
// (자동 중단이 아닌 근거 제공 — 기획서 T3).
func (m *MainModel) warnIdenticalFailures() {
	if m.wf.EarlyAbortAdvised() {
		m.layout.LogPanel.AppendLine(i18n.T("log.identicalFailures", m.wf.IdenticalFailureCount()))
	}
}

// startArchitectTask는 요구사항 제출(새 작업·업무 이어가기 공용)의 공통 초기화다:
// 세션 ID·재시도 예산·Engine 동기화·태스크 시작 기록·지식 검색·세션 저장 후 Architect를 시작한다.
func (m *MainModel) startArchitectTask(requirement, filename string) tea.Cmd {
	if m.wf.Work != nil {
		m.dropSuspended(m.wf.Work.Dir) // planned anew
	}
	m.state.Requirement = requirement
	m.state.Filename = filename
	m.state.SessionID = fmt.Sprintf("sess_%d", time.Now().Unix())
	// 새 요구사항은 재시도 예산을 새로 받는다 — 이전 파이프라인의
	// 소진된 RetryCount가 다음 파이프라인 첫 실패를 즉시 초과 처리하지
	// 않도록 한다(I7).
	m.state.RetryCount = 0
	// Engine 단일 출처 동기화(Stage3) + 태스크 시작 기록(Stage4)
	m.wf.Stage = model.StageArchitect
	m.wf.Requirement = requirement
	m.wf.Filename = filename
	m.wf.RetryCount = 0
	m.wf.StartTask(requirement)
	m.emitEvent(events.EventTaskStarted, "", "", nil)
	m.beginKnowledgeForRequirement(requirement)

	m.saveSessionState("architect", true)

	return func() tea.Msg {
		return model.PhaseStartMsg{Phase: model.StageArchitect}
	}
}

// enterPendingDecision은 최대 재시도 초과 시 사용자 선택 대기 상태로 진입한다
// (Stage4 behavior_change_3 — 기존 자동 중단 대체).
// discardRevisedPlan은 [기획수정] 후 새 요구사항이 제출될 때 버려진 이전 TEMP
// 기획서와 스키마 검증 실패 원문(.raw.txt)을 지운다. [기획수정] 시점이 아니라
// 재제출 시점에 지우는 이유: 재제출 전 앱이 종료되면 세션(hitl)이 그 기획서로
// 복구되기 때문이다. 같은 요구사항이면 같은 경로를 Architect가 다시 쓰므로 두고,
// TEMP 형식이 아닌(완료된) 기획서는 절대 지우지 않는다.
func (m *MainModel) discardRevisedPlan(prev, next string) {
	if prev == "" || prev == next || !agent.IsTempPlanFile(prev) {
		return
	}
	removed := false
	for _, p := range []string{prev, prev + ".raw.txt"} {
		err := os.Remove(p)
		switch {
		case err == nil:
			removed = true
		case !os.IsNotExist(err):
			m.layout.LogPanel.AppendLine(i18n.T("log.prevPlanCleanupFail", err))
			logger.LogError("plan_revise_cleanup", fmt.Sprintf("%s: %v", p, err))
		}
	}
	if removed {
		m.layout.LogPanel.AppendLine(i18n.T("log.planEditCleanup", filepath.Base(prev)))
	}
}

// planInvalidCmd는 기획서 형식 검증 실패 공통 처리다(Architect JSON·PLAN Markdown 공용):
// 원문을 .raw.txt로 보존하고 Engine 판정에 따라 재생성 재시도 또는 PlanInvalid HITL로 보낸다.
func (m *MainModel) planInvalidCmd(planContent []byte, readErr, planErr error) tea.Cmd {
	if readErr == nil {
		// 원문 보존(제약: 파싱 실패 시 반드시 보존). 쓰기 실패는
		// 조용히 넘기지 않고 즉시 표면화한다(Stage5 리뷰 I5).
		if werr := os.WriteFile(m.wf.Filename+".raw.txt", planContent, 0o644); werr != nil {
			m.layout.LogPanel.AppendLine(i18n.T("log.rawSaveFail", werr))
			logger.LogError("plan_raw_preserve", fmt.Sprintf("%s: %v", m.wf.Filename+".raw.txt", werr))
		}
	} else {
		m.layout.LogPanel.AppendLine(i18n.T("log.rawSaveSkip"))
	}
	m.layout.LogPanel.AppendLine(i18n.T("log.planSchemaFail", planErr))
	m.wf.FinishStep(workflow.StepArchitect, workflow.StepFailed)
	m.emitEvent(events.EventStepFailed, "", "", map[string]string{"stage": "architect", "reason": "plan_schema"})
	d := m.wf.OnArchitectPlanInvalid(planErr.Error())
	m.syncWorkflow()
	if d.Retry {
		m.emitEvent(events.EventRetryScheduled, "", "", map[string]string{"to": "architect", "attempt": strconv.Itoa(m.state.RetryCount)})
		m.layout.LogPanel.AppendLine(i18n.T("log.planRegenLoop", m.state.RetryCount, m.wf.MaxRetries))
		m.warnIdenticalFailures()
		return func() tea.Msg {
			return model.PhaseStartMsg{Phase: model.StageArchitect}
		}
	}
	// 예산 소진 — 중단 대신 [기획수정] 재기획 안내(플랜 architect_flow).
	// PlanInvalid 플래그로 HITL 진입 화면의 기본 포커스를 바꾼다(리뷰 I3).
	m.layout.LogPanel.AppendLine(i18n.T("log.planInvalidRepeated"))
	return func() tea.Msg {
		return model.PhaseStartMsg{Phase: model.StageHITL, PlanInvalid: true}
	}
}

// architectPassedCmd는 유효한 기획서가 나온 뒤의 공통 전이다(Architect JSON·PLAN Markdown 공용).
func (m *MainModel) architectPassedCmd(exitCode int) tea.Cmd {
	// 재시도/전이 판정은 workflow.Engine이 담당(Stage3 위임)
	m.wf.FinishStep(workflow.StepArchitect, workflow.StepPassed)
	m.emitEvent(events.EventStepCompleted, "", "", map[string]string{"stage": "architect"})
	d := m.wf.OnArchitectDone(exitCode)
	m.syncWorkflow()
	if d.Next == model.StageHITL {
		m.saveSessionState("hitl", false)
		return func() tea.Msg {
			return model.PhaseStartMsg{Phase: model.StageHITL}
		}
	}
	// 그 외(크래시 등): 기존 동작 유지 — 전이·알림 없음
	return nil
}

// finalizePlan은 검증 통과 시 기획서를 최종 이름(AI_PLAN_{date}_{slug}.json)으로
// 바꾸고 판정 결과를 {최종이름}_RESULT.json으로 저장한다. 같은 이름의 다른
// 기획서는 덮어쓰지 않는다(UniquePlanPath). 실패는 로그로 표면화하되 완료
// 흐름은 막지 않는다 — 기획서·실행 로그 원문은 그대로 남아 있다.
func (m *MainModel) finalizePlan(verdict agent.Verdict) {
	src := m.wf.Filename
	if src == "" {
		return
	}
	planContent, err := os.ReadFile(src)
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("log.finalizeReadFail", err))
		logger.LogError("plan_finalize", fmt.Sprintf("%s: %v", src, err))
		return
	}
	var final string
	if ref := m.wf.Work; ref != nil {
		// 업무 폴더: 1단계면 TEMP 폴더를 먼저 확정 리네임하고, 단계 파일은 _TEMP만 뗀다.
		if agent.IsTempWorkDir(ref.Dir) {
			if dir, err := agent.FinalizeWorkDir(ref.Dir, string(planContent), time.Now()); err != nil {
				m.layout.LogPanel.AppendLine(i18n.T("log.workDirRenameFail", err))
				logger.LogError("WORK", fmt.Sprintf("finalize %s: %v", ref.Dir, err))
			} else if dir != ref.Dir {
				src = filepath.Join(dir, filepath.Base(src))
				ref.Dir = dir
				m.wf.Filename, m.state.Filename = src, src
				m.layout.LogPanel.AppendLine(i18n.T("log.workDirFinalized", filepath.Base(dir)))
			}
		}
		final = agent.FinalStagePath(src)
	} else {
		final = agent.UniquePlanPath(src, agent.SummarizePlanFilename(src, string(planContent)))
	}
	if final != src {
		if err := os.Rename(src, final); err != nil {
			m.layout.LogPanel.AppendLine(i18n.T("log.planRenameFail", err))
			logger.LogError("plan_finalize", fmt.Sprintf("rename %s -> %s: %v", src, final, err))
			final = src
		} else {
			m.layout.LogPanel.AppendLine(i18n.T("log.planRenamed", filepath.Base(final)))
		}
	}
	m.wf.Filename = final
	m.state.Filename = final

	requirement := m.wf.BaseRequirement
	if requirement == "" {
		requirement = m.wf.Requirement
	}
	attempts := m.passAttempts()
	sourcePlan := ""
	if m.wf.Attached != nil {
		sourcePlan = relPlanPath(m.wf.Attached.Path)
	}
	if m.wf.Work != nil {
		// 업무 폴더에 PLAN.md가 있으면 source_plan은 그 상대경로다(문서 29 4.8) — 평면 첨부로 만든
		// 업무의 원래 경로는 work.json sourcePlanOrigin에 있다. 첨부 헤더(Attached.Path)는 그대로 둔다.
		if doc := filepath.Join(m.wf.Work.Dir, planDocName); fileExists(doc) {
			sourcePlan = relPlanPath(doc)
		}
	}
	usageReport := m.usageReport()
	if line := usageReport.Summary(); line != "" {
		m.layout.LogPanel.AppendLine(i18n.T("log.tokenUsage", line))
	}
	resultPath, err := agent.WriteVerificationResult(final, requirement, verdict, attempts, m.wf.LastLogPath, m.state.VerifierOutput, time.Now(), sourcePlan, m.verifiedByRef(), m.resultWork(string(planContent)), usageReport)
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("log.resultSaveFail", err, m.wf.LastLogPath))
		logger.LogError("plan_result", fmt.Sprintf("%s: %v", final, err))
		resultPath = ""
	} else {
		m.layout.LogPanel.AppendLine(i18n.T("log.resultSaved", filepath.Base(resultPath)))
	}
	// 단계 완료 기록은 결과 파일 저장 실패와 무관하게 남긴다(업무가 없으면 no-op).
	m.completeWorkStage(final, resultPath, string(planContent))
	if err == nil {
		t := knowledge.CompletedTask{
			PlanPath: final, PlanContent: string(planContent), Requirement: requirement,
			ResultPath: resultPath, ExecLog: m.wf.LastLogPath, Attempts: attempts,
			Verdict: verdict, At: time.Now(),
		}
		if ref := m.wf.Work; ref != nil {
			// 여러 단계 업무는 적재 제목을 "{업무 제목} — K단계: {단계 제목}"으로(문서 29 4.8).
			// work.json은 방금 completeWorkStage가 단계 목록을 확정해 저장했다.
			if w, werr := agent.ReadWork(ref.Dir); werr == nil {
				t.WorkTitle, t.StageTitle = knowledge.WorkStageLabel(w, ref.Stage)
				if t.WorkTitle != "" {
					t.StageIndex = ref.Stage
				}
			}
		}
		m.ingestCompletedKnowledge(t)
	}
	if m.wf.Work != nil {
		// 폴더·파일 경로가 바뀌었으므로 커밋 검토 중 종료돼도 새 경로로 복구되게 저장한다.
		m.saveSessionState(config.StageVerifier, false)
	}
}

// passAttempts는 검증 통과까지의 시도 횟수를 돌려준다.
func (m *MainModel) passAttempts() int {
	attempts := m.state.RetryCount + 1
	if s, ok := m.wf.StepByKind(workflow.StepVerifier); ok && s.Attempts > 0 {
		attempts = s.Attempts
	}
	return attempts
}

func (m *MainModel) enterPendingDecision(retryTarget string, reason string) {
	m.wf.PendingDecision = "retry:" + retryTarget
	m.layout.LogPanel.AppendLine(i18n.T("log.maxRetriesExceeded", reason))
	m.layout.LogPanel.AppendLine(i18n.T("log.retryChoicePrompt"))
	m.warnIdenticalFailures()
	m.layout.InputPanel.ShowRetryButtons()
	m.emitEvent(events.EventStepFailed, "", "", map[string]string{"reason": "max_attempts", "retry_target": retryTarget})
	beeep.Notify(i18n.T("log.notifyPauseTitle"), i18n.T("log.notifyMaxRetriesBody"), "")
	// 대기 상태를 세션에 저장 — 재시작 후에도 선택 가능.
	m.saveSessionState(pipelineStageName(m.wf.Stage), false)
}

// detectUsageLimit은 현재 실행의 출력 꼬리·stderr·추가 라인(기획서 본문 등)에서
// 사용량 한도 초과 문구를 찾는다.
func (m *MainModel) detectUsageLimit(errLog string, extra []string) (string, bool) {
	lines := append([]string{}, m.runTail...)
	if errLog != "" {
		lines = append(lines, strings.Split(errLog, "\n")...)
	}
	lines = append(lines, extra...)
	return workflow.DetectUsageLimit(lines)
}

// usageLimitStep은 에이전트 논리 이름을 (세션 단계명, StepKind)로 바꾼다.
func usageLimitStep(agentName string) (string, workflow.StepKind) {
	switch agentName {
	case "claude", "planner": // PLAN 기획서 작성도 Architect 단계로 기록·재개한다
		return "architect", workflow.StepArchitect
	case "opencode":
		return "builder", workflow.StepBuilder
	default:
		return "verifier", workflow.StepVerifier
	}
}

// enterUsageLimitPause는 사용량 한도 초과 시의 공통 처리다: 재시도 예산과
// Requirement를 건드리지 않고, 실패한 바로 그 단계를 재실행 대상으로 세션에
// 저장한다. 실행 원문은 이미 .dev-flow/logs/executions/{id}.log에 보존되어 있으며,
// 요약은 에러 로그에도 남긴다. 앱을 종료해도 다음 실행 시 같은 선택 UI가 복구된다.
func (m *MainModel) enterUsageLimitPause(agentName string, exitCode int, errLog string, matched string) {
	stage, kind := usageLimitStep(agentName)
	m.wf.FinishStep(kind, workflow.StepFailed)
	m.wf.OnUsageLimit(stage)
	m.syncWorkflow()
	logger.LogError(agentName, fmt.Sprintf("usage limit reached (stage=%s, exit=%d, log=%s): %s | stderr: %s", stage, exitCode, m.wf.LastLogPath, matched, errLog))
	m.emitEvent(events.EventStepFailed, "", "", map[string]string{"stage": stage, "reason": "usage_limit"})

	label := stage
	if agentName == "planner" {
		label = i18n.T("log.plannerStageLabel")
	}
	m.layout.LogPanel.AppendLine(i18n.T("log.usageLimitPaused", label, matched))
	if m.wf.LastLogPath != "" {
		m.layout.LogPanel.AppendLine(i18n.T("log.usageLimitLogKept", m.wf.LastLogPath))
	}
	m.layout.LogPanel.AppendLine(i18n.T("log.usageLimitSessionSaved"))
	m.layout.SetLogTitle(i18n.T("log.usageLimitTitle"), lipgloss.Color("208"))
	m.layout.InputPanel.Blur()
	m.showUsageLimitChoice(stage)
	beeep.Notify(i18n.T("log.notifyPauseTitle"), i18n.T("log.notifyUsageLimitBody"), "")
	m.saveSessionState(config.Stage(stage), false)
}

// architectCrashTailLines는 비정상 종료 시 로그 패널에 보여줄 에러 꼬리 줄 수다.
const architectCrashTailLines = 5

// handleArchitectCrash는 Architect/Planner 비정상 종료(exit≠0, 사용량 한도는 앞에서 처리)를
// 처리한다. 스폰 실패 같은 구성 오류는 이유를 보여주고 즉시 중단하고, 그 밖의 크래시는
// 자동 재시도 없이 [다시 시도]/[중단] 선택을 세션에 저장한다(crash:architect).
func (m *MainModel) handleArchitectCrash(msg model.AgentDoneMsg) {
	label := "Architect"
	if msg.Agent == "planner" {
		label = i18n.T("log.plannerStageLabel")
	}
	m.wf.FinishStep(workflow.StepArchitect, workflow.StepFailed)
	d := m.wf.OnArchitectCrash(msg.ErrorLog)
	m.syncWorkflow()

	tail := tailNonEmpty(msg.ErrorLog, architectCrashTailLines)
	if d.PolicyRejected {
		m.emitEvent(events.EventStepFailed, "", "", map[string]string{"stage": "architect", "reason": "config_error"})
		for _, l := range tail {
			m.layout.LogPanel.AppendLine("   " + l)
		}
		m.abortPipelineFatal(i18n.T("log.fatalSpawnFail", label))
		return
	}

	m.emitEvent(events.EventStepFailed, "", "", map[string]string{"stage": "architect", "reason": "crash", "exit": strconv.Itoa(msg.ExitCode)})
	m.layout.LogPanel.AppendLine(i18n.T("log.crashedExit", label, msg.ExitCode))
	for _, l := range tail {
		m.layout.LogPanel.AppendLine("   " + l)
	}
	if m.wf.LastLogPath != "" {
		m.layout.LogPanel.AppendLine(i18n.T("log.usageLimitLogKept", m.wf.LastLogPath))
	}
	m.layout.LogPanel.AppendLine(i18n.T("log.crashedChoicePrompt"))
	m.layout.SetLogTitle(i18n.T("log.crashedTitle"), lipgloss.Color("208"))
	m.layout.InputPanel.Blur()
	m.layout.InputPanel.ShowRetryButtons()
	beeep.Notify(i18n.T("log.notifyPauseTitle"), i18n.T("log.notifyCrashedBody", label), "")
	m.saveSessionState(config.StageArchitect, false)
}

// tailNonEmpty는 s의 비어 있지 않은 마지막 n줄을 순서대로 반환한다.
func tailNonEmpty(s string, n int) []string {
	var out []string
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			out = append(out, l)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// pipelineStageName은 Engine Stage(enum)를 세션 저장용 소문자 단계명으로 바꾼다
// (세션 stage 문자열 규약: architect/builder/hitl/verifier — SessionResumeMsg 스위치와 짝).
func pipelineStageName(s model.Stage) config.Stage {
	switch s {
	case model.StageArchitect:
		return config.StageArchitect
	case model.StageHITL:
		return config.StageHITL
	case model.StageBuilder:
		return config.StageBuilder
	case model.StageVerifier:
		return config.StageVerifier
	}
	return config.Stage(s.String())
}

// --- 작업 체크포인트·롤백(P1-2) ---

// ensureCheckpoint는 Builder 첫 시작 시 작업 체크포인트를 1회 만든다.
// 설정이 꺼져 있거나 이미 있으면 건너뛰고, 생성 실패는 경고와 error.log 기록 후
// 롤백 없이 계속 진행한다(체크포인트는 부가 기능이므로 파이프라인을 막지 않는다).
func (m *MainModel) ensureCheckpoint() {
	if !m.cfg.Checkpoint.Enabled || m.wf.Checkpoint != nil || m.wf.Mode == workflow.ModePlan {
		return
	}
	if len(m.wf.Tasks) == 0 {
		return
	}
	taskID := m.wf.Tasks[len(m.wf.Tasks)-1].ID
	cp, err := git.CreateCheckpoint(taskID)
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("log.checkpointFail", err))
		logger.LogError("checkpoint", fmt.Sprintf("create %s: %v", taskID, err))
		return
	}
	m.wf.Checkpoint = &cp
	m.layout.LogPanel.AppendLine(i18n.T("log.checkpointCreated"))
	m.emitEvent(events.EventCheckpointCreated, "", "", map[string]string{"task": taskID, "ref": cp.Ref})
}

// rollbackAvailable은 Builder가 한 번 이상 실행된 작업에 체크포인트가 남아
// 있어 롤백 제안이 가능한지 반환한다.
func (m *MainModel) rollbackAvailable() bool {
	if m.wf.Checkpoint == nil {
		return false
	}
	if s, ok := m.wf.StepByKind(workflow.StepBuilder); !ok || s.Attempts < 1 {
		return false
	}
	return true
}

// offerRollback은 중단 확정 전 [작업 롤백]/[변경 유지] 선택을 요청한다.
// fromQuit는 ctrl+c로 시작된 중단임을 나타낸다([변경 유지] 선택 시 종료로 이어짐).
// 제안 조건이 아니면 false를 돌려 호출자가 기존 중단 경로를 이어가게 한다.
func (m *MainModel) offerRollback(fromQuit bool) bool {
	if !m.rollbackAvailable() {
		return false
	}
	m.layout.LogPanel.AppendLine(i18n.T("log.rollbackPrompt"))
	if stat, err := git.DiffStatAgainst(m.wf.Checkpoint.Sha); err == nil && stat != "" {
		m.layout.LogPanel.AppendLine(i18n.T("log.rollbackStat", stat))
	}
	m.layout.SetLogTitle(i18n.T("log.rollbackTitle"), lipgloss.Color("208"))
	m.layout.InputPanel.Blur()
	m.layout.InputPanel.ShowRollbackButtons()
	stage := m.stoppedStage() // before the pending choice that names it is replaced
	if fromQuit {
		m.layout.LogPanel.AppendLine(i18n.T("resume.quitHint", stageLabel(stage)))
	} else {
		m.rollbackStage = stage // after ctrl+c the agent may still finish and move on
	}
	m.resetLimitedAgent()
	m.wf.PendingDecision = workflow.PendingRollback
	m.rollbackFromQuit = fromQuit
	m.saveSessionState(stage, false) // 대기 상태 저장(재시작 후에도 선택 가능)
	return true
}

// handleRollbackChoice는 [작업 롤백]/[변경 유지] 버튼 판정이다(P1-2).
func (m *MainModel) handleRollbackChoice(kind layout.ButtonKind) tea.Cmd {
	cp := m.wf.Checkpoint
	if cp == nil {
		// 세션 복구 후 체크포인트가 없으면 기존 중단 경로로 폴백한다.
		m.wf.PendingDecision = ""
		m.layout.InputPanel.HideButtons()
		m.abortPipeline(true)
		return nil
	}

	if kind == layout.ButtonKeepChanges && m.rollbackFromQuit {
		// Quitting ends the program, not the task: keep the session (and the
		// checkpoint) so that the next start goes on at this stage.
		stage := m.stoppedStage()
		m.wf.PendingDecision = ""
		m.rollbackFromQuit = false
		m.layout.InputPanel.HideButtons()
		m.recordInterruptedTempWork()
		m.saveSessionState(stage, false)
		return m.quit()
	}

	if kind == layout.ButtonKeepChanges {
		if err := git.DropCheckpoint(*cp); err != nil {
			m.layout.LogPanel.AppendLine(i18n.T("log.checkpointRefDeleteFail", err))
			logger.LogError("checkpoint", err.Error())
		}
		m.wf.Checkpoint = nil
		m.wf.PendingDecision = ""
		m.layout.InputPanel.HideButtons()
		m.layout.LogPanel.AppendLine(i18n.T("log.rollbackKeepChanges"))
		m.abortPipeline(true)
		return nil
	}

	// [작업 롤백] — 시작 시점으로 되돌리고 Idle로 복귀한다.
	deleted, err := git.RollbackCheckpoint(*cp)
	if err != nil {
		m.layout.LogPanel.AppendLine(i18n.T("log.rollbackError", err))
		logger.LogError("checkpoint", err.Error())
	}
	m.wf.Checkpoint = nil
	m.wf.PendingDecision = ""
	m.emitEvent(events.EventCheckpointRolledBack, "", "", map[string]string{"deleted_files": strconv.Itoa(len(deleted))})
	for _, f := range deleted {
		m.layout.LogPanel.AppendLine(i18n.T("log.rollbackDeletedFile", f))
	}
	m.layout.LogPanel.AppendLine(i18n.T("log.rollbackDone"))
	// 되돌려도 .dev-flow/의 기획서는 남으므로 재개 대상으로 기록한다(문서 29).
	// The Builder's work is gone, so going on means the approval of the kept plan.
	recorded := m.recordInterruptedTempWork()
	if suspended := m.suspendSession(config.StageHITL); recorded || suspended {
		m.notifyResumableWorkPreserved(config.StageHITL, suspended)
	}
	beeep.Notify(i18n.T("log.notifyRollbackTitle"), i18n.T("log.notifyRollbackBody"), "")
	m.clearSessionState()
	m.resetWorkflow()
	m.state.Stage = model.StageIdle
	m.state.Requirement = ""
	m.state.Filename = ""
	m.state.RetryCount = 0
	m.state.SpinnerActive = false
	m.progress.Stop()
	m.layout.InputPanel.Reset()
	m.layout.InputPanel.Focus()
	m.layout.LogPanel.AppendLine(i18n.T("log.newRequirementPrompt"))
	m.setIdleTitle()
	return nil
}

// dropCheckpoint는 작업 완료 시 체크포인트 ref를 정리한다(P1-2).
func (m *MainModel) dropCheckpoint() {
	if m.wf.Checkpoint == nil {
		return
	}
	if err := git.DropCheckpoint(*m.wf.Checkpoint); err != nil {
		logger.LogError("checkpoint", err.Error())
	}
	m.wf.Checkpoint = nil
}

// abortPipeline은 사용자 중단의 공용 경로다. preservePlan=false(HITL 중단)는
// 기존 동작대로 기획서를 삭제하고, true(재시도 대기 중단)는 기획서를 보존한다 —
// 기존 최대초과 자동 중단이 계획서를 지우지 않았으므로(I6: 허용되지 않은 변경 방지).
// 예외(재시도 대기 중단): Architect crash·사용량 초과로 실패한 2단계 이상의
// stage{K}_TEMP.json(과 .raw.txt)은 이어가기에서 다시 쓰이므로 여기서 지운다.
func (m *MainModel) abortPipeline(preservePlan bool) {
	agent.KillActiveProcess()
	// 확정된(TEMP가 아닌) 기획서는 지우지 않는다 — 커밋 검토 중 종료 후 복구된 PLAN 세션 등.
	if !preservePlan && m.wf.Work != nil && m.wf.Work.Stage == 1 && agent.IsTempWorkDir(m.wf.Work.Dir) {
		// 확정 전 1단계 업무는 TEMP 폴더를 통째로 지운다(문서 29 4.6).
		m.discardTempWorkDir(m.wf.Work.Dir, "")
	} else if !preservePlan && m.state.Filename != "" && agent.IsTempPlanFile(m.state.Filename) {
		os.Remove(m.state.Filename) // 2단계 이상은 stage{K}_TEMP.json만 — 업무는 active로 남는다
	} else if preservePlan {
		m.discardCrashedArchitectTempPlan()
	}
	// 승인된 1단계 기획서가 TEMP 폴더에 남으면 재개 대상으로 기록한다(문서 29).
	stage := m.stoppedStage()
	resumable := preservePlan && m.recordInterruptedTempWork()
	suspended := preservePlan && m.suspendSession(stage)
	resumable = resumable || suspended
	m.wf.CompleteTask(workflow.TaskAborted)
	var abortPayload map[string]string
	if resumable {
		abortPayload = map[string]string{"resumable": "true"}
	}
	m.emitEvent(events.EventPipelineAborted, "", "", abortPayload)
	m.clearSessionState()
	m.resetWorkflow()
	m.state.Stage = model.StageIdle
	m.state.Requirement = ""
	m.state.Filename = ""
	m.state.RetryCount = 0
	m.state.SpinnerActive = false
	m.progress.Stop()
	m.layout.InputPanel.Reset()
	m.layout.InputPanel.HideButtons()
	m.layout.InputPanel.Focus()
	m.layout.LogPanel.AppendLine(i18n.T("log.workAborted"))
	if resumable {
		m.notifyResumableWorkPreserved(stage, suspended)
	}
	m.showWorkBanner() // 2단계 이상 중단이면 업무는 active로 남는다
	m.setIdleTitle()
}

// recordInterruptedTempWork는 중단으로 1단계 TEMP 업무 폴더에 승인된 기획서가 남는
// 순간 work.json에 interruptedAt을 기록한다(문서 29 — 중단 업무 재개). 조건: 1단계
// 업무, TEMP 폴더, 이번 세션의 기획서가 그 업무의 stage1_TEMP.json이고 스키마 검증을
// 통과함(0바이트·Architect 잔여물 제외). 기록 실패는 경고 한 줄과 에러 로그만 남기고
// false를 돌려 중단 흐름이 그대로 계속되게 한다. 재개 판정(ResumableTempWork)은 이
// 필드 없이도 동작하므로 필드 없는 레거시 폴더와 호환된다.
func (m *MainModel) recordInterruptedTempWork() bool {
	ref := m.wf.Work
	if ref == nil || ref.Stage != 1 || !agent.IsTempWorkDir(ref.Dir) {
		return false
	}
	if m.state.Filename == "" || filepath.Clean(m.state.Filename) != filepath.Clean(agent.StagePlanPath(ref.Dir, 1)) {
		return false
	}
	b, err := os.ReadFile(m.state.Filename)
	if err != nil || agent.ValidatePlan(string(b)) != nil {
		return false
	}
	w, err := agent.ReadWork(ref.Dir)
	if err != nil {
		m.warnInterruptedRecord(err)
		return false
	}
	w.InterruptedAt = time.Now().Format(time.RFC3339)
	if err := agent.WriteWork(ref.Dir, w); err != nil {
		m.warnInterruptedRecord(err)
		return false
	}
	return true
}

// warnInterruptedRecord는 interruptedAt 기록 실패를 알린다 — 중단 흐름은 계속된다.
func (m *MainModel) warnInterruptedRecord(err error) {
	m.layout.LogPanel.AppendLine(i18n.T("log.abortedWorkRecordFail", err))
	logger.LogError("WORK", fmt.Sprintf("record interruptedAt: %v", err))
}

// notifyResumableWorkPreserved는 중단 안내 다음에 재개 안내 한 줄을 남긴다.
// suspended means the stage was kept too, so the line names it.
func (m *MainModel) notifyResumableWorkPreserved(stage config.Stage, suspended bool) {
	if suspended {
		m.layout.LogPanel.AppendLine(i18n.T("resume.preservedAt", stageLabel(stage)))
		return
	}
	m.layout.LogPanel.AppendLine(i18n.T("work.resumablePreserved"))
}

// discardCrashedArchitectTempPlan은 재시도 대기 중 중단 시 Architect crash·사용량 초과로
// 실패한 이번 단계(2단계 이상)의 TEMP 기획서와 스키마 실패 원문(.raw.txt)을 지운다.
// 이어가기가 같은 경로에 다시 쓰므로 남겨 둘 필요가 없다. 1단계 TEMP 폴더 정리(HITL 중단)
// 이나 Builder 이후 단계의 기획서 보존(I6)에는 관여하지 않고, 조건이 아니면 no-op다.
func (m *MainModel) discardCrashedArchitectTempPlan() {
	kind, st := workflow.ParsePendingDecision(m.wf.PendingDecision)
	if (kind != workflow.PendingCrash && kind != workflow.PendingUsageLimit) || st != "architect" {
		return
	}
	ref := m.wf.Work
	if ref == nil || ref.Stage < 2 || m.state.Filename == "" {
		return
	}
	if filepath.Clean(m.state.Filename) != filepath.Clean(agent.StagePlanPath(ref.Dir, ref.Stage)) {
		return // 이번 단계 TEMP 기획서가 아니면 건드리지 않는다
	}
	for _, p := range []string{m.state.Filename, m.state.Filename + ".raw.txt"} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			logger.LogError("WORK", fmt.Sprintf("discard %s: %v", p, err))
		}
	}
}

// abortPipelineFatal은 정책 거부(UserCancel/ConfigError) 중단이다 — 재시도가
// 무의미하므로 선택 UI 없이 즉시 종료하며, 기획서는 보존한다(기존 자동 중단과 동일).
// Builder 실행 이력이 있는 작업은 롤백 선택을 먼저 제안한다(P1-2).
func (m *MainModel) abortPipelineFatal(reason string) {
	if m.wf.PendingDecision == "" && m.offerRollback(false) {
		m.layout.LogPanel.AppendLine("❌ " + reason)
		return
	}
	agent.KillActiveProcess()
	// 기획서를 보존하는 즉시 중단도 재개 대상 기록에서는 같은 취급이다(문서 29).
	stage := m.stoppedStage()
	resumable := m.recordInterruptedTempWork()
	suspended := m.suspendSession(stage)
	resumable = resumable || suspended
	m.wf.CompleteTask(workflow.TaskFailed)
	fatalPayload := map[string]string{"reason": "policy_rejected"}
	if resumable {
		fatalPayload["resumable"] = "true"
	}
	m.emitEvent(events.EventPipelineAborted, "", "", fatalPayload)
	m.clearSessionState()
	m.resetWorkflow()
	m.state.Stage = model.StageIdle
	m.state.Requirement = ""
	m.state.Filename = ""
	m.state.RetryCount = 0
	m.state.SpinnerActive = false
	m.progress.Stop()
	m.layout.InputPanel.Reset()
	m.layout.InputPanel.HideButtons()
	m.layout.InputPanel.Focus()
	m.layout.LogPanel.AppendLine(i18n.T("log.abortPipeline", reason))
	if resumable {
		m.notifyResumableWorkPreserved(stage, suspended)
	}
	m.setIdleTitle()
	beeep.Notify(i18n.T("log.notifyAbortedTitle"), reason, "")
}

// 세션 저장 세대 가드(I5): SaveState/ClearState는 모두 비동기 goroutine으로
// 실행되므로, 오래된 저장이 최신 저장·폐기 뒤에 반영되면 복구 지점이 퇴행하거나
// 유령 세션이 생긴다. 세대 번호로 최신 저장만 반영하고, 폐기 시 보류 저장을 버린다.
var sessionSaveMu sync.Mutex
var sessionSaveGen int

// sessionSaveWG는 진행 중인 비동기 세션 저장 goroutine을 추적한다.
// 테스트가 임시 디렉터리 정리 전에 저장 완료를 기다리는 데 쓴다(waitSessionSaves).
var sessionSaveWG sync.WaitGroup

// waitSessionSaves는 진행 중인 모든 비동기 세션 저장이 끝날 때까지 기다린다.
func waitSessionSaves() { sessionSaveWG.Wait() }

// sessionPidWait는 단계 시작 직후 PID 기록을 위해 기다리는 최대 시간이다(테스트에서 단축).
var sessionPidWait = time.Second

// syncWorkflow는 Engine 단일 출처 값을 UI 렌더링용 state로 동기화한다(Stage3).
func (m *MainModel) syncWorkflow() {
	m.state.Stage = m.wf.Stage
	m.state.RetryCount = m.wf.RetryCount
	m.state.Requirement = m.wf.Requirement
	m.state.Filename = m.wf.Filename
}

// resetWorkflow는 파이프라인 완료/생략/폐기 후 Engine을 Idle 기준값으로 되돌린다.
func (m *MainModel) resetWorkflow() {
	m.wf.Stage = model.StageIdle
	m.wf.RetryCount = 0
	m.wf.Requirement = ""
	m.wf.Filename = ""
	m.wf.PendingDecision = ""
	m.wf.LastLogPath = ""
	m.wf.AttemptHistory = nil
	m.wf.Mode = "" // 작업 모드만 비운다 — 저장된 모드(m.mode)는 유지
	m.wf.Attached = nil
	m.wf.Work = nil
	m.wf.Checkpoint = nil // ref 정리는 완료/롤백 시점에 이미 수행됨(P1-2)
	m.wf.Fallback.Reset() // 대체 전환은 작업 단위
	m.fallbackRerun = false
	m.fallbackNotice = ""
	m.rollbackFromQuit = false
	m.rollbackStage = ""
	m.builderResumed = false
	m.suspendedOffer = ""
	m.preVerifying = false
	m.stallActive = false
	m.stallStage = ""
	m.timedOutStage = ""
	m.timedOutSeconds = 0
	m.ocWatch = nil
	m.currentAgentName = ""
	m.pendingAttach = nil
	m.oneShotBuild = false
	m.pendingWork = ""
	m.workNextDir = ""
	m.closePicker()
	m.clearCommitUI() // 커밋 diff 화면·메시지 편집 상태 초기화(문서 18 결정 6)
	m.wf.Knowledge = workflow.KnowledgeState{}
	m.knowledgeOffOnce = false
	m.knowledgeReq = ""
	m.retryVerdict = agent.Verdict{}
	m.knowledge.ResetEmbedding() // 임베딩 차단기는 작업 단위(I2)
}

// clearSessionState는 보류 중인 세션 저장을 폐기하고 상태 파일을 삭제한다(I5).
func (m *MainModel) clearSessionState() {
	sessionSaveMu.Lock()
	sessionSaveGen++
	sessionSaveMu.Unlock()
	_ = m.sessions.Clear()
}

// sessionSnapshot copies the Engine state into a session at stage. The copy
// shares no slices or maps with the Engine, so it can be written later (I1).
func (m *MainModel) sessionSnapshot(stage config.Stage) session.Session {
	tasks, steps, execs := m.wf.HistorySnapshot() // 깊은 복사 — goroutine 경합 방지
	snap := session.Session{
		Stage:           string(stage),
		Requirement:     m.wf.Requirement,
		Filename:        m.wf.Filename,
		RetryCount:      m.wf.RetryCount,
		SessionID:       m.state.SessionID,
		Tasks:           tasks,
		Steps:           steps,
		Executions:      execs,
		PendingDecision: m.wf.PendingDecision,
		MaxRetries:      m.wf.MaxRetries,
		BaseRequirement: m.wf.BaseRequirement,
		// 값 복제 — 지연 저장 goroutine이 Engine 슬라이스를 공유하지 않도록.
		AttemptHistory: append([]workflow.AttemptSummary(nil), m.wf.AttemptHistory...),
		Mode:           string(m.wf.Mode),
		AgentFallback:  m.wf.Fallback.Snapshot(), // 새 맵 — 지연 goroutine과 공유 안 함
	}
	if cp := m.wf.Checkpoint; cp != nil {
		cpc := *cp // 값 복사(Untracked 슬라이스는 불변 취급 — 생성 후 갱신 없음)
		snap.Checkpoint = &cpc
	}
	if a := m.wf.Attached; a != nil {
		ac := *a // 값 복사 — 지연 goroutine 경합 방지
		snap.AttachedPlan = &ac
	}
	if w := m.wf.Work; w != nil {
		wc := *w // 값 복사 — 지연 goroutine 경합 방지
		snap.Work = &wc
	}
	if k := m.wf.Knowledge; len(k.Refs) > 0 || len(k.Excluded) > 0 || len(k.SuspectMarked) > 0 || len(k.Failures) > 0 || k.Disabled {
		kc := k // 값 복사 후 슬라이스도 복제 — 지연 goroutine 경합 방지
		kc.Refs = append([]workflow.KnowledgeRef(nil), k.Refs...)
		for i := range kc.Refs {
			kc.Refs[i].Stages = append([]string(nil), k.Refs[i].Stages...)
		}
		kc.Excluded = append([]string(nil), k.Excluded...)
		kc.SuspectMarked = append([]string(nil), k.SuspectMarked...)
		kc.Failures = append([]string(nil), k.Failures...)
		snap.Knowledge = &kc
	}
	return snap
}

// saveSessionState는 세션 상태를 비동기로 저장한다. waitForPid가 true면 단계
// 시작 직후 에이전트 프로세스가 기동되므로, PID 기록을 위해 최대 1초까지
// 대기한다(best-effort — 스폰 실패 시 PID 0으로 저장되고 생존 검증은 생략된다).
// 호출 시점의 Engine 값을 스냅샷으로 복사한다 — 지연 goroutine이 이후 변이
// (재시도 피드백 누적 등)를 읽어 모순된 복구 지점을 기록하지 않도록(I1).
func (m *MainModel) saveSessionState(stage config.Stage, waitForPid bool) {
	sessionSaveMu.Lock()
	sessionSaveGen++
	gen := sessionSaveGen
	sessionSaveMu.Unlock()

	// 스냅샷은 이 함수(호출 시점, 동기)에서 확정된다 — 호출부가 go로 감싸지
	// 않도록 계약(I3): goroutine은 PID 대기와 파일 기록만 수행한다.
	snap := m.sessionSnapshot(stage)

	pidWait := sessionPidWait // goroutine 밖에서 읽어 전역 변수 경합 방지
	sessionSaveWG.Add(1)
	go func() {
		defer sessionSaveWG.Done()
		save := func(pid int, cmdName string) {
			sessionSaveMu.Lock()
			defer sessionSaveMu.Unlock()
			if gen != sessionSaveGen {
				return // 이후 세대(저장/폐기)가 존재 — 이전 저장은 폐기(I5)
			}
			snap.LastPid = pid
			snap.LastAgent = cmdName
			if err := m.sessions.Save(snap); err != nil {
				logger.LogError("MAIN", err.Error())
			}
		}
		pid := agent.ActivePid()
		// 실제 실행 명령을 기록한다 — 논리 이름(verifier 등)은 실제 바이너리명과
		// 달라 /proc cmdline 매칭에 실패한다(I3).
		cmdName := agent.ActiveCmd()
		if waitForPid && pid == 0 {
			// The stage first, the PID when it is known: a window closed in
			// between must not go back to the previous stage.
			save(0, "")
			deadline := time.Now().Add(pidWait)
			for time.Now().Before(deadline) && pid == 0 {
				time.Sleep(50 * time.Millisecond)
				pid = agent.ActivePid()
				cmdName = agent.ActiveCmd()
			}
		}
		save(pid, cmdName)
	}()
}

// changeLines는 FileChange 목록을 로그 표시용 문자열로 변환한다.
func changeLines(changes []git.FileChange) []string {
	return reviewChangeLines(changes, nil)
}

// reviewChangeLines는 커밋 검토 화면의 변경 목록이다. 런타임 산출물(runtime)은
// runtimeSummaryLine 한 줄로만 안내하므로 목록에서 뺀다 — 실행 로그가 쌓이면
// 같은 경로가 두 번씩 찍혀 앞쪽 로그(검증 완료 등)를 화면 밖으로 밀어낸다.
func reviewChangeLines(changes []git.FileChange, runtime []string) []string {
	skip := make(map[string]bool, len(runtime))
	for _, p := range runtime {
		skip[p] = true
	}
	lines := make([]string, 0, len(changes))
	for _, c := range changes {
		if skip[c.Path] {
			continue
		}
		lines = append(lines, c.Status+" "+c.Path)
	}
	return lines
}

// runtimeSummaryShown은 런타임 산출물 요약에 이름을 보여줄 최대 개수다.
const runtimeSummaryShown = 3

// runtimeSummaryLine은 커밋에서 자동 제외되는 런타임 산출물을 한 줄로 요약한다(없으면 "").
func runtimeSummaryLine(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	shown := paths
	if len(shown) > runtimeSummaryShown {
		shown = shown[:runtimeSummaryShown]
	}
	line := i18n.T("log.runtimeFilesSummary", len(paths), strings.Join(shown, ", "))
	if rest := len(paths) - len(shown); rest > 0 {
		line += i18n.T("log.runtimeFilesMore", rest)
	}
	return line
}

// runCommitReview는 커밋 전 변경 파일 검토 데이터를 수집해 CommitReviewMsg로
// 반환한다. 수집 로직은 internal/git(CollectReview)이 담당하며 상태 조회 실패 시
// 기존 커밋 실패 경로(GitCommitDoneMsg)로 전달한다.
// 커밋 대상(민감 파일·런타임 산출물 제외)이 0건이면 — 단계마다 Builder나 사용자가
// 이미 커밋해 둔 경우 — 검토 화면을 띄우지 않고 CommitNothingMsg로 push/완료로
// 직행한다.
func (m MainModel) runCommitReview() tea.Cmd {
	return func() tea.Msg {
		if targets, err := git.BuildCommitTargets(); err == nil && len(targets) == 0 {
			ahead, aheadErr := git.AheadOfUpstream()
			if aheadErr != nil {
				return model.CommitNothingMsg{Ahead: ahead, AheadErr: aheadErr.Error()}
			}
			return model.CommitNothingMsg{Ahead: ahead}
		}
		review, err := git.CollectReview()
		if err != nil {
			return model.GitCommitDoneMsg{Success: false, Error: err.Error()}
		}
		msg := model.CommitReviewMsg{
			Changes:   reviewChangeLines(review.Changes, review.Runtime),
			Sensitive: review.Sensitive,
			Runtime:   review.Runtime,
		}
		// 변경 요약은 커밋 대상 기준(internal/git과 같은 필터)으로 계산한다(문서 18 결정 1·3).
		if targets, err := git.BuildCommitTargets(); err != nil {
			msg.StatErr = err.Error()
		} else if lines, err := git.DiffStat(targets); err != nil {
			msg.StatErr = err.Error()
		} else {
			msg.Stat = git.FormatStat(lines)
		}
		return msg
	}
}

// runCommitExecute는 민감 파일 제외 스테이징·커밋을 internal/git(ExecuteCommit)에
// 위임하고 결과를 기존 GitCommitDoneMsg로 변환한다. 커밋 메시지는 사용자가 수정했으면
// 그 값을 쓰고(문서 18 결정 6), 아니면 기획서 JSON의 title을 우선 사용한다(P1-1).
// 메시지는 클로저 밖에서 확정한다 — 비동기 실행 중 편집값이 바뀌어도 이미 띄운
// 커밋에 반영되지 않게 한다.
func (m MainModel) runCommitExecute() tea.Cmd {
	message := m.commitMessage()
	return func() tea.Msg {
		_, outcome, detail := git.ExecuteCommit(message)
		switch outcome {
		case git.CommitOK:
			return model.GitCommitDoneMsg{Success: true}
		default:
			return model.GitCommitDoneMsg{Success: false, Error: detail}
		}
	}
}

// finishGitSkipped는 커밋 없이 작업을 마무리하는 공통 경로다 — [커밋 생략]과
// 커밋할 변경 없음(CommitNothingMsg)이 같은 마무리를 쓴다. StepGit을 skipped로
// 종료하고 태스크를 완료한 뒤, PLAN이면 showPlanDone, BUILD면 finishBuildToIdle로
// 돌아간다(남은 업무 단계가 있으면 [다음 단계 진행] 버튼).
func (m *MainModel) finishGitSkipped() {
	m.wf.FinishStep(workflow.StepGit, workflow.StepSkipped)
	m.wf.CompleteTask(workflow.TaskCompleted)
	beeep.Notify(i18n.T("log.notifyDoneTitle"), i18n.T("log.notifyDoneBody", m.state.Filename), "")
	if m.isPlanTask() {
		m.showPlanDone(m.wf.Filename) // 인자는 리셋 전에 평가된다
		return
	}
	m.finishBuildToIdle()
}

func (m MainModel) runGitPush() tea.Cmd {
	return func() tea.Msg {
		// push 사전 검증: origin 원격 저장소, 현재 브랜치, upstream 확인.
		// 실패 시 push를 실행하지 않고 사유를 반환해 자동 push를 중단한다.
		if err := git.ValidatePushReadiness(); err != nil {
			return model.GitPushDoneMsg{Success: false, Error: err.Error()}
		}
		cmd := exec.Command("git", "push", "origin", "HEAD")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return model.GitPushDoneMsg{Success: false, Error: stderr.String()}
		}
		return model.GitPushDoneMsg{Success: true}
	}
}

func (m MainModel) spinnerTickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg {
		return model.SpinnerTickMsg{}
	})
}
