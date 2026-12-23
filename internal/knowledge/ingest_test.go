package knowledge

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/workflow"
	"github.com/selfesteem/dev-flow/rag"
)

const planJSON = `{"title":"세션 만료 처리","summary":"로그인 세션 만료를 처리한다","tasks":[{"title":"토큰 검증 추가"},{"title":"만료 UI 표시"}]}`

func baseTask() CompletedTask {
	return CompletedTask{
		PlanPath: "/x/plans/AI_PLAN_20260101_session.json", PlanContent: planJSON,
		Requirement: "세션 만료 처리", ExecLog: "/x/logs/e1.log", Attempts: 2,
		Verdict:  agent.Verdict{Passed: true, Issues: []string{"만료 누락"}},
		Failures: []string{"발견된 이슈: 만료 누락"}, At: time.Unix(1700000000, 0),
	}
}

func byKind(es []rag.Entry, k rag.Kind) *rag.Entry {
	for i := range es {
		if es[i].Kind == k {
			return &es[i]
		}
	}
	return nil
}

func TestIngestCompletedEntries(t *testing.T) {
	s := newStores(t)
	es, err := IngestCompleted(s.Project, baseTask(), false)
	if err != nil {
		t.Fatal(err)
	}
	plan, res := byKind(es, rag.KindPlan), byKind(es, rag.KindResult)
	if plan == nil || res == nil || byKind(es, rag.KindFailureFix) != nil {
		t.Fatalf("entries: %+v", es)
	}
	for _, want := range []string{"로그인 세션 만료를 처리한다", "토큰 검증 추가", "만료 UI 표시"} {
		if !strings.Contains(plan.Body, want) {
			t.Errorf("plan body missing %q: %s", want, plan.Body)
		}
	}
	if plan.Status != rag.StatusApproved || plan.Sources[0].Plan != "AI_PLAN_20260101_session.json" || plan.Sources[0].ExecLog != "/x/logs/e1.log" {
		t.Errorf("plan meta: %+v", plan)
	}
	if !filepath.IsAbs(plan.Sources[0].Project) {
		t.Errorf("project not abs: %q", plan.Sources[0].Project)
	}
	if !strings.Contains(res.Body, "시도 2회") || !strings.Contains(res.Body, "만료 누락") {
		t.Errorf("result body: %s", res.Body)
	}
	es, _ = IngestCompleted(s.Project, baseTask(), true)
	if ff := byKind(es, rag.KindFailureFix); ff == nil || !strings.Contains(ff.Body, "재시도 1회 후 통과") {
		t.Errorf("failure_fix: %+v", ff)
	}
}

