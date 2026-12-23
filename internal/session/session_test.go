package session_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/session"
)

// Repository 저장/로드/삭제 라운드트립.
func TestRepositoryRoundTrip(t *testing.T) {
	repo := session.NewJSONFileRepository(t.TempDir())

	if _, found, err := repo.Load(); found || err != nil {
		t.Fatalf("빈 저장소 Load: found=%v err=%v, want found=false", found, err)
	}

	want := session.Session{
		Stage:       "architect",
		Requirement: "요구사항",
		Filename:    "plans/X.json",
		RetryCount:  2,
		SessionID:   "sess_1",
		LastPid:     1234,
		LastAgent:   "claude",
	}
	if err := repo.Save(want); err != nil {
		t.Fatalf("Save 실패: %v", err)
	}

	got, found, err := repo.Load()
	if !found || err != nil {
		t.Fatalf("Load: found=%v err=%v, want found=true", found, err)
	}
	// updatedAt은 저장 시점에 기록된다(기존 동작 유지).
	if got.UpdatedAt == "" {
		t.Error("UpdatedAt이 기록되지 않음")
	}
	got.UpdatedAt = "" // 시간 필드는 위에서 별도 검증 — 나머지 필드 비교
	if got.Stage != want.Stage || got.Requirement != want.Requirement ||
		got.Filename != want.Filename || got.RetryCount != want.RetryCount ||
		got.SessionID != want.SessionID || got.LastPid != want.LastPid ||
		got.LastAgent != want.LastAgent ||
		len(got.Tasks) != 0 || len(got.Steps) != 0 || len(got.Executions) != 0 {
		t.Errorf("라운드트립 불일치:\n got %+v\nwant %+v", got, want)
	}

	if err := repo.Clear(); err != nil {
		t.Fatalf("Clear 실패: %v", err)
	}
	if _, found, _ := repo.Load(); found {
		t.Error("Clear 후 파일이 남음")
	}
	// 두 번 지워도 오류 없음(기존 ClearState 동작 유지).
	if err := repo.Clear(); err != nil {
		t.Errorf("멱등 Clear 실패: %v", err)
	}
}

// 스키마 호환: config.SessionState가 기록한 JSON 파일을 session.Repository가
// 그대로 읽어야 한다(세션 파일 형식 불변 제약).
func TestSessionSchemaCompatibleWithConfig(t *testing.T) {
	dir := t.TempDir()
	cfgState := config.SessionState{
		Stage:       config.StageVerifier,
		Requirement: "R",
		Filename:    "F",
		RetryCount:  1,
		SessionID:   "s",
		LastPid:     42,
		LastAgent:   "claude",
	}
	data, err := json.Marshal(cfgState)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".dev-flow"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, session.StateFileName), data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	got, found, err := session.NewJSONFileRepository(dir).Load()
	if !found || err != nil {
		t.Fatalf("Load: found=%v err=%v", found, err)
	}
	if got.Stage != "verifier" || got.Requirement != "R" || got.Filename != "F" ||
		got.RetryCount != 1 || got.SessionID != "s" || got.LastPid != 42 || got.LastAgent != "claude" {
		t.Errorf("스키마 호환 실패: %+v", got)
	}
}

// 역방향: session.Session이 기록한 파일도 config.SessionState로 읽힌다.
func TestConfigReadsSessionWrittenFile(t *testing.T) {
	dir := t.TempDir()
	repo := session.NewJSONFileRepository(dir)
	if err := repo.Save(session.Session{Stage: "hitl", Requirement: "R", Filename: "F", LastPid: 7, LastAgent: "opencode"}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, session.StateFileName))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var cfgState config.SessionState
	if err := json.Unmarshal(data, &cfgState); err != nil {
		t.Fatalf("config.SessionState 역직렬화 실패(스키마 불일치): %v", err)
	}
	if cfgState.Stage != config.StageHITL || cfgState.LastPid != 7 || cfgState.LastAgent != "opencode" {
		t.Errorf("필드 불일치: %+v", cfgState)
	}
}

// PreviousAlive: /proc/{pid}/cmdline 존재·명령 일치로 생존 판정(Linux 전용).
// mainmodel previousRunAlive에서 이동(Stage3) — 판정 로직 동일.
func TestPreviousAlive(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("/proc 기반 검증은 Linux 전용")
	}

	if !session.PreviousAlive(session.Session{LastPid: os.Getpid(), LastAgent: filepath.Base(os.Args[0])}) {
		t.Error("자기 자신 프로세스(cmdline 일치)를 생존으로 판정해야 함")
	}
	if session.PreviousAlive(session.Session{LastPid: os.Getpid(), LastAgent: "no-such-command-xyz"}) {
		t.Error("명령 불일치(PID 재사용) 시 종료로 판정해야 함")
	}
	if session.PreviousAlive(session.Session{}) {
		t.Error("PID 기록이 없는 세션을 생존으로 판정하면 안 됨")
	}
	if session.PreviousAlive(session.Session{LastPid: 4000000, LastAgent: "claude"}) {
		t.Error("존재하지 않는 PID를 생존으로 판정하면 안 됨")
	}
}

// 빈 dir 저장소는 생성 시점 cwd에 고정된다 — 이후 cwd가 바뀌어도(비동기 저장이
// 테스트 Chdir 복원 뒤 실행되는 경우 등) 원래 위치에 저장·조회한다.
func TestNewJSONFileRepositoryPinsCwdAtConstruction(t *testing.T) {
	dirA, dirB := t.TempDir(), t.TempDir()
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWd) })

	if err := os.Chdir(dirA); err != nil {
		t.Fatal(err)
	}
	repo := session.NewJSONFileRepository("")
	if err := os.Chdir(dirB); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(session.Session{Stage: "hitl", Requirement: "R"}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dirA, session.StateFileName)); err != nil {
		t.Errorf("생성 시점 cwd(dirA)에 저장되지 않음: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dirB, ".dev-flow")); !os.IsNotExist(err) {
		t.Error("현재 cwd(dirB)에 .dev-flow가 생성됨")
	}
	got, found, err := repo.Load()
	if err != nil || !found || got.Requirement != "R" {
		t.Errorf("Load: found=%v err=%v got=%+v", found, err, got)
	}
}
