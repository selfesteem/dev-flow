package agent

import (
	"strings"
	"testing"
)

// Stage5 T1 — Architect 기획서 최소 스키마 검증(브리프 3.8).
// 표준 라이브러리 기반 수동 검증, 코드펜스 관용 허용.

const validPlanJSON = `{
  "title": "Stage5 출력 계약 강화",
  "summary": "Architect/Verifier 출력 계약을 강화한다",
  "tasks": [{"id": "T1", "title": "스키마 검증"}]
}`

func TestValidatePlanAcceptsValidJSON(t *testing.T) {
	if err := ValidatePlan(validPlanJSON); err != nil {
		t.Errorf("정상 JSON 거부: %v", err)
	}
	// implementation_steps 배열도 tasks 대신 인정한다(플랜 명시).
	if err := ValidatePlan(`{"title": "T", "implementation_steps": [{"step": 1}]}`); err != nil {
		t.Errorf("implementation_steps JSON 거부: %v", err)
	}
}

func TestValidatePlanAcceptsMarkdownFencedJSON(t *testing.T) {
	fenced := "```json\n" + validPlanJSON + "\n```"
	if err := ValidatePlan(fenced); err != nil {
		t.Errorf("코드펜스 래핑 JSON 거부: %v", err)
	}
}

func TestValidatePlanRejectsMissingTitle(t *testing.T) {
	err := ValidatePlan(`{"summary": "S", "tasks": [{"id": "T1"}]}`)
	if err == nil {
		t.Fatal("title 누락이 통과됨")
	}
	if !strings.Contains(err.Error(), "title") {
		t.Errorf("어느 검증에서 실패했는지 포함해야 함: %v", err)
	}
}

func TestValidatePlanRejectsEmptyOrMissingTaskArray(t *testing.T) {
	err := ValidatePlan(`{"title": "T", "tasks": []}`)
	if err == nil || !strings.Contains(err.Error(), "tasks") {
		t.Errorf("빈 tasks 배열: %v", err)
	}
	err = ValidatePlan(`{"title": "T", "summary": "S"}`)
	if err == nil {
		t.Error("tasks/implementation_steps 모두 없는 기획서가 통과됨")
	}
}

func TestValidatePlanRejectsNonJSON(t *testing.T) {
	err := ValidatePlan("이것은 기획 내용을 담은 자연어 텍스트입니다.")
	if err == nil || !strings.Contains(err.Error(), "JSON") {
		t.Errorf("JSON 아닌 출력: %v", err)
	}
	// 최상위가 배열이면 거부(객체 계약)
	err = ValidatePlan(`[{"title": "T"}]`)
	if err == nil {
		t.Error("최상위 배열(JSON 객체 아님)이 통과됨")
	}
}

func TestPlanPreviewExtractsTitleAndSummary(t *testing.T) {
	title, summary, err := PlanPreview(validPlanJSON)
	if err != nil {
		t.Fatalf("PlanPreview 실패: %v", err)
	}
	if title != "Stage5 출력 계약 강화" {
		t.Errorf("title = %q", title)
	}
	if !strings.Contains(summary, "Architect/Verifier") {
		t.Errorf("summary = %q", summary)
	}

	// 무효 입력은 오류 반환(미리보기 불가)
	if _, _, err := PlanPreview("not json"); err == nil {
		t.Error("무효 JSON에 오류 없음")
	}
}
