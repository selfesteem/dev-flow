package rag

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

type fakeEmb struct {
	model string
	vec   []float32
	err   error
}

func (f fakeEmb) Embed(_ context.Context, texts []string) ([][]float32, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([][]float32, len(texts))
	for i := range out {
		out[i] = f.vec
	}
	return out, nil
}
func (f fakeEmb) Model() string { return f.model }

var approved = []Status{StatusApproved}

func TestHybridFallsBackOnError(t *testing.T) {
	s := openTestStore(t)
	addE(t, s, KindRule, StatusApproved, "에러 처리 규칙", "에러 래핑 규칙")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", 500)
	}))
	defer srv.Close()
	emb := &OpenAIEmbedder{BaseURL: srv.URL, ModelName: "m"}
	q := Query{Text: "에러 래핑", Statuses: approved}
	got, mode, err := s.Search(context.Background(), q, emb)
	if err != nil || mode != ModeKeyword {
		t.Fatalf("mode=%s err=%v", mode, err)
	}
	want, _ := s.SearchKeyword(q)
	if len(want) == 0 || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v want %+v", got, want)
	}
	// 임의 에러도 동일
	_, mode, err = s.Search(context.Background(), q, fakeEmb{model: "m", err: errors.New("x")})
	if err != nil || mode != ModeKeyword {
		t.Fatal(mode, err)
	}
}

func TestHybridNilEmbedder(t *testing.T) {
	s := openTestStore(t)
	addE(t, s, KindRule, StatusApproved, "에러 처리 규칙", "에러 래핑 규칙")
	res, mode, err := s.Search(context.Background(), Query{Text: "에러 래핑"}, nil)
	if err != nil || mode != ModeKeyword || len(res) != 1 {
		t.Fatalf("%v %s %v", res, mode, err)
	}
}

func TestHybridIgnoresOtherModelVectors(t *testing.T) {
	s := openTestStore(t)
	e := addE(t, s, KindRule, StatusApproved, "에러 처리 규칙", "에러 래핑 규칙")
	if err := s.PutEmbedding(e.ID, "old", []float32{1, 0}); err != nil {
		t.Fatal(err)
	}
	q := Query{Text: "에러 래핑", Statuses: approved}
	kw, _ := s.SearchKeyword(q)
	res, mode, err := s.Search(context.Background(), q, fakeEmb{model: "new", vec: []float32{1, 0}})
	if err != nil || mode != ModeHybrid || len(res) != 1 || res[0].Score != kw[0].Score {
		t.Fatalf("%+v %s %v (kw %v)", res, mode, err, kw)
	}
}

func TestHybridBoostsSemantic(t *testing.T) {
	s := openTestStore(t)
	sem := addE(t, s, KindRule, StatusApproved, "전혀 다른 제목", "관련 없는 본문")
	pend := addE(t, s, KindRule, StatusPending, "대기 항목", "대기 본문")
	other := addE(t, s, KindRule, StatusApproved, "차원 불일치", "다른 본문")
	for _, e := range []Entry{sem, pend} {
		s.PutEmbedding(e.ID, "new", []float32{1, 0})
	}
	s.PutEmbedding(other.ID, "new", []float32{1, 0, 0})
	res, mode, err := s.Search(context.Background(), Query{Text: "에러 래핑", Statuses: approved},
		fakeEmb{model: "new", vec: []float32{1, 0}})
	if err != nil || mode != ModeHybrid {
		t.Fatal(mode, err)
	}
	var found bool
	for _, r := range res {
		if r.Entry.ID == pend.ID {
			t.Fatal("pending leaked")
		}
		if r.Entry.ID == other.ID && r.Score != 0 {
			t.Fatalf("dim mismatch should be keyword-only: %v", r.Score)
		}
		if r.Entry.ID == sem.ID {
			found = true
			if r.Score < 0.5 || math.Abs(r.Score-0.5) > 1e-6 {
				t.Fatalf("score %v", r.Score)
			}
		}
	}
	if !found {
		t.Fatalf("semantic entry missing: %+v", res)
	}
	res, _, _ = s.Search(context.Background(), Query{Text: "에러 래핑", Statuses: approved, Limit: 1},
		fakeEmb{model: "new", vec: []float32{1, 0}})
	if len(res) != 1 || res[0].Entry.ID != sem.ID {
		t.Fatalf("limit: %+v", res)
	}
}

func TestEmbedEntry(t *testing.T) {
	s := openTestStore(t)
	e := addE(t, s, KindRule, StatusApproved, "t", "b")
	if err := s.EmbedEntry(context.Background(), e, fakeEmb{model: "m", vec: []float32{1, 2}}); err != nil {
		t.Fatal(err)
	}
	m, _ := s.Embeddings("m")
	if !reflect.DeepEqual(m[e.ID], []float32{1, 2}) {
		t.Fatal(m)
	}
}
