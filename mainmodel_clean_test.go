package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/housekeeping"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/session"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// T4 — 시작 시 백그라운드 자동 정리: 게이트, 하루 1회, 세션 보호,
// 실패 무시, TUI 안내·이벤트, 위자드 retention 보존.

// chdirCleanTemp는 임시 디렉터리로 cwd를 옮기고 글로벌 설정(XDG)을 격리한다.
// 프로세스 전역 상태를 변경하므로 t.Parallel 금지.
func chdirCleanTemp(t *testing.T) string {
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
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg-config"))
	return dir
}

func writeCleanLog(t *testing.T, path string, size int, age time.Duration) {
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

// retention.enabled=false이거나 DEV_FLOW_NO_CLEANUP=1이면 시작 시 정리가 돌지 않는다.
func TestStartupCleanupGate(t *testing.T) {
	base := config.DefaultConfig()
	if !startupCleanupGate(base) {
		t.Fatal("기본 설정에서 게이트가 닫혀 있음")
	}

	disabled := base
	disabled.Retention.Enabled = false
	if startupCleanupGate(disabled) {
		t.Fatal("retention.enabled=false인데 게이트가 열려 있음")
	}

	offStartup := base
	offStartup.Retention.OnStartup = false
	if startupCleanupGate(offStartup) {
		t.Fatal("retention.onStartup=false인데 게이트가 열려 있음")
	}

	t.Setenv("DEV_FLOW_NO_CLEANUP", "1")
	if startupCleanupGate(base) {
		t.Fatal("DEV_FLOW_NO_CLEANUP=1인데 게이트가 열려 있음")
	}
}

// 정리가 실행되면 파일이 지워지고 .last-cleanup이 기록되며, 24시간 안의
// 재시작은 정리를 건너뛴다.
func TestStartupCleanupRunsOncePerDay(t *testing.T) {
	root := chdirCleanTemp(t)
	exec := filepath.Join(root, config.DataDir, "logs", "executions")
	writeCleanLog(t, filepath.Join(exec, "fresh.log"), 10, 1*24*time.Hour)
	writeCleanLog(t, filepath.Join(exec, "old.log"), 10, 40*24*time.Hour)
	writeCleanLog(t, filepath.Join(root, config.DataDir, "plans", "AI_PLAN_x_TEMP.json"), 10, 40*24*time.Hour)

	cfg := config.DefaultConfig()
	cfg.Retention.Executions.KeepRecent = 1 // 최근 1개만 보존(테스트 단축)
	rep, ran := startupCleanup(cfg)
	if !ran {
		t.Fatal("정리가 실행되지 않음")
	}
	if len(rep.Deleted) != 2 || rep.Bytes != 20 {
		t.Fatalf("보고: %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(exec, "old.log")); !os.IsNotExist(err) {
		t.Fatal("old.log가 지워지지 않음")
	}
	if _, err := os.Stat(filepath.Join(exec, "fresh.log")); err != nil {
		t.Fatal("KeepRecent 보호 실패")
	}
	if _, err := os.Stat(filepath.Join(root, config.DataDir, "logs", ".last-cleanup")); err != nil {
		t.Fatalf(".last-cleanup 기록 없음: %v", err)
	}

	// 24시간 안의 재시작 — 새로 늘어난 오래된 로그가 있어도 건너뛴다.
	writeCleanLog(t, filepath.Join(exec, "old2.log"), 10, 40*24*time.Hour)
	rep2, ran2 := startupCleanup(cfg)
	if ran2 {
		t.Fatal("24시간 안에 재실행됨")
	}
	_ = rep2
	if _, err := os.Stat(filepath.Join(exec, "old2.log")); err != nil {
		t.Fatal("건너뛴 실행이 파일을 지움")
	}
}

// retention.enabled=false이면 아무 파일도 지우지 않는다.
func TestStartupCleanupDisabledDoesNothing(t *testing.T) {
	root := chdirCleanTemp(t)
	exec := filepath.Join(root, config.DataDir, "logs", "executions")
	writeCleanLog(t, filepath.Join(exec, "fresh.log"), 10, 1*24*time.Hour)
	writeCleanLog(t, filepath.Join(exec, "old.log"), 10, 40*24*time.Hour)

	cfg := config.DefaultConfig()
	cfg.Retention.Enabled = false
	rep, ran := startupCleanup(cfg)
	if ran || len(rep.Deleted) != 0 {
		t.Fatalf("비활성 정리가 실행됨: ran=%v %+v", ran, rep)
	}
	if _, err := os.Stat(filepath.Join(exec, "old.log")); err != nil {
		t.Fatal("비활성인데 파일이 지워짐")
	}
}

// 세션 복구 대기 상태(시작 시점 state.json)가 참조하는 실행 로그와 TEMP
// 기획서가 보존된다.
func TestStartupCleanupProtectsSessionReferences(t *testing.T) {
	root := chdirCleanTemp(t)
	exec := filepath.Join(root, config.DataDir, "logs", "executions")
	writeCleanLog(t, filepath.Join(exec, "fresh.log"), 10, 1*24*time.Hour)
	writeCleanLog(t, filepath.Join(exec, "ref.log"), 10, 40*24*time.Hour)
	writeCleanLog(t, filepath.Join(root, config.DataDir, "plans", "AI_PLAN_ref_TEMP.json"), 10, 40*24*time.Hour)
	writeCleanLog(t, filepath.Join(root, config.DataDir, "plans", "AI_PLAN_unref_TEMP.json"), 10, 40*24*time.Hour)

	// 복구 대기 중인 세션을 기록한다(재개 확인 전 상태).
	s := session.Session{
		Stage:     "builder",
		Filename:  config.DataDir + "/plans/AI_PLAN_ref_TEMP.json",
		LastAgent: "opencode",
		Executions: []workflow.Execution{
			{ID: "e1", LogFile: config.DataDir + "/logs/executions/ref.log"},
		},
	}
	if err := session.NewJSONFileRepository("").Save(s); err != nil {
		t.Fatal(err)
	}

	rep, ran := startupCleanup(func() config.Config {
		cfg := config.DefaultConfig()
		cfg.Retention.Executions.KeepRecent = 1 // 최근 1개만 보존(테스트 단축)
		return cfg
	}())
	if !ran {
		t.Fatal("정리가 실행되지 않음")
	}
	if _, err := os.Stat(filepath.Join(exec, "ref.log")); err != nil {
		t.Fatal("세션 참조 실행 로그가 지워짐")
	}
	if _, err := os.Stat(filepath.Join(root, config.DataDir, "plans", "AI_PLAN_ref_TEMP.json")); err != nil {
		t.Fatal("세션 참조 TEMP 기획서가 지워짐")
	}
	if len(rep.Deleted) != 1 {
		t.Fatalf("세션 참조 외 항목만 지워져야 함: %+v", rep)
	}
}

// 정리가 실패해도 패닉 없이 건너뛴다(에러 로그만 남는다).
func TestStartupCleanupFailureSkipsQuietly(t *testing.T) {
	root := chdirCleanTemp(t)
	exec := filepath.Join(root, config.DataDir, "logs", "executions")
	writeCleanLog(t, filepath.Join(exec, "old.log"), 10, 40*24*time.Hour)

	// 실행 로그 디렉터리를 읽을 수 없게 만들어 Plan이 실패하게 한다.
	if err := os.Chmod(exec, 0o000); err != nil {
		t.Skipf("chmod 불가 환경: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(exec, 0o755) })

	rep, ran := startupCleanup(config.DefaultConfig())
	if ran {
		t.Fatal("계획 수립 실패인데 실행된 것으로 보고됨")
	}
	if len(rep.Deleted) != 0 {
		t.Fatalf("실패 시 삭제가 일어남: %+v", rep)
	}
}

// CleanupDoneMsg: 안내 한 줄(🧹 정리)과 cleanup_applied 이벤트(trigger=startup).
func TestCleanupDoneMsgHandler(t *testing.T) {
	m := setupPipelineTest(t)

	out, _ := m.Update(model.CleanupDoneMsg{
		ExecCount: 3,
		TempCount: 2,
		Bytes:     1024 * 1024,
		Rotated:   true,
		Trigger:   "startup",
	})
	m2 := out.(MainModel)

	var foundLine bool
	for _, l := range m2.layout.LogPanel.Content() {
		if strings.Contains(l, "🧹 정리: 실행 로그 3개·임시 기획서 2개 (1.0 MB) · 에러 로그 회전") {
			foundLine = true
		}
	}
	if !foundLine {
		t.Fatalf("안내 라인 없음: %q", m2.layout.LogPanel.Content())
	}

	data, err := os.ReadFile(filepath.Join(config.DataDir, "logs", "events.jsonl"))
	if err != nil {
		t.Fatalf("events.jsonl 읽기: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, events.EventCleanupApplied) {
		t.Fatalf("cleanup_applied 이벤트 없음: %s", text)
	}
	for _, want := range []string{`"files":"5"`, `"bytes":"1048576"`, `"trigger":"startup"`, `"rotated":"true"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("페이로드 %s 없음: %s", want, text)
		}
	}
}

// 첫 실행 위자드가 저장하는 로컬 설정은 retention을 0 값으로 덮어쓰지 않는다.
func TestWizardKeepsRetentionConfig(t *testing.T) {
	m := setupPipelineTest(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.TempDir(), "wizard-clean-xdg"))
	m.cfg.Retention.Executions.MaxAgeDays = 7 // 전역에서 바뀐 값이라고 가정
	m.state.Stage = model.StageConfigWizard
	m.state.WizardStep = model.WizardStepConfirm
	m.state.WizardAnswers = map[string]string{"maxRetries": "5", "gitAutoCommit": "false"}
	m.layout.InputPanel.Clear()
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("no cmd")
	}
	var done model.WizardDoneMsg
	found := false
	var walk func(tea.Msg)
	walk = func(msg tea.Msg) {
		switch v := msg.(type) {
		case model.WizardDoneMsg:
			done, found = v, true
		case tea.BatchMsg:
			for _, c := range v {
				if c != nil {
					walk(c())
				}
			}
		}
	}
	walk(cmd())
	if !found {
		t.Fatal("WizardDoneMsg not produced")
	}
	cfg := done.Config.(config.Config)
	if cfg.MaxRetries != 5 || cfg.GitAutoCommit {
		t.Fatalf("wizard fields: %+v", cfg)
	}
	if cfg.Retention != m.cfg.Retention {
		t.Fatalf("retention overwritten: %+v want %+v", cfg.Retention, m.cfg.Retention)
	}
	// 저장·재로드해도 retention이 유지된다.
	if err := config.WriteLocalConfig(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Retention.Executions.MaxAgeDays != 7 || loaded.Retention.Executions.KeepRecent != 20 ||
		loaded.Retention.TempPlans.MaxAgeDays != 14 || !loaded.Retention.Enabled {
		t.Fatalf("round trip 유지 실패: %+v", loaded.Retention)
	}
}

// 빌드 시그니처 고정 — runStartupCleanup 배선이 그대로 컴파일되는지 확인.
func TestStartupCleanupWiringCompiles(t *testing.T) {
	var _ func(cfg config.Config) (housekeeping.Report, bool) = startupCleanup
	var _ func(cfg config.Config) bool = startupCleanupGate
}
