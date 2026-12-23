package knowledge

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/rag"
)

func TestNeedsCurator(t *testing.T) {
	if NeedsCurator(1, agent.Verdict{}) {
		t.Error("(1, 빈) false 기대")
	}
	if !NeedsCurator(2, agent.Verdict{}) {
		t.Error("(2, 빈) true 기대")
	}
	if !NeedsCurator(1, agent.Verdict{Issues: []string{"x"}}) {
		t.Error("(1, issues) true 기대")
	}
	if !NeedsCurator(1, agent.Verdict{FixRequests: []string{"x"}}) {
		t.Error("(1, fix_requests) true 기대")
	}
}

func TestCuratorPromptContents(t *testing.T) {
	in := CuratorInput{Requirement: "로그인 만료", Failures: []string{"실패A", "실패B"}, Stack: []string{"go", "sqlite"}, Attempts: 2}
	p := CuratorPrompt(in)
	for _, want := range []string{"로그인 만료", "실패A", "실패B", "go, sqlite",
		`{"candidates":[{"kind":"rule"|"build_fix","title":"","body":"","tags":[],"evidence":""}], "project_fix": {"title":"","body":""}|null}`,
		"프로젝트 고유 내용은 candidates에 넣지 말라", "증상 → 원인 → 해결"} {
		if !strings.Contains(p, want) {
			t.Errorf("프롬프트에 %q 없음", want)
		}
	}
}

func TestCuratorPromptFailureCap(t *testing.T) {
	old := strings.Repeat("옛", 5000)
	mid := strings.Repeat("중", 3000)
	new := strings.Repeat("신", 2000)
	p := CuratorPrompt(CuratorInput{Failures: []string{old, mid, new}})
	if strings.Contains(p, "옛") {
		t.Error("오래된 피드백이 남음")
	}
	if !strings.Contains(p, mid) || !strings.Contains(p, new) {
		t.Error("최신 피드백 누락")
	}
	huge := strings.Repeat("Ω", 9000)
	p = CuratorPrompt(CuratorInput{Failures: []string{huge}})
	if n := strings.Count(p, "Ω"); n != curatorFailureRunes {
		t.Errorf("단독 초과 절단 = %d", n)
	}
}

func TestParseCuratorOutputFenced(t *testing.T) {
	s := "분석 결과입니다.\n```json\n{\"candidates\":[{\"kind\":\"rule\",\"title\":\"R\",\"body\":\"b\",\"tags\":[\"go\"],\"evidence\":\"e\"},{\"kind\":\"build_fix\",\"title\":\"B\",\"body\":\"증상 → 원인 → 해결\"},{\"kind\":\"plan\",\"title\":\"X\",\"body\":\"y\"}],\"project_fix\":{\"title\":\"P\",\"body\":\"q\"}}\n```\n"
	out, err := ParseCuratorOutput(s)
	if err != nil || len(out.Candidates) != 2 || out.ProjectFix == nil || out.ProjectFix.Title != "P" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestParseCuratorOutputBareAndEmpty(t *testing.T) {
	out, err := ParseCuratorOutput(`서두 {"candidates":[],"project_fix":null} 끝`)
	if err != nil || len(out.Candidates) != 0 || out.ProjectFix != nil {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	out, err = ParseCuratorOutput(`{"candidates":[]}`)
	if err != nil || len(out.Candidates) != 0 {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestParseCuratorOutputGarbage(t *testing.T) {
	for _, s := range []string{"죄송합니다", "", "{not json}", "```\n```"} {
		if _, err := ParseCuratorOutput(s); err == nil {
			t.Errorf("%q: 에러 기대", s)
		}
	}
}

func TestApplyCuratorOutput(t *testing.T) {
	g, err := rag.Open(filepath.Join(t.TempDir(), "g.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	p, err := rag.Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	rej, _, _ := g.Add(rag.Entry{Kind: rag.KindRule, Status: rag.StatusPending, Title: "거절됨", Body: "x"})
	if err := g.SetStatus(rej.ID, rag.StatusRejected); err != nil {
		t.Fatal(err)
	}
	src := rag.Source{Project: "/proj", Plan: "AI_PLAN_x.json", ExecLog: "log", At: time.Now()}
	out := CuratorOutput{
		Candidates: []Candidate{{Kind: rag.KindRule, Title: "새 규칙", Body: "b", Evidence: "e"}, {Kind: rag.KindRule, Title: "거절됨", Body: "x"}},
		ProjectFix: &struct{ Title, Body string }{"수정", "본문"},
	}
	added, merged, suppressed, _, err := ApplyCuratorOutput(g, p, out, src)
	if err != nil || added != 1 || merged != 0 || suppressed != 1 {
		t.Fatalf("a=%d m=%d s=%d err=%v", added, merged, suppressed, err)
	}
	ge, _ := g.List(rag.ListFilter{Statuses: []rag.Status{rag.StatusPending}})
	if len(ge) != 1 || ge[0].Sources[0].Project != "/proj" {
		t.Errorf("global pending = %+v", ge)
	}
	pe, _ := p.List(rag.ListFilter{})
	if len(pe) != 1 || pe[0].Kind != rag.KindFailureFix || pe[0].Status != rag.StatusApproved {
		t.Errorf("project = %+v", pe)
	}
}

func TestSaveLoadCuratorInput(t *testing.T) {
	dir := t.TempDir()
	in := CuratorInput{Requirement: "r", PlanPath: "plans/AI_PLAN_20260101_x.json", Attempts: 2, Failures: []string{"f"}, Final: agent.Verdict{Issues: []string{"i"}}}
	path, err := SaveCuratorInput(dir, in)
	if err != nil || filepath.Base(path) != "AI_PLAN_20260101_x.input.json" {
		t.Fatalf("path=%q err=%v", path, err)
	}
	got, err := LoadCuratorInput(path)
	if err != nil || got.Requirement != "r" || got.Attempts != 2 || len(got.Final.Issues) != 1 {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}

func TestIngestFallbackFailureFixGuard(t *testing.T) {
	p, _ := rag.Open(filepath.Join(t.TempDir(), "p.db"))
	defer p.Close()
	e, err := IngestFallbackFailureFix(p, CuratorInput{Attempts: 2}, "", time.Now())
	if e != nil || err != nil {
		t.Fatalf("빈 Failures 는 건너뛰어야 함: %v %v", e, err)
	}
	e, err = IngestFallbackFailureFix(p, CuratorInput{Attempts: 2, Failures: []string{"깨짐"}, Requirement: "요구"}, "", time.Now())
	if e == nil || err != nil || e.Kind != rag.KindFailureFix {
		t.Fatalf("e=%v err=%v", e, err)
	}
}

func TestCuratorInputNameWorkDir(t *testing.T) {
	if got := CuratorInputName(filepath.Join(config.PlansDir, "AI_PLAN_20261211_x.json")); got != "AI_PLAN_20261211_x.input.json" {
		t.Errorf("평면 = %q", got)
	}
	if got := CuratorInputName(filepath.Join(config.PlansDir, "20261211_a", "stage1.json")); got != "20261211_a__stage1.input.json" {
		t.Errorf("업무 = %q", got)
	}
}
