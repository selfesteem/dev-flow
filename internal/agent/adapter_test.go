package agent

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
)

// P0-1: '| tee {filename}' 래핑은 엔진이 직접 파일을 기록하는 방식으로 변환된다.
// tee 토큰은 잘려 나가고, 남은 인자에 파이프가 없으므로 직접 실행 경로가 된다
// (exit code가 tee 때문에 0으로 뒤덮이지 않는다).
func TestGenericAdapterTeeConvertedToOutputFile(t *testing.T) {
	cfg := config.AgentConfig{
		Cmd:  "claude",
		Args: []string{"--print", "--dangerously-skip-permissions", `"{prompt}"`, "|", "tee", "{filename}"},
	}

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: "요구\n사항", Filename: "plans/X.json", AgentKey: "architect"})
	if err != nil {
		t.Fatalf("BuildCommand 실패: %v", err)
	}

	if spec.UseShell {
		t.Errorf("UseShell = true, want false (tee 제거 후엔 직접 실행)")
	}
	if spec.Cmd != "claude" {
		t.Errorf("Cmd = %q, want claude", spec.Cmd)
	}
	want := []string{"--print", "--dangerously-skip-permissions", "요구\n사항"}
	if len(spec.Args) != len(want) {
		t.Fatalf("Args = %v, want %v", spec.Args, want)
	}
	for i := range want {
		if spec.Args[i] != want[i] {
			t.Errorf("Args[%d] = %q, want %q", i, spec.Args[i], want[i])
		}
	}
	if spec.OutputFile != "plans/X.json" {
		t.Errorf("OutputFile = %q, want plans/X.json", spec.OutputFile)
	}
	if len(spec.Env) != 0 {
		t.Errorf("Env = %v, want 비어 있음 (직접 실행은 raw 인자 전달)", spec.Env)
	}
}

// P0-1: 'tee -a' 변형은 append 모드로 변환된다.
func TestGenericAdapterTeeAppendConvertedToOutputFile(t *testing.T) {
	cfg := config.AgentConfig{
		Cmd:  "claude",
		Args: []string{"--print", `"{prompt}"`, "|", "tee", "-a", "{filename}"},
	}

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: "p", Filename: "plans/A.json", AgentKey: "architect"})
	if err != nil {
		t.Fatalf("BuildCommand 실패: %v", err)
	}

	if spec.UseShell {
		t.Error("tee -a 제거 후에도 UseShell=true")
	}
	if spec.OutputFile != "plans/A.json" || !spec.OutputAppend {
		t.Errorf("OutputFile=%q append=%v, want plans/A.json true", spec.OutputFile, spec.OutputAppend)
	}
	want := []string{"--print", "p"}
	if len(spec.Args) != len(want) {
		t.Fatalf("Args = %v, want %v", spec.Args, want)
	}
}

// P0-1: tee 외의 파이프는 sh -c 경로를 유지하되 pipefail을 붙여 앞 명령의
// 실패가 종료 코드에 반영되게 한다.
func TestGenericAdapterOtherPipeKeepsShellWithPipefail(t *testing.T) {
	cfg := config.AgentConfig{
		Cmd:  "claude",
		Args: []string{"--print", `"{prompt}"`, "|", "jq", "."},
	}

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: "요구", Filename: "", AgentKey: "architect"})
	if err != nil {
		t.Fatalf("BuildCommand 실패: %v", err)
	}

	if !spec.UseShell {
		t.Fatal("다른 파이프가 남아 있으면 UseShell=true여야 함")
	}
	if spec.Cmd != "sh" || len(spec.Args) != 2 || spec.Args[0] != "-c" {
		t.Fatalf("sh -c 구성 불일치: cmd=%q args=%v", spec.Cmd, spec.Args)
	}
	script := spec.Args[1]
	if !strings.HasPrefix(script, "set -o pipefail 2>/dev/null; ") {
		t.Errorf("pipefail 접두 누락: %q", script)
	}
	if !strings.Contains(script, "$DEV_FLOW_PROMPT") || strings.Contains(script, "{prompt}") {
		t.Errorf("프롬프트 치환 실패: %q", script)
	}
	foundEnv := false
	for _, e := range spec.Env {
		if strings.HasPrefix(e, "DEV_FLOW_PROMPT=요구") {
			foundEnv = true
		}
	}
	if !foundEnv {
		t.Errorf("DEV_FLOW_PROMPT 환경변수 미포함: %v", spec.Env)
	}
}

