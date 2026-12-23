package session_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/session"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// Stage4 T2 — 세션 저장 v2: 기존 필드 유지 + Task/Step/Execution 이력 확장.
// 신규 필드는 전부 omitempty — v1 파일과의 상호 호환 제약.

func TestSessionV2RoundTripWithHistory(t *testing.T) {
	repo := session.NewJSONFileRepository(t.TempDir())

	want := session.Session{
		Stage:       "builder",
		Requirement: "요구사항",
		Filename:    "plans/X.json",
		RetryCount:  1,
		SessionID:   "sess_1",
		LastPid:     99,
		LastAgent:   "opencode",
		Tasks: []workflow.Task{
			{ID: "task_1700000000_ab3f", Requirement: "요구사항", Status: workflow.TaskActive},
		},
		Steps: []workflow.Step{
			{ID: "step_architect_1", TaskID: "task_1700000000_ab3f", Kind: workflow.StepArchitect, Status: workflow.StepPassed, Attempts: 1, Approved: true},
			{ID: "step_builder_1", TaskID: "task_1700000000_ab3f", Kind: workflow.StepBuilder, Status: workflow.StepRunning, Attempts: 2},
		},
		Executions: []workflow.Execution{
			{ID: "exec_1700000000_9xz1", StepID: "step_builder_1", TaskID: "task_1700000000_ab3f", Agent: "opencode", LogFile: "logs/executions/exec_1700000000_9xz1.log"},
		},
	}
	if err := repo.Save(want); err != nil {
		t.Fatalf("Save 실패: %v", err)
	}

	got, found, err := repo.Load()
	if !found || err != nil {
		t.Fatalf("Load: found=%v err=%v", found, err)
	}
	if len(got.Tasks) != 1 || got.Tasks[0].ID != "task_1700000000_ab3f" || got.Tasks[0].Status != workflow.TaskActive {
		t.Errorf("Tasks 라운드트립 실패: %+v", got.Tasks)
	}
	if len(got.Steps) != 2 || got.Steps[0].Kind != workflow.StepArchitect || !got.Steps[0].Approved ||
		got.Steps[1].Attempts != 2 {
		t.Errorf("Steps 라운드트립 실패: %+v", got.Steps)
	}
	if len(got.Executions) != 1 || got.Executions[0].ID != "exec_1700000000_9xz1" ||
		got.Executions[0].LogFile != "logs/executions/exec_1700000000_9xz1.log" {
		t.Errorf("Executions 라운드트립 실패: %+v", got.Executions)
	}
}

// v1 파일(신규 필드 부재)은 빈 이력으로 정상 로드된다(하위 호환 제약).
func TestV1FileLoadsAsV2WithEmptyHistory(t *testing.T) {
	dir := t.TempDir()
	v1JSON := `{"stage":"architect","requirement":"R","filename":"F","retryCount":1,"sessionId":"s","updatedAt":"2026-01-01T00:00:00Z"}`
	if err := os.MkdirAll(filepath.Join(dir, ".dev-flow"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, session.StateFileName), []byte(v1JSON), 0o644); err != nil {
		t.Fatalf("v1 파일 작성 실패: %v", err)
	}

	got, found, err := session.NewJSONFileRepository(dir).Load()
	if !found || err != nil {
		t.Fatalf("v1 로드 실패: found=%v err=%v", found, err)
	}
	if got.Stage != "architect" || got.RetryCount != 1 {
		t.Errorf("v1 필드 손상: %+v", got)
	}
	if len(got.Tasks) != 0 || len(got.Steps) != 0 || len(got.Executions) != 0 {
		t.Errorf("빈 이력이어야 함: %+v", got)
	}
}

