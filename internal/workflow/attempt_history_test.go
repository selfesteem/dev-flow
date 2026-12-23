package workflow

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/selfesteem/dev-flow/internal/model"
)

const testSummaryHeader = "\n\n[이전 시도 요약 — 아래 문제는 이전 시도에서 지적된 것이다. 이미 해결한 문제가 다시 깨지지 않게 하라]:\n"

func newVerifierEngine(max int) *Engine {
	return &Engine{Stage: model.StageVerifier, MaxRetries: max, Requirement: "원본"}
}

// 이전 시도가 없으면 섹션을 넣지 않는다 — 첫 재시도 프롬프트는 기존과 동일.
func TestFirstRetryPromptUnchanged(t *testing.T) {
	e := newVerifierEngine(3)
	e.OnVerifierDone(0, false, "실패A")
	if e.Requirement != "원본\n\n[검증 버그 리포트 - 재시도 1/3]:\n실패A" {
		t.Fatalf("Requirement = %q", e.Requirement)
	}
}

// 요약에는 직전 이전의 시도만, 직전은 피드백 본문으로만 들어간다.
func TestSecondRetryIncludesPreviousAttemptOnly(t *testing.T) {
	e := newVerifierEngine(3)
	e.NoteVerdictIssues([]string{"이슈1", "이슈2"}, nil)
	e.OnVerifierDone(0, false, "본문1")
	e.OnVerifierDone(0, false, "본문2")
	want := "원본" + testSummaryHeader + "- 시도 1 (검증 실패): 이슈1 / 이슈2\n" +
		"\n\n[검증 버그 리포트 - 재시도 2/3]:\n본문2"
	if e.Requirement != want {
		t.Fatalf("Requirement =\n%q\nwant\n%q", e.Requirement, want)
	}
	if strings.Contains(e.Requirement, "본문1") {
		t.Fatal("JSON 이슈가 있으면 원문을 요약에 쓰지 않는다")
	}
}

func TestAttemptSummaryFallbackLastLine(t *testing.T) {
	e := newVerifierEngine(3)
	e.OnVerifierDone(0, false, "a\nb\n\n")
	if len(e.AttemptHistory) != 1 {
		t.Fatalf("len = %d", len(e.AttemptHistory))
	}
	got := e.AttemptHistory[0]
	if got.Kind != AttemptKindVerify || got.Attempt != 1 || len(got.Issues) != 1 || got.Issues[0] != "b" {
		t.Fatalf("summary = %+v", got)
	}
}

func TestAttemptSummaryFixRequestFallback(t *testing.T) {
	e := newVerifierEngine(3)
	e.NoteVerdictIssues(nil, []string{"고쳐", "또"})
	e.OnVerifierDone(0, false, "x")
	if iss := e.AttemptHistory[0].Issues; len(iss) != 1 || iss[0] != "고쳐" {
		t.Fatalf("issues = %v", iss)
	}
	e.NoteVerdictIssues(nil, nil)
	e.OnVerifierDone(0, false, "y")
	if iss := e.AttemptHistory[1].Issues; len(iss) != 1 || iss[0] != "(구조화 이슈 없음)" {
		t.Fatalf("issues = %v", iss)
	}
}

func TestAttemptSummaryEmptyOutput(t *testing.T) {
	e := newVerifierEngine(3)
	e.OnVerifierDone(0, false, "  \n")
	if iss := e.AttemptHistory[0].Issues; len(iss) != 1 || iss[0] != "(내용 없음)" {
		t.Fatalf("issues = %v", iss)
	}
}

func TestAttemptIssueTruncatesByRune(t *testing.T) {
	e := newVerifierEngine(3)
	e.NoteVerdictIssues([]string{strings.Repeat("가", 200)}, nil)
	e.OnVerifierDone(0, false, "x")
	s := e.AttemptHistory[0].Issues[0]
	if !utf8.ValidString(s) {
		t.Fatal("잘린 이슈가 유효한 UTF-8이 아님")
	}
	if n := utf8.RuneCountInString(s); n != 151 || !strings.HasSuffix(s, "…") {
		t.Fatalf("rune 길이 = %d, %q", n, s)
	}
}

