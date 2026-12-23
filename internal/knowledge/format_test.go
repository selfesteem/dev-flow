package knowledge

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

func item(id, scope, kind, title, body string, score float64) Item {
	return Item{Ref: workflow.KnowledgeRef{ID: id, Scope: scope, Kind: kind, Title: title, Score: score}, Body: body}
}

func TestFormatSectionEmpty(t *testing.T) {
	s, inc := FormatSection(nil, 4000)
	if s != "" || len(inc) != 0 {
		t.Fatal(s, inc)
	}
}

func TestFormatSectionExactCopy(t *testing.T) {
	items := []Item{
		item("1", "project", "plan", "A", "line1\nline2", 0.9),
		item("2", "project", "result", "B", "b", 0.8),
		item("3", "project", "failure_fix", "C", "c", 0.7),
		item("4", "global", "rule", "D", "d", 0.6),
		item("5", "global", "build_fix", "E", "e", 0.5),
	}
	want := "\n\n[참고: 과거 지식 — 이번 요구사항과 관련 없으면 무시하라. 요구사항과 충돌하면 요구사항이 우선이다]\n" +
		"- (프로젝트·기획) A: line1 line2\n" +
		"- (프로젝트·결과) B: b\n" +
		"- (프로젝트·수정이력) C: c\n" +
		"- (공통·규칙) D: d\n" +
		"- (공통·빌드해결) E: e\n"
	got, inc := FormatSection(items, 4000)
	if got != want || len(inc) != 5 {
		t.Fatalf("%q", got)
	}
}

func TestFormatSectionMaxCharsDropsWhole(t *testing.T) {
	big := strings.Repeat("가", 100)
	items := []Item{
		item("hi", "global", "rule", "H", big, 0.9),
		item("lo", "global", "rule", "L", big, 0.3),
		item("mid", "global", "rule", "M", big, 0.6),
	}
	full, _ := FormatSection(items, 100000)
	max := utf8.RuneCountInString(full) - 50 // 하나는 빠져야 함
	got, inc := FormatSection(items, max)
	if utf8.RuneCountInString(got) > max || len(inc) != 2 {
		t.Fatalf("len %d inc %d", utf8.RuneCountInString(got), len(inc))
	}
	for _, it := range inc {
		if it.Ref.ID == "lo" {
			t.Fatal("lowest score must be dropped first")
		}
		if !strings.Contains(got, big) {
			t.Fatal("item truncated")
		}
	}
	if s, inc := FormatSection(items, 10); s != "" || len(inc) != 0 {
		t.Fatal("nothing fits")
	}
}

// TestFormatSectionLanguageIndependent pins the prompt section to a single
// language: FormatSection feeds the agent prompt, which is a data contract
// independent of the UI language, so Korean and English modes must produce
// byte-identical sections and included-item lists.
func TestFormatSectionLanguageIndependent(t *testing.T) {
	prev := i18n.Current()
	t.Cleanup(func() { i18n.SetLang(prev) })

	items := []Item{
		item("1", "project", "plan", "A", "line1\nline2", 0.9),
		item("2", "project", "result", "B", "b", 0.8),
		item("3", "project", "failure_fix", "C", "c", 0.7),
		item("4", "global", "rule", "D", "d", 0.6),
		item("5", "global", "build_fix", "E", "e", 0.5),
	}

	i18n.SetLang(i18n.LangKo)
	koFull, koFullInc := FormatSection(items, 100000)
	// A cap below the full size drops the lowest-score items first.
	max := utf8.RuneCountInString(koFull) - 50
	koEvict, koEvictInc := FormatSection(items, max)
	koNone, koNoneInc := FormatSection(items, 10) // below the header — nothing fits

	i18n.SetLang(i18n.LangEn)
	enFull, enFullInc := FormatSection(items, 100000)
	enEvict, enEvictInc := FormatSection(items, max)
	enNone, enNoneInc := FormatSection(items, 10)

	if koFull != enFull || koEvict != enEvict || koNone != enNone {
		t.Fatalf("FormatSection differs by UI language:\nko full=%q\nen full=%q\nko evict=%q\nen evict=%q",
			koFull, enFull, koEvict, enEvict)
	}
	if !reflect.DeepEqual(koFullInc, enFullInc) || !reflect.DeepEqual(koEvictInc, enEvictInc) || !reflect.DeepEqual(koNoneInc, enNoneInc) {
		t.Fatal("included items differ by UI language")
	}
	if koFullInc[0].Ref.ID != "1" || len(koFullInc) != len(items) || len(koEvictInc) >= len(items) || len(koEvictInc) == 0 || koNone != "" || len(koNoneInc) != 0 {
		t.Fatalf("unexpected result: full=%d evict=%d none=%q/%d", len(koFullInc), len(koEvictInc), koNone, len(koNoneInc))
	}
}

func TestFormatHITLList(t *testing.T) {
	if FormatHITLList(workflow.KnowledgeState{}) != nil && len(FormatHITLList(workflow.KnowledgeState{})) != 0 {
		t.Fatal("empty")
	}
	k := workflow.KnowledgeState{
		Refs: []workflow.KnowledgeRef{
			{ID: "a", Scope: "project", Kind: "plan", Title: "T1", Stages: []string{"architect", "builder"}},
			{ID: "b", Scope: "global", Kind: "rule", Title: "T2", Stages: []string{"builder", "verifier"}},
		},
		Excluded: []string{"b"},
	}
	got := FormatHITLList(k)
	want := []string{
		"📚 이번 작업에 참조할 과거 지식 (숫자·영문 키로 Builder/Verifier 전달 제외 토글):",
		"   [1] ✓ (프로젝트·기획) T1  — architect, builder",
		"   [2] ✗ (공통·규칙) T2  — builder, verifier",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("%q", got)
	}
}

// M2: 10번째 항목부터는 a, b, … 키로 표시·토글한다.
func TestHITLKeysBeyondNine(t *testing.T) {
	var k workflow.KnowledgeState
	for i := 0; i < 13; i++ {
		k.Refs = append(k.Refs, workflow.KnowledgeRef{ID: fmt.Sprint(i), Scope: "project", Kind: "plan", Title: fmt.Sprint("T", i)})
	}
	got := FormatHITLList(k)
	if !strings.HasPrefix(got[9], "   [9] ") || !strings.HasPrefix(got[10], "   [a] ") || !strings.HasPrefix(got[13], "   [d] ") {
		t.Fatalf("%q", got)
	}
	for r, want := range map[rune]int{'1': 0, '9': 8, 'a': 9, 'd': 12, 'z': 34} {
		if i, ok := HITLKeyIndex(r); !ok || i != want || HITLKeyLabel(want) != string(r) {
			t.Fatalf("%c → %d %v", r, i, ok)
		}
	}
	for _, r := range []rune{'0', 'A', ' ', '한'} {
		if _, ok := HITLKeyIndex(r); ok {
			t.Fatalf("%q must be ignored", r)
		}
	}
}