func TestGenericAdapterBuildCommandDirectPath(t *testing.T) {
	cfg := config.AgentConfig{
		Cmd:    "opencode",
		Args:   []string{"run", "{prompt}", "-f", "{filename}"},
		UsePty: true,
	}

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: "raw 프롬프트", Filename: "plans/Y.json", AgentKey: "builder"})
	if err != nil {
		t.Fatalf("BuildCommand 실패: %v", err)
	}

	if spec.UseShell {
		t.Error("파이프 없이는 UseShell=false여야 함")
	}
	if spec.Cmd != "opencode" {
		t.Errorf("Cmd = %q, want opencode", spec.Cmd)
	}
	if spec.UsePty != true {
		t.Errorf("UsePty = %v, want true(cfg 전달)", spec.UsePty)
	}
	want := []string{"run", "raw 프롬프트", "-f", "plans/Y.json"}
	if len(spec.Args) != len(want) {
		t.Fatalf("Args = %v, want %v", spec.Args, want)
	}
	for i, a := range want {
		if spec.Args[i] != a {
			t.Errorf("Args[%d] = %q, want %q", i, spec.Args[i], a)
		}
	}
	if len(spec.Env) != 0 {
		t.Errorf("직접 경로는 Env가 비어야 함: %v", spec.Env)
	}
}

// agy_verifier_config_test T2 — verifier를 agy로 바꾼 설정(-p {prompt}
// --dangerously-skip-permissions, 파이프 없음, usePty=false)의 명령줄 구성.
// 프롬프트는 셸 분할 없이 -p 바로 다음의 단일 인자로 바이트 단위 그대로 전달된다.
func TestGenericAdapterAgyVerifierDirectPath(t *testing.T) {
	cfg := config.AgentConfig{
		Name:   "Antigravity CLI",
		Cmd:    "agy",
		Args:   []string{"-p", "{prompt}", "--dangerously-skip-permissions"},
		UsePty: false,
	}

	// 공백·줄바꿈·따옴표·역따옴표·달러·백슬래시·한글이 섞인 긴 프롬프트 —
	// 셸 분할/이스케이프가 끼어들면 바이트 값이 달라진다.
	prompt := "검증 요청: internal/agent 패키지를 검토하라.\n" +
		`조건 1: "VERIFICATION_PASSED" 마커가 아니라 판정 JSON을 출력` + "\n" +
		"조건 2: `$HOME` 등 환경변수 치환이 일어나면 안 됨 (it's $NOT_EXPANDED)\n" +
		`조건 3: 백슬래시 \n 리터럴과 | 파이프 문자도 인자 안에 그대로` + "\n" +
		strings.Repeat("긴 프롬프트 라인 — 공백    많    음. ", 20)

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: prompt, AgentKey: "verifier"})
	if err != nil {
		t.Fatalf("BuildCommand 실패: %v", err)
	}

	// 파이프가 없으므로 셸(sh -c)/tee 경로를 타지 않고 직접 실행 경로다.
	if spec.UseShell {
		t.Errorf("UseShell = true, want false (파이프 없는 agy 설정은 직접 실행 경로)")
	}
	if spec.Cmd != "agy" {
		t.Errorf("Cmd = %q, want agy", spec.Cmd)
	}
	if spec.UsePty {
		t.Errorf("UsePty = true, want false (설정 전달)")
	}

	want := []string{"-p", prompt, "--dangerously-skip-permissions"}
	if len(spec.Args) != len(want) {
		t.Fatalf("Args 길이 = %d, want %d (프롬프트가 단일 인자로 전달되어야 함): %v", len(spec.Args), len(want), spec.Args)
	}
	for i := range want {
		if spec.Args[i] != want[i] {
			t.Errorf("Args[%d] 불일치(-p 다음 인자가 원본 프롬프트와 바이트 단위로 같아야 함)\n got[%d] = %q\nwant[%d] = %q", i, i, spec.Args[i], i, want[i])
		}
	}

	// 직접 실행 경로는 프롬프트를 환경변수로 넘기지 않는다(DEV_FLOW_PROMPT
	// 환경변수 크기 제약 자체가 없음 — 셸 경로(claude tee)만 환경변수를 쓴다).
	for _, e := range spec.Env {
		if strings.HasPrefix(e, "DEV_FLOW_PROMPT=") {
			t.Errorf("직접 경로에서 DEV_FLOW_PROMPT 환경변수가 설정됨: %q", e)
		}
	}
	if len(spec.Env) != 0 {
		t.Errorf("Env = %v, want 비어 있음 (raw 인자 전달)", spec.Env)
	}
}