func TestAttemptIssuesCappedAtThree(t *testing.T) {
	e := newVerifierEngine(3)
	e.NoteVerdictIssues([]string{"1", "2", "3", "4", "5"}, nil)
	e.OnVerifierDone(0, false, "x")
	if iss := e.AttemptHistory[0].Issues; len(iss) != 3 || iss[2] != "3" {
		t.Fatalf("issues = %v", iss)
	}
}

func TestAttemptHistoryKeepsLastFive(t *testing.T) {
	e := newVerifierEngine(10)
	for i := 1; i <= 7; i++ {
		e.OnVerifierDone(0, false, fmt.Sprintf("f%d", i))
	}
	for i := 2; i <= 6; i++ {
		if !strings.Contains(e.Requirement, fmt.Sprintf("- 시도 %d (검증 실패): f%d\n", i, i)) {
			t.Errorf("요약에 시도 %d 없음: %q", i, e.Requirement)
		}
	}
	if strings.Contains(e.Requirement, "- 시도 1 ") || strings.Contains(e.Requirement, "- 시도 7 ") {
		t.Errorf("요약 범위 밖 시도가 포함됨: %q", e.Requirement)
	}
	if len(e.AttemptHistory) != 5 || e.AttemptHistory[0].Attempt != 3 {
		t.Fatalf("history = %+v", e.AttemptHistory)
	}
}

func TestPendingIssuesConsumedOnce(t *testing.T) {
	e := newVerifierEngine(3)
	e.NoteVerdictIssues([]string{"JSON이슈"}, nil)
	e.OnVerifierDone(0, false, "x")
	e.OnVerifierDone(0, false, "마지막줄")
	if iss := e.AttemptHistory[1].Issues; len(iss) != 1 || iss[0] != "마지막줄" {
		t.Fatalf("issues = %v", iss)
	}
}

func TestBuilderCrashRecordsCrashKind(t *testing.T) {
	e := &Engine{Stage: model.StageBuilder, MaxRetries: 3, Requirement: "원본"}
	e.OnBuilderCrash("err\nboom", true)
	e.OnBuilderCrash("again", true)
	got := e.AttemptHistory[0]
	if got.Kind != AttemptKindCrash || len(got.Issues) != 1 || got.Issues[0] != "boom" {
		t.Fatalf("summary = %+v", got)
	}
	if !strings.Contains(e.Requirement, "- 시도 1 (실행 오류): boom\n") {
		t.Fatalf("Requirement = %q", e.Requirement)
	}
}

func TestVerifierCrashRecordsCrashKind(t *testing.T) {
	e := newVerifierEngine(3)
	e.OnVerifierDone(1, false, "panic: x")
	if e.AttemptHistory[0].Kind != AttemptKindCrash {
		t.Fatalf("kind = %q", e.AttemptHistory[0].Kind)
	}
}

// 예산 소진 실패도 기록 — [다시 시도] 후 다음 재시도 요약에 들어간다.
func TestAttemptHistoryRecordedOnAbort(t *testing.T) {
	e := newVerifierEngine(1)
	e.OnVerifierDone(0, false, "a")
	d := e.OnVerifierDone(0, false, "b")
	if !d.Abort {
		t.Fatal("예산 소진이어야 함")
	}
	if len(e.AttemptHistory) != 2 || e.AttemptHistory[1].Issues[0] != "b" {
		t.Fatalf("history = %+v", e.AttemptHistory)
	}
}

func TestAttemptHistoryNotRecordedOnPolicyReject(t *testing.T) {
	e := &Engine{Stage: model.StageBuilder, MaxRetries: 3, Requirement: "원본"}
	d := e.OnBuilderCrash("executable file not found", true)
	if !d.PolicyRejected {
		t.Fatal("정책 거부여야 함")
	}
	if len(e.AttemptHistory) != 0 {
		t.Fatalf("history = %+v", e.AttemptHistory)
	}
}

func TestStartTaskClearsAttemptHistory(t *testing.T) {
	e := newVerifierEngine(3)
	e.OnVerifierDone(0, false, "a")
	e.NoteVerdictIssues([]string{"남은이슈"}, nil)
	e.StartTask("새 작업")
	if e.AttemptHistory != nil {
		t.Fatalf("history = %+v", e.AttemptHistory)
	}
	e.Stage = model.StageVerifier
	e.OnVerifierDone(0, false, "새실패")
	if iss := e.AttemptHistory[0].Issues; iss[0] != "새실패" {
		t.Fatalf("이전 작업의 대기 이슈가 새어 들어옴: %v", iss)
	}
}

