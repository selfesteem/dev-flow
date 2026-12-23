package rag

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func openTemp(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "k.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func newEntry(kind Kind, title string) Entry {
	return Entry{Kind: kind, Status: StatusPending, Title: title, Body: "body of " + title}
}

func TestFingerprintNormalizes(t *testing.T) {
	a := Fingerprint(KindRule, "  Go 에러는  %w로 감싼다 ")
	b := Fingerprint(KindRule, "go 에러는 %w로 감싼다")
	if a != b {
		t.Fatalf("expected equal fingerprints: %s vs %s", a, b)
	}
	if len(a) != 16 {
		t.Fatalf("expected 16 hex chars, got %d", len(a))
	}
	if a == Fingerprint(KindPlan, "go 에러는 %w로 감싼다") {
		t.Fatal("different kinds must differ")
	}
}

func TestAddGetRoundTrip(t *testing.T) {
	s := openTemp(t)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	e := newEntry(KindRule, "rule one")
	e.Tags = []string{"go"}
	e.Sources = []Source{{Project: "p", Plan: "plan.json", ExecLog: "x.log", At: at}}
	got, out, err := s.Add(e)
	if err != nil || out != AddCreated {
		t.Fatalf("Add: %v %v", out, err)
	}
	if got.ID == "" || got.Occurrences != 1 {
		t.Fatalf("bad added entry: %+v", got)
	}
	g, ok, err := s.Get(got.ID)
	if err != nil || !ok {
		t.Fatalf("Get: %v %v", ok, err)
	}
	if !reflect.DeepEqual(g.Tags, []string{"go"}) || len(g.Sources) != 1 || !g.Sources[0].At.Equal(at) || g.Sources[0].Project != "p" {
		t.Fatalf("round trip mismatch: %+v", g)
	}
	if g.Title != e.Title || g.Body != e.Body || g.Kind != KindRule || g.Status != StatusPending {
		t.Fatalf("fields mismatch: %+v", g)
	}
	if _, ok, _ := s.Get("nope"); ok {
		t.Fatal("Get of missing id should be !ok")
	}
}

func TestAddMergesSameFingerprint(t *testing.T) {
	s := openTemp(t)
	e := newEntry(KindRule, "dup")
	e.Sources = []Source{{Project: "a"}}
	first, _, _ := s.Add(e)
	e.Sources = []Source{{Project: "b"}}
	merged, out, err := s.Add(e)
	if err != nil || out != AddMerged {
		t.Fatalf("expected AddMerged, got %v %v", out, err)
	}
	if merged.ID != first.ID || merged.Occurrences != 2 || len(merged.Sources) != 2 {
		t.Fatalf("bad merge: %+v", merged)
	}
	l, _ := s.List(ListFilter{})
	if len(l) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(l))
	}
}

func TestAddSuppressesRejected(t *testing.T) {
	s := openTemp(t)
	first, _, _ := s.Add(newEntry(KindRule, "bad"))
	if err := s.SetStatus(first.ID, StatusRejected); err != nil {
		t.Fatal(err)
	}
	_, out, err := s.Add(newEntry(KindRule, "bad"))
	if err != nil || out != AddSuppressed {
		t.Fatalf("expected AddSuppressed, got %v %v", out, err)
	}
	l, _ := s.List(ListFilter{Statuses: []Status{StatusPending}})
	if len(l) != 0 {
		t.Fatalf("expected 0 pending, got %d", len(l))
	}
	g, _, _ := s.Get(first.ID)
	if g.Occurrences != 2 {
		t.Fatalf("expected occurrences 2, got %d", g.Occurrences)
	}
}

func TestSetStatusApprovedSetsTime(t *testing.T) {
	s := openTemp(t)
	e, _, _ := s.Add(newEntry(KindRule, "ok"))
	if e.ApprovedAt != nil {
		t.Fatal("approved_at should be nil initially")
	}
	if err := s.SetStatus(e.ID, StatusApproved); err != nil {
		t.Fatal(err)
	}
	g, _, _ := s.Get(e.ID)
	if g.Status != StatusApproved || g.ApprovedAt == nil || time.Since(*g.ApprovedAt) > time.Minute {
		t.Fatalf("bad approval: %+v", g)
	}
	if err := s.SetStatus("missing", StatusApproved); err == nil {
		t.Fatal("expected error for missing id")
	}
}

