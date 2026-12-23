package housekeeping

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/session"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// T2 — 정리 엔진: 기간·개수·용량·보존·보호 규칙, Plan/Apply 분리.

const day = 24 * time.Hour

func execDirOf(root string) string {
	return filepath.Join(root, config.DataDir, "logs", "executions")
}

func plansDirOf(root string) string {
	return filepath.Join(root, config.DataDir, "plans")
}

func errorLogOf(root string) string {
	return filepath.Join(root, config.DataDir, "logs", "dev-flow-error.log")
}

// writeLog는 path에 size 바이트 파일을 age 나이(기준 now)로 만든다.
func writeLog(t *testing.T, path string, size int, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", size)), 0o644); err != nil {
		t.Fatal(err)
	}
	setAge(t, path, age)
}

func setAge(t *testing.T, path string, age time.Duration) {
	t.Helper()
	mt := time.Now().Add(-age)
	if err := os.Chtimes(path, mt, mt); err != nil {
		t.Fatal(err)
	}
}

func itemPaths(p CleanupPlan) []string {
	out := make([]string, 0, len(p.Items))
	for _, it := range p.Items {
		out = append(out, it.Path)
	}
	sort.Strings(out)
	return out
}

func hasPath(paths []string, want string) bool {
	for _, p := range paths {
		if p == want {
			return true
		}
	}
	return false
}

func baseCfg() config.RetentionConfig {
	return config.RetentionConfig{
		Enabled:       true,
		OnStartup:     true,
		Executions:    config.ExecutionsRetentionConfig{MaxAgeDays: 30, MaxCount: 200, MaxTotalMB: 200, KeepRecent: 20},
		TempPlans:     config.TempPlansRetentionConfig{MaxAgeDays: 14},
		ErrorLogMaxMB: 5,
	}
}

// 기간 기준: MaxAgeDays를 넘은 실행 로그(.log+.log.display 쌍)만 대상이다.
func TestPlanExecutionsByAge(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeLog(t, filepath.Join(execDirOf(root), "exec_old.log"), 10, 40*day)
	writeLog(t, filepath.Join(execDirOf(root), "exec_old.log.display"), 5, 40*day)
	writeLog(t, filepath.Join(execDirOf(root), "exec_new.log"), 10, 5*day)
	writeLog(t, filepath.Join(execDirOf(root), "exec_new.log.display"), 5, 5*day)

	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	plan, err := Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	got := itemPaths(plan)
	wantOld := []string{
		".dev-flow/logs/executions/exec_old.log",
		".dev-flow/logs/executions/exec_old.log.display",
	}
	if len(got) != len(wantOld) {
		t.Fatalf("계획 항목 = %v, want %v", got, wantOld)
	}
	for _, w := range wantOld {
		if !hasPath(got, w) {
			t.Fatalf("항목 누락 %s: %v", w, got)
		}
	}
	// .log와 .log.display는 항상 함께 대상이 된다.
	if !hasPath(got, ".dev-flow/logs/executions/exec_old.log.display") {
		t.Fatal("display 파일이 쌍으로 포함되지 않음")
	}
}

// 최근 KeepRecent개는 기간이 지나도 보존된다.
func TestPlanKeepRecentProtectsNewestUnits(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	// 전부 30일 초과 — 나이만 보면 전부 대상.
	writeLog(t, filepath.Join(execDirOf(root), "exec_c.log"), 10, 40*day) // 가장 오래됨
	writeLog(t, filepath.Join(execDirOf(root), "exec_b.log"), 10, 35*day)
	writeLog(t, filepath.Join(execDirOf(root), "exec_a.log"), 10, 32*day) // 가장 최신

	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	plan, err := Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	got := itemPaths(plan)
	if hasPath(got, ".dev-flow/logs/executions/exec_a.log") {
		t.Fatalf("KeepRecent 1이 최신 유닛을 보호하지 못함: %v", got)
	}
	if !hasPath(got, ".dev-flow/logs/executions/exec_b.log") || !hasPath(got, ".dev-flow/logs/executions/exec_c.log") {
		t.Fatalf("오래된 유닛이 대상이 아님: %v", got)
	}

	// KeepRecent=2면 두 개를 보호한다.
	cfg.Executions.KeepRecent = 2
	plan, err = Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	got = itemPaths(plan)
	if hasPath(got, ".dev-flow/logs/executions/exec_b.log") {
		t.Fatalf("KeepRecent 2 보호 실패: %v", got)
	}

	// KeepRecent 0 이하는 최소 1로 보정된다(직전 실행 로그 보호).
	cfg.Executions.KeepRecent = 0
	plan, err = Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if hasPath(itemPaths(plan), ".dev-flow/logs/executions/exec_a.log") {
		t.Fatal("KeepRecent=0이 보정되지 않아 최신 유닛이 대상이 됨")
	}
}