// --- P0-2: 대용량 프롬프트 전달 (stdin / 임시 파일 / 자동 폴백) ---

// arg 모드 기본값에서 32KB 초과 프롬프트는 임시 파일로 자동 폴백된다.
func TestGenericAdapterLargePromptAutoFallsBackToFile(t *testing.T) {
	prompt := strings.Repeat("가", 200*1024) // 200KB(UTF-8 바이트 기준 3배 = 600KB)
	cfg := config.AgentConfig{
		Cmd:  "claude",
		Args: []string{"--print", "--dangerously-skip-permissions", `"{prompt}"`, "|", "tee", "{filename}"},
	}

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: prompt, Filename: "plans/X.json", AgentKey: "architect"})
	if err != nil {
		t.Fatalf("BuildCommand 실패: %v", err)
	}
	t.Cleanup(func() { removeTempFilesForTest(t, spec.TempFiles) })

	for _, a := range spec.Args {
		if len(a) > LargePromptThreshold {
			t.Errorf("인자에 대용량 프롬프트가 그대로 남음 (len=%d) — 임시 파일 참조여야 함", len(a))
		}
	}
	if len(spec.TempFiles) != 1 {
		t.Fatalf("TempFiles = %v, want 1개", spec.TempFiles)
	}
	data, err := os.ReadFile(spec.TempFiles[0])
	if err != nil {
		t.Fatalf("임시 프롬프트 파일 읽기 실패: %v", err)
	}
	if string(data) != prompt {
		t.Errorf("임시 파일 내용이 프롬프트와 다름 (len=%d, want=%d)", len(data), len(prompt))
	}
	if spec.Notice == "" {
		t.Error("자동 폴백 시 Notice가 있어야 함")
	}
	// 인자는 파일 참조 문구로 치환된다.
	found := false
	for _, a := range spec.Args {
		if strings.Contains(a, spec.TempFiles[0]) {
			found = true
		}
	}
	if !found {
		t.Errorf("Args에 임시 파일 참조 없음: %v", spec.Args)
	}
	if spec.StdinData != nil {
		t.Error("파일 폴백 경로에서 StdinData 불필요")
	}
}