// 빈 이력 재저장 시 v2 키가 JSON에 나타나지 않는다(omitempty — v1 형태 유지).
func TestEmptyHistoryStaysV1CompatibleOnDisk(t *testing.T) {
	dir := t.TempDir()
	repo := session.NewJSONFileRepository(dir)

	if err := repo.Save(session.Session{Stage: "hitl", Requirement: "R", Filename: "F"}); err != nil {
		t.Fatalf("Save 실패: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, session.StateFileName))
	if err != nil {
		t.Fatalf("읽기 실패: %v", err)
	}
	for _, key := range []string{"tasks", "steps", "executions"} {
		if strings.Contains(string(data), `"`+key+`"`) {
			t.Errorf("빈 이력인데 %q 키가 기록됨: %s", key, data)
		}
	}
}

// 이력이 있으면 v2 키가 기록된다(첫 저장 시 v1→v2 자동 전환).
func TestHistoryRecordedOnSave(t *testing.T) {
	dir := t.TempDir()
	repo := session.NewJSONFileRepository(dir)

	if err := repo.Save(session.Session{
		Stage: "builder",
		Tasks: []workflow.Task{{ID: "task_1", Status: workflow.TaskActive}},
	}); err != nil {
		t.Fatalf("Save 실패: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, session.StateFileName))
	if !strings.Contains(string(data), `"tasks"`) {
		t.Errorf("이력이 기록되지 않음: %s", data)
	}
}

// 구조체 태그 고정: 신규 필드는 전부 omitempty다(제약 회귀 방지).
func TestV2FieldsHaveOmitEmptyTags(t *testing.T) {
	data, err := json.Marshal(session.Session{})
	if err != nil {
		t.Fatalf("marshal 실패: %v", err)
	}
	for _, key := range []string{"tasks", "steps", "executions"} {
		if strings.Contains(string(data), key) {
			t.Errorf("omitempty 누락 의심(%q): %s", key, data)
		}
	}
}

func TestSessionModeFieldsOmitEmpty(t *testing.T) {
	data, err := json.Marshal(session.Session{Stage: "hitl"})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"mode"`, `"attachedPlan"`} {
		if strings.Contains(string(data), key) {
			t.Errorf("빈 값인데 %s 키가 직렬화됨: %s", key, data)
		}
	}

	repo := session.NewJSONFileRepository(t.TempDir())
	want := session.Session{
		Stage:        "hitl",
		Mode:         "plan",
		AttachedPlan: &workflow.AttachedPlan{Path: "a.json", Content: "{}"},
	}
	if err := repo.Save(want); err != nil {
		t.Fatal(err)
	}
	got, found, err := repo.Load()
	if err != nil || !found {
		t.Fatalf("Load: found=%v err=%v", found, err)
	}
	if got.Mode != "plan" || got.AttachedPlan == nil || *got.AttachedPlan != *want.AttachedPlan {
		t.Errorf("왕복 불일치: %+v", got)
	}

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".dev-flow"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, session.StateFileName), []byte(`{"stage":"hitl","requirement":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	old, found, err := session.NewJSONFileRepository(dir).Load()
	if err != nil || !found {
		t.Fatalf("v1 Load: found=%v err=%v", found, err)
	}
	if old.Mode != "" || old.AttachedPlan != nil {
		t.Errorf("v1 파일: Mode=%q AttachedPlan=%v", old.Mode, old.AttachedPlan)
	}
}

// 재시도 이력 요약(attemptHistory)은 세션에 왕복되어 복구·[다시 시도] 후에도 유지된다.
func TestSessionAttemptHistoryRoundTrip(t *testing.T) {
	repo := session.NewJSONFileRepository(t.TempDir())
	want := []workflow.AttemptSummary{
		{Attempt: 1, Kind: workflow.AttemptKindVerify, Issues: []string{"이슈1", "이슈2"}},
		{Attempt: 2, Kind: workflow.AttemptKindCrash, Issues: []string{"boom"}},
	}
	if err := repo.Save(session.Session{Stage: "builder", AttemptHistory: want}); err != nil {
		t.Fatalf("Save 실패: %v", err)
	}
	got, found, err := repo.Load()
	if !found || err != nil {
		t.Fatalf("Load: found=%v err=%v", found, err)
	}
	if !reflect.DeepEqual(got.AttemptHistory, want) {
		t.Fatalf("AttemptHistory = %+v, want %+v", got.AttemptHistory, want)
	}
}

func TestSessionAttemptHistoryOmittedWhenEmpty(t *testing.T) {
	b, err := json.Marshal(session.Session{Stage: "builder"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "attemptHistory") {
		t.Fatalf("빈 이력은 생략되어야 함: %s", b)
	}
}

// 에이전트 대체 위치(agentFallback)는 왕복 보존되고, 비어 있으면 키가 생략된다.
func TestSessionAgentFallbackRoundTrip(t *testing.T) {
	repo := session.NewJSONFileRepository(t.TempDir())
	want := map[string]int{"verifier": 2}
	if err := repo.Save(session.Session{Stage: "verifier", AgentFallback: want}); err != nil {
		t.Fatalf("Save 실패: %v", err)
	}
	got, found, err := repo.Load()
	if !found || err != nil {
		t.Fatalf("Load: found=%v err=%v", found, err)
	}
	if !reflect.DeepEqual(got.AgentFallback, want) {
		t.Fatalf("AgentFallback = %v, want %v", got.AgentFallback, want)
	}
	b, err := json.Marshal(session.Session{Stage: "builder"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "agentFallback") {
		t.Errorf("빈 agentFallback이 직렬화됨: %s", b)
	}
}
