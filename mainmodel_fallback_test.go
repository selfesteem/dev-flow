package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

// 에이전트 대체(fallbacks) 전환 — 설계 23 / 계획 24 Task 2.

const (
	agyQuotaLine    = "transport error (ResourceExhausted, HTTP 429): Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 136h14m47s.: RESOURCE_EXHAUSTED (code 429)"
	agyCapacityLine = "transport error (Unavailable, HTTP 503): No capacity available for model gemini-4-hydrogen-high on the server: UNAVAILABLE (code 503)"
)

func verifierWithFallbacks() config.AgentConfig {
	return config.AgentConfig{
		Name: "Antigravity CLI", Cmd: "agy", Args: []string{"-p", "{prompt}"},
		Fallbacks: []config.AgentConfig{
			{Name: "agy GPT-OSS", Cmd: "agy", Args: []string{"-p", "{prompt}", "--model", "gpt-oss-120b-medium"}},
			{Name: "OpenCode GPT", Cmd: "opencode", Args: []string{"run", "{prompt}"}},
		},
	}
}

func seedVerifierFallback(t *testing.T) (MainModel, *fakeEventSink) {
	t.Helper()
	m := seedStage(t, model.StageVerifier)
	m.cfg.Agents["verifier"] = verifierWithFallbacks()
	fake := &fakeEventSink{}
	m.events = fake
	return m, fake
}

func fallbackEvent(f *fakeEventSink) (events.Event, bool) {
	for _, e := range f.evs {
		if e.Type == events.EventAgentFallback {
			return e, true
		}
	}
	return events.Event{}, false
}

func TestVerifierUsageLimitSwitchesToFallback(t *testing.T) {
	m, fake := seedVerifierFallback(t)
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "verifier", ErrorLog: agyQuotaLine})
	m2 := out.(MainModel)
	if cmd == nil {
		t.Fatal("전환 재실행 cmd가 없음")
	}
	if m2.wf.PendingDecision != "" {
		t.Errorf("PendingDecision = %q, want 빈 값(일시 정지 금지)", m2.wf.PendingDecision)
	}
	if m2.wf.RetryCount != 1 || m2.wf.Requirement != "원본" {
		t.Errorf("예산/요구사항 변경: retry=%d req=%q", m2.wf.RetryCount, m2.wf.Requirement)
	}
	if m2.wf.Fallback.Sticky["verifier"] != 1 {
		t.Errorf("sticky = %d, want 1", m2.wf.Fallback.Sticky["verifier"])
	}
	if got := strings.Join(m2.activeAgent("verifier").Args, " "); !strings.Contains(got, "gpt-oss-120b-medium") {
		t.Errorf("activeAgent args = %q, want gpt-oss 포함", got)
	}
	e, ok := fallbackEvent(fake)
	if !ok {
		t.Fatal("agent_fallback 이벤트 없음")
	}
	if e.Payload["reason"] != "usage" || e.Payload["index"] != "1" || e.Payload["role"] != "verifier" || e.Payload["to"] != "agy GPT-OSS" {
		t.Errorf("이벤트 payload = %v", e.Payload)
	}

	// 재실행 PhaseStart: 전환 안내 출력, Current 유지
	out, _ = m2.Update(model.PhaseStartMsg{Phase: model.StageVerifier})
	m3 := out.(MainModel)
	if !logHas(m3, "🔀 Verifier 사용량 한도 초과 → agy GPT-OSS로 전환 (2/3)") {
		t.Errorf("전환 안내 로그 없음: %v", m3.layout.LogPanel.Content())
	}
	if m3.wf.Fallback.Index("verifier") != 1 {
		t.Errorf("재실행 후 current = %d, want 1", m3.wf.Fallback.Index("verifier"))
	}
}

func TestVerifierExitZeroNoVerdictCapacityFallback(t *testing.T) {
	m, fake := seedVerifierFallback(t)
	out, _ := m.Update(model.AgentOutputMsg{Agent: "verifier", Line: agyCapacityLine})
	m = out.(MainModel)
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m2 := out.(MainModel)
	if cmd == nil {
		t.Fatal("혼잡 전환 cmd 없음")
	}
	if m2.wf.Fallback.Index("verifier") != 1 || m2.wf.Fallback.Sticky["verifier"] != 0 {
		t.Errorf("current=%d sticky=%d, want 1,0", m2.wf.Fallback.Index("verifier"), m2.wf.Fallback.Sticky["verifier"])
	}
	if e, _ := fallbackEvent(fake); e.Payload["reason"] != "capacity" {
		t.Errorf("reason = %q, want capacity", e.Payload["reason"])
	}
	if m2.wf.RetryCount != 1 {
		t.Errorf("RetryCount = %d, want 1", m2.wf.RetryCount)
	}
	out, _ = m2.Update(model.PhaseStartMsg{Phase: model.StageVerifier})
	m3 := out.(MainModel)
	if m3.wf.Fallback.Index("verifier") != 1 {
		t.Error("전환 재실행에서 current가 되돌아감")
	}
	if !logHas(m3, "서버 혼잡") {
		t.Error("혼잡 안내 로그 없음")
	}
	// 다음 단계 실행(전환 재실행 아님)은 원래 설정부터
	out, _ = m3.Update(model.PhaseStartMsg{Phase: model.StageVerifier})
	if out.(MainModel).wf.Fallback.Index("verifier") != 0 {
		t.Error("새 단계 시작 시 current가 sticky(0)로 돌아가지 않음")
	}
}

