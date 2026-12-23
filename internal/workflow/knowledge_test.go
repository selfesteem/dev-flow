package workflow

import (
	"reflect"
	"strings"
	"testing"
)

func TestAppendKnowledgeEmpty(t *testing.T) {
	if AppendKnowledge(ArchitectPrompt("x"), "") != ArchitectPrompt("x") {
		t.Fatal("empty section must be identity")
	}
	if got := AppendKnowledge("a", "\n\nb"); got != "a\n\nb" {
		t.Fatal(got)
	}
}

func TestKnowledgeStateAddRefsMergesStages(t *testing.T) {
	var k KnowledgeState
	k.AddRefs([]KnowledgeRef{{ID: "a", Stages: []string{"architect", "builder"}}})
	k.AddRefs([]KnowledgeRef{{ID: "a", Stages: []string{"builder", "verifier"}}, {ID: "b", Stages: []string{"builder"}}})
	if len(k.Refs) != 2 || !reflect.DeepEqual(k.Refs[0].Stages, []string{"architect", "builder", "verifier"}) {
		t.Fatalf("%+v", k.Refs)
	}
}

func TestForStageHonorsExcluded(t *testing.T) {
	k := KnowledgeState{Refs: []KnowledgeRef{
		{ID: "a", Stages: []string{"architect", "builder", "verifier"}},
		{ID: "b", Stages: []string{"architect", "builder"}},
	}}
	if !k.ToggleExcluded("a") {
		t.Fatal("toggle on")
	}
	if len(k.ForStage("architect")) != 2 {
		t.Fatal("architect ignores exclusion")
	}
	if g := k.ForStage("builder"); len(g) != 1 || g[0].ID != "b" {
		t.Fatalf("%+v", g)
	}
	if len(k.ForStage("verifier")) != 0 {
		t.Fatal("verifier excluded")
	}
	if k.ToggleExcluded("a") || len(k.ForStage("verifier")) != 1 {
		t.Fatal("toggle off")
	}
}

func TestRecordFailureCap(t *testing.T) {
	var k KnowledgeState
	for _, s := range []string{"1", "2", "3", "4"} {
		k.RecordFailure(s)
	}
	if !reflect.DeepEqual(k.Failures, []string{"2", "3", "4"}) {
		t.Fatalf("%v", k.Failures)
	}
	k.RecordFailure(strings.Repeat("가", 2000))
	if n := len([]rune(k.Failures[2])); n != 1500 {
		t.Fatalf("runes %d", n)
	}
}

func TestForPlannerAppliesExclusions(t *testing.T) {
	k := KnowledgeState{Refs: []KnowledgeRef{{ID: "a", Stages: []string{"architect"}}, {ID: "b", Stages: []string{"architect"}}, {ID: "c", Stages: []string{"verifier"}}}, Excluded: []string{"b"}}
	got := k.ForPlanner()
	if len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("%+v", got)
	}
}
