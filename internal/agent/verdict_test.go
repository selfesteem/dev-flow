package agent

import (
	"os"
	"strings"
	"testing"
)

// Stage5 T2 — Verifier 구조화 판정 파서 (브리프 3.8).
// JSON 우선, 기존 VERIFICATION_PASSED 문자열 판정은 하위 호환 폴백.

func passedJSONVerdict(extra string) string {
	return `{"passed": true, "issues": [], "fix_requests": [], "evidence": "모든 요구사항 충족"}` + extra
}

// (1) 정상 JSON 통과
func TestParseVerdictJSONPassed(t *testing.T) {
	lines := []string{"검증 시작", "코드 리뷰 완료", passedJSONVerdict("")}
	v := ParseVerdict(lines)

	if !v.Passed || v.FoundBy != VerdictFoundJSON {
		t.Errorf("Verdict = %+v, want Passed/json", v)
	}
	if v.Evidence != "모든 요구사항 충족" {
		t.Errorf("Evidence = %q", v.Evidence)
	}
}

// (2) JSON passed=false인데 본문에 VERIFICATION_PASSED 언급 → 실패(JSON 우선 오판 방지)
func TestParseVerdictJSONFalseOverridesStringMention(t *testing.T) {
	lines := []string{
		"검토 결과 VERIFICATION_PASSED 마커를 출력하라는 안내를 따르면",
		"아래와 같이 판정한다.",
		`{"passed": false, "issues": ["테스트 미작성"], "fix_requests": ["테스트 추가"], "evidence": "go test 실패"}`,
	}
	v := ParseVerdict(lines)

	if v.Passed {
		t.Error("JSON passed=false인데 통과 처리됨 (오판)")
	}
	if v.FoundBy != VerdictFoundJSON {
		t.Errorf("FoundBy = %q, want json", v.FoundBy)
	}
	if len(v.Issues) != 1 || v.Issues[0] != "테스트 미작성" {
		t.Errorf("Issues = %v", v.Issues)
	}
	if len(v.FixRequests) != 1 || v.FixRequests[0] != "테스트 추가" {
		t.Errorf("FixRequests = %v", v.FixRequests)
	}
}

// (3) JSON 없음 + 문자열 포함 → 폴백 통과(구형 CLI 호환)
func TestParseVerdictStringFallbackPass(t *testing.T) {
	lines := []string{"검증 결과 이상 없음", "VERIFICATION_PASSED"}
	v := ParseVerdict(lines)

	if !v.Passed || v.FoundBy != VerdictFoundString {
		t.Errorf("Verdict = %+v, want Passed/string-fallback", v)
	}
}

// (4) 둘 다 없음 → 실패
func TestParseVerdictNeitherFails(t *testing.T) {
	v := ParseVerdict([]string{"검증 실패", "문제가 발견되었다"})
	if v.Passed {
		t.Error("판정 근거가 없는데 통과 처리됨")
	}
	if v.FoundBy != VerdictFoundString {
		t.Errorf("FoundBy = %q, want string-fallback", v.FoundBy)
	}
}

// (5) JSON 중간에 다른 텍스트 섞임 → 마지막 유효 객체 사용
func TestParseVerdictUsesLastValidJSONBlock(t *testing.T) {
	lines := []string{
		`{"passed": true, "issues": [], "fix_requests": [], "evidence": "첫 번째 판정(무시되어야 함)"}`,
		"중간 코멘트: 추가 검증을 수행했다.",
		`{"passed": true, "issues": [], "fix_requests": [], "evidence": "최종 판정"}`,
	}
	v := ParseVerdict(lines)

	if !v.Passed || v.FoundBy != VerdictFoundJSON {
		t.Fatalf("Verdict = %+v", v)
	}
	if v.Evidence != "최종 판정" {
		t.Errorf("마지막 객체 미사용: Evidence = %q", v.Evidence)
	}
}

// (6) passed 필드 타입 오류 → 폴백으로 이동(불완전 JSON 무시)
func TestParseVerdictInvalidPassedTypeFallsBack(t *testing.T) {
	lines := []string{
		`{"passed": "true", "issues": []}`, // bool 아님
		"VERIFICATION_PASSED",
	}
	v := ParseVerdict(lines)

	if !v.Passed || v.FoundBy != VerdictFoundString {
		t.Errorf("Verdict = %+v, want 폴백 통과", v)
	}
}