// 예산 소진 실패도 Requirement를 재구성해야 [다시 시도] 직후 Builder가 그 실패를 받는다.
func TestAbortRebuildsRequirementForResume(t *testing.T) {
	e := newVerifierEngine(1)
	e.OnVerifierDone(0, false, "실패1")
	d := e.OnVerifierDone(0, false, "실패2")
	if !d.Abort {
		t.Fatal("예산 소진이어야 함")
	}
	want := "원본" + testSummaryHeader + "- 시도 1 (검증 실패): 실패1\n" +
		"\n\n[검증 버그 리포트 - 시도 2, 재시도 예산 소진]:\n실패2"
	if e.Requirement != want {
		t.Fatalf("Requirement =\n%q\nwant\n%q", e.Requirement, want)
	}
}

func TestBuilderCrashAbortRebuildsRequirement(t *testing.T) {
	e := &Engine{Stage: model.StageBuilder, MaxRetries: 0, Requirement: "원본"}
	d := e.OnBuilderCrash("boom", true)
	if !d.Abort || !strings.HasSuffix(e.Requirement, "\n\n[빌드 에러 로그 피드백]:\nboom") {
		t.Fatalf("abort=%v Requirement=%q", d.Abort, e.Requirement)
	}
}

// TestBuilderRetryContext는 Builder 진입 문구 판정(첫 구현/재시도)을 표로 검증한다.
// 판정은 AttemptHistory·RetryCount·MaxRetries만 읽는 순수 함수여야 한다.
func TestBuilderRetryContext(t *testing.T) {
	hist := func(kinds ...string) []AttemptSummary {
		hs := make([]AttemptSummary, 0, len(kinds))
		for i, k := range kinds {
			hs = append(hs, AttemptSummary{Attempt: i + 1, Kind: k, Issues: []string{"x"}})
		}
		return hs
	}
	tests := []struct {
		name string
		e    Engine
		want BuilderRetryInfo
	}{
		{"이력 없음(첫 구현)", Engine{}, BuilderRetryInfo{}},
		{"nil 이력(새 작업 초기화 뒤)", Engine{AttemptHistory: nil, RetryCount: 0, MaxRetries: 3}, BuilderRetryInfo{}},
		{"verify", Engine{AttemptHistory: hist(AttemptKindVerify), RetryCount: 1, MaxRetries: 3},
			BuilderRetryInfo{Retry: true, Kind: AttemptKindVerify, Attempt: 1, Max: 3}},
		{"preverify", Engine{AttemptHistory: hist(AttemptKindPreVerify), RetryCount: 2, MaxRetries: 3},
			BuilderRetryInfo{Retry: true, Kind: AttemptKindPreVerify, Attempt: 2, Max: 3}},
		{"crash", Engine{AttemptHistory: hist(AttemptKindCrash), RetryCount: 2, MaxRetries: 3},
			BuilderRetryInfo{Retry: true, Kind: AttemptKindCrash, Attempt: 2, Max: 3}},
		{"timeout", Engine{AttemptHistory: hist(AttemptKindTimeout), RetryCount: 3, MaxRetries: 3},
			BuilderRetryInfo{Retry: true, Kind: AttemptKindTimeout, Attempt: 3, Max: 3}},
		// 마지막 실패 유형이 우선 — 두 번 실패 뒤 재진입은 마지막 kind로 표시.
		{"마지막 이력 우선", Engine{AttemptHistory: hist(AttemptKindCrash, AttemptKindVerify), RetryCount: 2, MaxRetries: 3},
			BuilderRetryInfo{Retry: true, Kind: AttemptKindVerify, Attempt: 2, Max: 3}},
		// 예산 소진 뒤 [다시 시도]로 재진입(RetryCount > MaxRetries) — 상한 없는 추가 재시도.
		{"예산 소진 뒤 재진입", Engine{AttemptHistory: hist(AttemptKindVerify), RetryCount: 4, MaxRetries: 3},
			BuilderRetryInfo{Retry: true, Kind: AttemptKindVerify, Attempt: 4, Max: 3, Extra: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.e.BuilderRetryContext(); got != tt.want {
				t.Errorf("BuilderRetryContext() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
