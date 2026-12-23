package workflow

import (
	"testing"

	"github.com/selfesteem/dev-flow/internal/model"
)

// Architect/Planner 비정상 종료 — 자동 재시도 없이 사용자 선택 대기(예산·Requirement 불변).
func TestOnArchitectCrashPendsWithoutBudget(t *testing.T) {
	e := &Engine{Stage: model.StageArchitect, MaxRetries: 3, RetryCount: 1, Requirement: "req"}
	d := e.OnArchitectCrash("panic: boom")
	if !d.Abort || d.PolicyRejected || d.Retry {
		t.Fatalf("decision = %+v, want Abort(선택 대기)", d)
	}
	if e.PendingDecision != "crash:architect" {
		t.Errorf("PendingDecision = %q, want crash:architect", e.PendingDecision)
	}
	if e.RetryCount != 1 || e.Requirement != "req" || e.Stage != model.StageArchitect {
		t.Errorf("상태 변경됨: retry=%d req=%q stage=%v", e.RetryCount, e.Requirement, e.Stage)
	}
}

// 스폰 실패 같은 구성 오류는 재시도가 무의미하므로 즉시 중단한다.
func TestOnArchitectCrashConfigErrorRejects(t *testing.T) {
	e := &Engine{Stage: model.StageArchitect, MaxRetries: 3}
	d := e.OnArchitectCrash(`failed to start command: exec: "nope": executable file not found in $PATH`)
	if !d.Abort || !d.PolicyRejected {
		t.Fatalf("decision = %+v, want PolicyRejected", d)
	}
	if e.PendingDecision != "" {
		t.Errorf("PendingDecision = %q, want empty", e.PendingDecision)
	}
}
