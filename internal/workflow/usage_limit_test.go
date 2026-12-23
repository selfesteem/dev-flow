package workflow

import (
	"testing"

	"github.com/selfesteem/dev-flow/internal/model"
)

func TestDetectUsageLimit(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  bool
	}{
		{"claude legacy", []string{"Claude AI usage limit reached|1731300000"}, true},
		{"claude new", []string{"some output", "5-hour limit reached ∙ resets 3pm"}, true},
		{"claude hit limit", []string{"You've hit your limit · resets 3pm (Asia/Seoul)"}, true},
		// claude 2.1.x — "your"와 "limit" 사이에 한도 종류가 끼는 문구
		{"claude session limit", []string{"You've hit your session limit · resets 3pm"}, true},
		{"claude weekly limit", []string{"You’ve hit your weekly limit · resets Mon 9am"}, true},
		{"claude monthly limit", []string{"You've hit your monthly limit — raise it below, or it resets next month"}, true},
		{"claude spend limit", []string{"You've hit your monthly spend limit. See Usage in Settings"}, true},
		{"claude reached model limit", []string{"You've reached your Fable limit for this week. Switch models?"}, true},
		{"claude team budget", []string{"You've hit your team's shared budget. /model to switch models."}, true},
		{"opencode go limit", []string{"OpenCode Go usage limit reached. Switch to a free model"}, true},
		{"api rate limit", []string{`API Error: 429 {"type":"error","error":{"type":"rate_limit_error"}}`}, true},
		{"quota", []string{"Error: insufficient_quota: You exceeded your current quota"}, true},
		{"too many requests", []string{"HTTP 429 Too Many Requests"}, true},
		{"gemini exhausted", []string{"RESOURCE_EXHAUSTED"}, true},
		{"normal failure", []string{"panic: runtime error", "exit status 2"}, false},
		{"empty", nil, false},
		// 오래된 라인(꼬리 범위 밖)은 무시 — 코드 본문 속 "rate limit" 언급 오탐 방지
		{"outside tail", append([]string{"rate limit reached"}, make([]string, usageLimitTail+5)...), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			line, ok := DetectUsageLimit(c.lines)
			if ok != c.want {
				t.Fatalf("DetectUsageLimit(%q) = %v, want %v", c.lines, ok, c.want)
			}
			if ok && line == "" {
				t.Fatal("matched line must be returned")
			}
		})
	}
}

// agy_verifier_config_test T4 — Gemini/Antigravity 계열 한도 문구 감지.
// RESOURCE_EXHAUSTED(언더스코어), quota exceeded 등은 기존 마커로 잡힌다.
// 놓치고 있던 형태: 공백형 "Resource has been exhausted", 문맥 없는 bare "429".
// bare "429"는 숫자·영문자 경계(1429, 4291, L429 오탐 방지)로만 잡는다.
func TestDetectUsageLimitGeminiStyle(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
		want  bool
	}{
		{"gemini underscore status", []string{"APIError: RESOURCE_EXHAUSTED — retry later"}, true},
		{"gemini json error", []string{`{"error":{"code":429,"message":"Quota exceeded","status":"RESOURCE_EXHAUSTED"}}`}, true},
		{"gemini spaced exhausted", []string{"Resource has been exhausted (e.g. check quota)."}, true},
		{"google api error 429", []string{"google api error 429: resource has been exhausted"}, true},
		{"api error bare 429", []string{"API Error: 429"}, true},
		{"http 429 paren", []string{"request failed (429)"}, true},
		{"rate limit reached", []string{"Rate limit reached. Retrying in 60s."}, true},
		{"quota exceeded", []string{"Quota exceeded for project"}, true},
		// 비감지 — 일반 숫자/코드 오탐 방지
		{"line count 4291", []string{"processed 4291 lines"}, false},
		{"prefix 1429", []string{"error 14290"}, false},
		{"identifier L429", []string{"const L429 = 1"}, false},
		{"normal panic", []string{"panic: runtime error: index out of range"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			line, ok := DetectUsageLimit(c.lines)
			if ok != c.want {
				t.Fatalf("DetectUsageLimit(%q) = %v, want %v", c.lines, ok, c.want)
			}
			if ok && line == "" {
				t.Fatal("matched line must be returned")
			}
		})
	}
}

func TestClassifyUsageLimit(t *testing.T) {
	if got := Classify(StepBuilder, 1, false, "Claude AI usage limit reached|123"); got != FailureUsageLimit {
		t.Fatalf("got %v, want FailureUsageLimit", got)
	}
	if NewRetryPolicyAllowsUsage := (RetryPolicy{}).AllowRetry(FailureUsageLimit); NewRetryPolicyAllowsUsage {
		t.Fatal("usage limit must not be auto-retried")
	}
}

func TestPendingDecisionParse(t *testing.T) {
	cases := []struct {
		in        string
		wantKind  string
		wantStage string
	}{
		{"retry:builder", PendingRetry, "builder"},
		{"usage:verifier", PendingUsageLimit, "verifier"},
		{"crash:architect", PendingCrash, "architect"},
		{"builder", "", ""},
		{"", "", ""},
	}
	for _, c := range cases {
		k, s := ParsePendingDecision(c.in)
		if k != c.wantKind || s != c.wantStage {
			t.Errorf("ParsePendingDecision(%q) = (%q,%q), want (%q,%q)", c.in, k, s, c.wantKind, c.wantStage)
		}
	}
}

