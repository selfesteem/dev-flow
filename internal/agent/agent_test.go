package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
)

func TestStripMarkdownCodeBlock(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "markdown json wrapped",
			input:    "```json\n{\"title\": \"test\"}\n```",
			expected: "{\"title\": \"test\"}",
		},
		{
			name:     "markdown code wrapped without lang",
			input:    "```\n{\"title\": \"test\"}\n```",
			expected: "{\"title\": \"test\"}",
		},
		{
			name:     "no markdown",
			input:    "{\"title\": \"test\"}",
			expected: "{\"title\": \"test\"}",
		},
		{
			name:     "extra whitespace",
			input:    "  ```json\n  {\"title\": \"test\"}\n  ```  ",
			expected: "{\"title\": \"test\"}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := stripMarkdownCodeBlock(tt.input)
			if result != tt.expected {
				t.Errorf("stripMarkdownCodeBlock() = %q, want %q", result, tt.expected)
			}
		})
	}
}

func TestExtractPlanTitle(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "markdown json wrapped with title",
			input:    "```json\n{\"title\": \"완료_파일명_타이틀_추출_버그_수정\"}\n```",
			expected: "완료_파일명_타이틀_추출_버그_수정",
		},
		{
			name:     "pure json with title",
			input:    "{\"title\": \"test_title\"}",
			expected: "test_title",
		},
		{
			name:     "markdown heading fallback",
			input:    "# My Title",
			expected: "My Title",
		},
		{
			name:     "no title returns empty",
			input:    "```json\n{\"id\": \"test\"}\n```",
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := extractPlanTitle(tt.input)
			if result != tt.expected {
				t.Errorf("extractPlanTitle() = %q, want %q", result, tt.expected)
			}
		})
	}
}

// (P1-1: 죽은 코드 sanitizeFilename과 그 테스트는 삭제됨 — 호출처가 없었다.)

// --- buildAgentCommand: '| tee' 변환(P0-1) — 직접 실행 + OutputFile ---

func TestBuildAgentCommandTeeConverted(t *testing.T) {
	cfg := config.AgentConfig{
		Name: "Claude Code",
		Cmd:  "claude",
		Args: []string{"--print", "--dangerously-skip-permissions", "\"{prompt}\"", "|", "tee", "{filename}"},
	}

	prompt := "멀티라인\n요구사항 \"특수문자\" 포함"
	filename := "plans/AI_PLAN_20260101_abc1234_TEMP.json"

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: prompt, Filename: filename, AgentKey: "architect"})
	if err != nil {
		t.Fatalf("BuildCommand() error = %v", err)
	}

	if got := spec.Cmd; got != "claude" {
		t.Fatalf("spec.Cmd = %q, want \"claude\" (직접 실행 경로)", got)
	}
	if spec.UseShell {
		t.Error("tee가 제거되면 UseShell=false여야 함 (exit code 보존)")
	}
	if spec.OutputFile != filename {
		t.Errorf("OutputFile = %q, want %q", spec.OutputFile, filename)
	}
	want := []string{"--print", "--dangerously-skip-permissions", prompt}
	if len(spec.Args) != len(want) {
		t.Fatalf("Args = %v, want %v", spec.Args, want)
	}
	for i := range want {
		if spec.Args[i] != want[i] {
			t.Errorf("Args[%d] = %q, want %q", i, spec.Args[i], want[i])
		}
	}
	if len(spec.Env) != 0 {
		t.Errorf("직접 경로에서 Env 불필요: %v", spec.Env)
	}
}

// --- buildAgentCommand: 직접 실행 경로 ('|' 불포함) ---

func TestBuildAgentCommandDirectPath(t *testing.T) {
	cfg := config.AgentConfig{
		Name: "OpenCode",
		Cmd:  "opencode",
		Args: []string{"run", "--dangerously-skip-permissions", "\"{prompt}\"", "-f", "{filename}"},
	}

	prompt := "raw prompt with 'quotes' & <special>"
	filename := "plans/AI_PLAN_x_TEMP.json"

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: prompt, Filename: filename, AgentKey: "builder"})
	if err != nil {
		t.Fatalf("BuildCommand() error = %v", err)
	}

	if got := spec.Cmd; got != "opencode" {
		t.Errorf("spec.Cmd = %q, want \"opencode\"", got)
	}
	if got := spec.Args[2]; got != prompt {
		t.Errorf("프롬프트 인자 = %q, want 원본 %q (raw 전달)", got, prompt)
	}
	if got := spec.Args[4]; got != filename {
		t.Errorf("파일명 인자 = %q, want %q", got, filename)
	}
	if len(spec.Env) != 0 {
		t.Errorf("직접 경로에서 Env 설정 불필요: %v", spec.Env)
	}
}

