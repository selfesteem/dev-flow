package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/workflow"
)

// chdirTempSession은 임시 디렉터리로 cwd를 이동해 .dev-flow/state.json을 격리한다.
// 프로세스 전역 cwd를 변경하므로 t.Parallel 금지.
func chdirTempSession(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir %s: %v", dir, err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(oldWd); err != nil {
			t.Errorf("restore cwd to %s: %v", oldWd, err)
		}
	})

	return dir
}

// Save→Load 라운드트립: 모든 필드가 보존되어야 한다.
func TestSessionStateSaveLoadRoundTrip(t *testing.T) {
	chdirTempSession(t)

	saved := SessionState{
		Stage:       StageBuilder,
		Requirement: "요구사항 원문 텍스트",
		Filename:    "plans/AI_PLAN_20260101_abc1234_TEMP.json",
		RetryCount:  2,
		SessionID:   "sess_1760000000",
	}

	if err := SaveState(saved); err != nil {
		t.Fatalf("SaveState() error = %v", err)
	}

	loaded, exists, err := LoadState()
	if err != nil {
		t.Fatalf("LoadState() error = %v", err)
	}
	if !exists {
		t.Fatalf("LoadState() exists = false, want true (방금 저장함)")
	}

	if loaded.Stage != saved.Stage {
		t.Errorf("Stage = %q, want %q", loaded.Stage, saved.Stage)
	}
	if loaded.Requirement != saved.Requirement {
		t.Errorf("Requirement = %q, want %q", loaded.Requirement, saved.Requirement)
	}
	if loaded.Filename != saved.Filename {
		t.Errorf("Filename = %q, want %q", loaded.Filename, saved.Filename)
	}
	if loaded.RetryCount != saved.RetryCount {
		t.Errorf("RetryCount = %d, want %d", loaded.RetryCount, saved.RetryCount)
	}
	if loaded.SessionID != saved.SessionID {
		t.Errorf("SessionID = %q, want %q", loaded.SessionID, saved.SessionID)
	}
}

// 파일 없음: exists=false, 에러 없음.
func TestLoadStateNoFile(t *testing.T) {
	chdirTempSession(t)

	_, exists, err := LoadState()
	if err != nil {
		t.Fatalf("LoadState() error = %v (파일이 없으면 에러가 아니어야 함)", err)
	}
	if exists {
		t.Errorf("LoadState() exists = true, want false")
	}
}

// 손상된 JSON: 에러 반환.
func TestLoadStateCorruptedJSON(t *testing.T) {
	dir := chdirTempSession(t)

	if err := os.MkdirAll(filepath.Join(dir, DataDir), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, StateFile), []byte(`{"stage": "builder`), 0644); err != nil {
		t.Fatalf("write state file: %v", err)
	}

	_, _, err := LoadState()
	if err == nil {
		t.Fatalf("LoadState() 에러가 발생해야 함 (손상된 JSON)")
	}
}

// ClearState 멱등성: 파일 삭제 후 재호출해도 에러 없음.
func TestClearStateIdempotent(t *testing.T) {
	dir := chdirTempSession(t)

	// 1) 파일이 없는 상태에서 호출 → 에러 없음
	if err := ClearState(); err != nil {
		t.Fatalf("ClearState() (파일 없음) error = %v", err)
	}

	// 2) 파일 존재 → 삭제 성공
	if err := SaveState(SessionState{Stage: StageHITL, Requirement: "x"}); err != nil {
		t.Fatalf("SaveState() error = %v", err)
	}
	if err := ClearState(); err != nil {
		t.Fatalf("ClearState() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, StateFile)); !os.IsNotExist(err) {
		t.Errorf("상태 파일이 삭제되지 않음")
	}

	// 3) 삭제 후 재호출 → 여전히 에러 없음
	if err := ClearState(); err != nil {
		t.Fatalf("ClearState() (재호출) error = %v", err)
	}
}

// Save 시 updatedAt이 RFC3339 형식으로 기록/갱신되는지 확인.
func TestSaveStateUpdatesTimestamp(t *testing.T) {
	chdirTempSession(t)

	first := SessionState{Stage: StageArchitect, Requirement: "ts"}
	if err := SaveState(first); err != nil {
		t.Fatalf("SaveState(1st) error = %v", err)
	}
	loaded1, _, err := LoadState()
	if err != nil {
		t.Fatalf("LoadState(1st) error = %v", err)
	}

	if _, err := time.Parse(time.RFC3339, loaded1.UpdatedAt); err != nil {
		t.Fatalf("UpdatedAt %q이(가) RFC3339 형식이 아님: %v", loaded1.UpdatedAt, err)
	}

	// 최소 1.1초 후 재저장 → updatedAt 갱신 (RFC3339는 초 단위라 같은 초 저장 시 값이 같아짐)
	time.Sleep(1100 * time.Millisecond)
	second := loaded1
	second.RetryCount = 1
	if err := SaveState(second); err != nil {
		t.Fatalf("SaveState(2nd) error = %v", err)
	}
	loaded2, _, err := LoadState()
	if err != nil {
		t.Fatalf("LoadState(2nd) error = %v", err)
	}

	firstTime, err := time.Parse(time.RFC3339, loaded1.UpdatedAt)
	if err != nil {
		t.Fatalf("1st UpdatedAt 파싱 실패: %v", err)
	}
	secondTime, err := time.Parse(time.RFC3339, loaded2.UpdatedAt)
	if err != nil {
		t.Fatalf("2nd UpdatedAt %q이(가) RFC3339 형식이 아님: %v", loaded2.UpdatedAt, err)
	}
	if !secondTime.After(firstTime) {
		t.Errorf("UpdatedAt이 갱신되지 않음: 1st=%s, 2nd=%s", loaded1.UpdatedAt, loaded2.UpdatedAt)
	}
	if loaded2.RetryCount != 1 {
		t.Errorf("RetryCount = %d, want 1 (갱신된 값 저장)", loaded2.RetryCount)
	}
}

func TestSessionStateKnowledgeMapping(t *testing.T) {
	k := &workflow.KnowledgeState{Excluded: []string{"x"}, Disabled: true}
	got := fromSession(toSession(SessionState{Knowledge: k}))
	if got.Knowledge == nil || got.Knowledge.Excluded[0] != "x" || !got.Knowledge.Disabled {
		t.Fatalf("%+v", got.Knowledge)
	}
}

func TestSessionStateAttemptHistoryWrapper(t *testing.T) {
	h := []workflow.AttemptSummary{{Attempt: 1, Kind: workflow.AttemptKindVerify, Issues: []string{"x"}}}
	got := fromSession(toSession(SessionState{AttemptHistory: h}))
	if len(got.AttemptHistory) != 1 || got.AttemptHistory[0].Issues[0] != "x" || got.AttemptHistory[0].Kind != workflow.AttemptKindVerify {
		t.Fatalf("%+v", got.AttemptHistory)
	}
}
