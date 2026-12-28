// Package session is the repository for pipeline session state (Stage3
// responsibility split). The file format stays compatible with the legacy
// .dev-flow-state.json schema (an invariant). The path is .dev-flow/state.json.
package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/selfesteem/dev-flow/internal/git"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// StateFileName은 저장소 디렉터리 기준 세션 파일 상대 경로다(config.StateFile과 동일).
const StateFileName = ".dev-flow/state.json"

// Session은 저장되는 세션 상태다. 필드와 JSON 태그는 config.SessionState와
// 동일하게 유지한다(스키마 호환 필수 — 양방향 직렬화 호환 테스트로 고정).
type Session struct {
	Stage       string `json:"stage"`
	Requirement string `json:"requirement"`
	Filename    string `json:"filename"`
	RetryCount  int    `json:"retryCount"`
	SessionID   string `json:"sessionId"`
	UpdatedAt   string `json:"updatedAt"`
	// LastPid/LastAgent는 마지막으로 시작한 에이전트 프로세스 기록이다.
	// 재개 시 이전 프로세스 생존 검증에 사용되며 선택 필드(omitempty)다.
	LastPid   int    `json:"lastPid,omitempty"`
	LastAgent string `json:"lastAgent,omitempty"`

	// Stage4 이력 모델 — workflow 도메인 타입 참조(session→workflow 단방향).
	// 전부 omitempty: v1 파일(신규 필드 부재)과 상호 호환되며, 빈 이력 저장은
	// v1 형태를 유지한다(제약: 하위 호환).
	Tasks      []workflow.Task      `json:"tasks,omitempty"`
	Steps      []workflow.Step      `json:"steps,omitempty"`
	Executions []workflow.Execution `json:"executions,omitempty"`
	// PendingDecision은 재시도 초과 후 사용자 선택 대기 상태("retry:{stage}")다.
	PendingDecision string `json:"pendingDecision,omitempty"`
	// MaxRetries는 재시도 예산(연장 포함)이다 — 재시작 후에도 유지(I4).
	MaxRetries int `json:"maxRetries,omitempty"`
	// BaseRequirement는 누적 없는 피드백 재구성 기점이다(I5).
	BaseRequirement string `json:"baseRequirement,omitempty"`
	// AttemptHistory는 실패한 시도 요약이다(재시도 프롬프트의 [이전 시도 요약]).
	AttemptHistory []workflow.AttemptSummary `json:"attemptHistory,omitempty"`
	// Knowledge는 이번 작업에 주입된 과거 지식 상태다(재개 시 재사용).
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

	// OfferDismissed marks a suspended session the user chose not to continue
	// when it was offered at startup (it stays reachable from the work list).
	OfferDismissed bool `json:"offerDismissed,omitempty"`
}

// Repository는 세션 저장소 인터페이스다(매체 교체는 비목표 — 경계만 확보).
type Repository interface {
	Save(s Session) error
	Load() (Session, bool, error)
	Clear() error
}

// fileRepo는 디렉터리 하나의 JSON 파일 구현체다.
type fileRepo struct {
	dir  string
	file string // path below dir
}

// stateFileMu는 쓰기/삭제를 직렬화한다. 동시 쓰기의 인터리브로 인한 잘린 JSON과
// 삭제-쓰기 경합을 방지한다. 읽기는 rename의 원자성으로 안전하다.
var stateFileMu sync.Mutex

// NewJSONFileRepository는 dir의 .dev-flow/state.json 저장소를 만든다.
// dir이 빈 문자열이면 생성 시점의 작업 디렉터리로 고정한다 — 비동기 저장
// goroutine이 이후 cwd 변경(테스트의 Chdir 복원 등)을 따라가 엉뚱한 위치에
// 세션 파일을 쓰지 않도록 한다. cwd 조회 실패 시에만 저장 시점에 다시 조회한다.
func NewJSONFileRepository(dir string) Repository {
	if dir == "" {
		if cwd, err := os.Getwd(); err == nil {
			dir = cwd
		}
	}
	return &fileRepo{dir: dir, file: StateFileName}
}

func (r *fileRepo) path() (string, error) {
	if r.dir != "" {
		return filepath.Join(r.dir, r.file), nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("failed to get working directory: %w", err)
	}
	return filepath.Join(cwd, r.file), nil
}

func (r *fileRepo) Save(s Session) error {
	stateFileMu.Lock()
	defer stateFileMu.Unlock()

	stateFile, err := r.path()
	if err != nil {
		return err
	}
	s.UpdatedAt = time.Now().Format(time.RFC3339)

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal state: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(stateFile), 0755); err != nil {
		return fmt.Errorf("failed to create state directory: %w", err)
	}

	// 원자적 쓰기: 임시 파일에 쓰고 rename — 크래시 중간에도 파일이 잘리지 않는다.
	tmpFile := stateFile + ".tmp"
	if err := os.WriteFile(tmpFile, data, 0644); err != nil {
		return fmt.Errorf("failed to write state temp file: %w", err)
	}
	if err := os.Rename(tmpFile, stateFile); err != nil {
		_ = os.Remove(tmpFile)
		return fmt.Errorf("failed to rename state file: %w", err)
	}

	return nil
}

func (r *fileRepo) Load() (Session, bool, error) {
	stateFile, err := r.path()
	if err != nil {
		return Session{}, false, err
	}

	if _, err := os.Stat(stateFile); os.IsNotExist(err) {
		return Session{}, false, nil
	}

	data, err := os.ReadFile(stateFile)
	if err != nil {
		return Session{}, false, fmt.Errorf("failed to read state file: %w", err)
	}

	var s Session
	if err := json.Unmarshal(data, &s); err != nil {
		return Session{}, false, fmt.Errorf("failed to unmarshal state: %w", err)
	}

	return s, true, nil
}

func (r *fileRepo) Clear() error {
	stateFileMu.Lock()
	defer stateFileMu.Unlock()

	stateFile, err := r.path()
	if err != nil {
		return err
	}

	if err := os.Remove(stateFile); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove state file: %w", err)
	}

	return nil
}

// PreviousAlive는 세션 기록의 LastPid 프로세스 생존 여부를 확인한다.
// Linux에서는 /proc/{pid}/cmdline의 존재와 명령 일치(LastAgent 부분문자열)로
// 판정하며, 파일 없음/불일치는 종료로 판정해 PID 재사용 오판을 줄인다.
// 비-Linux 환경과 기록 없는 세션은 항상 종료로 판정한다.
func PreviousAlive(s Session) bool {
	if s.LastPid == 0 || s.LastAgent == "" {
		return false
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", s.LastPid))
	if err != nil {
		return false
	}
	cmdline := strings.ReplaceAll(string(data), "\x00", " ")
	return strings.Contains(cmdline, s.LastAgent)
}