// --- ANSI 필터 (블랙리스트 / 정규식) ---

func TestStripHarmfulAnsi(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"color reset", "\x1b[0m", ""},
		{"red fg", "\x1b[31mred\x1b[0m text", "red text"},
		{"256-color fg", "\x1b[38;5;22mgreen\x1b[0m", "green"},
		{"cursor show/hide", "a\x1b[?25lb\x1b[?25h", "ab"},
		{"mouse mode", "x\x1b[?1000hy", "xy"},
		{"carriage return", "line1\r\nline2", "line1\nline2"},
		{"plain text untouched", "일반 텍스트 123", "일반 텍스트 123"},
		{"non-blacklisted csi preserved", "\x1b[38;5;200mkeep", "\x1b[38;5;200mkeep"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := stripHarmfulAnsi(tt.input); got != tt.expected {
				t.Errorf("stripHarmfulAnsi(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestStripAllAnsi(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"any csi color removed", "\x1b[38;5;200mX", "X"},
		{"cursor removed", "\x1b[?25lX", "X"},
		{"sgr removed", "\x1b[1mbold\x1b[0m", "bold"},
		{"charset select removed", "\x1b(Btext", "text"},
		{"carriage return", "a\rb", "ab"},
		{"korean preserved", "한글 내용", "한글 내용"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := stripAllAnsi(tt.input); got != tt.expected {
				t.Errorf("stripAllAnsi(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

// --- StripMarkdown ---

func TestStripMarkdown(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"bold", "**중요**", "중요"},
		{"italic underscore", "__강조__", "강조"},
		{"italic asterisk", "*기울임*", "기울임"},
		{"inline code", "`go build`", "go build"},
		{"code fence", "```go\ncode\n```", "go\ncode"},
		{"h3 downgraded to h2", "### 소제목", "## 소제목"},
		{"mixed", "**a** `b` *c*", "a b c"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := StripMarkdown(tt.input); got != tt.expected {
				t.Errorf("StripMarkdown(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

// --- 기획서 파일명 생성/리네임 ---

func TestGeneratePlanFilenameFormatAndIdempotency(t *testing.T) {
	req := "테스트 요구사항"
	first := GeneratePlanFilename(req)
	second := GeneratePlanFilename(req)

	if first != second {
		t.Errorf("동일 요구사항에 다른 파일명: %q vs %q (멱등성 위반)", first, second)
	}

	hash := sha256.Sum256([]byte(req))
	want := fmt.Sprintf("%s/AI_PLAN_%s_%s_TEMP.json", config.PlansDir, time.Now().Format("20060102"), hex.EncodeToString(hash[:])[:7])
	if first != want {
		t.Errorf("GeneratePlanFilename() = %q, want %q", first, want)
	}

	other := GeneratePlanFilename("다른 요구사항 " + req)
	if other == first {
		t.Errorf("다른 요구사항이 동일 파일명 생성 (해시 충돌 의심)")
	}
}

func TestSummarizePlanFilenameWithTitle(t *testing.T) {
	today := time.Now().Format("20060102") // 자정 경계 완화: 호출 전 계산
	original := "plans/AI_PLAN_20260101_abc1234_TEMP.json"
	content := `{"title": "My Feature Name", "summary": "..."}`

	got := SummarizePlanFilename(original, content)

	want := fmt.Sprintf("plans/AI_PLAN_%s_my_feature_name.json", today)
	if got != want {
		t.Errorf("SummarizePlanFilename() = %q, want %q", got, want)
	}
}

func TestSummarizePlanFilenameNoTitleFallback(t *testing.T) {
	today := time.Now().Format("20060102")
	original := "plans/AI_PLAN_20260101_abc1234_TEMP.json"

	got := SummarizePlanFilename(original, "{\"id\": \"no-title\"}")

	want := fmt.Sprintf("plans/AI_PLAN_%s_abc1234.json", today) // 제목 없음 → TEMP 해시 유지
	if got != want {
		t.Errorf("SummarizePlanFilename(제목 없음) = %q, want %q", got, want)
	}
}

// waitForActivePid는 에이전트 프로세스 등록을 최대 timeout까지 대기한다.
func waitForActivePid(t *testing.T, timeout time.Duration) int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pid := ActivePid(); pid != 0 {
			return pid
		}
		time.Sleep(20 * time.Millisecond)
	}
	return 0
}

// assertProbeGone은 고유 이름의 프로세스가 원하는 생존 상태에 도달할 때까지 폴링한다.
func assertProbeGone(t *testing.T, probe string, wantGone bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		out, _ := exec.Command("pgrep", "-f", filepath.Base(probe)).Output()
		gone := strings.TrimSpace(string(out)) == ""
		if gone == wantGone {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Errorf("프로세스(%s) 소멸 상태 = %v, want %v", filepath.Base(probe), !wantGone, wantGone)
}

// newGrandchildProbe는 고유 이름의 셸 스크립트로 손자 프로세스 식별자를 만든다.
// sleep 바이너리를 복사하지 않는다 — uutils 같은 멀티콜 coreutils는 argv[0]으로
// 동작을 고르므로 다른 이름으로 복사하면 "unknown program"으로 즉시 종료된다.
// 스크립트 프로세스의 cmdline에 probe 경로가 남아 pgrep -f로 식별된다.
func newGrandchildProbe(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("sleep 명령 없음")
	}
	probe := filepath.Join(t.TempDir(), "devflow-grandchild-probe")
	script := "#!/bin/sh\nsleep \"$1\"\n"
	if err := os.WriteFile(probe, []byte(script), 0o755); err != nil {
		t.Skipf("probe 생성 실패: %v", err)
	}
	return probe
}

// KillActiveProcess는 sh -c 경로의 손자 프로세스까지 종료해야 한다(프로세스 그룹 종료).
func TestKillActiveProcessTerminatesProcessGroup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("프로세스 그룹 종료는 Unix 전용")
	}

	probe := newGrandchildProbe(t)
	cfg := config.AgentConfig{
		Cmd:  "sh",
		Args: []string{"-c", fmt.Sprintf("%s 30 & wait", probe)},
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		RunAgentContext(context.Background(), cfg, "prompt", "file", "test")()
	}()

	pid := waitForActivePid(t, 5*time.Second)
	if pid == 0 {
		t.Fatal("에이전트 시작 확인 실패 (ActivePid == 0)")
	}
	assertProbeGone(t, probe, false) // 손자 프로세스 실행 중 확인

	KillActiveProcess()

	assertProbeGone(t, probe, true) // 그룹 전체(손자 포함) 종료 확인

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("에이전트 실행 고루틴이 종료되지 않음")
	}

	// 종료 후 PID 추적 초기화 확인
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ActivePid() == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("종료 후 ActivePid = %d, want 0", ActivePid())
}

// 컨텍스트 취소는 실제 하위 프로세스 종료로 연결되어야 한다(본 태스크 완료 조건).
func TestContextCancelTerminatesProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("프로세스 생존 검증은 Unix 전용")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cfg := config.AgentConfig{Cmd: "sleep", Args: []string{"30"}}

	done := make(chan struct{})
	go func() {
		defer close(done)
		RunAgentContext(ctx, cfg, "prompt", "file", "test")()
	}()

	pid := waitForActivePid(t, 5*time.Second)
	if pid == 0 {
		t.Fatal("에이전트 시작 확인 실패 (ActivePid == 0)")
	}

	cancel()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !processGroupAlive(pid) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if processGroupAlive(pid) {
		t.Errorf("컨텍스트 취소 후에도 프로세스 %d 생존", pid)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("에이전트 실행 고루틴이 종료되지 않음")
	}
	KillActiveProcess() // 안전망
}

// I3 회귀: 세션에 기록되는 것은 논리 이름이 아니라 실제 실행 명령이어야 한다.
// verifier는 실제로 claude 바이너리를 실행하므로 /proc cmdline 매칭이
// 논리 이름으로는 영원히 실패한다.
func TestActiveCmdReturnsExecutedCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("프로세스 기반 검증은 Unix 전용")
	}

	cfg := config.AgentConfig{Cmd: "sleep", Args: []string{"30"}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunAgentContext(context.Background(), cfg, "prompt", "file", "verifier")()
	}()

	if pid := waitForActivePid(t, 5*time.Second); pid == 0 {
		t.Fatal("에이전트 시작 확인 실패")
	}
	if got := ActiveCmd(); got != "sleep" {
		t.Errorf("ActiveCmd = %q, want sleep (실제 실행 명령)", got)
	}

	KillActiveProcess()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("에이전트 실행 고루틴이 종료되지 않음")
	}
}

// --- P0-1: OutputFile — 엔진 직접 기록(tee 대체) ---

// 실패 exit code가 tee 때문에 0으로 뒤덮이지 않는다(회귀 케이스).
func TestRunAgentDirectOutputFilePreservesExitCode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("프로세스 기반 검증은 Unix 전용")
	}

	out := filepath.Join(t.TempDir(), "plan.json")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	spec := CommandSpec{Cmd: "sh", Args: []string{"-c", "echo plan; exit 3"}, OutputFile: out}
	cmd := exec.Command(spec.Cmd, spec.Args...)
	res := runAgentDirect(ctx, cancel, cmd, spec, "sh", "test")

	if res.ExitCode != 3 {
		t.Errorf("ExitCode = %d, want 3 (tee 경로였다면 0이 나옴)", res.ExitCode)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("출력 파일 읽기 실패: %v", err)
	}
	if string(got) != "plan\n" {
		t.Errorf("출력 파일 = %q, want %q", string(got), "plan\n")
	}
}

