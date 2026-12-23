package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/logger"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// 에이전트 대체(fallbacks) 전환 — 설계 docs/my-dev-flow/23, 계획 24.
//
// 사용량 한도(429)·서버 혼잡(503)으로 단계가 결과 없이 끝나면, 해당 역할의
// agents.{role}.fallbacks에서 다음 항목을 골라 같은 단계를 다시 실행한다.
// 재시도 예산·Requirement·이력은 건드리지 않는다. fallbacks가 없는 역할은 이
// 경로를 전혀 타지 않아 기존 동작과 같다.

// fallbackReasonConfigError는 대체 항목 자체를 실행할 수 없을 때의 이벤트 사유다
// (상태 전이는 혼잡과 같이 Current만 옮긴다).
const fallbackReasonConfigError = "config_error"

// roleForAgent는 AgentDoneMsg의 논리 이름을 설정 역할 키로 바꾼다. 대체 대상이
// 아닌 에이전트(curator 등)는 빈 문자열이다.
func roleForAgent(agentName string) string {
	switch agentName {
	case "claude":
		return "architect"
	case "planner":
		return "planner"
	case "opencode":
		return "builder"
	case "verifier":
		return "verifier"
	}
	return ""
}

// fallbackRoleLabel은 로그에 쓰는 역할 표시다.
func fallbackRoleLabel(role string) string {
	switch role {
	case "architect":
		return "Architect"
	case "planner":
		return i18n.T("fallback.rolePlanner")
	case "builder":
		return "Builder"
	case "verifier":
		return "Verifier"
	}
	return role
}

// agentDisplayName은 에이전트 설정의 표시 이름이다(name, 비면 cmd).
func agentDisplayName(ac config.AgentConfig) string {
	if ac.Name != "" {
		return ac.Name
	}
	return ac.Cmd
}

// activeAgent는 role의 이번 실행에 쓸 에이전트 설정이다(전환 상태 반영).
func (m MainModel) activeAgent(role string) config.AgentConfig {
	ac := m.cfg.Agents[role]
	if m.wf.Fallback.Index(role) == workflow.TakeoverIndex {
		if c, ok := m.plannerAsBuilder(); ok {
			return c
		}
	}
	if c, ok := ac.Candidate(m.wf.Fallback.Index(role)); ok {
		return c
	}
	c, _ := ac.Candidate(0)
	return c
}

// fallbackCounts는 역할별 후보 수다(세션 복구 시 범위 검사용).
func (m MainModel) fallbackCounts() map[string]int {
	counts := map[string]int{}
	for role, ac := range m.cfg.Agents {
		counts[role] = ac.CandidateCount()
	}
	return counts
}

// beginFallbackStage는 단계 시작(PhaseStart) 시 호출한다. 전환 재실행이면 Current를
// 유지하고 보관해 둔 안내를 출력한다(Architect 재시작의 로그 Clear 뒤에 찍히도록).
// 그 밖의 새 단계 시작은 Current를 Sticky로 맞춘다.
func (m *MainModel) beginFallbackStage(role string) {
	if m.fallbackRerun {
		m.fallbackRerun = false
	} else {
		m.wf.Fallback.BeginStage(role)
	}
	if m.fallbackNotice != "" {
		m.layout.LogPanel.AppendLine(m.fallbackNotice)
		m.fallbackNotice = ""
	}
}

// fallbackTitle은 단계 제목의 에이전트 표시다. 전환 중일 때만 실제 에이전트 이름을
// 쓰고, 원래 설정이면 기존 제목 문구(def)를 그대로 둔다.
func (m MainModel) fallbackTitle(role, def string) string {
	if m.wf.Fallback.Index(role) == 0 {
		return def
	}
	return agentDisplayName(m.activeAgent(role))
}

// fallbackTailLines는 대체 전환 판정에 쓰는 화면 출력 마지막 줄 수다. 공급자 오류는
// 실행의 마지막에 나오므로, 그보다 앞의 출력(테스트 로그·코드 등)에 섞인 한도 문구로
// 사용자 확인 없이 전환하지 않도록 좁게 본다. 기존 일시 정지 판정은 그대로 넓게 본다.
const fallbackTailLines = 3

