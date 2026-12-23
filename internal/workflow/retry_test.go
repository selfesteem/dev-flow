package workflow

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/selfesteem/dev-flow/internal/model"
)

// Stage4 T3 — 재시도 정책 명시화 (브리프 3.6).
// 기존 3개 하드코딩 재시도 경로를 정책 객체로 대체한다.

func TestClassifyFailureKinds(t *testing.T) {
	cases := []struct {
		name     string
		kind     StepKind
		exitCode int
		passed   bool
		errLog   string
		want     FailureKind
	}{
		{"통과는 실패 아님", StepVerifier, 0, true, "", FailureNone},
		{"exit 0 + 미통과 = 검증 실패", StepVerifier, 0, false, "이슈: X", FailureVerificationFailed},
		{"exit != 0 = 프로세스 크래시", StepBuilder, -1, false, "panic: boom", FailureProcessCrash},
		{"일반 종료 코드도 크래시", StepVerifier, 2, false, "boom", FailureProcessCrash},
		{"스폰 실패 = 설정 오류", StepBuilder, -1, false, "failed to start command: exec: nope: executable file not found", FailureConfigError},
		{"커맨드 빌드 실패도 설정 오류", StepBuilder, -1, false, "failed to build command: unknown flag", FailureConfigError},
	}
	for _, c := range cases {
		if got := Classify(c.kind, c.exitCode, c.passed, c.errLog); got != c.want {
			t.Errorf("%s: Classify = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestRetryPolicyAllowRetry(t *testing.T) {
	p := DefaultRetryPolicy(3)
	allowed := []FailureKind{FailureNone, FailureVerificationFailed, FailureProcessCrash, FailureTimeout}
	for _, fk := range allowed {
		if !p.AllowRetry(fk) {
			t.Errorf("AllowRetry(%v) = false, want true", fk)
		}
	}
	denied := []FailureKind{FailureUserCancel, FailureConfigError}
	for _, fk := range denied {
		if p.AllowRetry(fk) {
			t.Errorf("AllowRetry(%v) = true, want false (재시도 불가 유형)", fk)
		}
	}
}

func TestEffectivePolicyDefaultsMatchMaxRetries(t *testing.T) {
	// Policy 미설정(제로) Engine은 MaxRetries를 MaxAttemptsPerStep으로, 2를
	// IdenticalFailureThreshold로 사용한다(행동 호환 — 기존 MaxRetries=3).
	e := &Engine{MaxRetries: 3}
	p := e.EffectivePolicy()
	if p.MaxAttemptsPerStep != 3 || p.IdenticalFailureThreshold != 2 {
		t.Errorf("EffectivePolicy = %+v, want {3 2}", p)
	}
}

// behavior_change_1: Builder 크래시 재시도 조건화.
// 기획서 존재(호출부 전달) + HITL 승인 기록(Engine Steps) → Builder만 재시도,
// 미충족 → 기존 경로(Architect).
func TestOnBuilderCrashConditionalRetryTarget(t *testing.T) {
	// 조건 미충족(기획서 부재) → 기존 경로 유지
	e := &Engine{Stage: model.StageBuilder, MaxRetries: 3, Requirement: "원본"}
	e.ApproveStep(StepHITL)
	d := e.OnBuilderCrash("boom", false)
	if !d.Retry || d.Next != model.StageArchitect {
		t.Errorf("기획서 부재: Decision = %+v, want Architect 재시도 (기존 경로)", d)
	}

	// 조건 미충족(승인 기록 없음) → 기존 경로 유지
	e2 := &Engine{Stage: model.StageBuilder, MaxRetries: 3, Requirement: "원본"}
	d2 := e2.OnBuilderCrash("boom", true)
	if !d2.Retry || d2.Next != model.StageArchitect {
		t.Errorf("미승인: Decision = %+v, want Architect 재시도 (기존 경로)", d2)
	}

	// 조건 충족(기획서 존재 + 승인) → Builder만 재시도
	e3 := &Engine{Stage: model.StageBuilder, MaxRetries: 3, Requirement: "원본"}
	e3.ApproveStep(StepHITL)
	d3 := e3.OnBuilderCrash("boom", true)
	if !d3.Retry || d3.Next != model.StageBuilder {
		t.Errorf("승인+기획서: Decision = %+v, want Builder 재시도", d3)
	}
}

// behavior_change_2: 재시도 피드백은 직전 실행 결과만 — 전체 이력 누적 제거.
// Requirement = BaseRequirement + 직전 피드백으로 재구성된다.
func TestRetryFeedbackReplacesNotAccumulates(t *testing.T) {
	e := &Engine{Stage: model.StageVerifier, MaxRetries: 3, Requirement: "원본"}

	e.OnVerifierDone(0, false, "첫번째실패내용")
	e.OnVerifierDone(0, false, "두번째실패내용")

	if !strings.Contains(e.Requirement, "두번째실패내용") {
		t.Errorf("Requirement에 직전 피드백 없음: %q", e.Requirement)
	}
	// 이전 피드백 원문 블록은 누적되지 않는다. 이전 시도의 이슈는 [이전 시도 요약]의
	// 한 줄로만 남는다(attempt_history.go — 재시도 진동 방지).
	if strings.Contains(e.Requirement, "[검증 버그 리포트 - 재시도 1/3]") {
		t.Errorf("Requirement에 이전 피드백 블록이 누적됨(behavior_change_2 위반): %q", e.Requirement)
	}
	if n := strings.Count(e.Requirement, "첫번째실패내용"); n != 1 || !strings.Contains(e.Requirement, "- 시도 1 (검증 실패): 첫번째실패내용\n") {
		t.Errorf("이전 시도는 요약 한 줄로만 있어야 함(%d회): %q", n, e.Requirement)
	}
	if e.BaseRequirement != "원본" {
		t.Errorf("BaseRequirement = %q, want 원본", e.BaseRequirement)
	}
}

// 피드백에 실행 로그 경로가 첨부된다(리스크 완화: 전체 이력 참조 가능).
// LastLogPath 미설정 시 기존 형식 그대로(Stage3 스냅샷 유지).
func TestRetryFeedbackAttachesLogPath(t *testing.T) {
	e := &Engine{Stage: model.StageVerifier, MaxRetries: 3, Requirement: "원본"}
	e.LastLogPath = "logs/executions/exec_1700000000_ab3f.log"

	d := e.OnVerifierDone(0, false, "이슈: X")

	want := "\n\n[검증 버그 리포트 - 재시도 1/3]:\n실행 로그: logs/executions/exec_1700000000_ab3f.log\n이슈: X"
	if d.Feedback != want {
		t.Errorf("Feedback = %q\nwant %q", d.Feedback, want)
	}
}

// 동일 오류 지문 추적 — IdenticalFailureThreshold(2)회 연속 동일 실패 시
// 조기 중단 근거를 제공한다(자동 중단이 아닌 근거).
func TestIdenticalFailureTracking(t *testing.T) {
	e := &Engine{MaxRetries: 3}
	if e.EarlyAbortAdvised() {
		t.Error("실패 기록 전에 조기 중단 근거가 있으면 안 됨")
	}

	fp := FailureFingerprint([]string{"같은 에러", "동일한 증거"})
	e.RecordFailure(fp)
	if e.EarlyAbortAdvised() {
		t.Error("1회 실패로는 근거 없음 (threshold=2)")
	}
	e.RecordFailure(fp)
	if !e.EarlyAbortAdvised() {
		t.Error("동일 지문 2회 연속 — 근거 있어야 함")
	}

	// 다른 지문 → 연속 카운트 리셋
	e.RecordFailure(FailureFingerprint([]string{"다른 에러"}))
	if e.EarlyAbortAdvised() {
		t.Error("다른 지문 도착 후 근거가 리셋되어야 함")
	}
}

// 지문 해시: 내용에 민감하고, 마지막 N줄 이전 변화에는 둔감해야 한다.
func TestFailureFingerprintTail(t *testing.T) {
	full := make([]string, 15)
	for i := range full {
		full[i] = "line"
	}
	full[14] = "마지막 에러 줄"

	a := FailureFingerprint(full)
	b := FailureFingerprint(full)

	if a != b {
		t.Error("동일 입력에 해시가 달라짐")
	}

	shifted := append([]string{"앞에 새 줄 추가"}, full...) // 앞에 추가 — 마지막 10줄 동일
	c := FailureFingerprint(shifted)
	if a != c {
		t.Errorf("마지막 N줄이 동일하면 해시가 동일해야 함(정규화): %q vs %q", a, c)
	}

	changed := append([]string{}, full...)
	changed[14] = "다른 마지막 줄"
	if FailureFingerprint(changed) == a {
		t.Error("마지막 줄 내용이 다르면 해시가 달라야 함")
	}
}

// 정책 거부 유형은 예산과 무관하게 즉시 중단한다(정책 명시화).
func TestConfigErrorAbortsImmediately(t *testing.T) {
	e := &Engine{Stage: model.StageVerifier, MaxRetries: 3, Requirement: "R"}

	d := e.OnVerifierDone(-1, false, "failed to start command: exec: claude: executable file not found")

	if !d.Abort || d.Retry {
		t.Errorf("ConfigError: Decision = %+v, want 즉시 Abort", d)
	}
	if e.RetryCount != 0 {
		t.Errorf("정책 거부 중단은 재시도 예산을 소진하지 않음: RetryCount = %d", e.RetryCount)
	}
}

// T6 — MaxAttemptsPerStep: 단계별 시도 수가 정책 상한에 도달했는지의 근거 판정.
// 전역 재시도 예산(MaxRetries)과 별개로 단계별 근거를 제공한다(자동 차단 아님 —
// 행동 호환: 기존 전역 예산이 우선).
func TestStepAttemptsExceeded(t *testing.T) {
	e := &Engine{Stage: model.StageBuilder, MaxRetries: 3, Requirement: "R"}
	if e.StepAttemptsExceeded(StepBuilder) {
		t.Error("기록 없는 단계는 초과 아님")
	}

	e.BeginStep(StepBuilder)
	e.RecordExecution(StepBuilder, "opencode", time.Now())
	e.RecordExecution(StepBuilder, "opencode", time.Now())
	if e.StepAttemptsExceeded(StepBuilder) {
		t.Error("2회 시도는 상한 3 미만")
	}
	e.RecordExecution(StepBuilder, "opencode", time.Now())
	if !e.StepAttemptsExceeded(StepBuilder) {
		t.Error("3회 시도는 상한 도달")
	}
}

// I1 회귀: PTY 스폰 실패도 설정 오류다(재시도 무의미).
func TestClassifyPtySpawnFailure(t *testing.T) {
	if got := Classify(StepVerifier, -1, false, "failed to start PTY: open /dev/ptmx: operation not permitted"); got != FailureConfigError {
		t.Errorf("PTY 스폰 실패 분류 = %v, want FailureConfigError", got)
	}
}

// I1 회귀: 정책 거부 중단은 Decision에 사유 플래그를 갖는다 —
// UI가 "최대 초과"와 구별할 수 있어야 한다.
func TestPolicyRejectedCarriesFlag(t *testing.T) {
	e := &Engine{Stage: model.StageVerifier, MaxRetries: 3, Requirement: "R"}
	d := e.OnVerifierDone(-1, false, "failed to start command: exec: claude: executable file not found")
	if !d.Abort || !d.PolicyRejected {
		t.Errorf("정책 거부: Decision = %+v, want Abort+PolicyRejected", d)
	}

	e2 := &Engine{Stage: model.StageVerifier, MaxRetries: 3, Requirement: "R", RetryCount: 3}
	d2 := e2.OnVerifierDone(0, false, "실패")
	if !d2.Abort || d2.PolicyRejected {
		t.Errorf("예산 소진: Decision = %+v, want Abort without PolicyRejected", d2)
	}
}

// A2: 피드백 상한 — 바이트 경계가 룬 중간이면 UTF-8 유효 경계로 내린다.
func TestTruncateFeedbackBoundary(t *testing.T) {
	e := &Engine{}
	body := strings.Repeat("검", 100)    // 300바이트
	got := e.truncateFeedback(body, 34) // 34는 룬 중간 → 33(11루)으로 내려야 함

	if !utf8.ValidString(got) {
		t.Fatalf("절단 결과가 유효 UTF-8이 아님: %q", got)
	}
	if !strings.HasSuffix(got, truncatedFeedbackMarker) {
		t.Fatalf("마커로 끝나지 않음: %q", got)
	}
	trimmed := strings.TrimSuffix(got, truncatedFeedbackMarker)
	if len(trimmed) > 34 || len(trimmed) == 0 {
		t.Fatalf("마커 제외 길이 = %d, want (0,34]: %q", len(trimmed), trimmed)
	}
	if len(trimmed)%3 != 0 {
		t.Fatalf("부분 룬이 남음(길이 %d): %q", len(trimmed), trimmed)
	}
}

// 상한 이하(또는 무제한)는 바이트 단위로 그대로 통과해야 한다(마커 없음).
func TestTruncateFeedbackPassthrough(t *testing.T) {
	e := &Engine{}
	body := "정상 크기 피드백"

	if got := e.truncateFeedback(body, 0); got != body {
		t.Errorf("limit 0 = 무제한인데 변형됨: %q", got)
	}
	if got := e.truncateFeedback(body, len(body)); got != body {
		t.Errorf("정확히 상한 크기인데 변형됨: %q", got)
	}
	if got := e.truncateFeedback(body, -1); got != body {
		t.Errorf("음수 = 무제한인데 변형됨: %q", got)
	}
}

// retryFeedback은 헤더·로그 경로 라인은 보존하고 본문에만 상한을 적용한다.
// Engine 제로값(세션 복구·임베더 경로)은 기존과 동일하게 무제한이다.
func TestRetryFeedbackAppliesCap(t *testing.T) {
	e := &Engine{MaxFeedbackBytes: 40, LastLogPath: "L.log"}
	got := e.retryFeedback("H: ", strings.Repeat("x", 200))

	if !strings.HasPrefix(got, "H: 실행 로그: L.log\n") {
		t.Fatalf("헤더·로그 경로 라인 변형: %q", got)
	}
	if !strings.HasSuffix(got, truncatedFeedbackMarker) {
		t.Fatalf("상한 초과 본문이 마커로 끝나지 않음: %q", got)
	}
	if strings.Count(got, "x") != 40 {
		t.Fatalf("본문이 상한(40)만큼만 남아야 함(%d): %q", strings.Count(got, "x"), got)
	}

	zero := &Engine{} // MaxFeedbackBytes 제로값 = 무제한
	if got := zero.retryFeedback("H: ", strings.Repeat("x", 200)); strings.Contains(got, truncatedFeedbackMarker) || strings.Count(got, "x") != 200 {
		t.Fatalf("제로값 Engine은 무제한이어야 함: %q", got)
	}
}