// OutputFile 내용은 stdout 원문과 같고 stderr 라인은 기록되지 않는다(tee와 동일).
func TestRunAgentDirectOutputFileExcludesStderr(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("프로세스 기반 검증은 Unix 전용")
	}

	out := filepath.Join(t.TempDir(), "plan.json")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	spec := CommandSpec{Cmd: "sh", Args: []string{"-c", "printf 'a\\nb\\n'; printf 'err-line\\n' >&2"}, OutputFile: out}
	cmd := exec.Command(spec.Cmd, spec.Args...)
	res := runAgentDirect(ctx, cancel, cmd, spec, "sh", "test")

	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", res.ExitCode)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("출력 파일 읽기 실패: %v", err)
	}
	if string(got) != "a\nb\n" {
		t.Errorf("출력 파일 = %q, want %q (stderr 미기록)", string(got), "a\nb\n")
	}
	if len(res.StderrLines) != 1 || res.StderrLines[0] != "err-line" {
		t.Errorf("StderrLines = %v, want [err-line]", res.StderrLines)
	}
}

// append 모드는 기존 내용을 보존하고 이어 쓴다.
func TestRunAgentDirectOutputFileAppendMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("프로세스 기반 검증은 Unix 전용")
	}

	out := filepath.Join(t.TempDir(), "plan.json")
	if err := os.WriteFile(out, []byte("first\n"), 0o644); err != nil {
		t.Fatalf("사전 파일 쓰기 실패: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	spec := CommandSpec{Cmd: "sh", Args: []string{"-c", "echo second"}, OutputFile: out, OutputAppend: true}
	cmd := exec.Command(spec.Cmd, spec.Args...)
	res := runAgentDirect(ctx, cancel, cmd, spec, "sh", "test")

	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", res.ExitCode)
	}
	got, _ := os.ReadFile(out)
	if string(got) != "first\nsecond\n" {
		t.Errorf("출력 파일 = %q, want %q", string(got), "first\nsecond\n")
	}
}

