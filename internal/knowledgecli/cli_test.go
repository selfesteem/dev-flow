package knowledgecli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/knowledge"
	"github.com/selfesteem/dev-flow/rag"
)

// setup은 임시 XDG_CONFIG_HOME 과 임시 작업 디렉터리를 만든다(종료 시 복원).
func setup(t *testing.T) config.Config {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
	cfg := config.DefaultConfig()
	cfg.RAG.Embedding.Enabled = false
	return cfg
}

func run(cfg config.Config, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Run(args, strings.NewReader(""), &out, &errb, cfg)
	return code, out.String(), errb.String()
}

func TestCLIAddListRemove(t *testing.T) {
	cfg := setup(t)
	if code, _, e := run(cfg, "add", "--kind", "rule", "--tags", "go, sql", "--title", "에러 래핑", "--body", "%w 사용"); code != 0 {
		t.Fatalf("add code=%d stderr=%s", code, e)
	}
	code, out, _ := run(cfg, "list")
	if code != 0 || !strings.Contains(out, "에러 래핑") || !strings.Contains(out, "approved") || !strings.Contains(out, "global") {
		t.Fatalf("list code=%d out=%s", code, out)
	}
	g, _ := rag.Open(knowledge.GlobalDBPath())
	es, _ := g.List(rag.ListFilter{})
	g.Close()
	if len(es) != 1 || len(es[0].Tags) != 2 || es[0].Tags[1] != "sql" {
		t.Fatalf("entries = %+v", es)
	}
	if !strings.Contains(out, es[0].ID[:8]) {
		t.Errorf("list lacks id prefix: %s", out)
	}
	if code, _, e := run(cfg, "remove", es[0].ID[:8]); code != 0 {
		t.Fatalf("remove code=%d stderr=%s", code, e)
	}
	code, out, _ = run(cfg, "list")
	if code != 0 || strings.Contains(out, "에러 래핑") {
		t.Fatalf("after remove: code=%d out=%s", code, out)
	}
}

func TestCLIListShowsUsage(t *testing.T) {
	cfg := setup(t)
	g, _ := rag.Open(knowledge.GlobalDBPath())
	used, _, _ := g.Add(rag.Entry{Kind: rag.KindRule, Status: rag.StatusApproved, Title: "used-rule", Body: "b"})
	g.Add(rag.Entry{Kind: rag.KindRule, Status: rag.StatusApproved, Title: "unused-rule", Body: "b"})
	for work, passed := range map[string]bool{"w1": true, "w2": false} {
		if err := g.RecordOutcome(work, []string{used.ID}, passed); err != nil {
			t.Fatal(err)
		}
	}
	g.Close()
	_, out, _ := run(cfg, "list", "--scope", "global")
	rows := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) == 9 {
			rows[f[8]] = f[6] + "/" + f[7]
		}
	}
	if rows["TITLE"] != "USED/PASS" || rows["used-rule"] != "2/1" || rows["unused-rule"] != "-/-" {
		t.Fatalf("rows = %v\n%s", rows, out)
	}
}

func TestCLIListStatusFilterAndScope(t *testing.T) {
	cfg := setup(t)
	g, _ := rag.Open(knowledge.GlobalDBPath())
	g.Add(rag.Entry{Kind: rag.KindRule, Status: rag.StatusPending, Title: "대기 규칙", Body: "b"})
	g.Add(rag.Entry{Kind: rag.KindRule, Status: rag.StatusApproved, Title: "승인 규칙", Body: "b"})
	g.Close()
	p, _ := rag.Open(knowledge.ProjectDBPath())
	p.Add(rag.Entry{Kind: rag.KindPlan, Status: rag.StatusApproved, Title: "프로젝트 기획", Body: "b"})
	p.Close()

	_, out, _ := run(cfg, "list", "--status", "pending")
	if !strings.Contains(out, "대기 규칙") || strings.Contains(out, "승인 규칙") || strings.Contains(out, "프로젝트 기획") {
		t.Errorf("status filter: %s", out)
	}
	_, out, _ = run(cfg, "list", "--scope", "project")
	if !strings.Contains(out, "프로젝트 기획") || strings.Contains(out, "규칙") {
		t.Errorf("scope project: %s", out)
	}
	_, out, _ = run(cfg, "list", "--scope", "global", "--status", "approved")
	if !strings.Contains(out, "승인 규칙") || strings.Contains(out, "대기") {
		t.Errorf("scope global: %s", out)
	}
	if code, _, _ := run(cfg, "list", "--scope", "bogus"); code != 2 {
		t.Errorf("bad scope code = %d", code)
	}
	if code, _, _ := run(cfg, "list", "--status", "bogus"); code != 2 {
		t.Errorf("bad status code = %d", code)
	}
}

