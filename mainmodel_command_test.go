package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/update"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// 입력창 슬래시 명령 테스트.

func submitInput(m MainModel, value string) (MainModel, tea.Cmd) {
	m.layout.InputPanel.SetValue(value)
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return out.(MainModel), cmd
}

func isQuitCmd(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestSlashExitQuits(t *testing.T) {
	for _, v := range []string{"/exit", "/quit", "  /EXIT  "} {
		m := setupPipelineTest(t)
		m, cmd := submitInput(m, v)
		if !isQuitCmd(cmd) || !m.state.Quitting {
			t.Errorf("%q: 종료되지 않음 (quitting=%v)", v, m.state.Quitting)
		}
		if m.state.Stage != model.StageIdle || m.state.Requirement != "" {
			t.Errorf("%q: 요구사항으로 제출됨 stage=%v req=%q", v, m.state.Stage, m.state.Requirement)
		}
	}
}

func TestSlashPlanBuildSwitchesMode(t *testing.T) {
	m := setupPipelineTest(t)
	m.mode = workflow.ModeBuild

	m, cmd := submitInput(m, "/plan")
	if cmd != nil || m.mode != workflow.ModePlan || readModeFile(t) != "plan" {
		t.Fatalf("/plan: mode=%v file=%q", m.mode, readModeFile(t))
	}
	if m.layout.InputPanel.Value() != "" {
		t.Errorf("/plan 후 입력창이 비지 않음: %q", m.layout.InputPanel.Value())
	}

	// 같은 모드로의 명령은 토글하지 않는다.
	m, _ = submitInput(m, "/plan")
	if m.mode != workflow.ModePlan {
		t.Errorf("/plan 두 번째에 모드가 바뀜: %v", m.mode)
	}

	m, _ = submitInput(m, "/build")
	if m.mode != workflow.ModeBuild || readModeFile(t) != "build" {
		t.Errorf("/build: mode=%v file=%q", m.mode, readModeFile(t))
	}
	if m.state.Stage != model.StageIdle {
		t.Errorf("명령이 제출됨: stage=%v", m.state.Stage)
	}
}

func TestSlashPlanCancelsOneShotBuild(t *testing.T) {
	m := setupPipelineTest(t)
	m.mode = workflow.ModePlan
	m.oneShotBuild = true
	m.pendingAttach = &workflow.AttachedPlan{Path: "x.md", Content: "# x"}

	m, _ = submitInput(m, "/plan")
	if m.oneShotBuild || m.pendingAttach != nil || m.mode != workflow.ModePlan {
		t.Errorf("1회성 BUILD 취소 안 됨: oneShot=%v attach=%v mode=%v", m.oneShotBuild, m.pendingAttach, m.mode)
	}
}

func TestSlashKbAndHelp(t *testing.T) {
	m := setupPipelineTest(t)
	m, _ = submitInput(m, "/kb")
	if !m.knowledgeOffOnce {
		t.Error("/kb: 지식 끄기 안 됨")
	}
	before := m.layout.HelpOpen()
	m, _ = submitInput(m, "/help")
	if m.layout.HelpOpen() == before {
		t.Error("/help: 안내 패널 토글 안 됨")
	}
}

func TestSlashAttachInPlanIgnored(t *testing.T) {
	m := setupPipelineTest(t)
	m.mode = workflow.ModePlan
	m, _ = submitInput(m, "/attach")
	if m.picker != nil || m.state.Stage != model.StageIdle {
		t.Errorf("PLAN에서 /attach가 동작함: picker=%v stage=%v", m.picker != nil, m.state.Stage)
	}
}

// `/`로 시작해도 등록된 명령과 정확히 같지 않으면 요구사항으로 제출된다.
func TestSlashLikeRequirementSubmitted(t *testing.T) {
	for _, v := range []string{"/api/users 응답 포맷 수정", "/exit 버튼 추가", "/unknown"} {
		m := setupPipelineTest(t)
		m, cmd := submitInput(m, v)
		if isQuitCmd(cmd) || m.state.Quitting {
			t.Errorf("%q: 종료됨", v)
		}
		if m.state.Requirement != v || m.wf.Stage != model.StageArchitect {
			t.Errorf("%q: 요구사항으로 제출되지 않음 req=%q", v, m.state.Requirement)
		}
	}
}

func TestSlashExitInWizard(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageConfigWizard
	_, cmd := submitInput(m, "/exit")
	if !isQuitCmd(cmd) {
		t.Error("위자드에서 /exit 종료 안 됨")
	}
}

// T9 — /version: 빌드 정보와 마지막 확인(캐시) 결과를 로그에 남긴다.
func TestSlashVersionLogsBuildInfo(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	m := setupPipelineTest(t)
	m, _ = submitInput(m, "/version")
	if m.state.Stage != model.StageIdle || m.state.Requirement != "" {
		t.Errorf("제출로 처리됨: stage=%v req=%q", m.state.Stage, m.state.Requirement)
	}
	logs := m.layout.LogPanel.Content()
	if !containsLine(logs, "dev-flow ") {
		t.Errorf("버전 문자열 없음: %v", logs)
	}
	if !containsLine(logs, "마지막 확인 결과 없음") {
		t.Errorf("캐시 없음 안내 없음: %v", logs)
	}
}

// T9 — /version: 캐시가 있으면 마지막 확인 결과를 표시한다.
func TestSlashVersionShowsCachedCheck(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := update.SaveCache(update.CheckState{
		CheckedAt:       time.Now().Add(-time.Hour),
		Current:         "aaaaaaaaaa",
		Latest:          "bbbbbbbbbb",
		Status:          update.StatusBehind,
		Source:          update.SourceGit,
		UpdateAvailable: true,
	}); err != nil {
		t.Fatalf("SaveCache: %v", err)
	}

	m := setupPipelineTest(t)
	m, _ = submitInput(m, "/version")
	logs := m.layout.LogPanel.Content()
	if !containsLine(logs, "aaaaaaa → bbbbbbb") || !containsLine(logs, "업데이트 있음") {
		t.Errorf("캐시 결과 미표시: %v", logs)
	}
}

// T9 — /update: 직접 적용하지 않고 종료 후 CLI 실행을 안내한다.
func TestSlashUpdateGuidesToCLI(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := update.SaveCache(update.CheckState{
		CheckedAt:       time.Now(),
		Current:         "aaaaaaaaaa",
		Latest:          "bbbbbbbbbb",
		Status:          update.StatusBehind,
		Source:          update.SourceGit,
		UpdateAvailable: true,
	}); err != nil {
		t.Fatalf("SaveCache: %v", err)
	}

	m := setupPipelineTest(t)
	m, cmd := submitInput(m, "/update")
	if isQuitCmd(cmd) || m.state.Stage != model.StageIdle {
		t.Errorf("종료/제출로 처리됨: cmd=%v stage=%v", cmd, m.state.Stage)
	}
	logs := m.layout.LogPanel.Content()
	if !containsLine(logs, "새 버전: aaaaaaa → bbbbbbb") {
		t.Errorf("새 버전 미표시: %v", logs)
	}
	if !containsLineWith(logs, "dev-flow update") {
		t.Errorf("CLI 실행 안내 없음: %v", logs)
	}
}

func containsLine(logs []string, needle string) bool {
	return containsLineWith(logs, needle)
}

func containsLineWith(logs []string, needle string) bool {
	for _, l := range logs {
		if strings.Contains(l, needle) {
			return true
		}
	}
	return false
}

// 다국어: en 모드에서 슬래시 명령 설명과 응답에 한글이 남지 않아야 한다.
func TestSlashCommandsEnglishNoHangul(t *testing.T) {
	t.Cleanup(func() { i18n.SetLang(i18n.LangKo) })
	i18n.SetLang(i18n.LangEn)

	for _, c := range slashCommands() {
		if hangulRe.MatchString(c.desc) {
			t.Errorf("en 슬래시 명령 설명에 한글: %+v", c)
		}
	}

	m := setupPipelineTest(t)
	m.mode = workflow.ModePlan
	before := len(m.layout.LogPanel.Content())
	m, _ = submitInput(m, "/plan")
	lines := m.layout.LogPanel.Content()[before:]
	if len(lines) == 0 {
		t.Fatal("이미 PLAN 모드 안내가 없음")
	}
	if hangulRe.MatchString(strings.Join(lines, "\n")) {
		t.Errorf("en /plan 응답에 한글: %v", lines)
	}
}

// 다국어: en 모드에서 /version 응답에 한글이 없어야 한다.
func TestSlashVersionEnglishNoHangul(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(func() { i18n.SetLang(i18n.LangKo) })
	i18n.SetLang(i18n.LangEn)

	m := setupPipelineTest(t)
	before := len(m.layout.LogPanel.Content())
	m, _ = submitInput(m, "/version")
	lines := m.layout.LogPanel.Content()[before:]
	if len(lines) == 0 {
		t.Fatal("/version 응답이 없음")
	}
	if hangulRe.MatchString(strings.Join(lines, "\n")) {
		t.Errorf("en /version 응답에 한글: %v", lines)
	}
}