func TestUpdateRecomputesFingerprint(t *testing.T) {
	s := openTemp(t)
	e, _, _ := s.Add(newEntry(KindRule, "old title"))
	e.Title = "new title"
	e.Body = "new body"
	e.Tags = []string{"x"}
	if err := s.Update(e); err != nil {
		t.Fatal(err)
	}
	g, _, _ := s.Get(e.ID)
	if g.Fingerprint != Fingerprint(KindRule, "new title") || g.Body != "new body" || len(g.Tags) != 1 {
		t.Fatalf("bad update: %+v", g)
	}
	// FTS stays in sync
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM entries_fts WHERE entries_fts MATCH '"new title"'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("fts new: %d %v", n, err)
	}
	if err := s.db.QueryRow(`SELECT count(*) FROM entries_fts WHERE entries_fts MATCH '"old title"'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("fts old: %d %v", n, err)
	}
}

func TestFTSTrigramKorean(t *testing.T) {
	s := openTemp(t)
	s.Add(newEntry(KindRule, "에러는 래핑해서 반환한다"))
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM entries_fts WHERE entries_fts MATCH '"래핑해"'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("trigram search: %d %v", n, err)
	}
}

func TestRemoveDeletesEmbedding(t *testing.T) {
	s := openTemp(t)
	e, _, _ := s.Add(newEntry(KindRule, "gone"))
	if err := s.PutEmbedding(e.ID, "m", []float32{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(e.ID); err != nil {
		t.Fatal(err)
	}
	m, err := s.Embeddings("m")
	if err != nil || len(m) != 0 {
		t.Fatalf("embeddings left: %v %v", m, err)
	}
	var n int
	s.db.QueryRow(`SELECT count(*) FROM entries_fts`).Scan(&n)
	if n != 0 {
		t.Fatalf("fts rows left: %d", n)
	}
	if _, ok, _ := s.Get(e.ID); ok {
		t.Fatal("entry still present")
	}
}

func TestIncrementSuspect(t *testing.T) {
	s := openTemp(t)
	e, _, _ := s.Add(newEntry(KindRule, "sus"))
	s.Add(newEntry(KindRule, "clean"))
	for i := 0; i < 2; i++ {
		if err := s.IncrementSuspect([]string{e.ID}); err != nil {
			t.Fatal(err)
		}
	}
	g, _, _ := s.Get(e.ID)
	if g.SuspectCount != 2 {
		t.Fatalf("suspect=%d", g.SuspectCount)
	}
	l, _ := s.List(ListFilter{MinSuspect: 2})
	if len(l) != 1 || l[0].ID != e.ID {
		t.Fatalf("list minsuspect: %+v", l)
	}
	if c, _ := s.Count(ListFilter{MinSuspect: 2}); c != 1 {
		t.Fatalf("count=%d", c)
	}
}

func TestRecordInjection(t *testing.T) {
	s := openTemp(t)
	e, _, _ := s.Add(newEntry(KindRule, "inj"))
	if err := s.RecordInjection("sess", "builder", []string{e.ID}); err != nil {
		t.Fatal(err)
	}
	var n int
	s.db.QueryRow(`SELECT count(*) FROM injections WHERE session_id='sess' AND stage='builder' AND entry_id=?`, e.ID).Scan(&n)
	if n != 1 {
		t.Fatalf("injection rows=%d", n)
	}
}

func TestEmbeddingsFilteredByModel(t *testing.T) {
	s := openTemp(t)
	e1, _, _ := s.Add(newEntry(KindRule, "one"))
	e2, _, _ := s.Add(newEntry(KindRule, "two"))
	e3, _, _ := s.Add(newEntry(KindRule, "three")) // stays pending
	_ = e3
	s.SetStatus(e1.ID, StatusApproved)
	s.SetStatus(e2.ID, StatusApproved)
	s.PutEmbedding(e1.ID, "a", []float32{0.5, -1.25})
	s.PutEmbedding(e2.ID, "b", []float32{1})
	m, err := s.Embeddings("a")
	if err != nil || len(m) != 1 || !reflect.DeepEqual(m[e1.ID], []float32{0.5, -1.25}) {
		t.Fatalf("Embeddings(a)=%v %v", m, err)
	}
	miss, err := s.MissingEmbeddings("b")
	if err != nil || len(miss) != 1 || miss[0].ID != e1.ID {
		t.Fatalf("MissingEmbeddings(b)=%+v %v", miss, err)
	}
	// replace existing
	if err := s.PutEmbedding(e1.ID, "a", []float32{9}); err != nil {
		t.Fatal(err)
	}
	m, _ = s.Embeddings("a")
	if !reflect.DeepEqual(m[e1.ID], []float32{9}) {
		t.Fatalf("not replaced: %v", m)
	}
}

func TestReopenPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "k.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	e, _, _ := s.Add(newEntry(KindPlan, "persist"))
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if _, ok, err := s2.Get(e.ID); err != nil || !ok {
		t.Fatalf("Get after reopen: %v %v", ok, err)
	}
}

func TestConcurrentWritersSameFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "k.db")
	var stores [2]*Store
	for i := range stores {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		stores[i] = s
	}
	var wg sync.WaitGroup
	errs := make(chan error, 100)
	for i, s := range stores {
		wg.Add(1)
		go func(i int, s *Store) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if _, _, err := s.Add(newEntry(KindRule, fmt.Sprintf("w%d-%d", i, j))); err != nil {
					errs <- err
				}
			}
		}(i, s)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("add error: %v", err)
	}
	if c, err := stores[0].Count(ListFilter{}); err != nil || c != 100 {
		t.Fatalf("count=%d err=%v", c, err)
	}
}

// v1 스키마(search_text 없음, FTS(title, body))로 만든 DB 가 Open 시 v2 로 이전되고
// 계속 검색되며, 다시 열어도(멱등) 깨지지 않는다.
func TestMigrateV1ToV2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schemaSQL); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_version(v) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO entries (id, kind, status, title, body, tags, sources, occurrences, suspect_count, fingerprint, created_at, updated_at, approved_at)
		VALUES ('old1','rule','approved','에러 래핑 규칙','fmt.Errorf 로 감싼다','[]','[]',1,0,'fp',1,1,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO entries_fts(rowid, title, body) SELECT rowid, title, body FROM entries`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	for i := 0; i < 2; i++ { // 두 번째 Open 은 멱등성 확인
		s, err := Open(path)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		var v int
		if err := s.db.QueryRow(`SELECT max(v) FROM schema_version`).Scan(&v); err != nil || v != 2 {
			t.Fatalf("version: %d %v", v, err)
		}
		e, ok, err := s.Get("old1")
		if err != nil || !ok || e.SearchText != "에러 래핑 규칙\nfmt.Errorf 로 감싼다" {
			t.Fatalf("migrated row: %+v %v %v", e, ok, err)
		}
		res, err := s.SearchKeyword(Query{Text: "fmt.Errorf 래핑"})
		if err != nil || len(res) != 1 || res[0].Entry.ID != "old1" {
			t.Fatalf("search after migrate: %+v %v", res, err)
		}
		if i == 0 {
			if _, _, err := s.Add(Entry{Kind: KindRule, Status: StatusApproved, Title: "새 항목", Body: "b", SearchText: "도커 멀티스테이지"}); err != nil {
				t.Fatal(err)
			}
		} else if res, _ := s.SearchKeyword(Query{Text: "멀티스테이지"}); len(res) != 1 {
			t.Fatalf("post-migration entry lost: %+v", res)
		}
		s.Close()
	}
}