// promptInput=stdin: 프롬프트 인자는 제거되고 StdinData로 전달된다.
func TestGenericAdapterPromptInputStdin(t *testing.T) {
	cfg := config.AgentConfig{
		Cmd:         "claude",
		Args:        []string{"--print", "--dangerously-skip-permissions", `"{prompt}"`},
		PromptInput: config.PromptInputStdin,
	}

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: "stdin\n프롬프트", AgentKey: "architect"})
	if err != nil {
		t.Fatalf("BuildCommand 실패: %v", err)
	}

	want := []string{"--print", "--dangerously-skip-permissions"}
	if len(spec.Args) != len(want) {
		t.Fatalf("Args = %v, want %v (프롬프트 인자 제거)", spec.Args, want)
	}
	for i := range want {
		if spec.Args[i] != want[i] {
			t.Errorf("Args[%d] = %q, want %q", i, spec.Args[i], want[i])
		}
	}
	if string(spec.StdinData) != "stdin\n프롬프트" {
		t.Errorf("StdinData = %q, want 프롬프트 원문", string(spec.StdinData))
	}
	for _, e := range spec.Env {
		if strings.HasPrefix(e, "DEV_FLOW_PROMPT=") {
			t.Errorf("stdin 모드에서 DEV_FLOW_PROMPT 환경변수 불필요: %q", e)
		}
	}
	if len(spec.TempFiles) != 0 {
		t.Errorf("stdin 모드에서 TempFiles 불필요: %v", spec.TempFiles)
	}
}

// promptInput=stdin + usePty 조합은 BuildCommand 단계에서 거부된다.
func TestGenericAdapterStdinWithPtyRejected(t *testing.T) {
	cfg := config.AgentConfig{
		Cmd:         "opencode",
		Args:        []string{"run", `"{prompt}"`},
		UsePty:      true,
		PromptInput: config.PromptInputStdin,
	}
	if _, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: "p", AgentKey: "builder"}); err == nil {
		t.Fatal("usePty+stdin 조합은 에러여야 함")
	}
}

// {prompt_file} 플레이스홀더는 임시 파일 경로로 치환된다.
func TestGenericAdapterPromptFilePlaceholder(t *testing.T) {
	cfg := config.AgentConfig{
		Cmd:  "agy",
		Args: []string{"-p", "{prompt_file}"},
	}

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: "파일로\n전달", AgentKey: "verifier"})
	if err != nil {
		t.Fatalf("BuildCommand 실패: %v", err)
	}
	t.Cleanup(func() { removeTempFilesForTest(t, spec.TempFiles) })

	if len(spec.TempFiles) != 1 {
		t.Fatalf("TempFiles = %v, want 1개", spec.TempFiles)
	}
	if len(spec.Args) != 2 || spec.Args[1] != spec.TempFiles[0] {
		t.Errorf("Args = %v, want [-p {임시파일경로}]", spec.Args)
	}
	data, _ := os.ReadFile(spec.TempFiles[0])
	if string(data) != "파일로\n전달" {
		t.Errorf("임시 파일 내용 = %q, want 프롬프트 원문", string(data))
	}
}

// 셸 경로 + stdin: "$DEV_FLOW_PROMPT" 인자도 제거되고 env 없이 StdinData만 남는다.
func TestGenericAdapterStdinShellPathRemovesPromptArg(t *testing.T) {
	cfg := config.AgentConfig{
		Cmd:         "claude",
		Args:        []string{"--print", `"{prompt}"`, "|", "jq", "."},
		PromptInput: config.PromptInputStdin,
	}

	spec, err := DefaultAdapter.BuildCommand(cfg, RunRequest{Prompt: "p", AgentKey: "architect"})
	if err != nil {
		t.Fatalf("BuildCommand 실패: %v", err)
	}

	if !spec.UseShell {
		t.Fatal("파이프가 남아 있으므로 sh 경로여야 함")
	}
	script := spec.Args[1]
	if strings.Contains(script, "$DEV_FLOW_PROMPT") || strings.Contains(script, "{prompt}") {
		t.Errorf("stdin 모드의 셸 스크립트에 프롬프트 참조 잔존: %q", script)
	}
	if !strings.Contains(script, "jq") {
		t.Errorf("셸 스크립트에서 jq 누락: %q", script)
	}
	if len(spec.Env) != 0 {
		t.Errorf("stdin 모드 셸 경로는 Env 없음: %v", spec.Env)
	}
	if string(spec.StdinData) != "p" {
		t.Errorf("StdinData = %q, want p", string(spec.StdinData))
	}
}