func TestCLIRemoveAmbiguousAndMissing(t *testing.T) {
	cfg := setup(t)
	g, _ := rag.Open(knowledge.GlobalDBPath())
	a, _, _ := g.Add(rag.Entry{Kind: rag.KindRule, Status: rag.StatusApproved, Title: "A", Body: "b"})
	g.Close()
	if code, _, e := run(cfg, "remove", "deadbeef"); code != 1 || !strings.Contains(e, "찾을 수 없습니다") {
		t.Errorf("missing: code=%d e=%s", code, e)
	}
	if code, _, _ := run(cfg, "remove", "abc"); code != 1 {
		t.Errorf("short id code = %d", code)
	}
	if code, _, e := run(cfg, "remove", a.ID); code != 0 {
		t.Errorf("full id remove code=%d e=%s", code, e)
	}
}

func TestCLIAddValidation(t *testing.T) {
	cfg := setup(t)
	if code, _, _ := run(cfg, "add", "--kind", "rule", "--body", "b"); code != 1 {
		t.Errorf("no title code = %d", code)
	}
	if code, _, _ := run(cfg, "add", "--kind", "plan", "--title", "t", "--body", "b"); code != 1 {
		t.Errorf("bad kind code = %d", code)
	}
}

func TestCLIUnknownCommand(t *testing.T) {
	cfg := setup(t)
	code, _, e := run(cfg, "frobnicate")
	if code != 2 || !strings.Contains(e, "사용법") {
		t.Fatalf("code=%d e=%s", code, e)
	}
	code, out, _ := run(cfg, "help")
	if code != 0 {
		t.Errorf("help code = %d", code)
	}
	for _, c := range []string{"list", "add", "remove", "backfill", "reindex", "extract", "review"} {
		if !strings.Contains(out, c) {
			t.Errorf("usage lacks %q", c)
		}
	}
}