func TestUpdateRefreshesStaleSearchText(t *testing.T) {
	s := openTemp(t)
	e, _, _ := s.Add(Entry{Kind: KindRule, Status: StatusPending, Title: "t", Body: "b", SearchText: "원래 검색어"})
	e.Body = "편집된 본문"
	if err := s.Update(e); err != nil {
		t.Fatal(err)
	}
	g, _, _ := s.Get(e.ID)
	if g.SearchText != "t\n편집된 본문" {
		t.Fatalf("stale search text kept: %q", g.SearchText)
	}
	g.SearchText = "명시 검색어"
	if err := s.Update(g); err != nil {
		t.Fatal(err)
	}
	g2, _, _ := s.Get(e.ID)
	if g2.SearchText != "명시 검색어" {
		t.Fatalf("explicit search text: %q", g2.SearchText)
	}
}

func TestResetSuspect(t *testing.T) {
	s := openTemp(t)
	e, _, _ := s.Add(newEntry(KindRule, "sus"))
	s.IncrementSuspect([]string{e.ID, e.ID})
	if err := s.ResetSuspect(e.ID); err != nil {
		t.Fatal(err)
	}
	g, _, _ := s.Get(e.ID)
	if g.SuspectCount != 0 {
		t.Fatalf("suspect: %d", g.SuspectCount)
	}
	if err := s.ResetSuspect("nope"); err == nil {
		t.Fatal("missing id must error")
	}
}
