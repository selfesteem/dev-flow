package workflow

import (
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/model"
)

// CanTransit 전이표 — 실제 파이프라인 동작(Stage1 고정)을 규칙으로 기술한다.
func TestCanTransitMatrix(t *testing.T) {
	allowed := [][2]model.Stage{
		{model.StageConfigWizard, model.StageIdle},
		{model.StageIdle, model.StageArchitect},
		{model.StageIdle, model.StageIdle},
		{model.StageIdle, model.StageBuilder},  // 세션 재개(새 실행)
		{model.StageIdle, model.StageHITL},     // 세션 재개(새 실행)
		{model.StageIdle, model.StageVerifier}, // 세션 재개(새 실행)
		{model.StageArchitect, model.StageHITL},
		{model.StageHITL, model.StageBuilder},
		{model.StageHITL, model.StageIdle},
		{model.StageBuilder, model.StageVerifier},
		{model.StageBuilder, model.StageArchitect}, // 크래시 재시도
		{model.StageVerifier, model.StageBuilder},  // 재시도
		{model.StageVerifier, model.StageConfirmCommit},
		{model.StageVerifier, model.StageIdle}, // gitAutoCommit=false
		{model.StageConfirmCommit, model.StageConfirmPush},
		{model.StageConfirmCommit, model.StageIdle}, // 커밋 생략
		{model.StageConfirmPush, model.StageIdle},
	}
	for _, p := range allowed {
		if !CanTransit(p[0], p[1]) {
			t.Errorf("허용 전이가 거부됨: %v → %v", p[0], p[1])
		}
	}

	forbidden := [][2]model.Stage{
		{model.StageIdle, model.StageConfirmPush},
		{model.StageIdle, model.StageConfirmCommit},
		{model.StageHITL, model.StageVerifier},
		{model.StageArchitect, model.StageBuilder},
		{model.StageArchitect, model.StageIdle},
		{model.StageBuilder, model.StageHITL},
		{model.StageVerifier, model.StageArchitect},
		{model.StageVerifier, model.StageHITL},
		{model.StageConfirmPush, model.StageBuilder},
		{model.StageConfigWizard, model.StageArchitect},
	}
	for _, p := range forbidden {
		if CanTransit(p[0], p[1]) {
			t.Errorf("금지 전이가 허용됨: %v → %v", p[0], p[1])
		}
	}
}

func TestOnArchitectDoneSuccessGoesToHITL(t *testing.T) {
	e := &Engine{Stage: model.StageArchitect, MaxRetries: 3}

	d := e.OnArchitectDone(0)

	if d.Next != model.StageHITL || d.Retry || d.Abort {
		t.Errorf("Decision = %+v, want Next=HITL 무재시도", d)
	}
	if e.Stage != model.StageHITL {
		t.Errorf("Engine.Stage = %v, want HITL (단일 출처 갱신)", e.Stage)
	}
}

// Architect 크래시는 기존 동작상 전이 없음(정지) — 재시도도 중단도 아니다.
func TestOnArchitectDoneCrashStays(t *testing.T) {
	e := &Engine{Stage: model.StageArchitect, MaxRetries: 3}

	d := e.OnArchitectDone(-1)

	if d.Retry || d.Abort {
		t.Errorf("Decision = %+v, want 무재시도·무중단 (기존 동작 유지)", d)
	}
	if d.Next != model.StageArchitect {
		t.Errorf("Next = %v, want Architect(유지)", d.Next)
	}
}

func TestOnVerifierDonePassedRoutesByGitAutoCommit(t *testing.T) {
	e := &Engine{Stage: model.StageVerifier, MaxRetries: 3, GitAutoCommit: true}
	d := e.OnVerifierDone(0, true, "")
	if d.Next != model.StageConfirmCommit || d.Retry || d.Abort {
		t.Errorf("autoCommit=true: Decision = %+v, want Next=ConfirmCommit", d)
	}

	e2 := &Engine{Stage: model.StageVerifier, MaxRetries: 3, GitAutoCommit: false}
	d2 := e2.OnVerifierDone(0, true, "")
	if d2.Next != model.StageIdle || d2.Retry || d2.Abort {
		t.Errorf("autoCommit=false: Decision = %+v, want Next=Idle", d2)
	}
}

// 기존 형식 스냅샷: "\n\n[검증 버그 리포트 - 재시도 %d/%d]:\n{출력}" (mainmodel 원본과 동일).
func TestOnVerifierDoneFailedRetriesBuilderWithExactFeedback(t *testing.T) {
	e := &Engine{
		Stage:       model.StageVerifier,
		MaxRetries:  3,
		Requirement: "원본 요구사항",
	}

	d := e.OnVerifierDone(0, false, "이슈: X 미구현\n증거: 실패")

	want := "\n\n[검증 버그 리포트 - 재시도 1/3]:\n이슈: X 미구현\n증거: 실패"
	if !d.Retry || d.Abort {
		t.Errorf("Decision = %+v, want 재시도", d)
	}
	if d.Next != model.StageBuilder {
		t.Errorf("Next = %v, want Builder", d.Next)
	}
	if d.Feedback != want {
		t.Errorf("Feedback = %q, want %q", d.Feedback, want)
	}
	if e.RetryCount != 1 {
		t.Errorf("RetryCount = %d, want 1", e.RetryCount)
	}
	if e.Requirement != "원본 요구사항"+want {
		t.Errorf("Requirement 누적 불일치:\n got %q\nwant %q", e.Requirement, "원본 요구사항"+want)
	}
}