func TestFallbackIgnoresCapacityTextWithJSONVerdict(t *testing.T) {
	m, fake := seedVerifierFallback(t)
	for _, l := range []string{
		agyCapacityLine,
		`{"passed": false, "issues": ["HTTP 503 처리 누락"], "fix_requests": ["503 응답 처리"], "evidence": "no capacity available 분기 없음"}`,
	} {
		out, _ := m.Update(model.AgentOutputMsg{Agent: "verifier", Line: l})
		m = out.(MainModel)
	}
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "verifier"})
	m2 := out.(MainModel)
	if _, ok := fallbackEvent(fake); ok {
		t.Error("JSON 판정이 있는데 전환함")
	}
	if m2.wf.RetryCount != 2 {
		t.Errorf("RetryCount = %d, want 2 (기존 검증 실패 → Builder 재시도)", m2.wf.RetryCount)
	}
}

func TestFallbackExhaustedPausesThenRetryResets(t *testing.T) {
	m, _ := seedVerifierFallback(t)
	m.wf.Fallback.Advance("verifier", workflow.FallbackUsage, 3)
	m.wf.Fallback.Advance("verifier", workflow.FallbackUsage, 3) // sticky 2 = 마지막
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "verifier", ErrorLog: agyQuotaLine})
	m2 := out.(MainModel)
	if cmd != nil {
		t.Fatal("대체 소진 후 재실행 cmd가 반환됨(일시 정지해야 함)")
	}
	assertUsagePaused(t, m2, nil, "verifier")

	out, _ = m2.Update(layout.ButtonClickMsg{Kind: layout.ButtonRetry})
	m3 := out.(MainModel)
	if m3.wf.Fallback.Index("verifier") != 0 || m3.wf.Fallback.Sticky["verifier"] != 0 {
		t.Errorf("[다시 시도] 후 sticky=%d current=%d, want 0,0", m3.wf.Fallback.Sticky["verifier"], m3.wf.Fallback.Index("verifier"))
	}
}

func TestRetryPendingKeepsSticky(t *testing.T) {
	m, _ := seedVerifierFallback(t)
	m.wf.Fallback.Advance("verifier", workflow.FallbackUsage, 3)
	m.wf.PendingDecision = "retry:builder"
	m.layout.InputPanel.ShowRetryButtons()
	out, _ := m.Update(layout.ButtonClickMsg{Kind: layout.ButtonRetry})
	if out.(MainModel).wf.Fallback.Sticky["verifier"] != 1 {
		t.Error("retry: 대기의 [다시 시도]가 sticky를 지움")
	}
}

func TestFallbackSpawnFailureSkipsToNext(t *testing.T) {
	m, _ := seedVerifierFallback(t)
	m.wf.Fallback.Advance("verifier", workflow.FallbackCapacity, 3) // current 1
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "verifier", ErrorLog: `exec: "agy": executable file not found in $PATH`})
	m2 := out.(MainModel)
	if cmd == nil || m2.wf.Fallback.Index("verifier") != 2 {
		t.Fatalf("다음 항목으로 넘어가지 않음: current=%d", m2.wf.Fallback.Index("verifier"))
	}
	if !logHas(m2, "⚠️ 대체 에이전트 agy GPT-OSS 실행 불가") {
		t.Errorf("경고 로그 없음: %v", m2.layout.LogPanel.Content())
	}

	// 원래 설정(current 0)의 구성 오류는 기존대로 즉시 중단
	m3, fake := seedVerifierFallback(t)
	out, _ = m3.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "verifier", ErrorLog: `exec: "agy": executable file not found in $PATH`})
	if _, ok := fallbackEvent(fake); ok {
		t.Error("원래 설정 구성 오류에서 전환함")
	}
	if !fake.has(events.EventPipelineAborted) {
		t.Error("원래 설정 구성 오류가 즉시 중단되지 않음")
	}
}