// 열 수 없는 OutputFile은 exit -1 실패로 표면화된다.
func TestRunAgentDirectOutputFileOpenFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("프로세스 기반 검증은 Unix 전용")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	spec := CommandSpec{Cmd: "sh", Args: []string{"-c", "echo x"}, OutputFile: filepath.Join(t.TempDir(), "no-such-dir", "p.json")}
	cmd := exec.Command(spec.Cmd, spec.Args...)
	res := runAgentDirect(ctx, cancel, cmd, spec, "sh", "test")

	if res.ExitCode != -1 {
		t.Errorf("ExitCode = %d, want -1 (출력 파일 열기 실패)", res.ExitCode)
	}
}

// --- P0-2: 대용량 프롬프트 실행 (E2BIG 회귀) ---

// executeSink는 ExecuteContext 실행의 원본/정제 라인을 모은다(프로세스 결과 검증용).
type executeSink struct {
	mu      sync.Mutex
	display []string
}

func (s *executeSink) RawLine(line string) {}

func (s *executeSink) DisplayLine(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.display = append(s.display, line)
}

func (s *executeSink) lines() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.display, "\n")
}

// stdin 모드: 250KB 프롬프트를 파이프로 주입해도 E2BIG 없이 바이트 수가 일치한다.
func TestExecuteContextStdinLargePrompt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("프로세스 기반 검증은 Unix 전용")
	}

	prompt := strings.Repeat("x", 250*1024)
	cfg := config.AgentConfig{
		Cmd:         "sh",
		Args:        []string{"-c", "wc -c"},
		PromptInput: config.PromptInputStdin,
	}

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: prompt, AgentKey: "test"})
	if err != nil {
		t.Fatalf("BuildCommand 실패: %v", err)
	}
	if len(spec.TempFiles) != 0 {
		t.Cleanup(func() { removeTempFilesForTest(t, spec.TempFiles) })
	}

	sink := &executeSink{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		Execute(context.Background(), spec, "test", sink)()
	}()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("Execute가 종료되지 않음 (E2BIG?)")
	}

	want := fmt.Sprintf("%d", len(prompt))
	if !strings.Contains(sink.lines(), want) {
		t.Errorf("wc -c 출력에 바이트 수(%s) 불일치: %q", want, sink.lines())
	}
}

