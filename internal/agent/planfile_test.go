package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/git"
)

// --- 기획서 최종 파일명 규칙 (slug 우선 → ASCII title → TEMP 해시) ---

func TestSummarizePlanFilenameRules(t *testing.T) {
	today := time.Now().Format("20060102")
	original := "plans/AI_PLAN_20260101_abc1234_TEMP.json"

	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"slug 우선", `{"title": "한글 제목", "slug": "php83-qa-recheck"}`, "php83_qa_recheck"},
		{"slug 정규화(대문자·기호·공백)", `{"title": "x", "slug": "  DB Open / PDO+Compat!! "}`, "db_open_pdo_compat"},
		{"slug 비ASCII는 버리고 title로", `{"title": "My Feature", "slug": "한글슬러그"}`, "my_feature"},
		{"slug 없음 + ASCII title", `{"title": "My Feature Name"}`, "my_feature_name"},
		{"slug 없음 + 한글 섞인 title → 해시", `{"title": "로컬 클론 DB 기반 브라우저 화면 테스트 — DB + 관전"}`, "abc1234"},
		{"title도 없음 → 해시", `{"id": "no-title"}`, "abc1234"},
		{"마크다운 코드블럭 감싼 JSON", "```json\n{\"title\": \"t\", \"slug\": \"wrapped_slug\"}\n```", "wrapped_slug"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SummarizePlanFilename(original, tt.content)
			want := fmt.Sprintf("plans/AI_PLAN_%s_%s.json", today, tt.want)
			if got != want {
				t.Errorf("SummarizePlanFilename() = %q, want %q", got, want)
			}
		})
	}
}

func TestSummarizePlanFilenameHashlessOriginalFallsBackToPlan(t *testing.T) {
	today := time.Now().Format("20060102")
	got := SummarizePlanFilename("plans/custom.json", `{"title": "한글만"}`)
	want := fmt.Sprintf("plans/AI_PLAN_%s_plan.json", today)
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// P1-1: PlanTitle은 기획서 본문의 title을 정규화해 반환한다(개행→공백, trim).
func TestPlanTitle(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"JSON title", `{"title": "한글 제목", "slug": "x"}`, "한글 제목"},
		{"코드블럭 감싼 JSON", "```json\n{\"title\": \"  공백 제거  \"}\n```", "공백 제거"},
		{"개행은 공백으로", `{"title": "줄바꿈\n제목"}`, "줄바꿈 제목"},
		{"title 없음", `{"id": "x"}`, ""},
		{"마크다운 헤딩 폴백", "# 헤딩 제목", "헤딩 제목"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PlanTitle(tt.content); got != tt.want {
				t.Errorf("PlanTitle(%q) = %q, want %q", tt.content, got, tt.want)
			}
		})
	}
}

func TestNormalizeSlugTruncatesAtWordBoundary(t *testing.T) {
	in := "goodeos_mobile_php_5_3_to_8_3_migration_strategy_a_minimal"
	got := normalizeSlug(in)
	if len(got) > maxSlugLen {
		t.Fatalf("len=%d > %d: %q", len(got), maxSlugLen, got)
	}
	if strings.HasSuffix(got, "_") || !strings.HasPrefix(in, got) {
		t.Errorf("단어 경계 절단 실패: %q", got)
	}
	if got != "goodeos_mobile_php_5_3_to_8_3_migration" {
		t.Errorf("got %q", got)
	}
}

func TestUniquePlanPathAvoidsOverwritingOtherPlan(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "AI_PLAN_20261111_abc1234_TEMP.json")
	dst := filepath.Join(dir, "AI_PLAN_20261111_same.json")
	os.WriteFile(src, []byte("new"), 0o644)

	if got := UniquePlanPath(src, dst); got != dst {
		t.Fatalf("충돌 없음인데 경로 변경: %q", got)
	}
	os.WriteFile(dst, []byte("old"), 0o644)
	want := filepath.Join(dir, "AI_PLAN_20261111_same_2.json")
	if got := UniquePlanPath(src, dst); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	os.WriteFile(want, []byte("old2"), 0o644)
	want3 := filepath.Join(dir, "AI_PLAN_20261111_same_3.json")
	if got := UniquePlanPath(src, dst); got != want3 {
		t.Fatalf("got %q, want %q", got, want3)
	}
	// 자기 자신으로의 리네임(이미 최종 이름)은 그대로 둔다.
	if got := UniquePlanPath(dst, dst); got != dst {
		t.Fatalf("자기 자신 경로 변경: %q", got)
	}
}

// --- Verifier 결과 파일 ---

func TestResultFilename(t *testing.T) {
	if got := ResultFilename("plans/AI_PLAN_20261111_x.json"); got != "plans/AI_PLAN_20261111_x_RESULT.json" {
		t.Errorf("got %q", got)
	}
}

