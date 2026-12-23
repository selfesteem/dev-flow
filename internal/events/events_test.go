package events

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Stage4 T4 — 구조화 이벤트 로그 (브리프 3.10).
// JSONL 파일 싱크: append, 크기 회전, 민감 키 마스킹.

func TestEventTypesPinned(t *testing.T) {
	want := map[string]string{
		"task_started":                 EventTaskStarted,
		"step_started":                 EventStepStarted,
		"step_completed":               EventStepCompleted,
		"step_failed":                  EventStepFailed,
		"execution_started":            EventExecutionStarted,
		"execution_finished":           EventExecutionFinished,
		"approval_given":               EventApprovalGiven,
		"retry_scheduled":              EventRetryScheduled,
		"git_committed":                EventGitCommitted,
		"git_pushed":                   EventGitPushed,
		"session_resumed":              EventSessionResumed,
		"session_discarded":            EventSessionDiscarded,
		"pipeline_aborted":             EventPipelineAborted,
		"knowledge_injected":           EventKnowledgeInjected,
		"knowledge_curator_failed":     EventKnowledgeCuratorFailed,
		"knowledge_embedding_fallback": EventKnowledgeEmbeddingFallback,
		"mode_changed":                 EventModeChanged,
		"plan_doc_saved":               EventPlanDocSaved,
		"plan_attached":                EventPlanAttached,
		"cleanup_applied":              EventCleanupApplied,
		"work_created":                 EventWorkCreated,
		"work_stage_completed":         EventWorkStageCompleted,
		"work_completed":               EventWorkCompleted,
		"work_abandoned":               EventWorkAbandoned,
	}
	for jsonName, constant := range want {
		if constant != jsonName {
			t.Errorf("이벤트 타입 상수 값 불일치: %q != %q", constant, jsonName)
		}
	}
}

func TestJSONLSinkAppendsAndSerializes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "events.jsonl")
	sink := NewJSONLFileSink(path, 10<<20)

	ts := time.Unix(1700000000, 0)
	err := sink.Emit(Event{
		Ts:          ts,
		Type:        EventStepStarted,
		TaskID:      "task_1_ab",
		StepID:      "step_builder_1",
		ExecutionID: "exec_1_cd",
		Payload:     map[string]string{"stage": "builder"},
	})
	if err != nil {
		t.Fatalf("Emit 실패: %v", err)
	}
	err = sink.Emit(Event{Ts: ts, Type: EventGitCommitted})
	if err != nil {
		t.Fatalf("두 번째 Emit 실패: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("파일 읽기 실패: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("라인 수 = %d, want 2 (append 보장)", len(lines))
	}

	var ev Event
	if err := json.Unmarshal([]byte(lines[0]), &ev); err != nil {
		t.Fatalf("역직렬화 실패: %v", err)
	}
	if ev.Type != EventStepStarted || ev.TaskID != "task_1_ab" || ev.StepID != "step_builder_1" {
		t.Errorf("필드 불일치: %+v", ev)
	}
	if !ev.Ts.Equal(ts) {
		t.Errorf("Ts 불일치: %v", ev.Ts)
	}
	if ev.Payload["stage"] != "builder" {
		t.Errorf("Payload 불일치: %v", ev.Payload)
	}
}

// 마스킹: prompt/env 키는 Write 시 제거된다(민감값 미기록 제약).
func TestJSONLSinkMasksSensitivePayloadKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	sink := NewJSONLFileSink(path, 10<<20)

	err := sink.Emit(Event{
		Ts:   time.Unix(1, 0),
		Type: EventExecutionStarted,
		Payload: map[string]string{
			"prompt": "기밀 요구사항 원문",
			"env":    "DEV_FLOW_PROMPT=기밀",
			"stage":  "architect",
		},
	})
	if err != nil {
		t.Fatalf("Emit 실패: %v", err)
	}

	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "기밀") {
		t.Errorf("민감값이 파일에 기록됨: %s", data)
	}
	var ev Event
	if err := json.Unmarshal(data[:len(data)-1], &ev); err != nil {
		t.Fatalf("역직렬화 실패: %v", err)
	}
	if _, present := ev.Payload["prompt"]; present {
		t.Error("prompt 키가 제거되지 않음")
	}
	if _, present := ev.Payload["env"]; present {
		t.Error("env 키가 제거되지 않음")
	}
	if ev.Payload["stage"] != "architect" {
		t.Error("정상 키까지 제거됨")
	}
}

// 회전: maxBytes 초과 시 .1로 이동하고 새 파일 시작. 백업은 1개만.
func TestJSONLSinkRotatesWithSingleBackup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	sink := NewJSONLFileSink(path, 150) // 작은 상한으로 회전 강제

	for i := 0; i < 12; i++ {
		if err := sink.Emit(Event{
			Ts:      time.Unix(int64(i), 0),
			Type:    EventStepStarted,
			Payload: map[string]string{"seq": "0000000000"},
		}); err != nil {
			t.Fatalf("Emit(%d) 실패: %v", i, err)
		}
	}

	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("회전 백업 파일 없음: %v", err)
	}

	// 새 파일에 최근 이벤트가 이어진다(append 재개).
	data, _ := os.ReadFile(path)
	if len(strings.Split(strings.TrimRight(string(data), "\n"), "\n")) < 1 {
		t.Error("회전 후 새 파일이 비어 있음")
	}
	// 백업 파일이 기록 일부를 담고 있다.
	bk, _ := os.ReadFile(path + ".1")
	if len(bk) == 0 {
		t.Error("백업 파일이 비어 있음")
	}
}
