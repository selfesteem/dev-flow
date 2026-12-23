package agent

import (
	"context"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
)

func TestRunCaptureEcho(t *testing.T) {
	if ActivePid() != 0 {
		t.Fatal("precondition")
	}
	res, err := RunCapture(context.Background(), config.AgentConfig{Cmd: "printf", Args: []string{"%s", "{prompt}"}}, "hi")
	if err != nil || res.Stdout != "hi" || res.ExitCode != 0 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if ActivePid() != 0 {
		t.Errorf("ActivePid = %d", ActivePid())
	}
}

func TestRunCaptureStripsANSIAndExitCode(t *testing.T) {
	res, err := RunCapture(context.Background(), config.AgentConfig{Cmd: "sh", Args: []string{"-c", `printf '\033[38;5;99mX\033[0m'; echo bad >&2; exit 3`}}, "")
	if err != nil || res.Stdout != "X" || res.ExitCode != 3 || res.Stderr != "bad\n" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestRunCaptureContextCancel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := RunCapture(ctx, config.AgentConfig{Cmd: "sleep", Args: []string{"5"}}, "")
	if err == nil {
		t.Fatal("에러 기대")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("반환 지연 %v", d)
	}
}