// 개수 기준: MaxCount 순위를 넘은 유닛만 대상이다(나이와 무관).
func TestPlanExecutionsByCount(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	names := []string{"u1", "u2", "u3", "u4", "u5"} // u1이 가장 최신
	for i, n := range names {
		writeLog(t, filepath.Join(execDirOf(root), n+".log"), 10, time.Duration(i+1)*day)
	}

	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	cfg.Executions.MaxAgeDays = 0 // 나이 기준 끔
	cfg.Executions.MaxCount = 3
	plan, err := Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	got := itemPaths(plan)
	if hasPath(got, ".dev-flow/logs/executions/u1.log") || hasPath(got, ".dev-flow/logs/executions/u2.log") || hasPath(got, ".dev-flow/logs/executions/u3.log") {
		t.Fatalf("순위 내 유닛이 대상이 됨: %v", got)
	}
	if !hasPath(got, ".dev-flow/logs/executions/u4.log") || !hasPath(got, ".dev-flow/logs/executions/u5.log") {
		t.Fatalf("순위 초과 유닛이 대상이 아님: %v", got)
	}
}

// 용량 기준: 총용량이 상한을 넘으면 오래된 것부터 한계 이하가 될 때까지 대상이다.
func TestPlanExecutionsByTotal(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	// 300KB × 5 = 1.5MB(1MB=1024*1024 가정). 상한 1MB → 오래된 2개 삭제로 900KB.
	for i, n := range []string{"u1", "u2", "u3", "u4", "u5"} { // u5가 가장 오래됨
		writeLog(t, filepath.Join(execDirOf(root), n+".log"), 300*1024, time.Duration(i+1)*day)
	}
	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	cfg.Executions.MaxAgeDays = 0
	cfg.Executions.MaxCount = 0
	cfg.Executions.MaxTotalMB = 1
	plan, err := Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	got := itemPaths(plan)
	if hasPath(got, ".dev-flow/logs/executions/u1.log") || hasPath(got, ".dev-flow/logs/executions/u2.log") || hasPath(got, ".dev-flow/logs/executions/u3.log") {
		t.Fatalf("한계 이하로 내려갔는데도 대상: %v", got)
	}
	if !hasPath(got, ".dev-flow/logs/executions/u4.log") || !hasPath(got, ".dev-flow/logs/executions/u5.log") {
		t.Fatalf("용량 초과분이 대상이 아님: %v", got)
	}
}

// curator 로그도 같은 규칙을 따른다(단일 파일, 분류는 별도).
func TestPlanCuratorLogsFollowRules(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeLog(t, filepath.Join(execDirOf(root), "curator_20260101_000000.log"), 10, 40*day)
	writeLog(t, filepath.Join(execDirOf(root), "exec_new.log"), 10, 5*day)

	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	plan, err := Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	got := itemPaths(plan)
	if !hasPath(got, ".dev-flow/logs/executions/curator_20260101_000000.log") {
		t.Fatalf("오래된 curator 로그가 대상이 아님: %v", got)
	}
	for _, it := range plan.Items {
		if strings.Contains(it.Path, "curator_") && it.Category != CategoryCurator {
			t.Fatalf("curator 분류 오류: %+v", it)
		}
	}
	// 최신 실행 로그가 KeepRecent로 보호되는 동안 curator가 대상이 될 수 있다.
	if hasPath(got, ".dev-flow/logs/executions/exec_new.log") {
		t.Fatalf("KeepRecent 보호 실패: %v", got)
	}
}

