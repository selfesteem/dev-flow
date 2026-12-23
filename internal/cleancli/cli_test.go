package cleancli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/session"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// T3 — `dev-flow clean`: 미리보기 기본, --yes 삭제, 플래그·검증, 이벤트 기록.

func chdirTemp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(oldWd); err != nil {
			t.Errorf("restore cwd: %v", err)
		}
	})
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg-config")) // 글로벌 설정 격리
	return dir
}

func execDir(root string) string {
	return filepath.Join(root, config.DataDir, "logs", "executions")
}

func plansDir(root string) string {
	return filepath.Join(root, config.DataDir, "plans")
}

func writeLog(t *testing.T, path string, size int, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o644); err != nil {
		t.Fatal(err)
	}
	mt := time.Now().Add(-age)
	if err := os.Chtimes(path, mt, mt); err != nil {
		t.Fatal(err)
	}
}

func baseCfg() config.Config {
	return config.DefaultConfig() // 기본 retention(실행 로그 30일·200개·200MB·keep 20, TEMP 14일, 에러 로그 5MB)
}

func runClean(t *testing.T, cfg config.Config, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut strings.Builder
	code := Run(args, &out, &errOut, cfg)
	return code, out.String(), errOut.String()
}

func fileExists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	return err == nil
}

// 인자 없이 실행하면 미리보기만 한다(파일을 지우지 않는다).
func TestCleanPreviewDoesNotDelete(t *testing.T) {
	root := chdirTemp(t)
	writeLog(t, filepath.Join(execDir(root), "exec_old.log"), 100, 40*24*time.Hour)
	writeLog(t, filepath.Join(execDir(root), "exec_old.log.display"), 60, 40*24*time.Hour)
	writeLog(t, filepath.Join(execDir(root), "exec_fresh.log"), 100, 1*24*time.Hour)
	writeLog(t, filepath.Join(plansDir(root), "AI_PLAN_x_TEMP.json"), 10, 40*24*time.Hour)

	cfg := baseCfg()
	cfg.Retention.Executions.KeepRecent = 1
	code, out, _ := runClean(t, cfg)
	if code != 0 {
		t.Fatalf("종료 코드 = %d, want 0", code)
	}
	for _, want := range []string{
		"exec_old.log", "exec_old.log.display", "AI_PLAN_x_TEMP.json",
		"미리보기", "160 B",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("출력에 %q 없음:\n%s", want, out)
		}
	}
	if strings.Contains(out, "exec_fresh.log") {
		// exec_fresh는 KeepRecent로 보호되므로 목록에 나오면 안 된다.
		t.Fatalf("보호된 최신 로그가 미리보기에 포함됨:\n%s", out)
	}
	// 어떤 파일도 지워지지 않는다.
	for _, p := range []string{
		filepath.Join(execDir(root), "exec_old.log"),
		filepath.Join(execDir(root), "exec_old.log.display"),
		filepath.Join(execDir(root), "exec_fresh.log"),
		filepath.Join(plansDir(root), "AI_PLAN_x_TEMP.json"),
	} {
		if !fileExists(t, p) {
			t.Fatalf("미리보기 실행에 파일이 지워짐: %s", p)
		}
	}
}

