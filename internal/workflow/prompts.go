package workflow

import "fmt"

// Agent prompts — pipeline domain content (moved from mainmodel, Stage3).
// The wording is pinned by legacy behavior snapshot tests (even a
// single-character change is detected).

// ArchitectPrompt builds the Phase 1 plan-generation prompt.
func ArchitectPrompt(requirement string) string {
	if CurrentPromptLang() == PromptEn {
		return architectPromptEn(requirement)
	}
	return fmt.Sprintf(
		"너는 수석 아키텍트이다. 기획안을 JSON으로 출력하라. 마크다운 코드블럭 없이 순수 JSON만 출력하라.\n[요구사항]: %s\nJSON에는 title(필수), slug, summary, tasks 배열을 포함하라. slug는 파일명에 쓰일 영문 소문자·숫자·밑줄로 된 3~5단어 요약이다(예: php83_qa_recheck).\n"+architectStageScopeRule,
		requirement,
	)
}

// architectStageScopeRule is the fixed wording that caps the scope of one
// Builder pass. Cramming a large plan into a single session accumulates
// context without compaction and explodes token usage (analysis 20 in
// docs/my-dev-flow), so only the first stage goes into tasks and the rest
// is deferred to next_stages. The Builder·Verifier prompts exclude
// next_stages from scope (a pair of contracts).
// Audits and documentation change no code, so a line count never splits them;
// they are sized by reading volume instead.
const architectStageScopeRule = "[작업 범위]: 한 번의 구현은 tasks 3~4개·코드 변경 약 1,000줄 이내로 잡아라. 조사·점검·문서 작성처럼 코드 변경이 적은 작업은 줄 수 대신 읽을 분량으로 잡아, 한 단계에서 직접 읽고 판정할 대상은 약 30개·읽을 자료는 약 20만 자 이내로 하라(스크립트로 일괄 처리하고 결과만 보는 파일은 세지 않는다). 대상 분류, 후보 판정, 기존 항목 재대조, 문서 마감은 서로 다른 단계로 나누고, 단계가 8개를 넘으면 우선순위가 높은 대상부터 담고 빠진 범위를 summary에 밝혀라. 요구사항이나 첨부 기획서가 이보다 크면 각각 빌드·테스트가 통과하는 독립 단계로 나누고, 요구사항이 구현할 단계를 지정하지 않았으면 첫 단계만 tasks에 담아라. 나머지 단계는 next_stages 배열(단계별 title과 포함 작업 요약)에 적고 summary 끝에 '전체 N단계 중 K단계'를 밝혀라. next_stages는 이번 구현·검증 대상이 아니다. 범위가 작으면 next_stages를 생략하라."

// BuilderPrompt builds the Phase 2 code-implementation prompt. The
// requirement carries the original requirement plus (on retry) the latest
// verification feedback — the feedback must actually reach the Builder
// prompt for the feedback loop to close (Stage5 review I1).
// Subagents are ruled out for research work too: a research-only plan once
// loaded the deep-research skill, which spawned six parallel subagents and
// used up the 5-hour limit without producing the document.
func BuilderPrompt(requirement string) string {
	if CurrentPromptLang() == PromptEn {
		return builderPromptEn(requirement)
	}
	return fmt.Sprintf("너는 빌더다. 첨부된 JSON 기획 파일을 읽고 소스코드로 구현하라. 코드 탐색은 grep·glob으로 위치를 좁힌 뒤 필요한 줄 범위만 읽고, 파일 전체 읽기·같은 파일 반복 재읽기·대용량 파일 통째 덤프는 피하라. 지금까지의 대화 전체가 호출할 때마다 다시 전송되므로 출력을 작게 유지하라. 큰 문서는 목차(제목 줄)를 먼저 뽑아 필요한 절만 읽고, 여러 항목의 대조·집계는 스크립트로 처리해 불일치만 출력하며, 긴 결과는 저장소 밖 임시 파일에 저장하고 건수와 일부만 출력하라. 서로 독립적인 조회는 한 번에 묶어 실행하라. 조사·점검 작업은 항목을 판정할 때마다 결과와 근거(파일:줄)를 산출 문서에 바로 적어, 대화가 요약되어도 이어서 할 수 있게 하라. 빌드와 기존 테스트 실행으로 컴파일·테스트 오류만 확인하고, 코드 리뷰나 검증용 서브에이전트(oracle, council, requesting-code-review 등)는 호출하지 마라. 독립 검증은 다음 단계에서 별도로 수행된다. 조사·검색·문서 작성 작업도 서브에이전트에 나눠 맡기지 말고 직접 순서대로 수행하며, 서브에이전트를 띄우는 스킬(deep-research, dispatching-parallel-agents, subagent-driven-development 등)은 로드하지 마라. 웹 조사는 기획서의 완료 기준을 채울 만큼만 하고, 확인한 내용은 그때그때 산출 문서에 적어라. 산출 문서가 이미 있으면 이어서 작성하라. 기획서의 next_stages는 이번 범위가 아니므로 구현하지 마라.\n[요구사항/피드백]: %s", requirement)
}