func TestWriteVerificationResult(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "AI_PLAN_20261111_x.json")
	v := Verdict{Passed: true, FoundBy: VerdictFoundJSON, Issues: []string{"i1"}, FixRequests: []string{"f1"}, Evidence: "ev"}
	at := time.Date(2026, 11, 11, 15, 37, 13, 0, time.Local)

	path, err := WriteVerificationResult(plan, "요구사항", v, 3, "logs/executions/e.log", []string{"tail"}, at, "", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "AI_PLAN_20261111_x_RESULT.json") {
		t.Fatalf("path=%q", path)
	}
	b, _ := os.ReadFile(path)
	var got VerificationResult
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("유효 JSON 아님: %v\n%s", err, b)
	}
	if !got.Passed || got.FoundBy != "json" || got.Plan != "AI_PLAN_20261111_x.json" || got.Attempts != 3 ||
		got.Evidence != "ev" || len(got.Issues) != 1 || len(got.FixRequests) != 1 ||
		got.ExecutionLog != "logs/executions/e.log" || got.Requirement != "요구사항" {
		t.Errorf("필드 불일치: %+v", got)
	}
	// JSON 판정이 있으면 원문 꼬리는 생략(실행 로그로 충분)
	if len(got.OutputTail) != 0 {
		t.Errorf("JSON 판정인데 output_tail 기록: %v", got.OutputTail)
	}
	if got.VerifiedAt != at.Format(time.RFC3339) {
		t.Errorf("verified_at=%q", got.VerifiedAt)
	}
}

func TestWriteVerificationResultStringFallbackKeepsTail(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "p.json")
	v := Verdict{Passed: true, FoundBy: VerdictFoundString}
	path, err := WriteVerificationResult(plan, "", v, 1, "", []string{"a", "VERIFICATION_PASSED"}, time.Now(), "", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	var got VerificationResult
	json.Unmarshal(b, &got)
	if len(got.OutputTail) != 2 || got.OutputTail[1] != "VERIFICATION_PASSED" {
		t.Errorf("문자열 폴백 시 output_tail 보존 실패: %v", got.OutputTail)
	}
	if got.Issues == nil || got.FixRequests == nil {
		t.Errorf("빈 배열이 null로 직렬화됨: %s", b)
	}
}

// 판정한 에이전트(verified_by)는 name·cmd·model만 기록되고(args 원문 제외), nil이면 키가 없다.
func TestWriteVerificationResultVerifiedBy(t *testing.T) {
	dir := t.TempDir()
	plan := filepath.Join(dir, "AI_PLAN_20261126_x.json")
	v := Verdict{Passed: true, FoundBy: VerdictFoundJSON}
	ref := &AgentRef{Name: "agy GPT-OSS", Cmd: "agy", Model: "gpt-oss-120b-medium"}
	path, err := WriteVerificationResult(plan, "r", v, 1, "", nil, time.Now(), "", ref, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	var got VerificationResult
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.VerifiedBy == nil || !reflect.DeepEqual(*got.VerifiedBy, *ref) {
		t.Errorf("verified_by = %+v, want %+v", got.VerifiedBy, ref)
	}
	if strings.Contains(string(b), `"args"`) {
		t.Errorf("verified_by에 args가 기록됨(키·토큰 유출 위험): %s", b)
	}

	path, err = WriteVerificationResult(plan, "r", v, 1, "", nil, time.Now(), "", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	if strings.Contains(string(b), "verified_by") {
		t.Errorf("nil인데 verified_by 기록: %s", b)
	}
}

// git.isTempPlanArtifact는 internal/git이 agent.IsTempPlanFile의 정규식을 import 순환
// 회피용으로 복제해 쓴다. 이 표는 두 판정이 plans/ 바로 아래 평면 파일명에서 어긋나지
// 않는지 지킨다 — 어느 한쪽만 고치면 실패한다. (*.raw.txt 진단물은 git의 별도 접미
// 규칙이라 표에서 제외하고, *_TEMP/ 폴더 단위 룰은 agent.IsTempWorkDir이 따로 지킨다.)
func TestIsTempPlanFileMatchesGitRuntimeArtifact(t *testing.T) {
	cases := map[string]bool{
		// agent가 실제로 만드는 TEMP 이름(agent.go·plandoc.go·workdir.go 생산 형식)
		"AI_PLAN_20261126_abcdef0_TEMP.json": true,
		"PLAN_20261126_abcdef0_TEMP.md":      true,
		"stage1_TEMP.json":                   true,
		"stage12_TEMP.json":                  true,
		"PLAN_TEMP.md":                       true,
		// 확정된 이름 — 커밋 대상
		"AI_PLAN_20261126_php83_qa.json": false,
		"PLAN_20261126_php83_qa.md":      false,
		"stage1.json":                    false,
		"stage1_RESULT.json":             false,
		"work.json":                      false,
		"work.json.tmp":                  false,
		"PLAN.md":                        false,
		// 경계: 느슨한 옛/변형 이름은 둘 다 거짓이어야 같은 범위다
		"AI_PLAN_X_TEMP.json":                 false,
		"AI_PLAN_20261126_abcdef01_TEMP.json": false, // 해시 8자리
		"AI_PLAN_20261126_ABCDEF0_TEMP.json":  false, // 대문자
		"AI_PLAN_261126_abcdef0_TEMP.json":    false, // 날짜 6자리
		"PLAN_ABC_TEMP.md":                    false,
		"stage1_TEMP.JSON":                    false,
		"stage_TEMP.json":                     false,
		"stage1_TEMP.jsonx":                   false,
		"plan_temp.md":                        false,
	}
	for name, want := range cases {
		if got := IsTempPlanFile(name); got != want {
			t.Errorf("IsTempPlanFile(%q) = %v, want %v", name, got, want)
		}
		if got := git.IsRuntimeArtifact(".dev-flow/plans/" + name); got != want {
			t.Errorf("git.IsRuntimeArtifact(.dev-flow/plans/%s) = %v, want %v — IsTempPlanFile과 어긋남", name, got, want)
		}
	}
}
