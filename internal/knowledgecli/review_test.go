package knowledgecli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/rag"
)

func reviewStore(t *testing.T) *rag.Store {
	t.Helper()
	s, err := rag.Open(filepath.Join(t.TempDir(), "g.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// seed는 Add 가 occurrences/suspect_count 를 1/0 으로 고정하므로 반복 Add·IncrementSuspect 로 값을 맞춘다.
func seed(t *testing.T, s *rag.Store, title string, st rag.Status, occ, suspect int, tags ...string) rag.Entry {
	t.Helper()
	time.Sleep(3 * time.Millisecond) // updated_at(ms) 구분
	var e rag.Entry
	for i := 0; i < occ; i++ {
		var err error
		e, _, err = s.Add(rag.Entry{Kind: rag.KindRule, Status: st, Title: title, Body: title + " 본문", Tags: tags})
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < suspect; i++ {
		if err := s.IncrementSuspect([]string{e.ID}); err != nil {
			t.Fatal(err)
		}
	}
	got, _, _ := s.Get(e.ID)
	return got
}

func key(m tea.Model, k tea.KeyMsg) ReviewModel {
	nm, _ := m.Update(k)
	return nm.(ReviewModel)
}

func runes(m ReviewModel, s string) ReviewModel {
	return key(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}

func special(m ReviewModel, t tea.KeyType) ReviewModel { return key(m, tea.KeyMsg{Type: t}) }

func TestReviewOrder(t *testing.T) {
	s := reviewStore(t)
	seed(t, s, "defer", rag.StatusDeferred, 1, 0)
	seed(t, s, "occ1new", rag.StatusPending, 1, 0)
	seed(t, s, "occ5", rag.StatusPending, 5, 0)
	seed(t, s, "sus", rag.StatusApproved, 1, 3)
	seed(t, s, "okapproved", rag.StatusApproved, 9, 0)
	m, err := NewReviewModel(s, SuspectReviewThreshold)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range m.Items() {
		got = append(got, e.Title)
	}
	want := []string{"sus", "occ5", "occ1new", "defer"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestReviewApproveConfirmsTags(t *testing.T) {
	s := reviewStore(t)
	e := seed(t, s, "A", rag.StatusPending, 2, 0, "go")
	seed(t, s, "B", rag.StatusPending, 1, 0)
	m, _ := NewReviewModel(s, 3)
	m = runes(m, "a")
	if !strings.Contains(m.View(), "go") || m.mode != modeTags {
		t.Fatalf("tag mode not prefilled: %s", m.View())
	}
	if m.tags.Value() != "go" {
		t.Fatalf("prefill = %q", m.tags.Value())
	}
	m.tags.SetValue("")
	m = runes(m, "Go, docker, GO")
	m = special(m, tea.KeyEnter)
	got, _, _ := s.Get(e.ID)
	if got.Status != rag.StatusApproved || strings.Join(got.Tags, ",") != "go,docker" {
		t.Fatalf("got %+v", got)
	}
	if m.idx != 1 || m.mode != modeBrowse {
		t.Errorf("idx=%d mode=%v", m.idx, m.mode)
	}
}

type failEmbedder struct{}

func (failEmbedder) Embed(context.Context, []string) ([][]float32, error) {
	return nil, errors.New("boom")
}
func (failEmbedder) Model() string { return "x" }

type okEmbedder struct{}

func (okEmbedder) Embed(_ context.Context, in []string) ([][]float32, error) {
	out := make([][]float32, len(in))
	for i := range in {
		out[i] = []float32{1, 0}
	}
	return out, nil
}
func (okEmbedder) Model() string { return "ok" }

func TestReviewApproveEmbeds(t *testing.T) {
	s := reviewStore(t)
	e := seed(t, s, "A", rag.StatusPending, 1, 0)
	m, _ := NewReviewModel(s, 3)
	m = m.WithEmbedder(okEmbedder{}, time.Second)
	m = special(runes(m, "a"), tea.KeyEnter)
	embs, err := s.Embeddings("ok")
	if err != nil || len(embs[e.ID]) != 2 {
		t.Fatalf("embeddings = %v err=%v", embs, err)
	}
}

func TestReviewEmbedFailureKeepsApproval(t *testing.T) {
	s := reviewStore(t)
	e := seed(t, s, "A", rag.StatusPending, 1, 0)
	m, _ := NewReviewModel(s, 3)
	m = m.WithEmbedder(failEmbedder{}, time.Second)
	m = special(runes(m, "a"), tea.KeyEnter)
	got, _, _ := s.Get(e.ID)
	if got.Status != rag.StatusApproved {
		t.Fatalf("status = %s", got.Status)
	}
	if !strings.Contains(m.View(), "임베딩 실패") {
		t.Errorf("no notice: %s", m.View())
	}
}

func TestReviewEditApprove(t *testing.T) {
	s := reviewStore(t)
	e := seed(t, s, "Old", rag.StatusPending, 1, 0, "a")
	m, _ := NewReviewModel(s, 3)
	m = runes(m, "e")
	if m.mode != modeEdit {
		t.Fatal("not in edit mode")
	}
	m.title.SetValue("새 제목")
	m = special(m, tea.KeyTab)
	m.body.SetValue("새 본문")
	m = special(m, tea.KeyTab)
	m.tags.SetValue("Rust, rust, Go")
	m = key(m, tea.KeyMsg{Type: tea.KeyCtrlS})
	got, _, _ := s.Get(e.ID)
	if got.Title != "새 제목" || got.Body != "새 본문" || got.Status != rag.StatusApproved || strings.Join(got.Tags, ",") != "rust,go" {
		t.Fatalf("got %+v", got)
	}
}

func TestReviewEditRejectsEmpty(t *testing.T) {
	s := reviewStore(t)
	e := seed(t, s, "Old", rag.StatusPending, 1, 0)
	m, _ := NewReviewModel(s, 3)
	m = runes(m, "e")
	m.title.SetValue("")
	m = key(m, tea.KeyMsg{Type: tea.KeyCtrlS})
	got, _, _ := s.Get(e.ID)
	if got.Status != rag.StatusPending || m.mode != modeEdit || !strings.Contains(m.View(), "비워둘 수 없습니다") {
		t.Fatalf("status=%s mode=%v", got.Status, m.mode)
	}
}

func TestReviewRejectDefer(t *testing.T) {
	s := reviewStore(t)
	a := seed(t, s, "A", rag.StatusPending, 3, 0)
	b := seed(t, s, "B", rag.StatusPending, 2, 0)
	c := seed(t, s, "C", rag.StatusPending, 1, 0)
	m, _ := NewReviewModel(s, 3)
	m = runes(m, "r")
	m = runes(m, "d")
	for id, want := range map[string]rag.Status{a.ID: rag.StatusRejected, b.ID: rag.StatusDeferred} {
		if g, _, _ := s.Get(id); g.Status != want {
			t.Errorf("%s = %s, want %s", id[:4], g.Status, want)
		}
	}
	// 편집 중 esc 는 변경 없음
	m = runes(m, "e")
	m.title.SetValue("변경")
	m = special(m, tea.KeyEsc)
	if g, _, _ := s.Get(c.ID); g.Title != "C" || g.Status != rag.StatusPending || m.mode != modeBrowse {
		t.Errorf("esc changed entry: %+v mode=%v", g, m.mode)
	}
	// 태그 확인 중 esc 도 변경 없음
	m = runes(m, "a")
	m = special(m, tea.KeyEsc)
	if g, _, _ := s.Get(c.ID); g.Status != rag.StatusPending {
		t.Errorf("tag esc approved entry")
	}
}

func TestReviewSuspectReReview(t *testing.T) {
	s := reviewStore(t)
	seed(t, s, "S", rag.StatusApproved, 1, 3, "old")
	seed(t, s, "R", rag.StatusApproved, 1, 4)
	m, _ := NewReviewModel(s, 3)
	if len(m.Items()) != 2 {
		t.Fatalf("items = %d", len(m.Items()))
	}
	// 첫 항목 재승인 → 상태 approved 유지, suspect_count 는 0 으로 초기화(R2)
	first := m.Items()[0]
	m = runes(m, "a")
	m.tags.SetValue("Go, NEW")
	m = special(m, tea.KeyEnter)
	if g, _, _ := s.Get(first.ID); g.Status != rag.StatusApproved || g.SuspectCount != 0 || strings.Join(g.Tags, ",") != "go,new" {
		t.Errorf("re-approve: %+v", g)
	}
	if m.Items()[0].SuspectCount != 0 {
		t.Errorf("model item suspect not reset: %d", m.Items()[0].SuspectCount)
	}
	second := m.Items()[1]
	m = runes(m, "r")
	if g, _, _ := s.Get(second.ID); g.Status != rag.StatusRejected {
		t.Errorf("reject on suspect = %s", g.Status)
	}
}

func TestReviewNavigationAndDone(t *testing.T) {
	s := reviewStore(t)
	seed(t, s, "A", rag.StatusPending, 2, 0)
	seed(t, s, "B", rag.StatusPending, 1, 0)
	m, _ := NewReviewModel(s, 3)
	if !strings.Contains(m.View(), "1/2") {
		t.Fatalf("view: %s", m.View())
	}
	m = special(m, tea.KeyRight)
	if m.idx != 1 || !strings.Contains(m.View(), "2/2") {
		t.Fatal("right")
	}
	m = special(m, tea.KeyLeft)
	if m.idx != 0 {
		t.Fatal("left")
	}
	m = runes(m, "d")
	m = runes(m, "d")
	if !strings.Contains(m.View(), "모든 후보를 검토했습니다") {
		t.Errorf("done view: %s", m.View())
	}
}

func TestReviewStoreErrorShownNotFatal(t *testing.T) {
	s := reviewStore(t)
	seed(t, s, "A", rag.StatusPending, 1, 0)
	m, _ := NewReviewModel(s, 3)
	s.Close()
	m = runes(m, "r")
	if !strings.Contains(m.View(), "저장 실패") || m.idx != 0 {
		t.Errorf("view: %s", m.View())
	}
}

func TestReviewEmpty(t *testing.T) {
	m, err := NewReviewModel(reviewStore(t), 3)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.View(), "검토할 후보가 없습니다") {
		t.Fatalf("view: %s", m.View())
	}
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil || cmd() != tea.Quit() {
		t.Errorf("q should quit")
	}
	_ = nm
}

func TestReviewShowsUsage(t *testing.T) {
	s := reviewStore(t)
	used := seed(t, s, "used", rag.StatusApproved, 3, 3)
	seed(t, s, "norecord", rag.StatusApproved, 2, 3)
	seed(t, s, "candidate", rag.StatusPending, 1, 0)
	for work, results := range map[string][]bool{"w1": {true}, "w2": {false, true}, "w3": {false}} {
		for _, passed := range results {
			if err := s.RecordOutcome(work, []string{used.ID}, passed); err != nil {
				t.Fatal(err)
			}
		}
	}
	today := time.Now().Format("2006-01-02")
	for _, tc := range []struct {
		lang       i18n.Lang
		want, none string
	}{
		{i18n.LangKo, "쓰인 작업 3건 · 통과 2건 (실패 없이 통과 1건) · " + today + "부터 집계", "쓰인 기록 없음 (이전 버전에서 한 작업은 세지 않음)"},
		{i18n.LangEn, "used by tasks: 3 · passed: 2 (without a failure: 1) · counted since " + today, "no use recorded (tasks from earlier versions are not counted)"},
	} {
		setLang(t, tc.lang)
		m, err := NewReviewModel(s, SuspectReviewThreshold)
		if err != nil {
			t.Fatal(err)
		}
		if v := m.View(); !strings.Contains(v, tc.want) {
			t.Errorf("used rule: %q not in\n%s", tc.want, v)
		}
		m = special(m, tea.KeyRight)
		if v := m.View(); !strings.Contains(v, tc.none) || strings.Contains(v, today) {
			t.Errorf("rule without records:\n%s", v)
		}
		m = special(m, tea.KeyRight)
		if v := m.View(); !strings.Contains(v, "candidate") || strings.Contains(v, tc.none) {
			t.Errorf("new candidate:\n%s", v)
		}
	}
}

func TestReviewSkipsRuleBelowFailureShare(t *testing.T) {
	s := reviewStore(t)
	often := seed(t, s, "often", rag.StatusApproved, 1, 3)
	rare := seed(t, s, "rare", rag.StatusApproved, 1, 3)
	time.Sleep(3 * time.Millisecond)
	for i := 0; i < 12; i++ {
		ids := []string{often.ID}
		if i < 5 {
			ids = append(ids, rare.ID)
		}
		if err := s.RecordOutcome(fmt.Sprintf("w%d", i), ids, i >= 3); err != nil {
			t.Fatal(err)
		}
	}
	m, err := NewReviewModel(s, SuspectReviewThreshold)
	if err != nil {
		t.Fatal(err)
	}
	if it := m.Items(); len(it) != 1 || it[0].ID != rare.ID {
		t.Fatalf("items = %+v, want only the rule that failed 3 of 5", it)
	}
}