// BuilderPlanFileHint is the plan-path hint appended right after the
// requirement in the Builder prompt (ahead of the knowledge section) when
// the builder CLI args carry no {filename} (a CLI without -f).
func BuilderPlanFileHint(path string) string {
	if CurrentPromptLang() == PromptEn {
		return builderPlanFileHintEn(path)
	}
	return "\n기획서 파일: " + path + " — 먼저 읽고 그대로 구현하라"
}

// BuilderTakeoverNote tells the agent that took over a Builder step stopped by a
// usage limit to continue from the changes already in the working tree.
func BuilderTakeoverNote() string {
	if CurrentPromptLang() == PromptEn {
		return builderTakeoverNoteEn()
	}
	return "\n[이어받기]: 다른 에이전트가 이 작업을 구현하다가 사용량 한도로 멈췄다. 작업 폴더에 이미 바뀐 파일이 있을 수 있으니 현재 상태를 먼저 확인하고, 되돌리거나 처음부터 다시 하지 말고 남은 부분을 이어서 구현하라."
}

// BuilderResumeNote tells the Builder that an earlier run of the same step
// stopped midway, so that it continues from the changes already made.
func BuilderResumeNote() string {
	if CurrentPromptLang() == PromptEn {
		return builderResumeNoteEn()
	}
	return "\n[이어서 진행]: 이 작업은 구현 도중 멈췄다가 다시 시작됐다. 작업 폴더에 이미 바뀐 파일이 있을 수 있으니 현재 상태를 먼저 확인하고, 되돌리거나 처음부터 다시 하지 말고 남은 부분을 이어서 구현하라."
}

// VerifierPrompt builds the Phase 3 verification prompt. It combines the
// JSON verdict instruction with the VERIFICATION_PASSED fallback
// instruction (Stage5 contract — a pair with ParseVerdict).
func VerifierPrompt(filename string) string {
	if CurrentPromptLang() == PromptEn {
		return verifierPromptEn(filename)
	}
	return fmt.Sprintf(
		"너는 QA 검증 엔지니어이다. 기획서(%s)에 따라 구현된 코드를 검토하라.\n1. 기획서의 모든 요구사항이 구현되었는지 확인하라(next_stages 항목은 이번 범위가 아니므로 검증 대상에서 제외한다)\n2. 코드 품질과 오류 여부를 검토하라\n3. 테스트가 있으면 실행하라\n4. 문제가 발견되면 상세히 기술하라. 이상이 없으면 마지막 줄에 'VERIFICATION_PASSED'를 출력하라.\n5. 가능하다면 마지막에 JSON 객체 {\"passed\": bool, \"issues\": [], \"fix_requests\": [], \"evidence\": \"\"}를 출력하라. JSON을 출력할 수 없는 경우에만 VERIFICATION_PASSED 문자열 판정을 사용한다.",
		filename,
	)
}

// AppendKnowledge appends the past-knowledge section to the end of a
// prompt. An empty section returns the prompt unchanged (byte-identical
// to the legacy prompt).
func AppendKnowledge(prompt, section string) string {
	if section == "" {
		return prompt
	}
	return prompt + section
}

// PlannerPrompt is the PLAN-mode prompt — output only a Markdown plan and
// touch no code or files.
func PlannerPrompt(requirement string) string {
	if CurrentPromptLang() == PromptEn {
		return plannerPromptEn(requirement)
	}
	return fmt.Sprintf(
		"너는 수석 아키텍트이다. 아래 요구사항에 대한 Markdown 기획서만 출력하라. 코드나 파일을 수정하지 말고, 설명이나 코드블럭 래핑 없이 기획서 본문만 출력하라.\n"+
			"첫 줄은 `# 제목` 형식의 제목이고, 바로 다음 줄은 `<!-- slug: 영문소문자_숫자_밑줄로 된 3~5단어 -->` 형식의 slug 주석이다(예: <!-- slug: login_flow_design -->).\n"+
			"권장 섹션: 배경, 목표/비목표, 설계, 작업 분해, 리스크, 열린 질문.\n[요구사항]: %s",
		requirement,
	)
}

// ArchitectPromptWithAttachment appends the attached plan's original text
// after ArchitectPrompt. A nil a yields exactly ArchitectPrompt(requirement).
func ArchitectPromptWithAttachment(requirement string, a *AttachedPlan) string {
	base := ArchitectPrompt(requirement)
	if a == nil {
		return base
	}
	suffix := "\n\n[첨부 기획서 — " + a.Name() + " — 이 기획서를 구현 계획(tasks)으로 옮겨라]\n"
	if CurrentPromptLang() == PromptEn {
		suffix = architectAttachmentSuffixEn(a.Name())
	}
	return base + suffix + a.Content
}
