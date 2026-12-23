package config

import (
	"os"
	"strings"
	"testing"
)

// isolateConfigEnv는 전역 설정 경로를 임시 디렉터리로 격리한다.
func isolateConfigEnv(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("DEV_FLOW_CONFIG_HOME", "")
}

// 레거시 루트 파일(.dev-flow-state.json, .dev-flow-rag.json)은 .dev-flow/ 아래로 이동한다.
func TestMigrateLegacyFilesMovesRootFiles(t *testing.T) {
	chdirTempSession(t)
	if err := os.WriteFile(legacyStateFile, []byte(`{"stage":"hitl"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyRAGFile, []byte(`{}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyLocalConfigFile, []byte(`{"maxRetries": 7}`), 0644); err != nil {
		t.Fatal(err)
	}

	notices, err := MigrateLegacyFiles()
	if err != nil {
		t.Fatalf("MigrateLegacyFiles: %v", err)
	}
	if len(notices) != 3 {
		t.Errorf("이동 안내 3건 기대: %v", notices)
	}

	for _, p := range []string{legacyStateFile, legacyRAGFile, legacyLocalConfigFile} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("레거시 파일 %s 이 남아 있음", p)
		}
	}
	s, found, err := LoadState()
	if err != nil || !found || s.Stage != StageHITL {
		t.Errorf("이동된 세션 로드 실패: found=%v err=%v state=%+v", found, err, s)
	}
	if _, err := os.Stat(RAGFile); err != nil {
		t.Errorf("RAG 파일 이동 실패: %v", err)
	}
	// 이동된 로컬 설정이 LoadConfig에 반영된다.
	isolateConfigEnv(t)
	cfg, err := LoadConfig()
	if err != nil || cfg.MaxRetries != 7 {
		t.Errorf("이동된 로컬 설정 미반영: maxRetries=%d err=%v", cfg.MaxRetries, err)
	}
	if !LocalConfigExists() {
		t.Error("LocalConfigExists = false, want true")
	}
}

// 새 경로에 파일이 이미 있으면 덮어쓰지 않고 레거시 파일도 그대로 둔다.
func TestMigrateLegacyFilesKeepsExistingTarget(t *testing.T) {
	chdirTempSession(t)
	if err := os.MkdirAll(DataDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(StateFile, []byte(`{"stage":"builder"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyStateFile, []byte(`{"stage":"hitl"}`), 0644); err != nil {
		t.Fatal(err)
	}

	notices, err := MigrateLegacyFiles()
	if err != nil {
		t.Fatalf("MigrateLegacyFiles: %v", err)
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "무시") {
		t.Errorf("무시 안내 1건 기대: %v", notices)
	}

	data, _ := os.ReadFile(StateFile)
	if string(data) != `{"stage":"builder"}` {
		t.Errorf("기존 세션이 덮어써짐: %s", data)
	}
	if _, err := os.Stat(legacyStateFile); err != nil {
		t.Errorf("레거시 파일이 사라짐: %v", err)
	}
}

// 레거시 파일이 없으면 아무것도 만들지 않는다.
func TestMigrateLegacyFilesNoop(t *testing.T) {
	chdirTempSession(t)
	notices, err := MigrateLegacyFiles()
	if err != nil || len(notices) != 0 {
		t.Fatalf("MigrateLegacyFiles: notices=%v err=%v", notices, err)
	}
	if _, err := os.Stat(DataDir); !os.IsNotExist(err) {
		t.Errorf("레거시 파일이 없는데 %s 가 생성됨", DataDir)
	}
}

// 모든 런타임 경로는 .dev-flow/ 아래에 있다.
func TestRuntimePathsUnderDataDir(t *testing.T) {
	for _, p := range []string{PlansDir, LogsDir, SessionsDir, StateFile, RAGFile, LocalConfigFile} {
		if len(p) <= len(DataDir)+1 || p[:len(DataDir)+1] != DataDir+"/" {
			t.Errorf("%q 가 %s/ 아래가 아님", p, DataDir)
		}
	}
}

// 사용자가 직접 고친 새 설정은 레거시 설정으로 덮어쓰지 않는다.
func TestMigrateLegacyFilesKeepsExistingLocalConfig(t *testing.T) {
	chdirTempSession(t)
	isolateConfigEnv(t)
	writeFileT(t, LocalConfigFile, `{"maxRetries": 2}`)
	writeFileT(t, legacyLocalConfigFile, `{"maxRetries": 7}`)

	if _, err := MigrateLegacyFiles(); err != nil {
		t.Fatalf("MigrateLegacyFiles: %v", err)
	}
	cfg, err := LoadConfig()
	if err != nil || cfg.MaxRetries != 2 {
		t.Errorf("maxRetries=%d err=%v, want 2 (새 설정 유지)", cfg.MaxRetries, err)
	}
	if _, err := os.Stat(legacyLocalConfigFile); err != nil {
		t.Errorf("레거시 설정이 사라짐: %v", err)
	}
}

// 이동 대상 디렉터리를 만들 수 없으면 에러를 돌려주고 레거시 파일을 보존한다.
func TestMigrateLegacyFilesReportsMkdirError(t *testing.T) {
	chdirTempSession(t)
	writeFileT(t, DataDir, "not a dir") // .dev-flow가 일반 파일
	writeFileT(t, legacyStateFile, `{}`)

	if _, err := MigrateLegacyFiles(); err == nil {
		t.Fatal("에러 기대")
	}
	if _, err := os.Stat(legacyStateFile); err != nil {
		t.Errorf("레거시 파일이 사라짐: %v", err)
	}
}

// 첫 실행(위자드)에서 .dev-flow/가 없어도 로컬 설정을 저장한다.
func TestWriteLocalConfigCreatesDataDir(t *testing.T) {
	chdirTempSession(t)
	isolateConfigEnv(t)
	cfg := DefaultConfig()
	cfg.MaxRetries = 4

	if err := WriteLocalConfig(cfg); err != nil {
		t.Fatalf("WriteLocalConfig: %v", err)
	}
	got, err := LoadConfig()
	if err != nil || got.MaxRetries != 4 {
		t.Errorf("재로드 maxRetries=%d err=%v, want 4", got.MaxRetries, err)
	}
	if _, err := os.Stat(legacyLocalConfigFile); !os.IsNotExist(err) {
		t.Error("루트에 레거시 설정 파일이 생성됨")
	}
}

func TestInitLocalConfigCreatesDataDir(t *testing.T) {
	chdirTempSession(t)
	if err := InitLocalConfig(); err != nil {
		t.Fatalf("InitLocalConfig: %v", err)
	}
	if !LocalConfigExists() {
		t.Error("LocalConfigExists = false")
	}
	if err := InitLocalConfig(); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("두 번째 호출 err = %v, want already exists", err)
	}
}

// 읽을 수 없는 로컬 설정은 기본값으로 조용히 대체하지 않고 에러를 낸다.
func TestLoadConfigUnreadableLocalConfigErrors(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root는 권한 검사를 우회한다")
	}
	chdirTempSession(t)
	isolateConfigEnv(t)
	writeFileT(t, LocalConfigFile, `{"gitAutoCommit": false}`)
	if err := os.Chmod(LocalConfigFile, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(LocalConfigFile, 0644) })

	if _, err := LoadConfig(); err == nil {
		t.Error("읽기 실패인데 에러 없음 — 사용자 설정이 기본값으로 대체됨")
	}
}
