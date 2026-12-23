package knowledge

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

const sectionHeader = "\n\n[참고: 과거 지식 — 이번 요구사항과 관련 없으면 무시하라. 요구사항과 충돌하면 요구사항이 우선이다]\n"

// sectionHeaderEn은 sectionHeader의 영문판이다(promptLanguage: en — 프롬프트 언어).
const sectionHeaderEn = "\n\n[Reference: past knowledge — ignore it if it is unrelated to this requirement. When it conflicts with the requirement, the requirement wins]\n"

// sectionHeaderText은 프롬프트에 붙일 지식 섹션 머리다. UI 언어(i18n)와 무관하게
// 프롬프트 언어(workflow.CurrentPromptLang)만 따른다.
func sectionHeaderText() string {
	if workflow.CurrentPromptLang() == workflow.PromptEn {
		return sectionHeaderEn
	}
	return sectionHeader
}

var kindLabels = map[string]string{
	"plan":        "프로젝트·기획",
	"result":      "프로젝트·결과",
	"failure_fix": "프로젝트·수정이력",
	"rule":        "공통·규칙",
	"build_fix":   "공통·빌드해결",
}

// kindLabelsEn은 kindLabels의 영문판이다(promptLanguage: en). 키(kind 값)는
// 저장 계약이므로 고정이다.
var kindLabelsEn = map[string]string{
	"plan":        "project plan",
	"result":      "project result",
	"failure_fix": "project fix history",
	"rule":        "common rule",
	"build_fix":   "common build fix",
}

func kindLabel(kind string) string {
	labels := kindLabels
	if workflow.CurrentPromptLang() == workflow.PromptEn {
		labels = kindLabelsEn
	}
	if l, ok := labels[kind]; ok {
		return l
	}
	return kind
}

// kindLabelDisplay returns the translated kind label for the HITL reference
// list. The prompt path (itemLine) keeps using kindLabel so agent prompts stay
// byte-identical regardless of the UI language.
func kindLabelDisplay(kind string) string {
	switch kind {
	case "plan":
		return i18n.T("kb.kindPlan")
	case "result":
		return i18n.T("kb.kindResult")
	case "failure_fix":
		return i18n.T("kb.kindFailureFix")
	case "rule":
		return i18n.T("kb.kindRule")
	case "build_fix":
		return i18n.T("kb.kindBuildFix")
	}
	return kind
}

func itemLine(it Item) string {
	body := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(it.Body)
	return fmt.Sprintf("- (%s) %s: %s\n", kindLabel(it.Ref.Kind), it.Ref.Title, body)
}

// FormatSection은 프롬프트에 붙일 지식 섹션을 만든다. maxChars(룬 수, 머리 문구 포함)를
// 넘으면 점수가 낮은 항목부터 항목 단위로 제외한다. 반환 Item은 실제 포함된 항목이다.
// maxChars<=0이면 상한이 없다. 어느 항목도 들어가지 않으면 ""를 돌려준다.
func FormatSection(items []Item, maxChars int) (string, []Item) {
	if len(items) == 0 {
		return "", nil
	}
	kept := append([]Item(nil), items...)
	lines := make([]string, len(kept))
	total := utf8.RuneCountInString(sectionHeaderText())
	for i, it := range kept {
		lines[i] = itemLine(it)
		total += utf8.RuneCountInString(lines[i])
	}
	for maxChars > 0 && total > maxChars && len(kept) > 0 {
		lowest := 0
		for i := range kept {
			if kept[i].Ref.Score <= kept[lowest].Ref.Score {
				lowest = i // 동점이면 뒤쪽을 먼저 제외
			}
		}
		total -= utf8.RuneCountInString(lines[lowest])
		kept = append(kept[:lowest], kept[lowest+1:]...)
		lines = append(lines[:lowest], lines[lowest+1:]...)
	}
	if len(kept) == 0 {
		return "", nil
	}
	return sectionHeaderText() + strings.Join(lines, ""), kept
}

// FormatHITLList는 HITL 화면용 로그 패널 줄을 만든다. 참조가 없으면 빈 슬라이스다.
func FormatHITLList(k workflow.KnowledgeState) []string {
	if len(k.Refs) == 0 {
		return []string{}
	}
	excluded := map[string]bool{}
	for _, id := range k.Excluded {
		excluded[id] = true
	}
	out := []string{i18n.T("kb.hitlHeader")}
	for i, r := range k.Refs {
		mark := "✓"
		if excluded[r.ID] {
			mark = "✗"
		}
		out = append(out, fmt.Sprintf("   [%s] %s (%s) %s  — %s", HITLKeyLabel(i), mark, kindLabelDisplay(r.Kind), r.Title, strings.Join(r.Stages, ", ")))
	}
	return out
}

// HITLKeyLabel은 i번째(0부터) 항목의 토글 키 표시다: 1~9, 그다음 a~z.
func HITLKeyLabel(i int) string {
	switch {
	case i < 9:
		return string(rune('1' + i))
	case i < 9+26:
		return string(rune('a' + i - 9))
	}
	return "-"
}

// HITLKeyIndex는 토글 키를 항목 인덱스(0부터)로 바꾼다. '1'~'9' → 0~8, 'a'~'z' → 9~34.
func HITLKeyIndex(r rune) (int, bool) {
	switch {
	case r >= '1' && r <= '9':
		return int(r - '1'), true
	case r >= 'a' && r <= 'z':
		return int(r-'a') + 9, true
	}
	return 0, false
}
