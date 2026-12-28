// Command dev-flow is a TUI application that drives external CLI agents
// (architect, builder, verifier) through a plan → build → verify pipeline
// with human-in-the-loop approval, retries, and Git integration.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/cleancli"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/housekeeping"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/knowledgecli"
	"github.com/selfesteem/dev-flow/internal/logger"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/session"
	"github.com/selfesteem/dev-flow/internal/update"
	"github.com/selfesteem/dev-flow/internal/updatecli"
	"github.com/selfesteem/dev-flow/internal/version"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

func main() {
	// i18n 언어 결정을 위해 LANG 강제 전의 원래 로케일을 캡처한다.
	origLCAll := os.Getenv("LC_ALL")
	origLCMessages := os.Getenv("LC_MESSAGES")
	origLANG := os.Getenv("LANG")
	// origEnvLookup은 강제 전 원래 값을 조회하는 i18n.Resolve용 조회 함수다.
	origEnvLookup := func(name string) string {
		switch name {
		case "DEV_FLOW_LANG":
			return os.Getenv("DEV_FLOW_LANG") // 강제로 덮어쓰지 않는 변수
		case "LC_ALL":
			return origLCAll
		case "LC_MESSAGES":
			return origLCMessages
		case "LANG":
			return origLANG
		}
		return ""
	}

	os.Setenv("LANG", "ko_KR.UTF-8")
	os.Setenv("LC_ALL", "ko_KR.UTF-8")

	migrationNotices, err := config.MigrateLegacyFiles()
	for _, n := range migrationNotices {
		fmt.Fprintf(os.Stderr, "[dev-flow] %s\n", n)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to migrate legacy dev-flow files: %v\n", err)
		os.Exit(1)
	}

	cfg, err := config.LoadConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to load config: %v\n", err)
		// 설정 없이도 언어는 정한다(환경변수만으로) — CLI 분기 전 경로와 같은 순서.
		i18n.SetLang(i18n.Resolve("", origEnvLookup))
		os.Exit(1)
	}
	// 정규화 경고(예: 잘못 적은 fallbacks 항목 제외) — 시작 시 안내하고 에러 로그에 남긴다.
	for _, w := range cfg.Warnings {
		fmt.Fprintf(os.Stderr, "[dev-flow] 설정 경고: %s\n", w)
		logger.LogError("CONFIG", w)
	}

	// UI 언어 초기화 — 서브커맨드 분기 전에 적용해 CLI도 같은 언어를 쓴다.
	// LANG·LC_ALL은 위에서 강제로 덮어썼으므로 캡처한 원래 값을 조회한다.
	i18n.SetLang(i18n.Resolve(cfg.Language, origEnvLookup))

	// 에이전트 프롬프트 언어(promptLanguage) — UI 언어와 독립적이며 명시적으로
	// en을 골랐을 때만 영문 프롬프트를 쓴다(workflow 기본값은 ko).
	if cfg.PromptLanguage == config.PromptLanguageEn {
		workflow.SetPromptLang(workflow.PromptEn)
	} else {
		workflow.SetPromptLang(workflow.PromptKo)
	}

	// 자식 프로세스 로케일 정책(agentLocale) — inherit이고 원래 실효 로케일이
	// UTF-8일 때만 강제를 되돌린다(기본 force는 현행 LANG=ko_KR.UTF-8 강제).
	agent.SetChildLocale(agent.ChildLocaleEnv(cfg.AgentLocale, origLCAll, origLCMessages, origLANG))

	// TUI·세션 로드보다 먼저 서브커맨드를 분기한다(knowledge와 같은 방식).
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "knowledge":
			os.Exit(knowledgecli.Run(os.Args[2:], os.Stdin, os.Stdout, os.Stderr, cfg))
		case "version", "update":
			os.Exit(updatecli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, cfg))
		case "clean":
			os.Exit(cleancli.Run(os.Args[2:], os.Stdout, os.Stderr, cfg))
		}
	}

	if !config.CheckGitRepo() {
		cfg.GitAutoCommit = false
		cfg.Checkpoint.Enabled = false // P1-2: Git 저장소가 아니면 체크포인트·롤백 불가
	}

	if err := config.EnsureGlobalDirs(); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create global directories: %v\n", err)
		os.Exit(1)
	}

	if err := config.EnsureDirectories(); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to create directories: %v\n", err)
		os.Exit(1)
	}
	// TUI가 화면을 덮으므로 마이그레이션 안내는 에러 로그에도 남긴다(로그 디렉터리 생성 후).
	for _, n := range migrationNotices {
		logger.LogError("MIGRATE", n)
	}

	sessionState, _, _ := config.LoadState()

	m := NewMainModel(cfg, sessionState)

	p := tea.NewProgram(
		m,
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(), // 마우스 클릭 활성화
	)
	agent.SetProgram(p)

	// T4: 시작 시 백그라운드 버전 확인 — 캐시 유효기간·환경변수로 건너뛰고,
	// 실패해도 에러 로그만 남겨 TUI를 막지 않는다.
	go runStartupUpdateCheck(p, cfg)

	// T4: 시작 시 백그라운드 런타임 산출물 정리 — 하루 1회(.last-cleanup),
	// retention.enabled·onStartup·DEV_FLOW_NO_CLEANUP로 건너뛰고 실패해도
	// TUI를 막지 않는다(업데이트 확인과 같은 원칙).
	go runStartupCleanup(p, cfg)

	if _, err := p.Run(); err != nil {
		logger.LogError("MAIN", err.Error())
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		waitSessionSaves()
		os.Exit(1)
	}
	waitSessionSaves() // the stage saved on quitting is what the next start goes on from
}