// fallbackOutputLines는 대체 전환 감지 대상이다: (Architect/Planner 결과 파일) + 화면 출력
// 마지막 fallbackTailLines줄 + stderr. 꼬리 창 밖으로 밀리지 않도록 결과 파일을 맨 앞에 둔다.
func (m *MainModel) fallbackOutputLines(role, errLog string) []string {
	var lines []string
	if role == "architect" || role == "planner" {
		if content, err := os.ReadFile(m.wf.Filename); err == nil {
			lines = append(lines, strings.Split(string(content), "\n")...)
		}
	}
	tail := m.runTail
	if len(tail) > fallbackTailLines {
		tail = tail[len(tail)-fallbackTailLines:]
	}
	lines = append(lines, tail...)
	if errLog != "" {
		lines = append(lines, strings.Split(errLog, "\n")...)
	}
	return lines
}

// stageProducedNothing은 실행이 쓸 만한 결과 없이 끝났는지 판정한다 — 대체 전환은
// 이 경우에만 한다(정상 결과의 본문에 섞인 429/503 문구로 오전환 방지).
func (m *MainModel) stageProducedNothing(role string, exitCode int) bool {
	if exitCode != 0 {
		return true
	}
	switch role {
	case "architect":
		content, err := os.ReadFile(m.wf.Filename)
		return err != nil || agent.ValidatePlan(string(content)) != nil
	case "planner":
		content, err := os.ReadFile(m.wf.Filename)
		return err != nil || agent.ValidatePlanDoc(string(content)) != nil
	case "verifier":
		v := agent.ParseVerdict(m.state.VerifierOutput)
		return !v.Passed && v.FoundBy != agent.VerdictFoundJSON
	}
	return false // Builder exit 0은 정상 완료
}

// maybeAgentFallback은 AgentDoneMsg를 받아 대체 전환이 필요하면 전환하고 재실행
// cmd를 돌려준다. handled=false면 호출자가 기존 처리를 계속한다.
func (m *MainModel) maybeAgentFallback(msg model.AgentDoneMsg) (tea.Cmd, bool) {
	role := roleForAgent(msg.Agent)
	if role == "" || (len(m.cfg.Agents[role].Fallbacks) == 0 && m.wf.Fallback.Index(role) == 0) {
		return nil, false
	}
	if !m.stageProducedNothing(role, msg.ExitCode) {
		return nil, false
	}
	lines := m.fallbackOutputLines(role, msg.ErrorLog)
	if line, hit := workflow.DetectUsageLimitPhrase(lines); hit {
		return m.tryAgentFallback(role, workflow.FallbackUsage, string(workflow.FallbackUsage), line)
	}
	if line, hit := workflow.DetectCapacityError(lines); hit {
		return m.tryAgentFallback(role, workflow.FallbackCapacity, string(workflow.FallbackCapacity), line)
	}
	// 전환으로 실행한 대체 항목 자체를 실행할 수 없음(명령 미설치 등) — 다음 항목으로.
	// 원래 설정(Current 0)의 구성 오류는 기존대로 즉시 중단한다.
	if cur := m.wf.Fallback.Index(role); cur != 0 && msg.ExitCode != 0 &&
		workflow.Classify(roleStepKind(role), msg.ExitCode, false, msg.ErrorLog) == workflow.FailureConfigError {
		failed := agentDisplayName(m.activeAgent(role))
		first := firstNonEmptyLine(msg.ErrorLog)
		m.layout.LogPanel.AppendLine(i18n.T("fallback.runFail", failed, first))
		logger.LogError(role, fmt.Sprintf("fallback agent %s failed to start: %s", failed, first))
		// 한도로 고정(sticky)된 항목이 실행 불가면 sticky도 함께 옮긴다 — 그 역할을 다시
		// 실행할 때마다 같은 실행 불가 항목에서 시작하지 않게.
		transition := workflow.FallbackCapacity
		if m.wf.Fallback.Sticky[role] == cur {
			transition = workflow.FallbackUsage
		}
		if cmd, ok := m.tryAgentFallback(role, transition, fallbackReasonConfigError, first); ok {
			return cmd, true
		}
		// 남은 대체가 없다 — 대체로 들어온 경로는 한도·혼잡이 원인이므로 구성 오류
		// 즉시 중단 대신 [다시 시도] 일시 정지(그 역할은 원래 설정부터 다시)로 둔다.
		m.enterUsageLimitPause(msg.Agent, msg.ExitCode, msg.ErrorLog, i18n.T("fallback.allUnavailable", first))
		return nil, true
	}
	return nil, false
}