func TestOnUsageLimitDoesNotConsumeBudget(t *testing.T) {
	e := &Engine{MaxRetries: 3, RetryCount: 1, Requirement: "req"}
	e.OnUsageLimit("verifier")
	if e.RetryCount != 1 || e.Requirement != "req" {
		t.Fatalf("budget/requirement changed: retry=%d req=%q", e.RetryCount, e.Requirement)
	}
	if e.PendingDecision != "usage:verifier" {
		t.Fatalf("PendingDecision = %q", e.PendingDecision)
	}
}

// agy_verifier_config_test T4 — Verifier 비정상 종료 경로.
// (1) agy가 0이 아닌 코드로 종료(일반 크래시) → 크래시 피드백과 함께 Builder
//
//	재시도(mainmodel은 이 Retry=true를 reason=crash 이벤트로 발행).
//
// (2) 명령이 설치되지 않은 경우(cmd 오타 등) → 스폰 실패는 ConfigError로 즉시
//
//	중단(PolicyRejected, 예산 미소진) — 크래시 루프가 아니다.
//
// (3) 크래시 로그가 사용량 한도(Gemini 429 계열)면 UsageLimit으로 분류되어
//
//	자동 재시도하지 않는다.
func TestOnVerifierDoneAgyCrashPaths(t *testing.T) {
	// (1) exit≠0 일반 크래시 → Builder 재시도(크래시 피드백)
	e := &Engine{Stage: model.StageVerifier, MaxRetries: 3, Requirement: "R"}
	d := e.OnVerifierDone(1, false, "agy exited abnormally")
	if !d.Retry || d.Next != model.StageBuilder {
		t.Errorf("exit 1 크래시: Decision = %+v, want Builder 재시도(crash 경로)", d)
	}
	if e.RetryCount != 1 {
		t.Errorf("RetryCount = %d, want 1 (크래시 재시도는 예산 소진)", e.RetryCount)
	}

	// (2) cmd 미설치(스폰 실패) → ConfigError 즉시 중단
	e2 := &Engine{Stage: model.StageVerifier, MaxRetries: 3, Requirement: "R"}
	d2 := e2.OnVerifierDone(-1, false, `failed to start command: exec: "agy-typo": executable file not found in $PATH`)
	if !d2.Abort || d2.Retry || !d2.PolicyRejected {
		t.Errorf("cmd 미설치: Decision = %+v, want Abort+PolicyRejected(ConfigError)", d2)
	}
	if e2.RetryCount != 0 {
		t.Errorf("RetryCount = %d, want 0 (정책 거부는 예산 미소진)", e2.RetryCount)
	}

	// (3) 크래시 로그가 Gemini 한도 문구 → UsageLimit(자동 재시도 금지)
	if got := Classify(StepVerifier, 1, false, "API Error: 429"); got != FailureUsageLimit {
		t.Errorf("Classify(429 크래시) = %v, want FailureUsageLimit", got)
	}
	e3 := &Engine{Stage: model.StageVerifier, MaxRetries: 3, Requirement: "R"}
	d3 := e3.OnVerifierDone(1, false, "API Error: 429 — quota")
	if !d3.Abort || !d3.PolicyRejected || e3.RetryCount != 0 {
		t.Errorf("한도 크래시: Decision = %+v RetryCount = %d, want 정책 거부(예산 보존)", d3, e3.RetryCount)
	}
}

func TestDetectCapacityError(t *testing.T) {
	agy503 := "transport error (Unavailable, HTTP 503): No capacity available for model gemini-4-hydrogen-high on the server: UNAVAILABLE (code 503)"
	pad := make([]string, 25)
	for i := range pad {
		pad[i] = "ok"
	}
	tests := []struct {
		name  string
		lines []string
		want  bool
	}{
		{"agy no capacity", []string{"x", agy503}, true},
		{"unavailable code 503만", []string{"rpc: UNAVAILABLE (code 503): busy"}, true},
		{"claude overloaded", []string{`{"type":"error","error":{"type":"overloaded_error"}}`}, true},
		{"웹 응답 503", []string{"GET /api returned 503"}, false},
		{"HTTP 503 본문", []string{"HTTP 503 Service Unavailable"}, false},
		{"줄 번호 503", []string{"line 503"}, false},
		{"꼬리 20줄 밖", append([]string{agy503}, pad...), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, got := DetectCapacityError(tt.lines); got != tt.want {
				t.Errorf("DetectCapacityError = %v, want %v", got, tt.want)
			}
		})
	}
}

// agy 내부 로그(2026-11-25)의 실제 한도 문구 — 기존 마커로 잡혀야 한다(회귀 고정).
func TestDetectUsageLimitAgyQuota(t *testing.T) {
	line := "transport error (ResourceExhausted, HTTP 429): Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 136h14m47s.: RESOURCE_EXHAUSTED (code 429)"
	if _, ok := DetectUsageLimit([]string{line}); !ok {
		t.Error("agy 429 문구 미감지")
	}
}
