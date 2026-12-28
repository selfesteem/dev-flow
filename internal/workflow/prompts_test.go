package workflow

import (
	"strings"
	"testing"
)

// 에이전트 프롬프트 — 파이프라인 도메인 콘텐츠(mainmodel에서 이동, Stage3).
// 문자열은 기존 동작 스냅샷으로 고정한다(한 글자 변경도 감지).

// stageScopeRule은 Architect 프롬프트 끝의 작업 범위(단계 분할) 고정 문구 스냅샷이다.
const stageScopeRule = "[작업 범위]: 한 번의 구현은 tasks 3~4개·코드 변경 약 1,000줄 이내로 잡아라. 조사·점검·문서 작성처럼 코드 변경이 적은 작업은 줄 수 대신 읽을 분량으로 잡아, 한 단계에서 직접 읽고 판정할 대상은 약 30개·읽을 자료는 약 20만 자 이내로 하라(스크립트로 일괄 처리하고 결과만 보는 파일은 세지 않는다). 대상 분류, 후보 판정, 기존 항목 재대조, 문서 마감은 서로 다른 단계로 나누고, 단계가 8개를 넘으면 우선순위가 높은 대상부터 담고 빠진 범위를 summary에 밝혀라. 요구사항이나 첨부 기획서가 이보다 크면 각각 빌드·테스트가 통과하는 독립 단계로 나누고, 요구사항이 구현할 단계를 지정하지 않았으면 첫 단계만 tasks에 담아라. 나머지 단계는 next_stages 배열(단계별 title과 포함 작업 요약)에 적고 summary 끝에 '전체 N단계 중 K단계'를 밝혀라. next_stages는 이번 구현·검증 대상이 아니다. 범위가 작으면 next_stages를 생략하라."

func TestArchitectPromptSnapshot(t *testing.T) {
	want := "너는 수석 아키텍트이다. 기획안을 JSON으로 출력하라. 마크다운 코드블럭 없이 순수 JSON만 출력하라.\n[요구사항]: 테스트 요구\nJSON에는 title(필수), slug, summary, tasks 배열을 포함하라. slug는 파일명에 쓰일 영문 소문자·숫자·밑줄로 된 3~5단어 요약이다(예: php83_qa_recheck).\n" + stageScopeRule
	if got := ArchitectPrompt("테스트 요구"); got != want {
		t.Errorf("ArchitectPrompt:\n got %q\nwant %q", got, want)
	}
}

func TestBuilderPromptSnapshot(t *testing.T) {
	want := "너는 빌더다. 첨부된 JSON 기획 파일을 읽고 소스코드로 구현하라. 코드 탐색은 grep·glob으로 위치를 좁힌 뒤 필요한 줄 범위만 읽고, 파일 전체 읽기·같은 파일 반복 재읽기·대용량 파일 통째 덤프는 피하라. 지금까지의 대화 전체가 호출할 때마다 다시 전송되므로 출력을 작게 유지하라. 큰 문서는 목차(제목 줄)를 먼저 뽑아 필요한 절만 읽고, 여러 항목의 대조·집계는 스크립트로 처리해 불일치만 출력하며, 긴 결과는 저장소 밖 임시 파일에 저장하고 건수와 일부만 출력하라. 서로 독립적인 조회는 한 번에 묶어 실행하라. 조사·점검 작업은 항목을 판정할 때마다 결과와 근거(파일:줄)를 산출 문서에 바로 적어, 대화가 요약되어도 이어서 할 수 있게 하라. 빌드와 기존 테스트 실행으로 컴파일·테스트 오류만 확인하고, 코드 리뷰나 검증용 서브에이전트(oracle, council, requesting-code-review 등)는 호출하지 마라. 독립 검증은 다음 단계에서 별도로 수행된다. 조사·검색·문서 작성 작업도 서브에이전트에 나눠 맡기지 말고 직접 순서대로 수행하며, 서브에이전트를 띄우는 스킬(deep-research, dispatching-parallel-agents, subagent-driven-development 등)은 로드하지 마라. 웹 조사는 기획서의 완료 기준을 채울 만큼만 하고, 확인한 내용은 그때그때 산출 문서에 적어라. 산출 문서가 이미 있으면 이어서 작성하라. 기획서의 next_stages는 이번 범위가 아니므로 구현하지 마라.\n[요구사항/피드백]: 테스트 피드백"
	if got := BuilderPrompt("테스트 피드백"); got != want {
		t.Errorf("BuilderPrompt:\n got %q\nwant %q", got, want)
	}
}