// tryAgentFallback은 role을 다음 후보로 옮기고 같은 단계를 다시 시작한다. 남은
// 후보가 없으면 상태를 바꾸지 않고 handled=false를 돌려준다(기존 처리로).
func (m *MainModel) tryAgentFallback(role string, reason workflow.FallbackReason, eventReason, matched string) (tea.Cmd, bool) {
	from := agentDisplayName(m.activeAgent(role))
	count := m.cfg.Agents[role].CandidateCount()
	next, ok := m.wf.Fallback.Advance(role, reason, count)
	if !ok {
		return nil, false
	}
	to := agentDisplayName(m.activeAgent(role))

	kind, phase := roleStepKind(role), roleStage(role)
	if kind == workflow.StepArchitect {
		// 한도 문구만 담긴 이전 산출물을 다시 읽지 않도록 TEMP 기획서만 정리한다.
		if agent.IsTempPlanFile(m.wf.Filename) {
			if err := os.Remove(m.wf.Filename); err != nil && !os.IsNotExist(err) {
				logger.LogError(role, fmt.Sprintf("fallback: remove %s: %v", m.wf.Filename, err))
			}
		}
	}
	m.wf.FinishStep(kind, workflow.StepFailed)

	cause := i18n.T("fallback.causeUsageLimit")
	switch eventReason {
	case string(workflow.FallbackCapacity):
		cause = i18n.T("fallback.causeOverloaded")
	case fallbackReasonConfigError:
		cause = i18n.T("fallback.causeUnavailable")
	}
	m.fallbackNotice = i18n.T("fallback.notice", fallbackRoleLabel(role), cause, to, next+1, count, matched)
	m.fallbackRerun = true
	logger.LogError(role, fmt.Sprintf("agent fallback (%s): %s → %s (%d/%d): %s", eventReason, from, to, next+1, count, matched))
	m.emitEvent(events.EventAgentFallback, "", "", map[string]string{
		"role": role, "reason": eventReason, "from": from, "to": to,
		"index": strconv.Itoa(next), "matched": matched,
	})
	return func() tea.Msg { return model.PhaseStartMsg{Phase: phase} }, true
}

// roleStepKind/roleStage는 역할의 Step 종류와 파이프라인 단계다(planner는 Architect 단계).
func roleStepKind(role string) workflow.StepKind {
	switch role {
	case "architect", "planner":
		return workflow.StepArchitect
	case "builder":
		return workflow.StepBuilder
	}
	return workflow.StepVerifier
}

func roleStage(role string) model.Stage {
	switch role {
	case "architect", "planner":
		return model.StageArchitect
	case "builder":
		return model.StageBuilder
	}
	return model.StageVerifier
}

func firstNonEmptyLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			return t
		}
	}
	return ""
}

// pendingStageRole은 대기 결정의 단계명을 역할 키로 바꾼다(PLAN 작업의 architect 단계는 planner).
func (m MainModel) pendingStageRole(stage string) string {
	if stage == "architect" && m.isPlanTask() {
		return "planner"
	}
	return stage
}

// verifiedByRef는 이번 판정을 내린 Verifier 설정이다(_RESULT.json verified_by).
func (m MainModel) verifiedByRef() *agent.AgentRef {
	ac := m.activeAgent("verifier")
	return &agent.AgentRef{Name: ac.Name, Cmd: ac.Cmd, Model: modelArg(ac.Args)}
}

// modelArg는 args에서 --model/-m 값을 찾는다(--model=값 형식 포함). 없으면 빈 문자열.
func modelArg(args []string) string {
	for i, a := range args {
		if v, ok := strings.CutPrefix(a, "--model="); ok {
			return v
		}
		if (a == "--model" || a == "-m") && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}