// 예산 소진: RetryCount == MaxRetries 상태에서 또 실패하면 즉시 중단(Aborted).
func TestOnVerifierDoneExceedsMaxRetriesAborts(t *testing.T) {
	e := &Engine{Stage: model.StageVerifier, MaxRetries: 3, RetryCount: 3}

	d := e.OnVerifierDone(0, false, "출력")

	if !d.Abort || d.Retry {
		t.Errorf("Decision = %+v, want Abort", d)
	}
	if e.RetryCount != 4 {
		t.Errorf("RetryCount = %d, want 4 (초과 시도도 카운트)", e.RetryCount)
	}
}

// Verifier 크래시(exit≠0)는 별도 형식 "[검증 실패 피드백]"을 사용한다.
func TestOnVerifierDoneCrashUsesCrashFeedback(t *testing.T) {
	e := &Engine{Stage: model.StageVerifier, MaxRetries: 3, Requirement: "원본"}

	d := e.OnVerifierDone(-1, false, "panic: boom")

	want := "\n\n[검증 실패 피드백]:\npanic: boom"
	if !d.Retry || d.Next != model.StageBuilder {
		t.Errorf("Decision = %+v, want Builder 재시도", d)
	}
	if d.Feedback != want {
		t.Errorf("Feedback = %q, want %q", d.Feedback, want)
	}
}

// Builder 크래시 → Architect 재시도, 형식 "[빌드 에러 로그 피드백]" (기존 동작 유지).
func TestOnBuilderCrashRetriesArchitectWithExactFeedback(t *testing.T) {
	e := &Engine{Stage: model.StageBuilder, MaxRetries: 3, Requirement: "원본"}

	d := e.OnBuilderCrash("build failed: boom", false)

	want := "\n\n[빌드 에러 로그 피드백]:\nbuild failed: boom"
	if !d.Retry || d.Next != model.StageArchitect {
		t.Errorf("Decision = %+v, want Architect 재시도", d)
	}
	if d.Feedback != want {
		t.Errorf("Feedback = %q, want %q", d.Feedback, want)
	}
	if e.RetryCount != 1 {
		t.Errorf("RetryCount = %d, want 1", e.RetryCount)
	}
}

func TestOnBuilderCrashExceedsMaxRetriesAborts(t *testing.T) {
	e := &Engine{Stage: model.StageBuilder, MaxRetries: 2, RetryCount: 2}

	d := e.OnBuilderCrash("err", false)

	if !d.Abort || d.Retry {
		t.Errorf("Decision = %+v, want Abort", d)
	}
}

// Stage5 T3 — Architect 출력 스키마 실패 판정: 재시도(VerificationFailed 의미) 후
// 예산 소진 시 중단이 아니라 HITL(수동 수정 안내)로 보낸다.
func TestOnArchitectPlanInvalidRetriesThenHITL(t *testing.T) {
	e := &Engine{Stage: model.StageArchitect, MaxRetries: 2, Requirement: "원본"}

	d := e.OnArchitectPlanInvalid("JSON 파싱 실패: unexpected token")

	if !d.Retry || d.Next != model.StageArchitect {
		t.Errorf("재시도 판정 = %+v, want Architect Retry", d)
	}
	if !strings.Contains(e.Requirement, "[기획서 스키마 오류 - 재시도 1/2]") {
		t.Errorf("피드백 헤더 누락: %q", e.Requirement)
	}
	if !strings.Contains(e.Requirement, "unexpected token") {
		t.Errorf("오류 원문 누락: %q", e.Requirement)
	}

	// 누적 아님 — behavior_change_2 체계 재사용(직전 결과만)
	e.OnArchitectPlanInvalid("필수 필드 검증 실패: title")
	if strings.Contains(e.Requirement, "unexpected token") {
		t.Errorf("이전 피드백이 누적됨: %q", e.Requirement)
	}

	// 예산 소진 → HITL 진입(중단 아님)
	e2 := &Engine{Stage: model.StageArchitect, MaxRetries: 1, RetryCount: 1, Requirement: "R"}
	d2 := e2.OnArchitectPlanInvalid("또 다른 오류")
	if d2.Retry || d2.Abort {
		t.Errorf("소진 판정 = %+v, want 무재시도·무중단(HITL 안내)", d2)
	}
	if d2.Next != model.StageHITL || e2.Stage != model.StageHITL {
		t.Errorf("소진 후 진로 = %v/%v, want HITL", d2.Next, e2.Stage)
	}
	// 소진 시점에도 원문 보존 등 후속 조치는 호출부 책임 — Requirement는 유지
	if e2.Requirement != "R" {
		t.Errorf("소진 판정이 Requirement를 변경함: %q", e2.Requirement)
	}
}