// agy_verifier_config_test T3 — agy(Antigravity CLI) 비대화형 출력을 흉내 낸
// 픽스처 케이스. JSON 우선 판정이 유지되고, JSON이 없을 때만 문자열 폴백.
func TestParseVerdictAgyStyleOutputs(t *testing.T) {
	cases := []struct {
		name        string
		lines       []string
		wantPassed  bool
		wantFoundBy string
		wantIssues  int
	}{
		{
			// (a) 설명 텍스트 뒤에 판정 JSON
			name:        "설명 텍스트 후 판정 JSON",
			lines:       []string{"코드베이스를 검토했다.", "몇 가지 관찰 후 판정한다.", `{"passed": true, "issues": [], "fix_requests": [], "evidence": "smoke"}`},
			wantPassed:  true,
			wantFoundBy: VerdictFoundJSON,
		},
		{
			// (b) ```json 코드펜스로 감싼 판정
			name:        "json 코드펜스",
			lines:       []string{"검토 결과는 다음과 같다.", "```json", `{"passed": true, "issues": [], "fix_requests": [], "evidence": "fenced"}`, "```"},
			wantPassed:  true,
			wantFoundBy: VerdictFoundJSON,
		},
		{
			// (c) 'Verdict: {...}' 접두 텍스트가 붙은 한 줄 JSON
			name:        "Verdict 접두 텍스트",
			lines:       []string{`Verdict: {"passed": true, "issues": [], "fix_requests": [], "evidence": "prefixed"}`},
			wantPassed:  true,
			wantFoundBy: VerdictFoundJSON,
		},
		{
			// (d) 판정 뒤에 도구 호출 로그의 다른 JSON(passed 없음)이 섞임 —
			// 마지막 "유효 판정" 객체를 선택해야 한다(passed 없는 객체는 건너뜀).
			name: "도구 로그 JSON 혼입 시 유효 판정 선택",
			lines: []string{
				`{"passed": true, "issues": [], "fix_requests": [], "evidence": "최종 판정"}`,
				`[tool] read_file → {"path": "/tmp/x.go", "lines": 429}`,
				"검증 완료.",
			},
			wantPassed:  true,
			wantFoundBy: VerdictFoundJSON,
		},
		{
			// (e) 코드펜스 + passed=false·issues·fix_requests
			name:        "코드펜스 실패 판정",
			lines:       []string{"```json", `{"passed": false, "issues": ["빌드 실패", "테스트 누락"], "fix_requests": ["로직 수정"], "evidence": "go build 에러"}`, "```"},
			wantPassed:  false,
			wantFoundBy: VerdictFoundJSON,
			wantIssues:  2,
		},
		{
			// (f) JSON 없이 VERIFICATION_PASSED만 → 문자열 폴백 통과(구형 호환)
			name:        "문자열 폴백 통과",
			lines:       []string{"검증 완료 — 이상 없음", "VERIFICATION_PASSED"},
			wantPassed:  true,
			wantFoundBy: VerdictFoundString,
		},
		{
			// (g) 판정 근거가 전혀 없음 → 실패
			name:        "판정 없음은 실패",
			lines:       []string{"검토하는 중 오류가 발생해 판정을 생성하지 못했다."},
			wantPassed:  false,
			wantFoundBy: VerdictFoundString,
		},
		{
			// (h) 진행 표시(스피너 잔재)가 판정 줄 앞에 붙어도 객체 탐색으로 인식
			name:        "스피너 접두 잔재",
			lines:       []string{`⠙ {"passed": true, "issues": [], "fix_requests": [], "evidence": "spinner"}`},
			wantPassed:  true,
			wantFoundBy: VerdictFoundJSON,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := ParseVerdict(c.lines)
			if v.Passed != c.wantPassed || v.FoundBy != c.wantFoundBy {
				t.Fatalf("Verdict = {Passed:%v FoundBy:%q}, want {Passed:%v FoundBy:%q}", v.Passed, v.FoundBy, c.wantPassed, c.wantFoundBy)
			}
			if got := len(v.Issues); got != c.wantIssues {
				t.Errorf("Issues 개수 = %d, want %d (%v)", got, c.wantIssues, v.Issues)
			}
		})
	}
}

// agy_verifier_config_test T3/T5 — 실제 agy(Antigravity CLI) 출력 표본 회귀 픽스처.
// testdata/agy_verifier_sample.txt는 2026-11-20 실제 실행 stdout 원본이다
// (프롬프트: 판정 JSON만 출력 지시 — 민감정보 없음, ESC/CR 0바이트 확인).
// 실제 파이프라인과 동일하게 라인별 stripHarmfulAnsi(runAgentDirect 규칙) 후 판정.
func TestParseVerdictAgySampleFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/agy_verifier_sample.txt")
	if err != nil {
		t.Fatalf("픽스처 읽기 실패: %v", err)
	}

	lines := make([]string, 0, 4)
	for _, l := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		lines = append(lines, stripHarmfulAnsi(l))
	}

	v := ParseVerdict(lines)
	if !v.Passed || v.FoundBy != VerdictFoundJSON {
		t.Fatalf("실제 agy 표본 판정 실패: Verdict = %+v, want Passed/json", v)
	}
	if v.Evidence != "smoke" {
		t.Errorf("Evidence = %q, want smoke(표본 원문 보존)", v.Evidence)
	}
}

// JSON 판정의 구조화 항목 → Builder 재시도 피드백 본문.
func TestVerdictFeedbackBody(t *testing.T) {
	v := Verdict{
		Passed:      false,
		FoundBy:     VerdictFoundJSON,
		Issues:      []string{"이슈A", "이슈B"},
		FixRequests: []string{"수정1"},
		Evidence:    "테스트 실패 로그",
	}
	body := v.FeedbackBody()

	for _, want := range []string{"이슈A", "이슈B", "수정1", "테스트 실패 로그"} {
		if !strings.Contains(body, want) {
			t.Errorf("FeedbackBody에 %q 누락: %q", want, body)
		}
	}

	empty := Verdict{FoundBy: VerdictFoundJSON}.FeedbackBody()
	if strings.TrimSpace(empty) == "" {
		t.Error("항목이 없으면 비어 있으면서도 유효한 본문이어야 함(플레이스홀더)")
	}
}