// plans/: TEMP 형식과 .raw.txt만 대상이고 완료 기획서·_RESULT.json은 대상이 아니다.
func TestPlanTempPlansAndRawDumps(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeLog(t, filepath.Join(plansDirOf(root), "AI_PLAN_20260101_abc_TEMP.json"), 10, 40*day)
	writeLog(t, filepath.Join(plansDirOf(root), "PLAN_20260101_x_TEMP.md"), 10, 40*day)
	writeLog(t, filepath.Join(plansDirOf(root), "AI_PLAN_20260101_abc_TEMP.json.raw.txt"), 10, 40*day)
	writeLog(t, filepath.Join(plansDirOf(root), "AI_PLAN_20260101_done.json"), 10, 400*day)        // 완료 기획서
	writeLog(t, filepath.Join(plansDirOf(root), "AI_PLAN_20260101_done_RESULT.json"), 10, 400*day) // 결과
	writeLog(t, filepath.Join(plansDirOf(root), "AI_PLAN_20260101_fresh_TEMP.json"), 10, 5*day)    // 최근 TEMP

	plan, err := Plan(root, baseCfg(), now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	got := itemPaths(plan)
	for _, w := range []string{
		".dev-flow/plans/AI_PLAN_20260101_abc_TEMP.json",
		".dev-flow/plans/PLAN_20260101_x_TEMP.md",
		".dev-flow/plans/AI_PLAN_20260101_abc_TEMP.json.raw.txt",
	} {
		if !hasPath(got, w) {
			t.Fatalf("대상 누락 %s: %v", w, got)
		}
	}
	for _, keep := range []string{
		".dev-flow/plans/AI_PLAN_20260101_done.json",
		".dev-flow/plans/AI_PLAN_20260101_done_RESULT.json",
		".dev-flow/plans/AI_PLAN_20260101_fresh_TEMP.json",
	} {
		if hasPath(got, keep) {
			t.Fatalf("대상이면 안 됨 %s: %v", keep, got)
		}
	}
	if len(got) != 3 {
		t.Fatalf("항목 수 = %d, want 3: %v", len(got), got)
	}
}

// 재개 가능(중단된) TEMP 업무 폴더는 승인된 1단계 기획서가 남아 있으므로 기간이 지나도
// 폴더째·기획서 단위로 지우지 않는다 — *.raw.txt만 기존 maxAgeDays 기준으로 정리한다.
// 업무가 abandoned로 바뀌면 기존 폴더째 삭제 규칙으로 돌아간다.
func TestPlanProtectsResumableTempWork(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	dir := filepath.Join(plansDirOf(root), "20261201_aaaaaaa_TEMP")
	os.MkdirAll(dir, 0o755)
	writeWorkJSON := func(status string) {
		p := filepath.Join(dir, "work.json")
		if err := os.WriteFile(p, []byte(`{"version":1,"id":"r","requirement":"R","status":"`+status+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		setAge(t, p, 40*day)
	}
	writeWorkJSON("active")
	if err := os.WriteFile(filepath.Join(dir, "stage1_TEMP.json"), []byte(`{"title":"중단 업무","summary":"S","tasks":[{"id":"T1"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	setAge(t, filepath.Join(dir, "stage1_TEMP.json"), 40*day)
	writeLog(t, filepath.Join(dir, "stage1_TEMP.json.raw.txt"), 10, 40*day)
	setAge(t, dir, 40*day) // 폴더 mtime도 함께 늙린다(파일을 쓰면 갱신되므로 마지막에)

	plan, err := Plan(root, baseCfg(), now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	got := itemPaths(plan)
	if len(got) != 1 || got[0] != ".dev-flow/plans/20261201_aaaaaaa_TEMP/stage1_TEMP.json.raw.txt" {
		t.Fatalf("중단 업무 정리 항목 = %v, want raw.txt 1개", got)
	}

	// abandoned로 바뀌면 폴더째 삭제 등 기존 규칙으로 돌아간다.
	writeWorkJSON("abandoned")
	setAge(t, dir, 40*day) // work.json 재기록으로 갱신된 폴더 mtime을 다시 늙린다
	plan, err = Plan(root, baseCfg(), now, nil)
	if err != nil {
		t.Fatalf("Plan(abandoned): %v", err)
	}
	got = itemPaths(plan)
	if len(got) != 1 || got[0] != ".dev-flow/plans/20261201_aaaaaaa_TEMP" {
		t.Fatalf("abandoned 업무 정리 항목 = %v, want 폴더째 1개", got)
	}
}

// 세션(state.json)이 참조하는 실행 로그와 TEMP 기획서는 기간이 지나도 보존된다.
func TestPlanProtectsSessionReferences(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeLog(t, filepath.Join(execDirOf(root), "exec_fresh.log"), 10, 5*day)  // KeepRecent 슬롯
	writeLog(t, filepath.Join(execDirOf(root), "exec_ref.log"), 10, 40*day)   // 세션 참조
	writeLog(t, filepath.Join(execDirOf(root), "exec_unref.log"), 10, 41*day) // 미참조
	writeLog(t, filepath.Join(plansDirOf(root), "AI_PLAN_ref_TEMP.json"), 10, 40*day)
	writeLog(t, filepath.Join(plansDirOf(root), "AI_PLAN_unref_TEMP.json"), 10, 40*day)

	s := session.Session{
		Filename: filepath.Join(config.DataDir, "plans", "AI_PLAN_ref_TEMP.json"),
		Executions: []workflow.Execution{
			{ID: "e1", LogFile: filepath.Join(config.DataDir, "logs", "executions", "exec_ref.log")},
		},
	}
	protect := NewProtectSet(root, ProtectPathsFromSession(s)...)

	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	plan, err := Plan(root, cfg, now, protect)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	got := itemPaths(plan)
	for _, keep := range []string{
		".dev-flow/logs/executions/exec_fresh.log",
		".dev-flow/logs/executions/exec_ref.log",
		".dev-flow/plans/AI_PLAN_ref_TEMP.json",
	} {
		if hasPath(got, keep) {
			t.Fatalf("세션 참조·보호 파일이 대상이 됨 %s: %v", keep, got)
		}
	}
	for _, w := range []string{
		".dev-flow/logs/executions/exec_unref.log",
		".dev-flow/plans/AI_PLAN_unref_TEMP.json",
	} {
		if !hasPath(got, w) {
			t.Fatalf("미참조 파일이 대상이 아님 %s: %v", w, got)
		}
	}
	if len(got) != 2 {
		t.Fatalf("항목 수 = %d, want 2: %v", len(got), got)
	}
}

// currentLogFile(현재 프로세스가 쓰는 실행 로그)도 보호된다.
func TestPlanProtectsCurrentLogFile(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeLog(t, filepath.Join(execDirOf(root), "exec_cur.log"), 10, 40*day)

	protect := NewProtectSet(root, filepath.Join(config.DataDir, "logs", "executions", "exec_cur.log"))
	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	plan, err := Plan(root, cfg, now, protect)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if hasPath(itemPaths(plan), ".dev-flow/logs/executions/exec_cur.log") {
		t.Fatal("현재 실행 로그가 대상이 됨")
	}
}

// git 추적 파일(커밋된 TEMP 포함)은 대상이 아니다.
func TestPlanSkipsGitTrackedFiles(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeLog(t, filepath.Join(plansDirOf(root), "AI_PLAN_tracked_TEMP.json"), 10, 40*day)
	writeLog(t, filepath.Join(plansDirOf(root), "AI_PLAN_untracked_TEMP.json"), 10, 40*day)
	writeLog(t, filepath.Join(execDirOf(root), "exec_fresh.log"), 10, 1*day)    // KeepRecent 슬롯
	writeLog(t, filepath.Join(execDirOf(root), "exec_tracked.log"), 10, 40*day) // 커밋된 실행 로그

	for _, args := range [][]string{
		{"init", "-q"},
		{"add", config.DataDir + "/plans/AI_PLAN_tracked_TEMP.json", config.DataDir + "/logs/executions/exec_tracked.log"},
		{"-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "-m", "init"},
	} {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	plan, err := Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	got := itemPaths(plan)
	if hasPath(got, ".dev-flow/plans/AI_PLAN_tracked_TEMP.json") {
		t.Fatalf("git 추적 TEMP가 대상이 됨: %v", got)
	}
	if hasPath(got, ".dev-flow/logs/executions/exec_tracked.log") {
		t.Fatalf("git 추적 실행 로그가 대상이 됨: %v", got)
	}
	if !hasPath(got, ".dev-flow/plans/AI_PLAN_untracked_TEMP.json") {
		t.Fatalf("미추적 TEMP가 대상이 아님: %v", got)
	}
	if len(got) != 1 {
		t.Fatalf("항목 수 = %d, want 1: %v", len(got), got)
	}
}

// git 저장소가 아니면 추적 검사를 건너뛴다(정리가 막히지 않는다).
func TestPlanWithoutGitRepoStillCleans(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeLog(t, filepath.Join(execDirOf(root), "exec_fresh.log"), 10, 1*day)
	writeLog(t, filepath.Join(execDirOf(root), "exec_a.log"), 10, 40*day)

	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	plan, err := Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if !hasPath(itemPaths(plan), ".dev-flow/logs/executions/exec_a.log") {
		t.Fatal("git 없는 경로에서 정리가 동작하지 않음")
	}
}

// knowledge.db·config.json·mode·state.json·sessions/·events.jsonl은
// 어떤 설정에서도 대상이 아니다(열거 단계부터 제외).
func TestPlanNeverTargetsCoreFiles(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeLog(t, filepath.Join(root, config.DataDir, "knowledge.db"), 10, 400*day)
	writeLog(t, filepath.Join(root, config.DataDir, "knowledge.db-wal"), 10, 400*day)
	writeLog(t, filepath.Join(root, config.DataDir, "config.json"), 10, 400*day)
	writeLog(t, filepath.Join(root, config.DataDir, "mode"), 10, 400*day)
	writeLog(t, filepath.Join(root, config.StateFile), 10, 400*day)
	writeLog(t, filepath.Join(root, config.DataDir, "sessions", "s1.json"), 10, 400*day)
	writeLog(t, filepath.Join(root, config.DataDir, "logs", "events.jsonl"), 10, 400*day)
	writeLog(t, filepath.Join(root, config.DataDir, "logs", "events.jsonl.1"), 10, 400*day)
	writeLog(t, filepath.Join(execDirOf(root), "exec_fresh.log"), 10, 1*day) // KeepRecent 슬롯
	writeLog(t, filepath.Join(execDirOf(root), "exec_old.log"), 10, 40*day)

	cfg := baseCfg()
	cfg.TempPlans.MaxAgeDays = 1 // 모든 기준을 공격적으로
	cfg.Executions.MaxAgeDays = 1
	cfg.Executions.KeepRecent = 1
	plan, err := Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	got := itemPaths(plan)
	if len(got) != 1 || got[0] != ".dev-flow/logs/executions/exec_old.log" {
		t.Fatalf("핵심 파일이 대상에 섞임: %v", got)
	}
}

// 심볼릭 링크는 따라가지 않는다(대상 열거에서 제외).
func TestPlanSkipsSymlinks(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	outside := t.TempDir()
	writeLog(t, filepath.Join(outside, "real.log"), 10, 40*day)
	if err := os.MkdirAll(execDirOf(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "real.log"), filepath.Join(execDirOf(root), "link.log")); err != nil {
		t.Skipf("symlink 생성 불가 환경: %v", err)
	}
	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	plan, err := Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if hasPath(itemPaths(plan), ".dev-flow/logs/executions/link.log") {
		t.Fatal("심볼릭 링크가 대상이 됨")
	}
	if _, err := os.Stat(filepath.Join(outside, "real.log")); err != nil {
		t.Fatalf("외부 파일이 영향을 받음: %v", err)
	}
}

// Plan은 파일 시스템을 바꾸지 않는다.
func TestPlanDoesNotMutate(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeLog(t, filepath.Join(execDirOf(root), "exec_old.log"), 10, 40*day)
	writeLog(t, filepath.Join(execDirOf(root), "exec_old.log.display"), 5, 40*day)
	writeLog(t, filepath.Join(plansDirOf(root), "AI_PLAN_x_TEMP.json"), 10, 40*day)
	writeLog(t, errorLogOf(root), 6<<20, 40*day)

	before := snapshotTree(t, root)
	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	plan, err := Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if !plan.RotateErrorLog {
		t.Fatal("에러 로그 회전이 계획에 반영되지 않음")
	}
	after := snapshotTree(t, root)
	if len(before) != len(after) {
		t.Fatalf("Plan이 파일 수를 변경함: %d → %d", len(before), len(after))
	}
	for i := range before {
		if before[i] != after[i] {
			t.Fatalf("Plan이 파일을 변경함: %s → %s", before[i], after[i])
		}
	}
}

func snapshotTree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			out = append(out, fmt.Sprintf("%s %d", rel, info.Size()))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// 에러 로그 회전: 상한 초과 시에만 .1 회전 계획이 잡힌다.
func TestPlanErrorLogRotation(t *testing.T) {
	root := t.TempDir()
	now := time.Now()

	writeLog(t, errorLogOf(root), 6<<20, 1*day)
	plan, err := Plan(root, baseCfg(), now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if !plan.RotateErrorLog || plan.ErrorLogSize != 6<<20 {
		t.Fatalf("회전 계획 오류: %+v", plan)
	}

	// 상한 이내면 회전하지 않는다.
	writeLog(t, errorLogOf(root), 1000, 1*day)
	plan, err = Plan(root, baseCfg(), now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if plan.RotateErrorLog {
		t.Fatal("상한 이내인데 회전 계획이 잡힘")
	}

	// ErrorLogMaxMB=0이면 회전하지 않는다.
	writeLog(t, errorLogOf(root), 6<<20, 1*day)
	cfg := baseCfg()
	cfg.ErrorLogMaxMB = 0
	plan, err = Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if plan.RotateErrorLog {
		t.Fatal("상한 0(끔)인데 회전 계획이 잡힘")
	}
}

// Apply: 계획한 항목만 지우고 보고한다.
func TestApplyDeletesPlannedItems(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeLog(t, filepath.Join(execDirOf(root), "exec_old.log"), 100, 40*day)
	writeLog(t, filepath.Join(execDirOf(root), "exec_old.log.display"), 60, 40*day)
	writeLog(t, filepath.Join(execDirOf(root), "exec_new.log"), 100, 5*day)

	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	plan, err := Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	rep, err := Apply(plan)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(rep.Errors) != 0 {
		t.Fatalf("오류 발생: %+v", rep.Errors)
	}
	if rep.Count(CategoryExecutions) != 2 || rep.Bytes != 160 {
		t.Fatalf("보고 오류: %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(execDirOf(root), "exec_old.log")); !os.IsNotExist(err) {
		t.Fatal("exec_old.log가 지워지지 않음")
	}
	if _, err := os.Stat(filepath.Join(execDirOf(root), "exec_old.log.display")); !os.IsNotExist(err) {
		t.Fatal(".display가 지워지지 않음(쌍 규칙)")
	}
	if _, err := os.Stat(filepath.Join(execDirOf(root), "exec_new.log")); err != nil {
		t.Fatal("보호된 최신 로그가 지워짐")
	}
}

// Apply: 하나가 삭제에 실패해도 나머지는 지워지고 오류가 보고된다.
func TestApplyReportsPartialFailures(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeLog(t, filepath.Join(execDirOf(root), "fresh.log"), 10, 1*day) // KeepRecent 슬롯
	writeLog(t, filepath.Join(execDirOf(root), "a.log"), 10, 42*day)
	writeLog(t, filepath.Join(execDirOf(root), "b.log"), 10, 41*day)
	writeLog(t, filepath.Join(execDirOf(root), "c.log"), 10, 40*day)

	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	plan, err := Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(plan.Items) != 3 {
		t.Fatalf("계획 항목 수 = %d, want 3: %v", len(plan.Items), itemPaths(plan))
	}

	// b.log를 지울 수 없는 상태로 만든다(비어 있지 않은 디렉터리로 교체 — os.Remove 실패).
	bPath := filepath.Join(execDirOf(root), "b.log")
	if err := os.Remove(bPath); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(bPath, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bPath, "child", "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := Apply(plan)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(rep.Errors) != 1 || rep.Errors[0].Path != ".dev-flow/logs/executions/b.log" {
		t.Fatalf("실패 보고 오류: %+v", rep.Errors)
	}
	if rep.Count(CategoryExecutions) != 2 {
		t.Fatalf("부분 실패 시 나머지가 지워지지 않음: %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(execDirOf(root), "a.log")); !os.IsNotExist(err) {
		t.Fatal("a.log가 지워지지 않음")
	}
	if _, err := os.Stat(filepath.Join(execDirOf(root), "c.log")); !os.IsNotExist(err) {
		t.Fatal("c.log가 지워지지 않음")
	}
}

// Apply: .dev-flow 밖을 가리키는 계획 항목은 거부된다(경로 탈출 방어).
func TestApplyRejectsPathEscape(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "outside.txt")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := CleanupPlan{
		Root: root,
		Items: []CleanupItem{{
			Path:     "../outside.txt",
			Category: CategoryExecutions,
			Size:     1,
		}},
	}
	rep, err := Apply(plan)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(rep.Errors) != 1 {
		t.Fatalf("경로 탈출이 오류로 보고되지 않음: %+v", rep)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal("경로 탈출 파일이 삭제됨")
	}
}

// Apply: 에러 로그 회전은 .1로 옮기고(백업 1개) 원본은 새로 시작한다.
func TestApplyRotatesErrorLog(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeLog(t, errorLogOf(root), 6<<20, 40*day)
	cfg := baseCfg()
	cfg.Executions.KeepRecent = 1
	plan, err := Plan(root, cfg, now, nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	rep, err := Apply(plan)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !rep.RotatedErrorLog {
		t.Fatalf("회전 보고 없음: %+v", rep)
	}
	if _, err := os.Stat(errorLogOf(root) + ".1"); err != nil {
		t.Fatalf(".1 백업 없음: %v", err)
	}
	if _, err := os.Stat(errorLogOf(root)); !os.IsNotExist(err) {
		t.Fatal("원본 에러 로그가 남아 있음")
	}
}

// ProtectSet: 경로 정규화(상대·절대)와 nil 수신자.
func TestProtectSet(t *testing.T) {
	root := t.TempDir()
	p := NewProtectSet(root,
		filepath.Join(config.DataDir, "logs", "executions", "a.log"),
		filepath.Join(root, config.DataDir, "plans", "p.json"),
	)
	p.Add(filepath.Join(config.DataDir, "mode"))
	if !p.Has(filepath.Join(root, ".dev-flow", "logs", "executions", "a.log")) {
		t.Fatal("상대 경로 보호 실패")
	}
	if !p.Has(filepath.Join(root, ".dev-flow", "plans", "p.json")) {
		t.Fatal("절대 경로 보호 실패")
	}
	if p.Has(filepath.Join(root, ".dev-flow", "logs", "executions", "b.log")) {
		t.Fatal("미보호 경로가 보호로 판정됨")
	}

	var nilSet *ProtectSet
	if nilSet.Has(filepath.Join(root, "x")) {
		t.Fatal("nil ProtectSet은 빈 집합이어야 함")
	}
}

// 시작 시 자동 정리의 24시간 1회 제한(.last-cleanup 시각 파일).
func TestStartupInterval(t *testing.T) {
	root := t.TempDir()
	now := time.Now()

	if RecentlyCleaned(root, now) {
		t.Fatal("기록 없으면 최근 실행이 아님")
	}
	if err := MarkCleanupRun(root, now); err != nil {
		t.Fatalf("MarkCleanupRun: %v", err)
	}
	if !RecentlyCleaned(root, now.Add(23*time.Hour)) {
		t.Fatal("24시간 안이면 최근 실행")
	}
	if RecentlyCleaned(root, now.Add(25*time.Hour)) {
		t.Fatal("24시간 지났으면 다시 실행 가능")
	}
}

// 업무 폴더: 확정 폴더 안의 오래된 TEMP·raw만 대상, 확정 파일은 비대상.
// 기간이 지난 TEMP 폴더는 폴더 단위 항목, 세션 Work.Dir·보호·git 추적 파일이 있는 TEMP 폴더는 비대상.
func TestScanPlansWorkDirProtection(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	plans := plansDirOf(root)
	work := filepath.Join(plans, "20261101_work")
	for _, n := range []string{"work.json", "stage1.json", "stage1_RESULT.json", "PLAN.md", "stage2_TEMP.json", "stage2_TEMP.json.raw.txt"} {
		writeLog(t, filepath.Join(work, n), 10, 40*day)
	}
	setAge(t, work, 40*day)
	stale := filepath.Join(plans, "20261101_aaaaaaa_TEMP")
	writeLog(t, filepath.Join(stale, "work.json"), 10, 40*day)
	writeLog(t, filepath.Join(stale, "stage1_TEMP.json"), 20, 40*day)
	setAge(t, stale, 40*day)
	sess := filepath.Join(plans, "20261101_bbbbbbb_TEMP")
	writeLog(t, filepath.Join(sess, "work.json"), 10, 40*day)
	writeLog(t, filepath.Join(sess, "stage1_TEMP.json"), 10, 40*day)
	setAge(t, sess, 40*day)
	fresh := filepath.Join(plans, "20261101_ccccccc_TEMP") // 폴더 안 최신 파일이 기간 안
	writeLog(t, filepath.Join(fresh, "work.json"), 10, 40*day)
	writeLog(t, filepath.Join(fresh, "stage1_TEMP.json"), 10, 1*day)
	setAge(t, fresh, 40*day)
	tracked := filepath.Join(plans, "20261101_ddddddd_TEMP") // git 추적 파일 포함
	writeLog(t, filepath.Join(tracked, "work.json"), 10, 40*day)
	writeLog(t, filepath.Join(tracked, "stage1_TEMP.json"), 10, 40*day)
	setAge(t, tracked, 40*day)
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", config.DataDir + "/plans/20261101_ddddddd_TEMP/work.json"},
		{"-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "-m", "init"},
	} {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	s := session.Session{Work: &workflow.WorkRef{Dir: filepath.Join(config.DataDir, "plans", "20261101_bbbbbbb_TEMP"), Stage: 1}}
	protect := NewProtectSet(root, ProtectPathsFromSession(s)...)
	plan, err := Plan(root, baseCfg(), now, protect)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	got := itemPaths(plan)
	want := []string{
		".dev-flow/plans/20261101_aaaaaaa_TEMP",
		".dev-flow/plans/20261101_ddddddd_TEMP/stage1_TEMP.json", // 추적 파일만 남기고 개별 정리
		".dev-flow/plans/20261101_work/stage2_TEMP.json",
		".dev-flow/plans/20261101_work/stage2_TEMP.json.raw.txt",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("대상\n got %v\nwant %v", got, want)
	}
	for _, it := range plan.Items {
		if it.Path == ".dev-flow/plans/20261101_aaaaaaa_TEMP" {
			if !it.Dir || it.Category != CategoryTempPlan || it.Size != 30 {
				t.Fatalf("폴더 항목 = %+v", it)
			}
		}
	}

	rep, err := Apply(plan)
	if err != nil || len(rep.Errors) != 0 {
		t.Fatalf("Apply: %v %+v", err, rep.Errors)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("기간이 지난 TEMP 폴더가 지워지지 않음")
	}
	for _, keep := range []string{
		filepath.Join(work, "work.json"), filepath.Join(work, "stage1.json"), filepath.Join(work, "stage1_RESULT.json"),
		filepath.Join(work, "PLAN.md"), filepath.Join(sess, "stage1_TEMP.json"), filepath.Join(fresh, "stage1_TEMP.json"),
		filepath.Join(tracked, "work.json"),
	} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("보호 파일이 지워짐: %s", keep)
		}
	}
}

// 업무 폴더 심볼릭 링크는 따라가지 않는다.
func TestScanPlansSkipsWorkDirSymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeLog(t, filepath.Join(outside, "stage1_TEMP.json"), 10, 40*day)
	setAge(t, outside, 40*day)
	if err := os.MkdirAll(plansDirOf(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(plansDirOf(root), "20261101_eeeeeee_TEMP")); err != nil {
		t.Skipf("symlink 생성 불가 환경: %v", err)
	}
	plan, err := Plan(root, baseCfg(), time.Now(), nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(plan.Items) != 0 {
		t.Fatalf("심볼릭 링크 업무 폴더가 대상이 됨: %v", itemPaths(plan))
	}
}

// 확정 리네임이 실패해 TEMP 이름에 확정 파일이 든 폴더는 폴더째 지우지 않고 TEMP·raw만 개별 정리한다.
func TestScanPlansTempDirWithFinalFilesKept(t *testing.T) {
	root := t.TempDir()
	plans := plansDirOf(root)
	build := filepath.Join(plans, "20261101_aaaaaaa_TEMP")
	for _, n := range []string{"work.json", "stage1.json", "stage1_RESULT.json", "stage1.json.raw.txt"} {
		writeLog(t, filepath.Join(build, n), 10, 40*day)
	}
	setAge(t, build, 40*day)
	doc := filepath.Join(plans, "20261101_bbbbbbb_TEMP")
	for _, n := range []string{"work.json", "PLAN.md", "PLAN_TEMP.md"} {
		writeLog(t, filepath.Join(doc, n), 10, 40*day)
	}
	setAge(t, doc, 40*day)

	plan, err := Plan(root, baseCfg(), time.Now(), nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	want := []string{
		".dev-flow/plans/20261101_aaaaaaa_TEMP/stage1.json.raw.txt",
		".dev-flow/plans/20261101_bbbbbbb_TEMP/PLAN_TEMP.md",
	}
	if got := itemPaths(plan); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("대상\n got %v\nwant %v", got, want)
	}
	if _, err := Apply(plan); err != nil {
		t.Fatal(err)
	}
	for _, keep := range []string{
		filepath.Join(build, "work.json"), filepath.Join(build, "stage1.json"), filepath.Join(build, "stage1_RESULT.json"),
		filepath.Join(doc, "work.json"), filepath.Join(doc, "PLAN.md"),
	} {
		if _, err := os.Stat(keep); err != nil {
			t.Errorf("확정 파일이 지워짐: %s", keep)
		}
	}
}

// 첨부로 만든(origin attach + sourcePlanOrigin) TEMP 업무 폴더는 PLAN.md가 원본의
// 복사본이라 폴더째 정리 대상이 된다(TempWorkDirDisposable의 첨부 복사본 예외 — 과제2 ③).
// PLAN 업무(origin plan)의 PLAN.md는 승인본이라 폴더째 지우지 않고 TEMP 기획서만
// 개별 정리한다.
func TestScanPlansAttachWorkDirRemovedWhole(t *testing.T) {
	root := t.TempDir()
	plans := plansDirOf(root)
	attach := filepath.Join(plans, "20261101_aaaaaaa_TEMP")
	for _, n := range []string{"PLAN.md", "stage1_TEMP.json", "stage1_TEMP.json.raw.txt"} {
		writeLog(t, filepath.Join(attach, n), 10, 40*day)
	}
	if err := agent.WriteWork(attach, workflow.Work{Origin: "attach", SourcePlanOrigin: ".dev-flow/plans/PLAN_20261101_orig.md", Status: workflow.WorkActive}); err != nil {
		t.Fatal(err)
	}
	setAge(t, filepath.Join(attach, "work.json"), 40*day)
	setAge(t, attach, 40*day)

	planWork := filepath.Join(plans, "20261101_bbbbbbb_TEMP")
	for _, n := range []string{"PLAN.md", "stage1_TEMP.json"} {
		writeLog(t, filepath.Join(planWork, n), 10, 40*day)
	}
	if err := agent.WriteWork(planWork, workflow.Work{Origin: "plan", Status: workflow.WorkActive}); err != nil {
		t.Fatal(err)
	}
	setAge(t, filepath.Join(planWork, "work.json"), 40*day)
	setAge(t, planWork, 40*day)

	plan, err := Plan(root, baseCfg(), time.Now(), nil)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	want := []string{
		".dev-flow/plans/20261101_aaaaaaa_TEMP",
		".dev-flow/plans/20261101_bbbbbbb_TEMP/stage1_TEMP.json",
	}
	if got := itemPaths(plan); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("대상\n got %v\nwant %v", got, want)
	}
	for _, it := range plan.Items {
		if it.Path == ".dev-flow/plans/20261101_aaaaaaa_TEMP" && (!it.Dir || it.Category != CategoryTempPlan) {
			t.Fatalf("첨부 TEMP 폴더 항목 = %+v, want Dir/CategoryTempPlan", it)
		}
	}

	rep, err := Apply(plan)
	if err != nil || len(rep.Errors) != 0 {
		t.Fatalf("Apply: %v %+v", err, rep.Errors)
	}
	if _, err := os.Stat(attach); !os.IsNotExist(err) {
		t.Fatal("첨부 TEMP 폴더(PLAN.md 포함)가 폴더째 지워지지 않음")
	}
	if _, err := os.Stat(filepath.Join(planWork, "PLAN.md")); err != nil {
		t.Fatal("PLAN 업무의 PLAN.md(승인본)가 지워짐")
	}
}

// Plan 이후 TEMP 폴더에 확정 파일이 생기면 Apply는 폴더 삭제를 거부한다(TOCTOU).
func TestApplyRefusesTempDirWithNewFinalFile(t *testing.T) {
	root := t.TempDir()
	stale := filepath.Join(plansDirOf(root), "20261101_aaaaaaa_TEMP")
	writeLog(t, filepath.Join(stale, "work.json"), 10, 40*day)
	writeLog(t, filepath.Join(stale, "stage1_TEMP.json"), 10, 40*day)
	setAge(t, stale, 40*day)
	plan, err := Plan(root, baseCfg(), time.Now(), nil)
	if err != nil || len(plan.Items) != 1 || !plan.Items[0].Dir {
		t.Fatalf("Plan: %v %+v", err, plan.Items)
	}
	writeLog(t, filepath.Join(stale, "stage1.json"), 10, 0) // Plan 뒤 확정 파일 등장
	rep, err := Apply(plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Errors) != 1 || len(rep.Deleted) != 0 {
		t.Fatalf("Apply 보고 = %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(stale, "stage1.json")); err != nil {
		t.Fatal("확정 파일이 지워짐")
	}
}
