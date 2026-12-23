// Package events handles the structured event log of the dev-flow pipeline
// (Stage4). It is fully separate from the on-screen log (LogPanel) and writes
// to a JSONL file for auditing and debugging.
// Constraint: sensitive values such as raw prompts and environment variable
// values are stripped at Write time.
package events

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Event는 파이프라인 전환점의 구조화 기록이다.
type Event struct {
	Ts          time.Time         `json:"ts"`
	Type        string            `json:"type"`
	TaskID      string            `json:"taskId,omitempty"`
	StepID      string            `json:"stepId,omitempty"`
	ExecutionID string            `json:"executionId,omitempty"`
	Payload     map[string]string `json:"payload,omitempty"`
}

// 이벤트 타입 상수 — 값 고정 테스트가 있다.
const (
	EventTaskStarted            = "task_started"
	EventStepStarted            = "step_started"
	EventStepCompleted          = "step_completed"
	EventStepFailed             = "step_failed"
	EventExecutionStarted       = "execution_started"
	EventExecutionFinished      = "execution_finished"
	EventApprovalGiven          = "approval_given"
	EventRetryScheduled         = "retry_scheduled"
	EventGitCommitted           = "git_committed"
	EventGitPushed              = "git_pushed"
	EventSessionResumed         = "session_resumed"
	EventSessionDiscarded       = "session_discarded"
	EventPipelineAborted        = "pipeline_aborted"
	EventKnowledgeInjected      = "knowledge_injected"
	EventKnowledgeCuratorFailed = "knowledge_curator_failed"
	// EventKnowledgeEmbeddingFallback: 임베딩 실패로 이번 작업 동안 키워드 검색으로 대체(작업당 1회).
	EventKnowledgeEmbeddingFallback = "knowledge_embedding_fallback"
	// PLAN 모드: 모드 전환, 마크다운 기획서 저장, 기획서 첨부.
	EventModeChanged  = "mode_changed"
	EventPlanDocSaved = "plan_doc_saved"
	EventPlanAttached = "plan_attached"
	// P1-2 체크포인트: 생성·롤백 실행.
	EventCheckpointCreated    = "checkpoint_created"
	EventCheckpointRolledBack = "checkpoint_rolled_back"
	// P2-1 로컬 사전 검증: 시작·통과·실패.
	EventPreVerifyStarted = "preverify_started"
	EventPreVerifyPassed  = "preverify_passed"
	EventPreVerifyFailed  = "preverify_failed"
	// P2-2 무응답(Stall) 감지·단계 제한시간 초과.
	EventStallDetected = "stall_detected"
	EventStageTimeout  = "stage_timeout"
	// 역할별 CLI 선택(/agents·alt+a) 저장 완료.
	EventAgentCLIChanged = "agent_cli_changed"
	// 에이전트 대체(fallbacks) 전환 — 사용량 한도·서버 혼잡·대체 항목 실행 불가 시.
	EventAgentFallback = "agent_fallback"
	// 업무 폴더(문서 29): 생성·단계 완료·업무 완료·사용자 종료.
	EventWorkCreated        = "work_created"
	EventWorkStageCompleted = "work_stage_completed"
	EventWorkCompleted      = "work_completed"
	EventWorkAbandoned      = "work_abandoned"
	// T4: 시작 시 백그라운드 버전 확인 결과.
	EventUpdateCheck = "update_check"
	// T3/T4: 런타임 산출물 정리 적용 결과(트리거: manual|startup).
	EventCleanupApplied = "cleanup_applied"
)

// Sink는 이벤트 수신처 계약이다.
type Sink interface {
	Emit(Event) error
}

// sensitivePayloadKeys는 Payload 기록 금지 키 블랙리스트다(기획서 제약:
// 프롬프트 원문/환경변수 값 미기록). 해당 키는 값과 함께 제거된다.
var sensitivePayloadKeys = map[string]bool{
	"prompt": true,
	"env":    true,
}

// jsonlFileSink는 JSONL 파일 싱크다. append 전용, maxBytes 초과 시
// {path}.1로 1회 회전(백업 1개만 유지 — 이전 백업은 덮어쓴다).
type jsonlFileSink struct {
	path     string
	maxBytes int64
	mu       sync.Mutex
}

// NewJSONLFileSink는 path의 JSONL 파일 싱크를 만든다. 부모 디렉터리는
// 없으면 생성한다.
func NewJSONLFileSink(path string, maxBytes int64) Sink {
	return &jsonlFileSink{path: path, maxBytes: maxBytes}
}

func (s *jsonlFileSink) Emit(ev Event) error {
	// 민감 키 제거 — 직렬화 전에 Payload를 정화한다(Write 시점 적용).
	if len(ev.Payload) > 0 {
		clean := make(map[string]string, len(ev.Payload))
		for k, v := range ev.Payload {
			if sensitivePayloadKeys[k] {
				continue
			}
			clean[k] = v
		}
		ev.Payload = clean
	}

	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}

	// 회전: 새 라인을 더했을 때 상한 초과면 현재 파일을 .1로 이동.
	if s.maxBytes > 0 {
		if fi, err := os.Stat(s.path); err == nil && fi.Size()+int64(len(line)) > s.maxBytes {
			if err := os.Rename(s.path, s.path+".1"); err != nil {
				return err
			}
		}
	}

	f, err := os.OpenFile(s.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(line)
	return err
}
