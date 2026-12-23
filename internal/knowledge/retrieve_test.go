package knowledge

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/workflow"
	"github.com/selfesteem/dev-flow/rag"
)

func newStores(t *testing.T) *Stores {
	t.Helper()
	cfg := config.DefaultConfig().RAG
	cfg.MinScore = 0
	s, warns := OpenStores(cfg, t.TempDir()+"/p/knowledge.db", t.TempDir()+"/g/knowledge.db")
	if len(warns) != 0 || s.Project == nil || s.Global == nil {
		t.Fatalf("open: %v", warns)
	}
	t.Cleanup(s.Close)
	return s
}

func add(t *testing.T, st *rag.Store, k rag.Kind, status rag.Status, title, body string, tags ...string) rag.Entry {
	t.Helper()
	e, _, err := st.Add(rag.Entry{Kind: k, Status: status, Title: title, Body: body, Tags: tags})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func count(items []Item, scope string, kinds ...string) int {
	n := 0
	for _, it := range items {
		if it.Ref.Scope != scope {
			continue
		}
		for _, k := range kinds {
			if it.Ref.Kind == k {
				n++
				break
			}
		}
	}
	return n
}

func stageItems(r Retrieval, stage string) []Item {
	var out []Item
	for _, it := range r.Items {
		for _, s := range it.Ref.Stages {
			if s == stage {
				out = append(out, it)
			}
		}
	}
	return out
}

func TestRetrieveInitialLimits(t *testing.T) {
	s := newStores(t)
	for i := 0; i < 5; i++ {
		add(t, s.Project, rag.KindPlan, rag.StatusApproved, fmt.Sprintf("로그인 세션 기획 %d", i), "로그인 세션 만료 처리")
	}
	for i := 0; i < 7; i++ {
		add(t, s.Global, rag.KindRule, rag.StatusApproved, fmt.Sprintf("로그인 세션 규칙 %d", i), "로그인 세션 만료 처리 규칙")
	}
	r, err := s.RetrieveInitial("로그인 세션 만료 처리", nil)
	if err != nil {
		t.Fatal(err)
	}
	arch := stageItems(r, "architect")
	if count(arch, "project", "plan", "result") != 3 || count(arch, "global", "rule", "build_fix") != 5 {
		t.Fatalf("architect: %d/%d", count(arch, "project", "plan", "result"), count(arch, "global", "rule", "build_fix"))
	}
	if len(stageItems(r, "builder")) != len(arch) {
		t.Fatal("builder should equal architect set")
	}
	ver := stageItems(r, "verifier")
	if count(ver, "project", "plan", "result", "failure_fix") != 0 || count(ver, "global", "rule") != 5 || len(ver) != 5 {
		t.Fatalf("verifier: %d", len(ver))
	}
	if r.Mode != rag.ModeKeyword {
		t.Fatal(r.Mode)
	}
}

func TestRetrieveTagFilter(t *testing.T) {
	s := newStores(t)
	add(t, s.Global, rag.KindRule, rag.StatusApproved, "배포 세션 규칙 php", "배포 세션 만료 배포 세션 만료 배포", "php")
	free := add(t, s.Global, rag.KindRule, rag.StatusApproved, "배포 세션 규칙 공통", "배포")
	goE := add(t, s.Global, rag.KindRule, rag.StatusApproved, "배포 세션 규칙 go", "배포", "Go")
	r, err := s.RetrieveInitial("배포 세션 만료", []string{"go"})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, it := range r.Items {
		ids[it.Ref.ID] = true
	}
	if len(ids) != 2 || !ids[free.ID] || !ids[goE.ID] {
		t.Fatalf("%v", ids)
	}
}

func TestRetrieveMinScore(t *testing.T) {
	s := newStores(t)
	s.Cfg.MinScore = 0.99
	add(t, s.Project, rag.KindPlan, rag.StatusApproved, "로그인 세션", "로그인 세션")
	add(t, s.Global, rag.KindRule, rag.StatusApproved, "로그인 세션", "로그인 세션")
	r, err := s.RetrieveInitial("로그인 세션", nil)
	if err != nil || len(r.Items) != 0 {
		t.Fatal(err, r.Items)
	}
}

func TestRetrieveRealisticScoreVsDefaultMinScore(t *testing.T) {
	s := newStores(t)
	s.Cfg.MinScore = config.DefaultConfig().RAG.MinScore
	add(t, s.Global, rag.KindRule, rag.StatusApproved, "세션 만료 처리 규칙", "로그인 세션 만료 시 토큰 갱신")
	add(t, s.Global, rag.KindRule, rag.StatusApproved, "Docker 이미지 규칙", "멀티스테이지 빌드")
	r, err := s.RetrieveInitial("로그인 세션 만료 처리 기능 추가", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range r.Items {
		t.Logf("score %.4f %s", it.Ref.Score, it.Ref.Title)
	}
	if len(r.Items) != 1 {
		t.Fatalf("realistic match dropped by default MinScore: %d items", len(r.Items))
	}
}

func TestRetrieveSuspectDemotion(t *testing.T) {
	// 같은 제목·본문(종류만 다름)이라 점수가 같다 — 어느 쪽이 의심 항목이어도 뒤로 가야 한다.
	for _, suspectKind := range []rag.Kind{rag.KindRule, rag.KindBuildFix} {
		s := newStores(t)
		r1 := add(t, s.Global, rag.KindRule, rag.StatusApproved, "로그인 세션 규칙", "로그인 세션 만료")
		r2 := add(t, s.Global, rag.KindBuildFix, rag.StatusApproved, "로그인 세션 규칙", "로그인 세션 만료")
		bad, good := r1, r2
		if suspectKind == rag.KindBuildFix {
			bad, good = r2, r1
		}
		for i := 0; i < 3; i++ {
			if err := s.Global.IncrementSuspect([]string{bad.ID}); err != nil {
				t.Fatal(err)
			}
		}
		r, err := s.RetrieveInitial("로그인 세션 만료", nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Items) != 2 || r.Items[0].Ref.ID != good.ID || r.Items[1].Ref.ID != bad.ID {
			t.Fatalf("kind %s: %+v", suspectKind, r.Items)
		}
	}
}

// A rule that failed 3 times but passes most tasks keeps its rank.
func TestRetrieveKeepsRankBelowFailureShare(t *testing.T) {
	s := newStores(t)
	often := add(t, s.Global, rag.KindRule, rag.StatusApproved, "로그인 세션 규칙 만료", "로그인 세션 만료")
	add(t, s.Global, rag.KindBuildFix, rag.StatusApproved, "로그인 세션 유지", "로그인 세션")
	time.Sleep(3 * time.Millisecond)
	first := func() string {
		t.Helper()
		r, err := s.RetrieveInitial("로그인 세션 만료 규칙", nil)
		if err != nil || len(r.Items) != 2 {
			t.Fatalf("items = %+v err = %v", r.Items, err)
		}
		return r.Items[0].Ref.ID
	}
	for i := 0; i < 3; i++ {
		if err := s.Global.RecordOutcome(fmt.Sprintf("f%d", i), []string{often.ID}, false); err != nil {
			t.Fatal(err)
		}
		if err := s.Global.IncrementSuspect([]string{often.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if first() == often.ID {
		t.Fatal("3 of 3 failures should be demoted")
	}
	for i := 0; i < 9; i++ {
		if err := s.Global.RecordOutcome(fmt.Sprintf("p%d", i), []string{often.ID}, true); err != nil {
			t.Fatal(err)
		}
	}
	if first() != often.ID {
		t.Fatal("3 of 12 failures should keep its rank")
	}
}

func TestRetrieveNilStores(t *testing.T) {
	s := &Stores{Cfg: config.DefaultConfig().RAG}
	r, err := s.RetrieveInitial("x y z", nil)
	if err != nil || len(r.Items) != 0 {
		t.Fatal(err, r)
	}
	r, err = s.RetrieveRetry("x", "y", nil, nil)
	if err != nil || len(r.Items) != 0 {
		t.Fatal(err, r)
	}
	if got := s.Resolve([]workflow.KnowledgeRef{{ID: "a", Scope: "global"}}); len(got) != 0 {
		t.Fatal(got)
	}
	s.Close()
}

func TestRetrieveRetryKinds(t *testing.T) {
	s := newStores(t)
	for i := 0; i < 5; i++ {
		add(t, s.Project, rag.KindFailureFix, rag.StatusApproved, fmt.Sprintf("타입 오류 수정 %d", i), "타입 오류 컴파일 실패 수정")
		add(t, s.Global, rag.KindBuildFix, rag.StatusApproved, fmt.Sprintf("타입 오류 빌드 %d", i), "타입 오류 컴파일 실패 해결")
	}
	add(t, s.Global, rag.KindRule, rag.StatusApproved, "타입 오류 규칙", "타입 오류 컴파일 실패")
	r, err := s.RetrieveRetry("기능 추가", "타입 오류 컴파일 실패", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if count(r.Items, "project", "failure_fix") != 3 || count(r.Items, "global", "build_fix") != 3 || len(r.Items) != 6 {
		t.Fatalf("%d items", len(r.Items))
	}
	for _, it := range r.Items {
		if len(it.Ref.Stages) != 1 || it.Ref.Stages[0] != "builder" {
			t.Fatal(it.Ref.Stages)
		}
	}
	have := []string{r.Items[0].Ref.ID, r.Items[1].Ref.ID}
	r2, _ := s.RetrieveRetry("기능 추가", "타입 오류 컴파일 실패", nil, have)
	for _, it := range r2.Items {
		if it.Ref.ID == have[0] || it.Ref.ID == have[1] {
			t.Fatal("have not excluded")
		}
	}
}

func TestResolveSkipsMissing(t *testing.T) {
	s := newStores(t)
	a := add(t, s.Global, rag.KindRule, rag.StatusApproved, "규칙 하나", "본문 하나")
	b := add(t, s.Project, rag.KindPlan, rag.StatusApproved, "기획 하나", "본문 둘")
	gone := add(t, s.Global, rag.KindRule, rag.StatusApproved, "규칙 삭제", "본문")
	if err := s.Global.Remove(gone.ID); err != nil {
		t.Fatal(err)
	}
	rej := add(t, s.Global, rag.KindRule, rag.StatusApproved, "규칙 거절", "본문")
	s.Global.SetStatus(rej.ID, rag.StatusRejected)
	items := s.Resolve([]workflow.KnowledgeRef{
		{ID: a.ID, Scope: "global"}, {ID: gone.ID, Scope: "global"}, {ID: b.ID, Scope: "project"}, {ID: rej.ID, Scope: "global"},
	})
	if len(items) != 2 || items[0].Body != "본문 하나" || items[1].Body != "본문 둘" {
		t.Fatalf("%+v", items)
	}
}

type fakeEmb struct{ fail bool }

func (f fakeEmb) Model() string { return "fake" }
func (f fakeEmb) Embed(_ context.Context, texts []string) ([][]float32, error) {
	if f.fail {
		return nil, errors.New("down")
	}
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = []float32{1, 0}
	}
	return out, nil
}

func TestRetrieveModeReflectsEmbedder(t *testing.T) {
	s := newStores(t)
	add(t, s.Project, rag.KindPlan, rag.StatusApproved, "로그인 세션", "로그인 세션")
	add(t, s.Global, rag.KindRule, rag.StatusApproved, "로그인 세션", "로그인 세션")
	s.Embedder = fakeEmb{}
	r, err := s.RetrieveInitial("로그인 세션", nil)
	if err != nil || r.Mode != rag.ModeHybrid {
		t.Fatal(err, r.Mode)
	}
	s.Embedder = fakeEmb{fail: true}
	r, err = s.RetrieveInitial("로그인 세션", nil)
	if err != nil || r.Mode != rag.ModeKeyword || len(r.Items) == 0 {
		t.Fatal(err, r.Mode, len(r.Items))
	}
}

// countEmb는 호출 횟수를 센다(fail 이면 매번 실패).
type countEmb struct {
	calls *int
	fail  bool
}

func (c countEmb) Model() string { return "fake" }
func (c countEmb) Embed(_ context.Context, texts []string) ([][]float32, error) {
	*c.calls++
	if c.fail {
		return nil, errors.New("down")
	}
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = []float32{1, 0}
	}
	return out, nil
}

// I2: 질의는 Retrieve* 호출당 한 번만 임베딩한다(세 검색이 벡터 공유).
func TestRetrieveEmbedsQueryOnce(t *testing.T) {
	s := newStores(t)
	add(t, s.Project, rag.KindPlan, rag.StatusApproved, "로그인 세션", "로그인 세션")
	add(t, s.Global, rag.KindRule, rag.StatusApproved, "로그인 세션", "로그인 세션")
	n := 0
	s.Embedder = countEmb{calls: &n}
	r, err := s.RetrieveInitial("로그인 세션", nil)
	if err != nil || r.Mode != rag.ModeHybrid || n != 1 {
		t.Fatalf("initial: mode=%s calls=%d err=%v", r.Mode, n, err)
	}
	n = 0
	if r, err = s.RetrieveRetry("로그인 세션", "세션 만료 누락", nil, nil); err != nil || n != 1 {
		t.Fatalf("retry calls=%d err=%v", n, err)
	}
}

// I2: 첫 임베딩 실패로 차단기가 열리면 작업이 끝날 때까지(ResetEmbedding) 임베더를 부르지 않는다.
// EmbedFallback 은 처음 열린 호출에서만 true 다. 적재 임베딩도 같은 차단기를 따른다.
func TestEmbeddingBreaker(t *testing.T) {
	s := newStores(t)
	add(t, s.Project, rag.KindPlan, rag.StatusApproved, "로그인 세션", "로그인 세션")
	n := 0
	s.Embedder = countEmb{calls: &n, fail: true}
	r, err := s.RetrieveInitial("로그인 세션", nil)
	if err != nil || !r.EmbedFallback || r.EmbedErr == nil || r.Mode != rag.ModeKeyword || len(r.Items) == 0 || n != 1 || !s.EmbeddingDown() {
		t.Fatalf("first: %+v calls=%d err=%v", r, n, err)
	}
	r, _ = s.RetrieveRetry("로그인 세션", "", nil, nil)
	if r.EmbedFallback || n != 1 {
		t.Fatalf("breaker open must skip embedder: fallback=%v calls=%d", r.EmbedFallback, n)
	}
	e := add(t, s.Project, rag.KindResult, rag.StatusApproved, "결과", "b")
	if tripped, err := s.EmbedEntries(s.Project, []rag.Entry{e}); tripped || err != nil || n != 1 {
		t.Fatalf("ingest while open: %v %v calls=%d", tripped, err, n)
	}
	s.ResetEmbedding()
	if tripped, err := s.EmbedEntries(s.Project, []rag.Entry{e, e}); !tripped || err == nil || n != 2 {
		t.Fatalf("ingest trips once and stops: %v %v calls=%d", tripped, err, n)
	}
}

func TestRetrieveInitialExcludingSkipsAttachedPlan(t *testing.T) {
	s := newStores(t)
	a := add(t, s.Project, rag.KindPlan, rag.StatusApproved, "로그인 세션 기획 A", "로그인 세션 만료 처리")
	b := add(t, s.Project, rag.KindPlan, rag.StatusApproved, "로그인 세션 기획 B", "로그인 세션 만료 처리")
	r, err := s.RetrieveInitialExcluding("로그인 세션 만료 처리", nil, []string{a.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Items) != 1 || r.Items[0].Ref.ID != b.ID {
		t.Fatalf("items=%v", r.Items)
	}
	all, _ := s.RetrieveInitial("로그인 세션 만료 처리", nil)
	if len(all.Items) != 2 {
		t.Errorf("RetrieveInitial items=%d", len(all.Items))
	}
}