// (7) 접두 텍스트가 붙은 한 줄 JSON — 라인 시작이 '{'가 아니어도 판정 인식(리뷰 I4).
func TestParseVerdictPrefixedJSONLine(t *testing.T) {
	lines := []string{`판정 결과: {"passed": true, "issues": [], "fix_requests": [], "evidence": "접두 텍스트 케이스"}`}
	v := ParseVerdict(lines)

	if !v.Passed || v.FoundBy != VerdictFoundJSON {
		t.Fatalf("Verdict = %+v, want Passed/json", v)
	}
	if v.Evidence != "접두 텍스트 케이스" {
		t.Errorf("Evidence = %q", v.Evidence)
	}
}

// (8) 같은 줄에서 마커 언급 뒤 JSON passed=false — JSON 우선 판정 확장(리뷰 I4).
func TestParseVerdictSameLineMarkerThenJSON(t *testing.T) {
	lines := []string{`VERIFICATION_PASSED 마커를 출력하라는 안내를 받았지만 {"passed": false, "issues": ["실패"], "evidence": "테스트 실패"}`}
	v := ParseVerdict(lines)

	if v.Passed || v.FoundBy != VerdictFoundJSON {
		t.Fatalf("Verdict = %+v, want 실패/json (마커 언급이 우선되면 안 됨)", v)
	}
}

// (9) 접두 텍스트 + 여러 줄 객체 + 후행 텍스트 — 회귀 방지(기존 동작 유지 확인).
func TestParseVerdictMultilineObjectWithPrefixAndTrailer(t *testing.T) {
	lines := []string{
		"최종 판정은 아래와 같다:",
		`{"passed": true,`,
		` "issues": [], "fix_requests": [], "evidence": "멀티라인"}`,
		"후행 코멘트",
	}
	v := ParseVerdict(lines)

	if !v.Passed || v.FoundBy != VerdictFoundJSON || v.Evidence != "멀티라인" {
		t.Errorf("Verdict = %+v, want Passed/json/멀티라인", v)
	}
}

// (10) issues/fix_requests가 문자열이 아닌 객체 배열인 경우 — 일부 모델
// (opencode deepseek-v4.1-flash-free 등)은 {severity, file, line, title, detail}
// 객체로 출력한다. 문자열만 받으면 이슈가 통째로 버려져 Builder 피드백이
// 비므로, 객체도 한 줄 문자열로 바꿔 보존한다.
func TestParseVerdictObjectIssues(t *testing.T) {
	out := `{"passed": false, "issues": [` +
		`{"severity": "P0", "file": "internal/housekeeping/housekeeping.go", "line": "452-455", "title": "scanPlans에서 git 추적 파일 제외 로직 삭제", "detail": "tracked 검사가 제거되었다."},` +
		`{"severity": "P1", "file": "a.go", "line": 411, "title": "TEMP 판정 확대"},` +
		`{"description": "설명만 있는 이슈"},` +
		`{"code": 7},` +
		`"문자열 이슈"` +
		`], "fix_requests": [{"title": "tracked 검사 복원"}, "go test 재실행"], "evidence": "테스트 실패"}`
	v := ParseVerdict([]string{out})

	if v.Passed || v.FoundBy != VerdictFoundJSON {
		t.Fatalf("Verdict = %+v, want failed/json", v)
	}
	want := []string{
		"[P0] internal/housekeeping/housekeeping.go:452-455 scanPlans에서 git 추적 파일 제외 로직 삭제 — tracked 검사가 제거되었다.",
		"[P1] a.go:411 TEMP 판정 확대",
		"설명만 있는 이슈",
		`{"code":7}`,
		"문자열 이슈",
	}
	if len(v.Issues) != len(want) {
		t.Fatalf("Issues = %q, want %d개", v.Issues, len(want))
	}
	for i := range want {
		if v.Issues[i] != want[i] {
			t.Errorf("Issues[%d] = %q, want %q", i, v.Issues[i], want[i])
		}
	}
	if len(v.FixRequests) != 2 || v.FixRequests[0] != "tracked 검사 복원" || v.FixRequests[1] != "go test 재실행" {
		t.Errorf("FixRequests = %q", v.FixRequests)
	}
}

// (11) null·빈 객체는 버리고, 숫자 같은 스칼라는 문자열로 보존한다.
func TestParseVerdictIssueScalarsAndNulls(t *testing.T) {
	v := ParseVerdict([]string{`{"passed": false, "issues": [null, {}, 42, true]}`})
	want := []string{"42", "true"}
	if len(v.Issues) != len(want) || v.Issues[0] != want[0] || v.Issues[1] != want[1] {
		t.Errorf("Issues = %q, want %q", v.Issues, want)
	}
}
