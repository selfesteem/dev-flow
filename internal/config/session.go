package config

import (
	"github.com/selfesteem/dev-flow/internal/git"
	"github.com/selfesteem/dev-flow/internal/session"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

const StateFile = session.StateFileName

type Stage string

const (
	StageArchitect Stage = "architect"
	StageBuilder   Stage = "builder"
	StageHITL      Stage = "hitl"
	StageVerifier  Stage = "verifier"
	// StagePreVerify is the local check gate between Builder and Verifier.
	StagePreVerify Stage = "preverify"
	// StageCommit is the commit review/push after a passed verification.
	StageCommit Stage = "commit"
)

type SessionState struct {
	Stage       Stage  `json:"stage"`
	Requirement string `json:"requirement"`
	Filename    string `json:"filename"`
	RetryCount  int    `json:"retryCount"`
	SessionID   string `json:"sessionId"`
	UpdatedAt   string `json:"updatedAt"`
	// LastPid/LastAgent는 마지막으로 시작한 에이전트 프로세스 기록이다.
	// 세션 재개 시 이전 프로세스 생존 검증(/proc/{pid}/cmdline)에 사용되며
	// 기존 세션 파일 하위 호환을 위해 선택 필드(omitempty)로 둔다.
	LastPid   int    `json:"lastPid,omitempty"`
	LastAgent string `json:"lastAgent,omitempty"`

	// Stage4 이력·대기 상태 — session.Session과 동기화되는 미러 필드(전부 omitempty).
	Tasks           []workflow.Task           `json:"tasks,omitempty"`
	Steps           []workflow.Step           `json:"steps,omitempty"`
	Executions      []workflow.Execution      `json:"executions,omitempty"`
	PendingDecision string                    `json:"pendingDecision,omitempty"`
	MaxRetries      int                       `json:"maxRetries,omitempty"`
	BaseRequirement string                    `json:"baseRequirement,omitempty"`
	AttemptHistory  []workflow.AttemptSummary `json:"attemptHistory,omitempty"`

	Knowledge *workflow.KnowledgeState `json:"knowledge,omitempty"`

	// Mode는 작업 모드("build"/"plan")이고, AttachedPlan은 첨부된 기획서다(둘 다 omitempty — v1 호환).
	Mode         string                 `json:"mode,omitempty"`
	AttachedPlan *workflow.AttachedPlan `json:"attachedPlan,omitempty"`

	// Checkpoint는 작업 시작 시점의 Git 체크포인트이다(P1-2, 롤백용 — omitempty).
	Checkpoint *git.Checkpoint `json:"checkpoint,omitempty"`

	// AgentFallback은 사용량 한도로 전환된 역할별 대체 에이전트 위치다(0 = 원래 설정, omitempty).
	AgentFallback map[string]int `json:"agentFallback,omitempty"`

	// Work는 진행 중 업무 폴더 참조다(문서 29, omitempty — 없으면 평면 기획서 흐름).
	Work *workflow.WorkRef `json:"work,omitempty"`
}

// SaveState는 session.Repository의 하위호환 래퍼다.
//
// Deprecated: internal/session.NewJSONFileRepository를 직접 사용할 것.
func SaveState(state SessionState) error {
	return session.NewJSONFileRepository("").Save(toSession(state))
}

// LoadState는 session.Repository의 하위호환 래퍼다.
//
// Deprecated: internal/session.NewJSONFileRepository를 직접 사용할 것.
func LoadState() (SessionState, bool, error) {
	s, found, err := session.NewJSONFileRepository("").Load()
	if err != nil || !found {
		return SessionState{}, found, err
	}
	return fromSession(s), found, nil
}

// ClearState는 session.Repository의 하위호환 래퍼다.
//
// Deprecated: internal/session.NewJSONFileRepository를 직접 사용할 것.
func ClearState() error {
	return session.NewJSONFileRepository("").Clear()
}

// FromSession converts a repository session to the state the TUI restores from.
func FromSession(s session.Session) SessionState { return fromSession(s) }

func toSession(s SessionState) session.Session {
	return session.Session{
		Stage:       string(s.Stage),
		Requirement: s.Requirement,
		Filename:    s.Filename,
		RetryCount:  s.RetryCount,
		SessionID:   s.SessionID,
		UpdatedAt:   s.UpdatedAt,
		LastPid:     s.LastPid,
		LastAgent:   s.LastAgent,

		Tasks:           s.Tasks,
		Steps:           s.Steps,
		Executions:      s.Executions,
		PendingDecision: s.PendingDecision,
		MaxRetries:      s.MaxRetries,
		BaseRequirement: s.BaseRequirement,
		AttemptHistory:  s.AttemptHistory,
		Knowledge:       s.Knowledge,
		Mode:            s.Mode,
		AttachedPlan:    s.AttachedPlan,
		Checkpoint:      s.Checkpoint,
		AgentFallback:   s.AgentFallback,
		Work:            s.Work,
	}
}

func fromSession(s session.Session) SessionState {
	return SessionState{
		Stage:       Stage(s.Stage),
		Requirement: s.Requirement,
		Filename:    s.Filename,
		RetryCount:  s.RetryCount,
		SessionID:   s.SessionID,
		UpdatedAt:   s.UpdatedAt,
		LastPid:     s.LastPid,
		LastAgent:   s.LastAgent,

		Tasks:           s.Tasks,
		Steps:           s.Steps,
		Executions:      s.Executions,
		PendingDecision: s.PendingDecision,
		MaxRetries:      s.MaxRetries,
		BaseRequirement: s.BaseRequirement,
		AttemptHistory:  s.AttemptHistory,
		Knowledge:       s.Knowledge,
		Mode:            s.Mode,
		AttachedPlan:    s.AttachedPlan,
		Checkpoint:      s.Checkpoint,
		AgentFallback:   s.AgentFallback,
		Work:            s.Work,
	}
}