func TestNoFallbackCapacityKeepsCrashPath(t *testing.T) {
	m := seedStage(t, model.StageVerifier) // fallbacks 없는 기본 cfg
	fake := &fakeEventSink{}
	m.events = fake
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "verifier", ErrorLog: agyCapacityLine})
	m2 := out.(MainModel)
	if _, ok := fallbackEvent(fake); ok {
		t.Error("fallbacks 없는데 전환 이벤트")
	}
	if m2.wf.RetryCount != 2 {
		t.Errorf("RetryCount = %d, want 2 (기존 crash → Builder 재시도)", m2.wf.RetryCount)
	}
	m2.saveSessionState(config.StageBuilder, false)
	waitSessionSaves()
	raw, err := os.ReadFile(config.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "agentFallback") {
		t.Error("미사용자 세션에 agentFallback 키가 저장됨")
	}
}

func TestArchitectFallbackRemovesTempPlan(t *testing.T) {
	m := seedStage(t, model.StageArchitect)
	m.cfg.Agents["architect"] = config.AgentConfig{
		Name: "Claude Code", Cmd: "claude", Args: []string{"--print", "{prompt}", "|", "tee", "{filename}"},
		Fallbacks: []config.AgentConfig{{Name: "agy Opus", Cmd: "agy", Args: []string{"-p", "{prompt}", "|", "tee", "{filename}"}}},
	}
	plan := filepath.Join(config.PlansDir, "AI_PLAN_20261126_abcdef0_TEMP.json")
	if err := os.MkdirAll(config.PlansDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plan, []byte(usageMsg+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.wf.Filename, m.state.Filename = plan, plan
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 0, Agent: "claude"})
	m2 := out.(MainModel)
	if cmd == nil || m2.wf.PendingDecision != "" {
		t.Fatalf("전환되지 않음: pending=%q", m2.wf.PendingDecision)
	}
	if _, err := os.Stat(plan); !os.IsNotExist(err) {
		t.Error("한도 문구만 담긴 TEMP 기획서가 삭제되지 않음")
	}
	out, _ = m2.Update(model.PhaseStartMsg{Phase: model.StageArchitect})
	m3 := out.(MainModel)
	if !logHas(m3, "🔀 Architect 사용량 한도 초과 → agy Opus로 전환 (2/2)") {
		t.Errorf("Clear 뒤 전환 안내 없음: %v", m3.layout.LogPanel.Content())
	}
	if !strings.Contains(m3.layout.LogPanel.Title(), "agy Opus") {
		t.Errorf("제목 = %q, want 대체 이름 포함", m3.layout.LogPanel.Title())
	}
}

func TestFallbackRestoreClampsIndex(t *testing.T) {
	dir := t.TempDir()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	cfg := config.DefaultConfig()
	cfg.Agents["verifier"] = verifierWithFallbacks()
	s := config.SessionState{Requirement: "r", Stage: "verifier", AgentFallback: map[string]int{"verifier": 5}}
	if got := NewMainModel(cfg, s).wf.Fallback.Index("verifier"); got != 0 {
		t.Errorf("범위 밖 복구 = %d, want 0", got)
	}
	s.AgentFallback = map[string]int{"verifier": 1}
	if got := NewMainModel(cfg, s).wf.Fallback.Index("verifier"); got != 1 {
		t.Errorf("복구 = %d, want 1", got)
	}
}

func TestResetWorkflowClearsFallback(t *testing.T) {
	m, _ := seedVerifierFallback(t)
	m.wf.Fallback.Advance("verifier", workflow.FallbackUsage, 3)
	m.fallbackRerun = true
	m.resetWorkflow()
	if m.wf.Fallback.Index("verifier") != 0 || m.fallbackRerun {
		t.Error("resetWorkflow 후 전환 상태가 남음")
	}
}

func seedBuilderFallback(t *testing.T) (MainModel, *fakeEventSink) {
	t.Helper()
	m := seedStage(t, model.StageBuilder)
	m.cfg.Agents["builder"] = config.AgentConfig{
		Name: "OpenCode", Cmd: "opencode", Args: []string{"run", "{prompt}"},
		Fallbacks: []config.AgentConfig{{Name: "OpenCode GPT", Cmd: "opencode", Args: []string{"run", "-m", "opencode/gpt-5.5", "{prompt}"}}},
	}
	fake := &fakeEventSink{}
	m.events = fake
	return m, fake
}