func TestVerifierPromptSnapshot(t *testing.T) {
	got := VerifierPrompt("plans/X.json")
	if !strings.Contains(got, "기획서(plans/X.json)") {
		t.Errorf("VerifierPrompt에 파일명 없음: %q", got)
	}
	if !strings.Contains(got, "VERIFICATION_PASSED") {
		t.Errorf("VerifierPrompt에 계약 문자열 없음: %q", got)
	}
	// Stage5: JSON 판정 지시 병행(폴백 호환 — 두 지시 공존)
	if !strings.Contains(got, `{"passed": bool, "issues": [], "fix_requests": [], "evidence": ""}`) {
		t.Errorf("VerifierPrompt에 JSON 판정 지시 없음: %q", got)
	}
	if !strings.Contains(got, "JSON을 출력할 수 없는 경우에만") {
		t.Errorf("VerifierPrompt에 폴백 지시 없음: %q", got)
	}
	if !strings.HasPrefix(got, "너는 QA 검증 엔지니어이다.") {
		t.Errorf("VerifierPrompt 서두 변경: %q", got)
	}
	if !strings.Contains(got, "next_stages") {
		t.Errorf("VerifierPrompt에 next_stages 제외 지시 없음: %q", got)
	}
	if strings.Count(got, "\n") < 3 {
		t.Errorf("VerifierPrompt 줄 구조 변경 의심: %q", got)
	}
}

func TestArchitectPromptWithAttachmentNilIsIdentical(t *testing.T) {
	if ArchitectPromptWithAttachment("요구", nil) != ArchitectPrompt("요구") {
		t.Fatal("첨부 없으면 바이트 동일해야 함")
	}
}

func TestArchitectPromptWithAttachmentContainsFullContent(t *testing.T) {
	body := strings.Repeat("가나다라 ", 5000) + "END_MARKER"
	p := ArchitectPromptWithAttachment("요구", &AttachedPlan{Path: ".dev-flow/plans/PLAN_20261112_x.md", Content: body})
	if !strings.Contains(p, body) || !strings.Contains(p, "[첨부 기획서") || !strings.Contains(p, "PLAN_20261112_x.md") {
		t.Fatal("원문 전체·헤더·파일명 포함 필요")
	}
	if !strings.HasPrefix(p, ArchitectPrompt("요구")) {
		t.Fatal("기존 프롬프트 뒤에 덧붙여야 함")
	}
}

func TestPlannerPromptRules(t *testing.T) {
	p := PlannerPrompt("로그인 설계")
	for _, s := range []string{"로그인 설계", "Markdown", "# ", "<!-- slug:", "수정하지"} {
		if !strings.Contains(p, s) {
			t.Errorf("missing %q", s)
		}
	}
}

// BuilderPlanFileHint — -f 없는 Builder CLI용 기획서 경로 안내 문구 고정.
func TestBuilderPlanFileHint(t *testing.T) {
	want := "\n기획서 파일: .dev-flow/plans/A.json — 먼저 읽고 그대로 구현하라"
	if got := BuilderPlanFileHint(".dev-flow/plans/A.json"); got != want {
		t.Errorf("BuilderPlanFileHint:\n got %q\nwant %q", got, want)
	}
}
