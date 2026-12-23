package agent

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
)

// P2-1 RunPreVerify — 로컬 사전 검증 게이트 단위 테스트.

// stopOnFirstFailure면 첫 실패에서 멈추고, 출력은 stdout+stderr 합집합에서
// ANSI가 제거된 형태로 보존된다.
func TestRunPreVerifyStopsOnFirstFailure(t *testing.T) {
	cfg := config.PreVerifyConfig{
		Enabled:            true,
		StopOnFirstFailure: true,
		TimeoutSeconds:     10,
		Commands:           []string{"true", `sh -c "echo bad; exit 2"`, "echo never"},
	}

	res := RunPreVerify(context.Background(), cfg)

	if len(res.Commands) != 2 {
		t.Fatalf("결과 개수 = %d, want 2 (첫 실패에서 중단): %+v", len(res.Commands), res.Commands)
	}
	if res.Passed() {
		t.Error("Passed = true, want false")
	}
	second := res.Commands[1]
	if second.ExitCode != 2 {
		t.Errorf("두 번째 명령 ExitCode = %d, want 2", second.ExitCode)
	}
	if !strings.Contains(second.Output, "bad") {
		t.Errorf("출력에 실패 원인 누락: %q", second.Output)
	}
	for _, c := range res.Commands {
		if strings.Contains(c.Command, "echo never") {
			t.Error("중단 이후 명령이 실행됨")
		}
	}
}

// stopOnFirstFailure=false면 모든 명령을 실행한다.
func TestRunPreVerifyRunsAllWithoutStop(t *testing.T) {
	cfg := config.PreVerifyConfig{
		Enabled:            true,
		StopOnFirstFailure: false,
		TimeoutSeconds:     10,
		Commands:           []string{"false", "echo ok"},
	}

	res := RunPreVerify(context.Background(), cfg)
	if len(res.Commands) != 2 {
		t.Fatalf("결과 개수 = %d, want 2: %+v", len(res.Commands), res.Commands)
	}
	if res.Commands[1].ExitCode != 0 || !strings.Contains(res.Commands[1].Output, "ok") {
		t.Errorf("두 번째 명령 결과 오류: %+v", res.Commands[1])
	}
}

// 명령별 타임아웃이 걸리면 TimedOut=true, 1초+α 안에 반환되며 sleep 프로세스가 남지 않는다.
func TestRunPreVerifyTimeoutKillsProcessGroup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("프로세스 그룹 종료는 Unix 전용")
	}

	cfg := config.PreVerifyConfig{
		Enabled:            true,
		StopOnFirstFailure: true,
		TimeoutSeconds:     1,
		Commands:           []string{"sleep 30"},
	}

	start := time.Now()
	res := RunPreVerify(context.Background(), cfg)
	elapsed := time.Since(start)

	if len(res.Commands) != 1 || !res.Commands[0].TimedOut {
		t.Fatalf("TimedOut 미감지: %+v", res.Commands)
	}
	if elapsed > 4*time.Second {
		t.Errorf("반환까지 %v — 타임아웃(1s)+WaitDelay(3s) 이내여야 함", elapsed)
	}
	// sleep 프로세스가 남아 있으면 안 된다(프로세스 그룹 종료 확인).
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		out, _ := exec.Command("pgrep", "-f", "sleep 30").Output()
		if strings.TrimSpace(string(out)) == "" {
			return // 정리 확인
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("타임아웃 후 sleep 프로세스가 남아 있음(프로세스 그룹 미종료)")
}

// 전부 통과하면 Passed=true다.
func TestRunPreVerifyAllPassed(t *testing.T) {
	cfg := config.PreVerifyConfig{
		Enabled:        true,
		TimeoutSeconds: 10,
		Commands:       []string{"echo one", "true"},
	}
	res := RunPreVerify(context.Background(), cfg)
	if !res.Passed() {
		t.Errorf("Passed = false, want true: %+v", res.Commands)
	}
	if _, failed := res.Failed(); failed {
		t.Error("Failed()가 실패를 보고함")
	}
}
