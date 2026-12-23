//go:build agy_smoke

// agy_verifier_config_test T5 — 실제 agy(Antigravity CLI) 실행 스모크 통합 테스트.
// 기본 go test는 외부 CLI·네트워크에 의존하지 않는다(agy_smoke 빌드 태그로 분리).
// 실행: go test -tags agy_smoke ./internal/agent/ -run AgySmoke -v
package agent

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
)

// agySmokeVerifierConfig는 사용자가 .dev-flow/config.json에 설정한 verifier
// 블록(cmd=agy, args=[-p,{prompt},--dangerously-skip-permissions], usePty=false)과 동일하다.
func agySmokeVerifierConfig() config.AgentConfig {
	return config.AgentConfig{
		Name:   "Antigravity CLI",
		Cmd:    "agy",
		Args:   []string{"-p", "{prompt}", "--dangerously-skip-permissions"},
		UsePty: false,
	}
}

const agySmokePrompt = `코드를 수정하지 말 것. 아래 JSON 객체만 그대로 출력하라 (다른 텍스트·설명 금지): {"passed":true,"issues":[],"fix_requests":[],"evidence":"smoke"}`

// TestAgySmokeRawExec — Verifier와 같은 형태의 명령줄을 원시 실행해
// 종료 코드·판정 JSON·ANSI 오염(usePty=false)·응답 시간을 검사한다.
func TestAgySmokeRawExec(t *testing.T) {
	if _, err := exec.LookPath("agy"); err != nil {
		t.Skipf("agy 미설치 — 스모크 생략: %v", err)
	}

	// 저장소 오염 방지 — 실행 디렉터리를 임시로 잡는다.
	t.Chdir(t.TempDir())

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	start := time.Now()
	cmd := exec.CommandContext(ctx, "agy", "-p", agySmokePrompt, "--dangerously-skip-permissions")
	var out bytes.Buffer
	cmd.Stdout = &out
	runErr := cmd.Run()
	elapsed := time.Since(start)
	t.Logf("응답 시간: %s, stdout %d바이트", elapsed, out.Len())

	exitCode := 0
	if runErr != nil {
		ee, ok := runErr.(*exec.ExitError)
		if !ok {
			t.Fatalf("agy 실행 실패(시작 오류): %v", runErr)
		}
		exitCode = ee.ExitCode()
	}
	if exitCode != 0 {
		t.Fatalf("종료 코드 = %d, want 0. stdout:\n%s", exitCode, out.String())
	}

	// ANSI 제어 시퀀스 오염 — 계약은 "필터 후 판정이 살아남는 것"이므로
	// 오염 자체는 기록만 한다(향후 agy가 진행 표시를 추가해도 필터가 처리).
	if n := strings.Count(out.String(), "\x1b"); n > 0 {
		t.Logf("주의: 원시 stdout에 ESC 시퀀스 %d건 — stripHarmfulAnsi/ParseVerdict로 정상 처리되는지 아래 단언이 담당", n)
	}

	// 파이프라인과 동일한 규칙: 라인별 stripHarmfulAnsi → ParseVerdict.
	lines := make([]string, 0, 8)
	for _, l := range strings.Split(strings.TrimRight(out.String(), "\n"), "\n") {
		lines = append(lines, stripHarmfulAnsi(l))
	}
	v := ParseVerdict(lines)
	if !v.Passed || v.FoundBy != VerdictFoundJSON {
		t.Fatalf("스모크 판정 실패: Verdict = %+v, want Passed/json. 원본 출력:\n%s", v, out.String())
	}
}

// TestAgySmokeRunCapture — 어댑터(CommandSpec) → RunCapture → ParseVerdict
// 전체 경로를 agy verifier 설정으로 검증한다(설정 파일 로드 이후의 실행 계약).
func TestAgySmokeRunCapture(t *testing.T) {
	if _, err := exec.LookPath("agy"); err != nil {
		t.Skipf("agy 미설치 — 스모크 생략: %v", err)
	}

	t.Chdir(t.TempDir())

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	start := time.Now()
	res, err := RunCapture(ctx, agySmokeVerifierConfig(), agySmokePrompt)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("RunCapture 오류: %v", err)
	}
	t.Logf("응답 시간: %s, stdout %d바이트, stderr %d바이트", elapsed, len(res.Stdout), len(res.Stderr))

	if res.ExitCode != 0 {
		t.Fatalf("종료 코드 = %d, want 0. stdout:\n%s\nstderr:\n%s", res.ExitCode, res.Stdout, res.Stderr)
	}

	v := ParseVerdict(strings.Split(strings.TrimRight(res.Stdout, "\n"), "\n"))
	if !v.Passed || v.FoundBy != VerdictFoundJSON {
		t.Fatalf("RunCapture 판정 실패: Verdict = %+v, want Passed/json. stdout:\n%s", v, res.Stdout)
	}
}