// removeTempFilesForTest는 어댑터 직접 호출 테스트의 임시 파일을 정리한다
// (엔진 경로는 ExecuteContext/RunCapture가 정리한다).
func removeTempFilesForTest(t *testing.T, files []string) {
	t.Helper()
	for _, f := range files {
		os.Remove(f)
	}
}

// Execute(ctx, spec, agentName)는 Stage2의 컨텍스트 취소를 유지한 채
// CommandSpec만으로 에이전트를 실행한다.
func TestExecuteRunsSpecAndTracksProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("프로세스 기반 검증은 Unix 전용")
	}

	spec := CommandSpec{Cmd: "sleep", Args: []string{"30"}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		Execute(context.Background(), spec, "test")()
	}()

	if pid := waitForActivePid(t, 5*time.Second); pid == 0 {
		t.Fatal("Execute가 프로세스를 시작하지 않음")
	}
	if got := ActiveCmd(); got != "sleep" {
		t.Errorf("ActiveCmd = %q, want sleep", got)
	}

	KillActiveProcess()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("Execute가 종료되지 않음")
	}
}

// AgentResult는 종료 코드·시그널·출력을 보존한다(직접 exec 경로).
func TestRunAgentDirectReturnsResult(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("프로세스 기반 검증은 Unix 전용")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// runner가 파이프 생성과 Start를 담당한다(사전 Start 금지).
	cmd := exec.Command("sh", "-c", "printf 'stdout-line\\n'; printf 'stderr-line\\n' >&2; exit 3")
	res := runAgentDirect(ctx, cancel, cmd, CommandSpec{}, "sh", "test")

	if res.ExitCode != 3 {
		t.Errorf("ExitCode = %d, want 3", res.ExitCode)
	}
	if len(res.StdoutLines) != 1 || res.StdoutLines[0] != "stdout-line" {
		t.Errorf("StdoutLines = %v, want [stdout-line]", res.StdoutLines)
	}
	if len(res.StderrLines) != 1 || res.StderrLines[0] != "stderr-line" {
		t.Errorf("StderrLines = %v, want [stderr-line]", res.StderrLines)
	}
	if res.Duration <= 0 {
		t.Errorf("Duration = %v, want > 0", res.Duration)
	}
}

// PTY 경로도 AgentResult를 반환한다(종료 코드·출력 보존).
func TestRunAgentWithPtyReturnsResult(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PTY는 Unix 전용")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// runner가 pty.Start를 담당한다(사전 Start 금지).
	cmd := exec.Command("sh", "-c", "printf 'pty-line\\n'; exit 0")
	res := runAgentWithPty(ctx, cancel, cmd, CommandSpec{}, "sh", "test")

	if res.ExitCode != 0 {
		t.Errorf("ExitCode = %d, want 0", res.ExitCode)
	}
	found := false
	for _, l := range res.StdoutLines {
		if strings.Contains(l, "pty-line") {
			found = true
		}
	}
	if !found {
		t.Errorf("PTY 출력 누락: %v", res.StdoutLines)
	}
}

// PTY 경로에서도 프로세스 그룹 종료가 동작해야 한다.
// 회귀: Setpgid + pty.Start(Setsid) 조합은 fork/exec EPERM으로 PTY 실행 자체가
// 깨졌었다(Stage2 잠재 결함). setsid가 그룹 리더를 만들므로 Setpgid는 불필요.
func TestRunAgentWithPtyGroupKill(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PTY는 Unix 전용")
	}

	probe := newGrandchildProbe(t)
	spec := CommandSpec{
		Cmd:    "sh",
		Args:   []string{"-c", probe + " 30 & wait"},
		UsePty: true,
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		Execute(context.Background(), spec, "test")()
	}()

	pid := waitForActivePid(t, 5*time.Second)
	if pid == 0 {
		t.Fatal("PTY 에이전트 시작 실패 (EPERM 회귀?)")
	}
	assertProbeGone(t, probe, false)

	KillActiveProcess()
	assertProbeGone(t, probe, true)

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("PTY 에이전트가 종료되지 않음")
	}
}
