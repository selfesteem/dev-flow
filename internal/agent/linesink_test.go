package agent

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// Stage4 T2 — 라인 싱크 확장: 에이전트 출력 라인 스트림을 싱크에 전달한다.
// Raw(원본)/Display(화면용 정제)를 구분 전달하는 것이 계약이다.

type recordingSink struct {
	mu      sync.Mutex
	raw     []string
	display []string
}

func (r *recordingSink) RawLine(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.raw = append(r.raw, line)
}

func (r *recordingSink) DisplayLine(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.display = append(r.display, line)
}

func (r *recordingSink) snapshot() (raw, display []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string{}, r.raw...), append([]string{}, r.display...)
}

// 직접 exec 경로: stdout/stderr 라인이 싱크에 전달된다.
func TestRunAgentDirectSendsLinesToSink(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sink := &recordingSink{}
	cmd := exec.Command("sh", "-c", "printf 'out-one\\nout-two\\n'; printf 'err-one\\n' >&2; exit 0")

	runAgentDirect(ctx, cancel, cmd, CommandSpec{}, "sh", "test", sink)

	raw, display := sink.snapshot()
	joinedRaw := strings.Join(raw, "|")
	joinedDisplay := strings.Join(display, "|")
	if !strings.Contains(joinedRaw, "out-one") || !strings.Contains(joinedRaw, "err-one") {
		t.Errorf("원본 라인 누락: %q", joinedRaw)
	}
	if !strings.Contains(joinedDisplay, "out-one") {
		t.Errorf("정제 라인(stdout) 누락: %q", joinedDisplay)
	}
	if !strings.Contains(joinedDisplay, "err-one") {
		t.Errorf("정제 라인(stderr) 누락: %q", joinedDisplay)
	}
}

// PTY 경로: 원본 라인에는 ANSI가 보존되고, 정제 라인에는 제거된다
// (원본 출력과 화면 표시용 정제 출력의 분리 — 브리프 3.10).
func TestRunAgentWithPtySeparatesRawAndDisplay(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sink := &recordingSink{}
	cmd := exec.Command("sh", "-c", `printf '\033[31mpty-red\033[0m\n'; exit 0`)

	runAgentWithPty(ctx, cancel, cmd, CommandSpec{}, "sh", "test", sink)

	raw, display := sink.snapshot()
	joinedRaw := strings.Join(raw, "|")
	joinedDisplay := strings.Join(display, "|")

	if !strings.Contains(joinedRaw, "\x1b[31m") || !strings.Contains(joinedRaw, "pty-red") {
		t.Errorf("PTY 원본 라인에 ANSI가 보존되지 않음: %q", joinedRaw)
	}
	if strings.ContainsRune(joinedDisplay, '\x1b') {
		t.Errorf("정제 라인에 ANSI 잔존: %q", joinedDisplay)
	}
	if !strings.Contains(joinedDisplay, "pty-red") {
		t.Errorf("정제 라인에 내용 없음: %q", joinedDisplay)
	}
}

// Execute 경로(공개 API)도 싱크를 옵션으로 받는다.
func TestExecuteForwardsSink(t *testing.T) {
	sink := &recordingSink{}
	spec := CommandSpec{Cmd: "sh", Args: []string{"-c", "printf 'wired-line\\n'"}}

	done := make(chan struct{})
	go func() {
		defer close(done)
		Execute(context.Background(), spec, "test", sink)()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Execute가 종료되지 않음")
	}

	_, display := sink.snapshot()
	if !strings.Contains(strings.Join(display, "|"), "wired-line") {
		t.Error("Execute가 싱크를 전달하지 않음")
	}
}

// 싱크 없이도 기존 경로가 그대로 동작한다(호출부 하위 호환).
func TestRunnersWorkWithoutSink(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := exec.Command("sh", "-c", "printf 'plain\\n'")
	res := runAgentDirect(ctx, cancel, cmd, CommandSpec{}, "sh", "test")
	if res.ExitCode != 0 {
		t.Errorf("싱크 없는 직접 경로: ExitCode = %d", res.ExitCode)
	}
}
