package workflow

import "testing"

func TestParseMode(t *testing.T) {
	cases := map[string]Mode{"plan": ModePlan, " plan\n": ModePlan, "build": ModeBuild, "": ModeBuild, "PLAN?": ModeBuild}
	for in, want := range cases {
		if got := ParseMode(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestAttachedPlanName(t *testing.T) {
	var nilPlan *AttachedPlan
	if nilPlan.Name() != "" {
		t.Fatal("nil이면 빈 문자열")
	}
	if got := (&AttachedPlan{Path: ".dev-flow/plans/a.md"}).Name(); got != "a.md" {
		t.Fatal(got)
	}
}

func TestAttachmentRequirement(t *testing.T) {
	if got := AttachmentRequirement("a.md"); got != "첨부 기획서(a.md)를 구현하라" {
		t.Fatal(got)
	}
}

func TestDocsCommitMessage(t *testing.T) {
	if got := DocsCommitMessage(".dev-flow/plans/PLAN_20261112_login.md"); got != "docs: PLAN_20261112_login" {
		t.Fatal(got)
	}
}
