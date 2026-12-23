package workflow

import (
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/model"
)

// P2-2 단계 제한시간/사용자 강제 종료 판정.

func TestTimeoutFailureAllowsRetry(t *testing.T) {
	if !DefaultRetryPolicy(3).AllowRetry(FailureTimeout) {
		t.Error("AllowRetry(FailureTimeout) = false, want true")
	}
}

func TestOnTimeoutBuilderRetriesWithHeader(t *testing.T) {
	e := &Engine{Stage: model.StageBuilder, MaxRetries: 3, Requirement: "원본", BaseRequirement: "원본"}

	d := e.OnTimeout("builder", 90, " defender output\n마지막 줄")

	if !d.Retry || d.Abort || d.Next != model.StageBuilder || e.Stage != model.StageBuilder {
		t.Fatalf("Decision = %+v, Stage = %v, want builder retry", d, e.Stage)
	}
	if e.RetryCount != 1 {
		t.Errorf("RetryCount = %d, want 1", e.RetryCount)
	}
	if !strings.Contains(e.Requirement, "[실행 시간 초과 — builder 90초]") || !strings.Contains(e.Requirement, "마지막 줄") {
		t.Errorf("피드백 누락: %q", e.Requirement)
	}
	if len(e.AttemptHistory) != 1 || e.AttemptHistory[0].Kind != AttemptKindTimeout {
		t.Errorf("AttemptHistory = %+v, want timeout 1건", e.AttemptHistory)
	}
	if _, ok := e.StepByKind(StepVerifier); ok {
		t.Error("Verifier 단계 기록이 생김")
	}
}

func TestOnTimeoutVerifierRetriesFromBuilder(t *testing.T) {
	e := &Engine{Stage: model.StageVerifier, MaxRetries: 3, Requirement: "R"}

	d := e.OnTimeout("verifier", 30, "timeout")

	if !d.Retry || d.Next != model.StageBuilder || e.Stage != model.StageBuilder {
		t.Fatalf("Decision = %+v, Stage = %v, want builder retry", d, e.Stage)
	}
}

func TestOnTimeoutExhaustsBudget(t *testing.T) {
	e := &Engine{Stage: model.StageBuilder, MaxRetries: 1, RetryCount: 1, Requirement: "R"}

	d := e.OnTimeout("builder", 10, "out")

	if d.Retry || !d.Abort || d.PolicyRejected {
		t.Fatalf("Decision = %+v, want Abort(예산 소진)", d)
	}
	if e.RetryCount != 2 { // 초과 시도도 카운트
		t.Errorf("RetryCount = %d, want 2", e.RetryCount)
	}
	if !strings.Contains(e.Requirement, "[실행 시간 초과 — builder 10초]") {
		t.Errorf("예산 소진 시에도 피드백 재구성 필요: %q", e.Requirement)
	}
}

// Architect/Planner는 crash 경로 재사용 — 예산을 소진하지 않고 선택 대기.
func TestOnTimeoutArchitectReusesCrashDecision(t *testing.T) {
	for _, stage := range []string{"architect", "planner"} {
		e := &Engine{Stage: model.StageArchitect, MaxRetries: 3, RetryCount: 1, Requirement: "R"}

		d := e.OnTimeout(stage, 120, "out")

		if d.Retry || !d.Abort || d.PolicyRejected {
			t.Errorf("%s: Decision = %+v, want Abort(crash 경로)", stage, d)
		}
		if e.PendingDecision != PendingCrash+":architect" {
			t.Errorf("%s: PendingDecision = %q, want crash:architect", stage, e.PendingDecision)
		}
		if e.RetryCount != 1 || e.Requirement != "R" {
			t.Errorf("%s: 예산/요구사항이 변경됨 retry=%d req=%q", stage, e.RetryCount, e.Requirement)
		}
	}
}