// 리뷰 #1: Builder 테스트 출력에 섞인 429 문구로 대체 전환하지 않는다(설계 반목표).
func TestBuilderTestOutput429DoesNotSwitch(t *testing.T) {
	for name, lines := range map[string][]string{
		"꼬리 깊숙한 429":     {"--- FAIL: TestRateLimit", "    expected status 429, got 200", "FAIL", "FAIL\tpkg\t0.01s", "exit status 1"},
		"마지막 줄 bare 429": {"running tests", "--- FAIL: TestRateLimit: expected 429, got 200"},
	} {
		t.Run(name, func(t *testing.T) {
			m, fake := seedBuilderFallback(t)
			for _, l := range lines {
				out, _ := m.Update(model.AgentOutputMsg{Agent: "opencode", Line: l})
				m = out.(MainModel)
			}
			m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "opencode"})
			if _, ok := fallbackEvent(fake); ok {
				t.Error("테스트 출력의 429로 대체 전환함")
			}
		})
	}
}

// 공급자 한도 문구가 출력 마지막 줄에 있으면 Builder도 전환한다(PTY 경로는 stderr가 비어 있음).
func TestBuilderProviderLimitLastLineSwitches(t *testing.T) {
	m, fake := seedBuilderFallback(t)
	out, _ := m.Update(model.AgentOutputMsg{Agent: "opencode", Line: "Error: insufficient_quota — You exceeded your current quota"})
	m = out.(MainModel)
	m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "opencode"})
	if _, ok := fallbackEvent(fake); !ok {
		t.Error("공급자 한도 문구에서 전환하지 않음")
	}
}

// 리뷰 #3: 마지막 대체 항목까지 실행 불가면 즉시 중단 대신 [다시 시도] 일시 정지로.
func TestLastFallbackSpawnFailurePauses(t *testing.T) {
	m, fake := seedVerifierFallback(t)
	m.wf.Fallback.Advance("verifier", workflow.FallbackUsage, 3)
	m.wf.Fallback.Advance("verifier", workflow.FallbackUsage, 3) // 마지막 항목(opencode)
	out, cmd := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "verifier", ErrorLog: `failed to start command: exec: "opencode": executable file not found in $PATH`})
	m2 := out.(MainModel)
	if cmd != nil {
		t.Fatal("재실행 cmd가 반환됨")
	}
	if fake.has(events.EventPipelineAborted) {
		t.Error("작업이 즉시 중단됨(일시 정지해야 함)")
	}
	assertUsagePaused(t, m2, nil, "verifier")
}

// 리뷰 #3 부수: 한도로 고정된(sticky) 항목이 실행 불가면 sticky도 다음으로 옮긴다.
func TestConfigErrorMovesSticky(t *testing.T) {
	m, _ := seedVerifierFallback(t)
	m.wf.Fallback.Advance("verifier", workflow.FallbackUsage, 3) // sticky=current=1
	out, _ := m.Update(model.AgentDoneMsg{ExitCode: 1, Agent: "verifier", ErrorLog: `failed to start command: exec: "agy": executable file not found in $PATH`})
	if got := out.(MainModel).wf.Fallback.Sticky["verifier"]; got != 2 {
		t.Errorf("sticky = %d, want 2 (실행 불가 항목에 고정되지 않게)", got)
	}
}

// 리뷰 #4: verified_by에는 args 원문(키·토큰 가능)을 남기지 않고 모델 값만 남긴다.
func TestVerifiedByRefRecordsModelOnly(t *testing.T) {
	m, _ := seedVerifierFallback(t)
	if ref := m.verifiedByRef(); ref.Name != "Antigravity CLI" || ref.Cmd != "agy" || ref.Model != "" {
		t.Errorf("원래 설정 ref = %+v", ref)
	}
	v := m.cfg.Agents["verifier"]
	v.Args = []string{"-p", "{prompt}", "--api-key", "sk-secret", "--model", "gemini-4-hydrogen-high"}
	m.cfg.Agents["verifier"] = v
	if ref := m.verifiedByRef(); ref.Model != "gemini-4-hydrogen-high" {
		t.Errorf("--model 값 = %q", ref.Model)
	}
	v.Args = []string{"run", "-m", "opencode/gpt-5.5", "{prompt}"}
	m.cfg.Agents["verifier"] = v
	if ref := m.verifiedByRef(); ref.Model != "opencode/gpt-5.5" {
		t.Errorf("-m 값 = %q", ref.Model)
	}
	v.Args = []string{"run", "--model=opencode/gpt-6-luna"}
	m.cfg.Agents["verifier"] = v
	if ref := m.verifiedByRef(); ref.Model != "opencode/gpt-6-luna" {
		t.Errorf("--model= 값 = %q", ref.Model)
	}
}