// --yes는 미리보기에 나온 항목만 지운다.
func TestCleanYesDeletesPreviewedItems(t *testing.T) {
	root := chdirTemp(t)
	writeLog(t, filepath.Join(execDir(root), "exec_old.log"), 100, 40*24*time.Hour)
	writeLog(t, filepath.Join(execDir(root), "exec_fresh.log"), 100, 1*24*time.Hour)
	writeLog(t, filepath.Join(plansDir(root), "AI_PLAN_20260101_x_TEMP.json"), 10, 40*24*time.Hour)
	writeLog(t, filepath.Join(plansDir(root), "AI_PLAN_20260101_done.json"), 10, 400*24*time.Hour)

	cfg := baseCfg()
	cfg.Retention.Executions.KeepRecent = 1
	code, out, _ := runClean(t, cfg, "--yes")
	if code != 0 {
		t.Fatalf("종료 코드 = %d, want 0\n%s", code, out)
	}
	if fileExists(t, filepath.Join(execDir(root), "exec_old.log")) {
		t.Fatal("exec_old.log가 지워지지 않음")
	}
	if !fileExists(t, filepath.Join(execDir(root), "exec_fresh.log")) {
		t.Fatal("보호된 최신 로그가 지워짐")
	}
	if fileExists(t, filepath.Join(plansDir(root), "AI_PLAN_20260101_x_TEMP.json")) {
		t.Fatal("오래된 TEMP가 지워지지 않음")
	}
	if !fileExists(t, filepath.Join(plansDir(root), "AI_PLAN_20260101_done.json")) {
		t.Fatal("완료 기획서가 지워짐")
	}

	// cleanup_applied 이벤트(개수·바이트·트리거=manual)가 events.jsonl에 남는다.
	evPath := filepath.Join(root, config.DataDir, "logs", "events.jsonl")
	data, err := os.ReadFile(evPath)
	if err != nil {
		t.Fatalf("events.jsonl 없음: %v", err)
	}
	var found bool
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var ev struct {
			Type    string            `json:"type"`
			Payload map[string]string `json:"payload"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("events.jsonl 파싱: %v", err)
		}
		if ev.Type == "cleanup_applied" {
			found = true
			if ev.Payload["files"] != "2" {
				t.Fatalf("files = %q, want 2", ev.Payload["files"])
			}
			if ev.Payload["bytes"] != "110" {
				t.Fatalf("bytes = %q, want 110", ev.Payload["bytes"])
			}
			if ev.Payload["trigger"] != "manual" {
				t.Fatalf("trigger = %q, want manual", ev.Payload["trigger"])
			}
		}
	}
	if !found {
		t.Fatal("cleanup_applied 이벤트가 기록되지 않음")
	}
}

// 정리할 것이 없으면 0으로 끝난다(이벤트도 남기지 않는다).
func TestCleanNothingToDo(t *testing.T) {
	root := chdirTemp(t)
	code, out, _ := runClean(t, baseCfg())
	if code != 0 {
		t.Fatalf("종료 코드 = %d, want 0", code)
	}
	if !strings.Contains(out, "정리할 항목이 없습니다") {
		t.Fatalf("출력: %s", out)
	}
	if fileExists(t, filepath.Join(root, config.DataDir, "logs", "events.jsonl")) {
		t.Fatal("빈 정리에 이벤트가 남음")
	}
}

// 잘못된 플래그나 --older-than 형식이면 종료 코드 2다.
func TestCleanUsageErrors(t *testing.T) {
	chdirTemp(t)
	cfg := baseCfg()
	for _, args := range [][]string{
		{"--bogus"},
		{"--older-than", "7x"},
		{"--older-than", "abc"},
		{"--older-than", "-3d"},
		{"extra-arg"},
	} {
		code, _, errOut := runClean(t, cfg, args...)
		if code != 2 {
			t.Fatalf("args=%v 종료 코드 = %d, want 2 (stderr: %s)", args, code, errOut)
		}
	}
}

// --older-than 7d는 이번 실행에 한해 기간 기준을 덮어쓴다.
func TestCleanOlderThanOverride(t *testing.T) {
	root := chdirTemp(t)
	writeLog(t, filepath.Join(execDir(root), "exec_fresh.log"), 100, 1*24*time.Hour)
	writeLog(t, filepath.Join(execDir(root), "exec_10d.log"), 100, 10*24*time.Hour) // 기본 30일 기준으로는 보존

	cfg := baseCfg()
	cfg.Retention.Executions.KeepRecent = 1

	// 기본: 10일 로그는 대상이 아니다.
	code, out, _ := runClean(t, cfg)
	if code != 0 || strings.Contains(out, "exec_10d.log") {
		t.Fatalf("기준 미적용: code=%d out=%s", code, out)
	}

	// --older-than 7d: 대상이 된다.
	code, out, _ = runClean(t, cfg, "--older-than", "7d", "--yes")
	if code != 0 {
		t.Fatalf("종료 코드 = %d, want 0", code)
	}
	if fileExists(t, filepath.Join(execDir(root), "exec_10d.log")) {
		t.Fatalf("--older-than이 적용되지 않음: %s", out)
	}
}

// --all-logs는 KeepRecent로 보호된 최근 로그를 제외한 실행 로그 전체를 대상으로 삼는다.
func TestCleanAllLogs(t *testing.T) {
	root := chdirTemp(t)
	writeLog(t, filepath.Join(execDir(root), "fresh.log"), 10, 1*24*time.Hour)
	writeLog(t, filepath.Join(execDir(root), "a_10d.log"), 10, 10*24*time.Hour) // 기간 내
	writeLog(t, filepath.Join(execDir(root), "b_20d.log"), 10, 20*24*time.Hour) // 기간 내

	cfg := baseCfg()
	cfg.Retention.Executions.KeepRecent = 1

	code, out, _ := runClean(t, cfg, "--all-logs", "--yes")
	if code != 0 {
		t.Fatalf("종료 코드 = %d, want 0\n%s", code, out)
	}
	if !fileExists(t, filepath.Join(execDir(root), "fresh.log")) {
		t.Fatal("KeepRecent 보호 실패")
	}
	if fileExists(t, filepath.Join(execDir(root), "a_10d.log")) || fileExists(t, filepath.Join(execDir(root), "b_20d.log")) {
		t.Fatalf("--all-logs 미적용: %s", out)
	}
}

// 세션(state.json)이 참조하는 실행 로그·TEMP 기획서는 --yes로도 보존된다.
func TestCleanProtectsSessionReferences(t *testing.T) {
	root := chdirTemp(t)
	writeLog(t, filepath.Join(execDir(root), "fresh.log"), 10, 1*24*time.Hour)
	writeLog(t, filepath.Join(execDir(root), "ref.log"), 10, 40*24*time.Hour)
	writeLog(t, filepath.Join(plansDir(root), "AI_PLAN_ref_TEMP.json"), 10, 40*24*time.Hour)

	s := session.Session{
		Filename: config.DataDir + "/plans/AI_PLAN_ref_TEMP.json",
		Executions: []workflow.Execution{
			{ID: "e1", LogFile: config.DataDir + "/logs/executions/ref.log"},
		},
	}
	if err := session.NewJSONFileRepository("").Save(s); err != nil {
		t.Fatal(err)
	}

	cfg := baseCfg()
	cfg.Retention.Executions.KeepRecent = 1
	code, _, _ := runClean(t, cfg, "--yes")
	if code != 0 {
		t.Fatalf("종료 코드 = %d, want 0", code)
	}
	if !fileExists(t, filepath.Join(execDir(root), "ref.log")) {
		t.Fatal("세션 참조 실행 로그가 지워짐")
	}
	if !fileExists(t, filepath.Join(plansDir(root), "AI_PLAN_ref_TEMP.json")) {
		t.Fatal("세션 참조 TEMP 기획서가 지워짐")
	}
}

// 다른 dev-flow 프로세스가 살아 있으면 --force 없이 삭제를 거부한다.
func TestCleanRefusesWhenProcessAlive(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("PID 생존 검증은 Linux 전용")
	}
	root := chdirTemp(t)
	writeLog(t, filepath.Join(execDir(root), "fresh.log"), 10, 1*24*time.Hour)
	writeLog(t, filepath.Join(execDir(root), "old.log"), 10, 40*24*time.Hour)

	// 현재 테스트 프로세스를 '살아 있는 이전 실행'으로 기록한다.
	s := session.Session{
		Filename:  "x",
		LastPid:   os.Getpid(),
		LastAgent: filepath.Base(os.Args[0]),
	}
	if err := session.NewJSONFileRepository("").Save(s); err != nil {
		t.Fatal(err)
	}
	if !session.PreviousAlive(s) {
		t.Skip("cmdline 판정이 이 환경에서 동작하지 않음")
	}

	cfg := baseCfg()
	cfg.Retention.Executions.KeepRecent = 1
	code, _, errOut := runClean(t, cfg, "--yes")
	if code == 2 {
		t.Fatalf("사용법 오류로 처리됨: %s", errOut)
	}
	if code == 0 {
		t.Fatal("살아 있는 프로세스가 있는데 삭제가 진행됨")
	}
	if !fileExists(t, filepath.Join(execDir(root), "old.log")) {
		t.Fatal("거부했는데 파일이 지워짐")
	}
	if !strings.Contains(errOut, "--force") {
		t.Fatalf("안내에 --force 언급 없음: %s", errOut)
	}

	// --force가 있으면 진행한다.
	code, _, _ = runClean(t, cfg, "--yes", "--force")
	if code != 0 {
		t.Fatalf("--force 실행 종료 코드 = %d, want 0", code)
	}
	if fileExists(t, filepath.Join(execDir(root), "old.log")) {
		t.Fatal("--force로 삭제되지 않음")
	}
}

// 기간이 지난 TEMP 업무 폴더는 미리보기에 폴더 항목으로 나오고 --yes가 그 폴더만 지운다.
func TestCleanTempWorkDir(t *testing.T) {
	root := chdirTemp(t)
	old := 40 * 24 * time.Hour
	stale := filepath.Join(plansDir(root), "20261101_aaaaaaa_TEMP")
	writeLog(t, filepath.Join(stale, "work.json"), 10, old)
	writeLog(t, filepath.Join(stale, "stage1_TEMP.json"), 20, old)
	mt := time.Now().Add(-old)
	if err := os.Chtimes(stale, mt, mt); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(plansDir(root), "20261101_done")
	writeLog(t, filepath.Join(work, "work.json"), 10, old)
	writeLog(t, filepath.Join(work, "stage1.json"), 10, old)

	code, out, _ := runClean(t, baseCfg())
	if code != 0 || !strings.Contains(out, "20261101_aaaaaaa_TEMP/ (폴더 전체)") || !strings.Contains(out, "30 B") {
		t.Fatalf("미리보기 code=%d:\n%s", code, out)
	}
	if strings.Contains(out, "20261101_done") || !fileExists(t, stale) {
		t.Fatalf("미리보기 오류:\n%s", out)
	}
	code, out, _ = runClean(t, baseCfg(), "--yes")
	if code != 0 || fileExists(t, stale) {
		t.Fatalf("--yes code=%d stale 존재=%v:\n%s", code, fileExists(t, stale), out)
	}
	for _, f := range []string{"work.json", "stage1.json"} {
		if !fileExists(t, filepath.Join(work, f)) {
			t.Fatalf("확정 업무 파일이 지워짐: %s", f)
		}
	}
}