func TestCLIBackfill(t *testing.T) {
	cfg := setup(t)
	dir := config.PlansDir
	os.MkdirAll(dir, 0o755)
	w := func(name, c string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("AI_PLAN_20260101_a.json", `{"title":"세션 만료 처리","summary":"s","tasks":[{"title":"t"}]}`)
	w("AI_PLAN_20260101_a_RESULT.json", `{"plan":"AI_PLAN_20260101_a.json","requirement":"r","passed":true,"attempts":1,"issues":[],"verified_at":"2026-01-01T00:00:00Z"}`)
	w("AI_PLAN_20260102_b.json", `{"title":"다른 작업","tasks":["x"]}`)
	code, out, e := run(cfg, "backfill")
	if code != 0 || !strings.Contains(out, "추가 3건") {
		t.Fatalf("code=%d out=%s e=%s", code, out, e)
	}
	_, out, _ = run(cfg, "backfill")
	if !strings.Contains(out, "추가 0건") {
		t.Errorf("second run: %s", out)
	}
}

func TestCLIReindexDisabled(t *testing.T) {
	cfg := setup(t)
	code, out, _ := run(cfg, "reindex")
	if code != 0 || !strings.Contains(out, "임베딩이 꺼져 있습니다") {
		t.Fatalf("code=%d out=%s", code, out)
	}
}

func TestCLIReindexEnabled(t *testing.T) {
	cfg := setup(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"embedding":[0.1,0.2],"index":0}]}`))
	}))
	defer srv.Close()
	cfg.RAG.Embedding = config.EmbeddingConfig{Enabled: true, BaseURL: srv.URL, Model: "m", TimeoutMs: 2000}
	g, _ := rag.Open(knowledge.GlobalDBPath())
	g.Add(rag.Entry{Kind: rag.KindRule, Status: rag.StatusApproved, Title: "G", Body: "b"})
	g.Close()
	p, _ := rag.Open(knowledge.ProjectDBPath())
	p.Add(rag.Entry{Kind: rag.KindPlan, Status: rag.StatusApproved, Title: "P", Body: "b"})
	p.Close()
	code, out, e := run(cfg, "reindex")
	if code != 0 || !strings.Contains(out, "1/2") || !strings.Contains(out, "2/2") || !strings.Contains(out, "성공 2건") {
		t.Fatalf("code=%d out=%s e=%s", code, out, e)
	}
	_, out, _ = run(cfg, "reindex")
	if !strings.Contains(out, "성공 0건") {
		t.Errorf("second reindex: %s", out)
	}
	// 서버 실패는 집계되고 종료 코드는 0
	srv.Close()
	g, _ = rag.Open(knowledge.GlobalDBPath())
	g.Add(rag.Entry{Kind: rag.KindRule, Status: rag.StatusApproved, Title: "G2", Body: "b"})
	g.Close()
	code, out, _ = run(cfg, "reindex")
	if code != 0 || !strings.Contains(out, "실패 1건") {
		t.Errorf("failure summary: code=%d out=%s", code, out)
	}
}

func TestCLIExtractMissingInput(t *testing.T) {
	cfg := setup(t)
	code, _, e := run(cfg, "extract", ".dev-flow/plans/AI_PLAN_20260101_x.json")
	if code != 1 || e == "" {
		t.Fatalf("code=%d e=%s", code, e)
	}
}

func writeCuratorInput(t *testing.T, plan string) {
	t.Helper()
	_, err := knowledge.SaveCuratorInput(filepath.Join(config.LogsDir, "curator"), knowledge.CuratorInput{
		Requirement: "r", PlanPath: plan, Project: "proj", Attempts: 2, Failures: []string{"f"},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCLIExtractApplies(t *testing.T) {
	cfg := setup(t)
	writeCuratorInput(t, ".dev-flow/plans/AI_PLAN_20260101_x.json")
	js := `{"candidates":[{"kind":"rule","title":"규칙 하나","body":"본문","tags":["go"],"evidence":"e"}],"project_fix":{"title":"고침","body":"증상 → 원인 → 해결"}}`
	cfg.Agents = map[string]config.AgentConfig{"curator": {Cmd: "sh", Args: []string{"-c", "printf '%s' '" + js + "'", "{prompt}"}}}
	code, out, e := run(cfg, "extract", ".dev-flow/plans/AI_PLAN_20260101_x.json")
	if code != 0 || !strings.Contains(out, "추가 1건 · 병합 0건 · 억제 0건") {
		t.Fatalf("code=%d out=%s e=%s", code, out, e)
	}
	_, out, _ = run(cfg, "list", "--status", "pending")
	if !strings.Contains(out, "규칙 하나") {
		t.Errorf("pending list: %s", out)
	}
	_, out, _ = run(cfg, "list", "--scope", "project")
	if !strings.Contains(out, "failure_fix") {
		t.Errorf("project list: %s", out)
	}
	code, out, _ = run(cfg, "extract", ".dev-flow/plans/AI_PLAN_20260101_x.json")
	if code != 0 || !strings.Contains(out, "병합 1건") {
		t.Errorf("rerun: code=%d out=%s", code, out)
	}
}

func TestCLIExtractCuratorFailure(t *testing.T) {
	cfg := setup(t)
	writeCuratorInput(t, "AI_PLAN_20260101_y.json")
	cfg.Agents = map[string]config.AgentConfig{"curator": {Cmd: "sh", Args: []string{"-c", "echo 엉망", "{prompt}"}}}
	code, _, e := run(cfg, "extract", "AI_PLAN_20260101_y.json")
	if code != 1 || !strings.Contains(e, "Curator 실패") {
		t.Fatalf("code=%d e=%s", code, e)
	}
	cfg.Agents = nil
	if code, _, _ := run(cfg, "extract", "AI_PLAN_20260101_y.json"); code != 1 {
		t.Errorf("no curator agent code = %d", code)
	}
}

func TestCLIReviewRunsTUI(t *testing.T) {
	cfg := setup(t)
	var out, errb bytes.Buffer
	code := Run([]string{"review"}, strings.NewReader("q"), &out, &errb, cfg)
	if code != 0 || !strings.Contains(out.String(), "검토할 후보가 없습니다") {
		t.Errorf("code=%d out=%q err=%s", code, out.String(), errb.String())
	}
}

func TestPickID(t *testing.T) {
	ids := []string{"abcdef012345", "abcdef019999", "zzzzzzzz0000"}
	if i, err := pickID(ids, "zzzzzzzz"); err != nil || i != 2 {
		t.Errorf("unique prefix: %d %v", i, err)
	}
	if _, err := pickID(ids, "abcdef01"); err == nil || !strings.Contains(err.Error(), "모호") {
		t.Errorf("ambiguous: %v", err)
	}
	if i, err := pickID(ids, "abcdef012345"); err != nil || i != 0 {
		t.Errorf("full id: %d %v", i, err)
	}
	if _, err := pickID(ids, "nope1234"); err == nil {
		t.Error("missing should error")
	}
}
