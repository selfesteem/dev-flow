package model

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/selfesteem/dev-flow/internal/usage"
)

type AgentOutputMsg struct {
	Line     string
	IsStderr bool
	Agent    string
	// Progress marks a line that only tells what the agent is doing. It must
	// not reach verdict parsing or usage-limit detection.
	Progress bool
	// Shown marks a line of the answer that is already on screen as progress.
	Shown bool
}

// AgentActivityMsg reports that the agent sent something with nothing to show
// for it. It resets stall detection only.
type AgentActivityMsg struct {
	Agent string
}

type AgentDoneMsg struct {
	ExitCode int
	ErrorLog string
	Agent    string
	// Notice는 사용자 안내 한 줄이다(예: 대용량 프롬프트 임시 파일 폴백, P0-2).
	Notice string
}

// PreVerifyCommandResult는 로컬 사전 검증 명령 하나의 결과다(P2-1).
// agent 패키지가 실행 주체이며, message 전달을 위해 여기에 정의한다.
type PreVerifyCommandResult struct {
	Command  string
	ExitCode int
	Output   string // stdout+stderr 합집합(ANSI 제거)
	TimedOut bool
	Duration time.Duration
}

// PreVerifyResult는 사전 검증 전체 결과다.
type PreVerifyResult struct {
	Commands []PreVerifyCommandResult
}

// Passed는 모든 명령이 성공(exit 0, 타임아웃 아님)했는지 반환한다.
func (r PreVerifyResult) Passed() bool {
	for _, c := range r.Commands {
		if c.ExitCode != 0 || c.TimedOut {
			return false
		}
	}
	return true
}

// Failed는 첫 번째 실패 명령을 반환한다(없으면 ok=false).
func (r PreVerifyResult) Failed() (PreVerifyCommandResult, bool) {
	for _, c := range r.Commands {
		if c.ExitCode != 0 || c.TimedOut {
			return c, true
		}
	}
	return PreVerifyCommandResult{}, false
}

// PreVerifyDoneMsg는 Builder 완료 후 실행된 로컬 사전 검증의 결과다(P2-1).
// LogFile은 원문을 보존한 실행 로그 경로다.
type PreVerifyDoneMsg struct {
	Result  PreVerifyResult
	LogFile string
}

type RequirementSubmitMsg struct {
	Value string
}

type ApproveMsg struct{}

type ModifyMsg struct{}

type AbortMsg struct{}

type PushConfirmedMsg struct{}

type PushSkippedMsg struct{}

type PhaseStartMsg struct {
	Phase Stage
	// PlanInvalid는 기획서 스키마 검증 실패 후(재시도 소진) HITL에 진입했음을
	// 나타낸다 — 진입 화면의 기본 포커스와 안내 문구가 달라진다(Stage5 리뷰 I3).
	PlanInvalid bool
}

type SpinnerTickMsg struct{}

// OpenCodeWatchMsg is the result of one opencode DB probe (design doc 31).
// Failure is nil when nothing terminal was found; Err reports a probe failure.
type OpenCodeWatchMsg struct {
	ExecID  string
	Failure *usage.SessionFailure
	Err     error
}

type FilenameReadyMsg struct {
	Path string
}

type GitCommitDoneMsg struct {
	Success bool
	Error   string
}

// CommitReviewMsg는 커밋 전 변경 파일 검토 데이터를 전달한다.
// Sensitive에는 민감 패턴에 걸린 파일 경로가 담긴다(커밋에서 제외 대상).
// Runtime에는 dev-flow 런타임 산출물 경로가 담긴다(커밋에서 자동 제외).
// Excluded에는 PLAN 커밋(기획서 md 하나만 커밋)에 포함되지 않는 다른 변경 경로가 담긴다.
// Stat/StatErr는 커밋 대상 --stat 요약 줄(문서 18 결정 3)과 그 계산 실패 사유다.
type CommitReviewMsg struct {
	Changes   []string
	Sensitive []string
	Runtime   []string
	Excluded  []string
	Stat      []string
	StatErr   string
}

// CommitDiffMsg는 alt+d diff 화면용 diff 본문(또는 계산 실패 사유)을 전달한다(문서 18 결정 4).
// Seq는 요청 시퀀스다 — 단계 이탈·중복 토글 후 늦게 도착한 결과가 로그를 덮지 않게 폐기한다.
type CommitDiffMsg struct {
	Text string
	Err  string
	Seq  int
}

type CommitConfirmedMsg struct{}

type CommitSkippedMsg struct{}

// CommitNothingMsg는 커밋 대상이 0건(이미 커밋되었거나 런타임 산출물·민감 파일만
// 변경됨)일 때 커밋 검토 화면을 건너뛰고 push/완료로 직행했음을 알린다.
// Ahead는 업스트림보다 앞선 로컬 커밋 수, AheadErr는 그 조회 실패 사유다
// (비어 있지 않으면 push를 생략하고 완료로 간다).
type CommitNothingMsg struct {
	Ahead    int
	AheadErr string
}

// SessionResumeMsg는 세션 복구 확인에서 이어서 진행을 선택했을 때 발행된다.
// 실행 중이던 실행의 이어가기가 아니라 해당 단계의 새 실행으로 진행한다.
type SessionResumeMsg struct{}

// SessionDiscardMsg는 세션 복구 확인에서 초기화를 선택했을 때 발행된다.
type SessionDiscardMsg struct{}

type GitPushDoneMsg struct {
	Success bool
	Error   string
}

type RenamePlanMsg struct {
	OldPath string
	NewPath string
}

type errorMsg struct {
	error
}

// UpdateAvailableMsg는 시작 시 백그라운드 버전 확인 결과다(T4).
// UpdateAvailable=false여도 이벤트(update_check) 기록을 위해 전달될 수 있다.
type UpdateAvailableMsg struct {
	Current         string
	Latest          string
	Status          string
	Source          string
	UpdateAvailable bool
}

type WizardDoneMsg struct {
	Config interface{}
}

// CleanupDoneMsg는 시작 시 백그라운드 자동 정리의 결과다(T4).
// 정리한 것이 없으면 전송되지 않는다(아무것도 출력하지 않는다).
type CleanupDoneMsg struct {
	ExecCount int    // 삭제한 실행·큐레이터 로그 파일 수
	TempCount int    // 삭제한 임시 기획서·raw 덤프 파일 수
	Bytes     int64  // 삭제한 총 바이트
	Rotated   bool   // 에러 로그 회전 여부
	Trigger   string // "startup" | "manual"
}

type WizardPromptMsg struct{}

func ToError(err error) tea.Msg {
	if err == nil {
		return nil
	}
	return errorMsg{err}
}

func (e errorMsg) Error() string {
	return e.error.Error()
}