// runStartupUpdateCheck는 시작 시 원격 최신 버전을 확인해 결과를 TUI로 보낸다.
// 다음 경우 건너뛴다: update 비활성화, checkOnStartup=false, 캐시 유효기간 내,
// DEV_FLOW_NO_UPDATE_CHECK=1. knowledge/version/update 서브커맨드는 이 함수에
// 도달하기 전에 이미 분기했다.
func runStartupUpdateCheck(p *tea.Program, cfg config.Config) {
	if !cfg.Update.Enabled || !cfg.Update.CheckOnStartup {
		return
	}
	if os.Getenv("DEV_FLOW_NO_UPDATE_CHECK") == "1" {
		return
	}
	if st, err := update.LoadCache(); err == nil && st.Fresh(cfg.Update.CheckIntervalHours) {
		return
	}
	uCfg := config.NormalizeUpdate(cfg.Update)
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(uCfg.TimeoutMs)*time.Millisecond)
	defer cancel()

	res, err := update.RunCheck(ctx, update.CheckOptions{Config: uCfg, Current: version.Info().Commit})
	if err != nil {
		logger.LogError("UPDATE", err.Error())
		return
	}
	_ = update.SaveCache(update.ResultToState(res))
	p.Send(model.UpdateAvailableMsg{
		Current:         res.Current,
		Latest:          res.Latest,
		Status:          res.Status,
		Source:          res.Source,
		UpdateAvailable: res.UpdateAvailable,
	})
}

// startupCleanupGate는 시작 시 자동 정리 실행 여부를 판단한다(T4).
// retention.enabled·retention.onStartup이 켜져 있어야 하고
// DEV_FLOW_NO_CLEANUP=1이면 끈다(NormalizeRetention이 OnStartup을 꺼두지만
// 정규화 전 설정에도 동작하도록 여기서 다시 확인한다).
func startupCleanupGate(cfg config.Config) bool {
	return cfg.Retention.Enabled && cfg.Retention.OnStartup && os.Getenv("DEV_FLOW_NO_CLEANUP") != "1"
}

// startupCleanup은 시작 시 자동 정리를 1회 실행하고 결과를 돌려준다.
// ran=false는 건너뛴 경우(게이트·24시간 1회·오류)다. 보호 집합은 시작 시점의
// state.json 참조(진행 중·복구 대기 세션)로 구성한다. 실패는 에러 로그만
// 남기고 파이프라인·TUI에 영향을 주지 않는다(지식 부수 기능과 같은 원칙).
func startupCleanup(cfg config.Config) (rep housekeeping.Report, ran bool) {
	if !startupCleanupGate(cfg) {
		return housekeeping.Report{}, false
	}
	root, err := os.Getwd()
	if err != nil {
		logger.LogError("CLEANUP", err.Error())
		return housekeeping.Report{}, false
	}
	now := time.Now()
	if housekeeping.RecentlyCleaned(root, now) {
		return housekeeping.Report{}, false // 24시간 안에 실행했으면 건너뛴다
	}
	// 복구 대기 중인 세션의 로그·기획서를 지우지 않기 위해 세션 참조를 읽는다.
	// 읽을 수 없으면 보호 집합을 만들 수 없으므로 이번 실행은 건너뛴다.
	s, _, err := session.NewJSONFileRepository("").Load()
	if err != nil {
		logger.LogError("CLEANUP", "세션 상태 읽기 실패로 자동 정리를 건너뜁니다: "+err.Error())
		return housekeeping.Report{}, false
	}
	protect := housekeeping.NewProtectSet(root, append(housekeeping.ProtectPathsFromSession(s), housekeeping.ProtectPathsFromSuspended(root)...)...)
	plan, err := housekeeping.Plan(root, cfg.Retention, now, protect)
	if err != nil {
		logger.LogError("CLEANUP", err.Error())
		return housekeeping.Report{}, false
	}
	rep, err = housekeeping.Apply(plan)
	if err != nil {
		logger.LogError("CLEANUP", err.Error())
		return housekeeping.Report{}, false
	}
	for _, e := range rep.Errors {
		logger.LogError("CLEANUP", fmt.Sprintf("삭제 실패 %s: %v", e.Path, e.Err))
	}
	if err := housekeeping.MarkCleanupRun(root, now); err != nil {
		logger.LogError("CLEANUP", "마지막 정리 시각 기록 실패: "+err.Error())
	}
	return rep, true
}

// runStartupCleanup은 백그라운드에서 정리를 실행하고 결과를 TUI로 보낸다.
// 정리한 것이 없으면 아무것도 출력하지 않는다.
func runStartupCleanup(p *tea.Program, cfg config.Config) {
	rep, ran := startupCleanup(cfg)
	if !ran || (len(rep.Deleted) == 0 && !rep.RotatedErrorLog) {
		return
	}
	p.Send(model.CleanupDoneMsg{
		ExecCount: rep.Count(housekeeping.CategoryExecutions) + rep.Count(housekeeping.CategoryCurator),
		TempCount: rep.Count(housekeeping.CategoryTempPlan) + rep.Count(housekeeping.CategoryRawDump),
		Bytes:     rep.Bytes,
		Rotated:   rep.RotatedErrorLog,
		Trigger:   "startup",
	})
}