// arg 자동 폴백 + {prompt_file}: 250KB도 임시 파일 경로 인자로 전달돼 성공한다.
func TestExecuteContextPromptFileLarge(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("프로세스 기반 검증은 Unix 전용")
	}

	prompt := strings.Repeat("y", 250*1024)
	cfg := config.AgentConfig{
		Cmd:  "sh",
		Args: []string{"-c", `wc -c < "$0"`, "{prompt_file}"},
	}

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: prompt, AgentKey: "test"})
	if err != nil {
		t.Fatalf("BuildCommand 실패: %v", err)
	}
	if len(spec.TempFiles) != 1 {
		t.Fatalf("TempFiles = %v, want 1개", spec.TempFiles)
	}

	sink := &executeSink{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		Execute(context.Background(), spec, "test", sink)()
	}()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("Execute가 종료되지 않음 (E2BIG?)")
	}

	// 실행 종료 후 임시 파일은 정리되어 있어야 한다.
	if _, statErr := os.Stat(spec.TempFiles[0]); statErr == nil {
		t.Errorf("임시 파일이 남아 있음: %s", spec.TempFiles[0])
	}
	want := fmt.Sprintf("%d", len(prompt))
	if !strings.Contains(sink.lines(), want) {
		t.Errorf("wc -c 출력에 바이트 수(%s) 불일치: %q", want, sink.lines())
	}
}

// arg 모드 자동 폴백: 250KB 프롬프트를 인자로 넘기면 임시 파일 참조로 바뀌어
// E2BIG 없이 실행되고, 그 파일의 바이트 수가 원본과 일치한다.
func TestExecuteContextArgAutoFallbackLargePrompt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("프로세스 기반 검증은 Unix 전용")
	}

	prompt := strings.Repeat("z", 250*1024)
	cfg := config.AgentConfig{
		Cmd: "sh",
		// {prompt}는 임시 파일 참조 문구("다음 파일의 지시를 …: /tmp/...")로 치환된다.
		// 마지막 공백 뒤(경로)만 남겨 파일 크기를 센다. 파이프('|')를 쓰면
		// 어댑터가 셸 경로로 보내므로 여기서는 파이프 없는 확장을 쓴다.
		Args: []string{"-c", `f=${0##* }; wc -c < "$f"`, "{prompt}"},
		// PromptInput 미지정 = arg 모드(32KB 초과 시 file 자동 폴백).
	}

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: prompt, AgentKey: "test"})
	if err != nil {
		t.Fatalf("BuildCommand 실패: %v", err)
	}
	if len(spec.TempFiles) != 1 {
		t.Fatalf("TempFiles = %v, want 1개 (자동 폴백)", spec.TempFiles)
	}
	for _, a := range spec.Args {
		if len(a) > LargePromptThreshold {
			t.Fatalf("인자에 32KB 초과 프롬프트가 남음 (len=%d)", len(a))
		}
	}

	sink := &executeSink{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		Execute(context.Background(), spec, "test", sink)()
	}()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("Execute가 종료되지 않음 (E2BIG?)")
	}

	if _, statErr := os.Stat(spec.TempFiles[0]); statErr == nil {
		t.Error("임시 파일이 남아 있음 (자동 폴백 경로도 정리되어야 함)")
	}
	want := fmt.Sprintf("%d", len(prompt))
	if !strings.Contains(sink.lines(), want) {
		t.Errorf("wc -c 출력에 바이트 수(%s) 불일치: %q", want, sink.lines())
	}
}

// PTY 경로도 읽은 raw 라인을 OutputFile에 기록한다(단, PTY는 stderr가 섞인다).
func TestRunAgentWithPtyOutputFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PTY는 Unix 전용")
	}

	out := filepath.Join(t.TempDir(), "plan.json")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	spec := CommandSpec{Cmd: "sh", Args: []string{"-c", "printf 'pty-out\\n'; exit 0"}, OutputFile: out}
	cmd := exec.Command(spec.Cmd, spec.Args...)
	res := runAgentWithPty(ctx, cancel, cmd, spec, "sh", "test")

	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", res.ExitCode)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("출력 파일 읽기 실패: %v", err)
	}
	if !strings.Contains(string(got), "pty-out") {
		t.Errorf("출력 파일에 PTY 출력 누락: %q", string(got))
	}
}