func TestIngestNonJSONPlan(t *testing.T) {
	s := newStores(t)
	task := baseTask()
	task.PlanContent = "not json"
	task.Requirement = strings.Repeat("가", 100)
	es, err := IngestCompleted(s.Project, task, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := byKind(es, rag.KindPlan).Title; got != strings.Repeat("가", 60) {
		t.Errorf("title = %q", got)
	}
}

func TestIngestTwiceMerges(t *testing.T) {
	s := newStores(t)
	IngestCompleted(s.Project, baseTask(), true)
	IngestCompleted(s.Project, baseTask(), true)
	if n, _ := s.Project.Count(rag.ListFilter{}); n != 3 {
		t.Fatalf("count = %d, want 3", n)
	}
	es, _ := s.Project.List(rag.ListFilter{Kinds: []rag.Kind{rag.KindPlan}})
	if es[0].Occurrences != 2 {
		t.Errorf("occurrences = %d", es[0].Occurrences)
	}
}

func TestBackfill(t *testing.T) {
	s := newStores(t)
	dir := t.TempDir()
	w := func(name, c string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("AI_PLAN_20260101_a.json", planJSON)
	w("AI_PLAN_20260101_a_RESULT.json", `{"plan":"AI_PLAN_20260101_a.json","requirement":"r","passed":true,"attempts":1,"issues":[],"verified_at":"2026-01-01T00:00:00Z"}`)
	w("AI_PLAN_20260102_b.json", `{"title":"다른 작업","tasks":["x"]}`)
	w("AI_PLAN_20260103_abcdef0_TEMP.json", planJSON)
	w("AI_PLAN_20260104_c.json.raw.txt", "raw")
	added, skipped, err := Backfill(s.Project, dir)
	if err != nil || added != 3 || skipped != 0 {
		t.Fatalf("added=%d skipped=%d err=%v", added, skipped, err)
	}
	added, skipped, _ = Backfill(s.Project, dir)
	if added != 0 || skipped != 3 {
		t.Errorf("rerun added=%d skipped=%d", added, skipped)
	}
}

func TestSuspectTargets(t *testing.T) {
	k := workflow.KnowledgeState{
		Refs: []workflow.KnowledgeRef{
			{ID: "g1", Scope: "global", Stages: []string{"builder", "verifier"}},
			{ID: "g2", Scope: "global", Stages: []string{"builder"}},
			{ID: "g3", Scope: "global", Stages: []string{"verifier"}},
			{ID: "g4", Scope: "global", Stages: []string{"architect"}},
			{ID: "p1", Scope: "project", Stages: []string{"builder"}},
		},
		Excluded:      []string{"g2"},
		SuspectMarked: []string{"g3"},
	}
	got := SuspectTargets(k)
	if len(got) != 1 || got[0] != "g1" {
		t.Fatalf("got %v", got)
	}
}

func TestIngestEmbedsWhenEnabled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"embedding":[1,0],"index":0}]}`))
	}))
	defer srv.Close()
	s := newStores(t)
	es, _ := IngestCompleted(s.Project, baseTask(), false)
	emb := &rag.OpenAIEmbedder{BaseURL: srv.URL, ModelName: "m"}
	if err := EmbedEntries(s.Project, es, emb, time.Second); err != nil {
		t.Fatal(err)
	}
	v, _ := s.Project.Embeddings("m")
	if len(v) != 2 {
		t.Fatalf("embeddings = %d", len(v))
	}
}

func TestIngestEmbedFailureStillStores(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", 500)
	}))
	defer srv.Close()
	s := newStores(t)
	es, err := IngestCompleted(s.Project, baseTask(), false)
	if err != nil {
		t.Fatal(err)
	}
	emb := &rag.OpenAIEmbedder{BaseURL: srv.URL, ModelName: "m"}
	if err := EmbedEntries(s.Project, es, emb, time.Second); err == nil {
		t.Error("want error")
	}
	if n, _ := s.Project.Count(rag.ListFilter{}); n != 2 {
		t.Errorf("stored = %d", n)
	}
	if v, _ := s.Project.Embeddings("m"); len(v) != 0 {
		t.Errorf("embeddings = %d", len(v))
	}
}

// 기본 timeout<=0 이면 즉시 타임아웃이 아니라 3초를 쓴다.
func TestEmbedEntriesZeroTimeoutUsesDefault(t *testing.T) {
	s := newStores(t)
	es, err := IngestCompleted(s.Project, baseTask(), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := EmbedEntries(s.Project, es, fakeEmb{}, 0); err != nil {
		t.Fatalf("timeout 0: %v", err)
	}
}

// M7: 제목이 같은 다른 작업(다른 최종 기획서)은 병합되지 않는다. 같은 기획서 재적재는 병합.
func TestIngestFingerprintIncludesPlan(t *testing.T) {
	s := newStores(t)
	a := baseTask()
	b := baseTask()
	b.PlanPath = "/x/plans/AI_PLAN_20260202_session_2.json"
	for _, tk := range []CompletedTask{a, b, a} {
		if _, err := IngestCompleted(s.Project, tk, true); err != nil {
			t.Fatal(err)
		}
	}
	n, _ := s.Project.Count(rag.ListFilter{})
	if n != 6 {
		t.Fatalf("entries = %d, want 6 (3 per plan)", n)
	}
	es, _ := s.Project.List(rag.ListFilter{Kinds: []rag.Kind{rag.KindPlan}})
	occ := 0
	for _, e := range es {
		occ += e.Occurrences
	}
	if occ != 3 {
		t.Fatalf("same-plan re-ingest should merge: occ=%d", occ)
	}
}

const planDocMD = "# 로그인 설계\n\n<!-- slug: login -->\n로그인 세션 만료 처리를 설계한다.\n\n## 세션 저장소\n내용\n\n## 만료 정책\n내용\n"

func TestIngestPlanDoc(t *testing.T) {
	s := newStores(t)
	es, err := IngestPlanDoc(s.Project, PlanDocTask{PlanPath: ".dev-flow/plans/PLAN_20261112_login.md", Content: planDocMD, At: time.Now()})
	if err != nil || len(es) != 1 {
		t.Fatalf("es=%v err=%v", es, err)
	}
	e := es[0]
	if e.Kind != rag.KindPlan || e.Title != "로그인 설계" {
		t.Fatalf("kind=%s title=%q", e.Kind, e.Title)
	}
	if !strings.Contains(e.Body, "세션 저장소") || !strings.Contains(e.Body, "만료 정책") {
		t.Errorf("body=%q", e.Body)
	}
	if len(e.Sources) == 0 || e.Sources[0].Plan != "PLAN_20261112_login.md" {
		t.Errorf("sources=%v", e.Sources)
	}
}

func TestIngestPlanDocTitleFallback(t *testing.T) {
	s := newStores(t)
	es, err := IngestPlanDoc(s.Project, PlanDocTask{PlanPath: "PLAN_x.md", Content: "제목 없음", Requirement: "결제 모듈 추가"})
	if err != nil || len(es) != 1 || es[0].Title != "결제 모듈 추가" {
		t.Fatalf("es=%v err=%v", es, err)
	}
}

func TestBackfillIncludesPlanDocs(t *testing.T) {
	s := newStores(t)
	dir := t.TempDir()
	w := func(name, c string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("PLAN_20261112_a.md", planDocMD)
	w("PLAN_20261112_abc1234_TEMP.md", planDocMD)
	w("AI_PLAN_20261112_b.json", `{"title":"다른 작업","tasks":["x"]}`)
	w("AI_PLAN_20261112_b_RESULT.json", `{"plan":"AI_PLAN_20261112_b.json","requirement":"r","passed":true,"attempts":1,"issues":[],"verified_at":"2026-01-01T00:00:00Z"}`)
	added, skipped, err := Backfill(s.Project, dir)
	if err != nil || added != 3 || skipped != 0 {
		t.Fatalf("added=%d skipped=%d err=%v", added, skipped, err)
	}
	added, skipped, _ = Backfill(s.Project, dir)
	if added != 0 || skipped != 3 {
		t.Errorf("rerun added=%d skipped=%d", added, skipped)
	}
}

func TestPlanEntryIDs(t *testing.T) {
	s := newStores(t)
	a, _ := IngestPlanDoc(s.Project, PlanDocTask{PlanPath: "PLAN_a.md", Content: "# A 작업\n본문"})
	IngestPlanDoc(s.Project, PlanDocTask{PlanPath: "PLAN_b.md", Content: "# B 작업\n본문"})
	ids, err := PlanEntryIDs(s.Project, "PLAN_a.md")
	if err != nil || len(ids) != 1 || ids[0] != a[0].ID {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
}

func TestPlanKeyFlatAndWork(t *testing.T) {
	plans := filepath.Join(".dev-flow", "plans")
	cases := []struct{ path, want string }{
		{filepath.Join(plans, "AI_PLAN_x.json"), "AI_PLAN_x.json"},
		{filepath.Join(plans, "20261211_a", "stage1.json"), "20261211_a/stage1.json"},
		{"./" + filepath.Join(plans, "20261211_a", "PLAN.md"), "20261211_a/PLAN.md"},
		{"/x/plans/AI_PLAN_y.json", "AI_PLAN_y.json"}, // plans 밖(상대 기준과 절대 경로) → basename
		{"PLAN_x.md", "PLAN_x.md"},                    // plans 밖 → basename
	}
	for _, c := range cases {
		if got := PlanKey(plans, c.path); got != c.want {
			t.Errorf("PlanKey(%q) = %q, want %q", c.path, got, c.want)
		}
	}
	abs, _ := filepath.Abs(plans)
	if got := PlanKey(abs, filepath.Join(plans, "20261211_a", "stage1.json")); got != "20261211_a/stage1.json" {
		t.Errorf("절대 기준·상대 경로 = %q", got)
	}
}

func TestIngestTwoWorksSameStageNameNotMerged(t *testing.T) {
	s := newStores(t)
	plans := t.TempDir()
	a := baseTask()
	a.PlansDir, a.PlanPath = plans, filepath.Join(plans, "20261211_a", "stage1.json")
	b := baseTask()
	b.PlansDir, b.PlanPath = plans, filepath.Join(plans, "20261211_b", "stage1.json")
	for _, tk := range []CompletedTask{a, b} {
		if _, err := IngestCompleted(s.Project, tk, false); err != nil {
			t.Fatal(err)
		}
	}
	es, _ := s.Project.List(rag.ListFilter{Kinds: []rag.Kind{rag.KindPlan}})
	if len(es) != 2 {
		t.Fatalf("plan 항목 = %d, want 2", len(es))
	}
	ids, err := PlanEntryIDs(s.Project, "20261211_a/stage1.json")
	if err != nil || len(ids) != 2 { // plan + result
		t.Fatalf("ids=%v err=%v", ids, err)
	}
}

func TestBackfillIncludesWorkDirs(t *testing.T) {
	s := newStores(t)
	dir := t.TempDir()
	w := func(name, c string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("AI_PLAN_20261211_flat.json", `{"title":"평면 작업","tasks":["x"]}`)
	w("20261211_work/stage1.json", `{"title":"업무 1단계","tasks":["y"]}`)
	w("20261211_work/stage1_RESULT.json", `{"plan":"stage1.json","requirement":"r","passed":true,"attempts":1,"issues":[],"verified_at":"2026-01-01T00:00:00Z"}`)
	w("20261211_work/stage2_TEMP.json", `{"title":"업무 2단계","tasks":["z"]}`)
	w("20261211_work/work.json", `{"id":"20261211_work"}`)
	w("20261211_doc/PLAN.md", planDocMD)
	w("20261211_abc1234_TEMP/PLAN_TEMP.md", planDocMD)
	w("20261211_abc1234_TEMP/stage1_TEMP.json", planJSON)
	added, skipped, err := Backfill(s.Project, dir)
	// 평면 plan 1 + 업무 stage1 plan·result 2 + PLAN.md 1
	if err != nil || added != 4 || skipped != 0 {
		t.Fatalf("added=%d skipped=%d err=%v", added, skipped, err)
	}
	ids, _ := PlanEntryIDs(s.Project, "20261211_work/stage1.json")
	if len(ids) != 2 {
		t.Errorf("업무 단계 키 ids=%v", ids)
	}
	ids, _ = PlanEntryIDs(s.Project, "20261211_doc/PLAN.md")
	if len(ids) != 1 {
		t.Errorf("업무 PLAN.md 키 ids=%v", ids)
	}
	added, _, _ = Backfill(s.Project, dir)
	if added != 0 {
		t.Errorf("rerun added=%d", added)
	}
}

func TestIngestWorkStageTitle(t *testing.T) {
	s := newStores(t)
	tk := baseTask()
	tk.PlansDir, tk.PlanPath = "/x/plans", "/x/plans/20261211_w/stage2.json"
	tk.WorkTitle, tk.StageIndex, tk.StageTitle = "로그 개편", 2, "보존 정책"
	es, err := IngestCompleted(s.Project, tk, true)
	if err != nil {
		t.Fatal(err)
	}
	if p := byKind(es, rag.KindPlan); p == nil || p.Title != "로그 개편 — 2단계: 보존 정책" {
		t.Fatalf("plan = %+v", p)
	}
	if r := byKind(es, rag.KindResult); r == nil || r.Title != "결과: 로그 개편 — 2단계: 보존 정책" {
		t.Fatalf("result = %+v", r)
	}
	// 평면(업무 정보 없음)은 기획서 제목 그대로
	es, _ = IngestCompleted(s.Project, baseTask(), false)
	if p := byKind(es, rag.KindPlan); p == nil || p.Title != "세션 만료 처리" {
		t.Fatalf("flat plan = %+v", p)
	}
}

func TestWorkStageLabel(t *testing.T) {
	two := workflow.Work{Title: "W", Stages: []workflow.WorkStage{{Index: 1, Title: "a"}, {Index: 2, Title: "b"}}}
	if wt, st := WorkStageLabel(two, 2); wt != "W" || st != "b" {
		t.Errorf("2단계 업무 = %q %q", wt, st)
	}
	if wt, _ := WorkStageLabel(two, 3); wt != "" {
		t.Error("없는 단계는 빈 값")
	}
	one := workflow.Work{Title: "W", Stages: []workflow.WorkStage{{Index: 1, Title: "a"}}}
	if wt, _ := WorkStageLabel(one, 1); wt != "" {
		t.Error("1단계 업무는 빈 값(기획서 제목 유지)")
	}
}

func TestBackfillWorkStageTitle(t *testing.T) {
	s := newStores(t)
	dir := t.TempDir()
	w := func(name, c string) {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("20261211_multi/work.json", `{"title":"로그 개편","stages":[{"index":1,"title":"엔진"},{"index":2,"title":"보존 정책"}]}`)
	w("20261211_multi/stage1.json", `{"title":"엔진 기획","tasks":["x"]}`)
	w("20261211_multi/stage2.json", `{"title":"보존 기획","tasks":["y"]}`)
	w("20261211_single/work.json", `{"title":"단일","stages":[{"index":1,"title":"하나"}]}`)
	w("20261211_single/stage1.json", `{"title":"단일 기획","tasks":["z"]}`)
	w("20261211_nowork/stage1.json", `{"title":"work 없음","tasks":["q"]}`)
	if _, _, err := Backfill(s.Project, dir); err != nil {
		t.Fatal(err)
	}
	es, _ := s.Project.List(rag.ListFilter{Kinds: []rag.Kind{rag.KindPlan}})
	got := map[string]bool{}
	for _, e := range es {
		got[e.Title] = true
	}
	for _, want := range []string{"로그 개편 — 1단계: 엔진", "로그 개편 — 2단계: 보존 정책", "단일 기획", "work 없음"} {
		if !got[want] {
			t.Errorf("제목 %q 없음: %v", want, got)
		}
	}
}
