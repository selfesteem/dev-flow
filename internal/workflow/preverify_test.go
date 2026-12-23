package workflow

import (
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/model"
)

// P2-1 OnPreVerifyFailed — 로컬 사전 검증 실패 재시도 판정.

// 재시도 예산 내: RetryCount+1, Next=StageBuilder, Requirement에 사전 검증
// 피드백 헤더가 포함되고 Verifier 단계 기록이 생기지 않는다.
func TestOnPreVerifyFailedRetriesBuilder(t *testing.T) {
	e := &Engine{Stage: model.StageBuilder, MaxRetries: 3, Requirement: "원본 요구사항"}
	e.BaseRequirement = "원본 요구사항"

	d := e.OnPreVerifyFailed("sh -c 'php -l broken.php' exit 255\nParse error: syntax error")

	if !d.Retry || d.Abort {
		t.Fatalf("Decision = %+v, want Retry", d)
	}
	if d.Next != model.StageBuilder || e.Stage != model.StageBuilder {
		t.Errorf("Next/Stage = %v/%v, want builder", d.Next, e.Stage)
	}
	if e.RetryCount != 1 {
		t.Errorf("RetryCount = %d, want 1", e.RetryCount)
	}
	if !strings.Contains(e.Requirement, "[로컬 사전 검증 실패 피드백]") {
		t.Errorf("Requirement에 사전 검증 피드백 없음: %q", e.Requirement)
	}
	if !strings.Contains(e.Requirement, "php -l") {
		t.Errorf("Requirement에 실패 본문 없음: %q", e.Requirement)
	}
	if _, ok := e.StepByKind(StepVerifier); ok {
		t.Error("Verifier 단계 기록이 생김(Verifier 미실행이어야 함)")
	}
	if len(e.AttemptHistory) != 1 || e.AttemptHistory[0].Kind != AttemptKindPreVerify {
		t.Errorf("AttemptHistory = %+v, want preverify 1건", e.AttemptHistory)
	}
}

// 예산 소진: Abort=true — 기존 [다시 시도]/[중단] UI로 간다.
func TestOnPreVerifyFailedExhaustsBudget(t *testing.T) {
	e := &Engine{Stage: model.StageBuilder, MaxRetries: 1, Requirement: "R"}
	e.BaseRequirement = "R"
	e.RetryCount = 1 // 예산 1회 이미 사용

	d := e.OnPreVerifyFailed("cmd exit 1")
	if d.Retry || !d.Abort {
		t.Fatalf("Decision = %+v, want Abort", d)
	}
	if e.RetryCount != 2 { // 초과 시도도 카운트 (OnVerifierDone과 동일)
		t.Errorf("RetryCount = %d, want 2", e.RetryCount)
	}
	if !strings.Contains(e.Requirement, "[로컬 사전 검증 실패 피드백]") {
		t.Errorf("예산 소건 시에도 재구성 필요: %q", e.Requirement)
	}
}

// FailurePreVerify는 재시도를 허용한다.
func TestPreVerifyFailureKindAllowsRetry(t *testing.T) {
	p := DefaultRetryPolicy(3)
	if !p.AllowRetry(FailurePreVerify) {
		t.Error("AllowRetry(FailurePreVerify) = false, want true")
	}
}
