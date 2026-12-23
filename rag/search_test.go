package rag

import (
	"fmt"
	"strings"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir() + "/k.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func addE(t *testing.T, s *Store, k Kind, st Status, title, body string) Entry {
	t.Helper()
	e, _, err := s.Add(Entry{Kind: k, Status: st, Title: title, Body: body})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestSearchRanksRelevant(t *testing.T) {
	s := openTestStore(t)
	goE := addE(t, s, KindRule, StatusApproved, "Go 에러 래핑", "fmt.Errorf %w 로 에러를 래핑한다")
	addE(t, s, KindRule, StatusApproved, "PHP 동적 프로퍼티 금지", "PHP 8.2 deprecated")
	addE(t, s, KindRule, StatusApproved, "Docker 멀티스테이지 빌드", "빌드 이미지 분리")
	res, err := s.SearchKeyword(Query{Text: "fmt.Errorf 에러 래핑", Statuses: []Status{StatusApproved}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res) == 0 || res[0].Entry.ID != goE.ID || res[0].Score <= 0 || res[0].Score >= 1 {
		t.Fatalf("unexpected: %+v", res)
	}
}

func TestSearchFiltersStatusKind(t *testing.T) {
	s := openTestStore(t)
	addE(t, s, KindRule, StatusApproved, "에러 처리 규칙", "에러 래핑 규칙")
	addE(t, s, KindRule, StatusPending, "에러 처리 대기", "에러 래핑 대기")
	fix := addE(t, s, KindBuildFix, StatusApproved, "에러 빌드 수정", "에러 래핑 빌드")
	res, _ := s.SearchKeyword(Query{Text: "에러 래핑", Statuses: []Status{StatusApproved}})
	if len(res) != 2 {
		t.Fatalf("want 2 approved, got %d", len(res))
	}
	for _, r := range res {
		if r.Entry.Status != StatusApproved {
			t.Fatal("non-approved leaked")
		}
	}
	res, _ = s.SearchKeyword(Query{Text: "에러 래핑", Kinds: []Kind{KindBuildFix}, Statuses: []Status{StatusApproved}})
	if len(res) != 1 || res[0].Entry.ID != fix.ID {
		t.Fatalf("kind filter: %+v", res)
	}
}

func TestSearchShortKoreanTokens(t *testing.T) {
	s := openTestStore(t)
	addE(t, s, KindRule, StatusApproved, "세션", "로그인 버그 원인은 세션 만료")
	res, err := s.SearchKeyword(Query{Text: "로그인 버그", Statuses: []Status{StatusApproved}})
	if err != nil || len(res) < 1 {
		t.Fatalf("res=%v err=%v", res, err)
	}
	// 서로 다른 짧은 토큰 2개 이상 → 인정
	res, _ = s.SearchKeyword(Query{Text: "세션 만료", Statuses: []Status{StatusApproved}})
	if len(res) != 1 || res[0].Score <= 0 {
		t.Fatalf("2 short tokens: %+v", res)
	}
}

// 짧은 토큰 하나만 겹치는 항목은 점수 0(제외)이다.
func TestSearchSingleShortTokenIgnored(t *testing.T) {
	s := openTestStore(t)
	addE(t, s, KindRule, StatusApproved, "세션", "로그인 원인은 세션 만료")
	for _, q := range []string{"만료", "세션 페이지네이션 설계"} {
		res, err := s.SearchKeyword(Query{Text: q, Statuses: []Status{StatusApproved}})
		if err != nil || len(res) != 0 {
			t.Fatalf("%q: res=%+v err=%v", q, res, err)
		}
	}
}

// 흔한 2음절 낱말(불용어)은 질의에서 버린다.
func TestSearchStopwordsDropped(t *testing.T) {
	s := openTestStore(t)
	addE(t, s, KindResult, StatusApproved, "결과: 내보내기", "요약: 결과 검증 통과 수정 추가")
	res, err := s.SearchKeyword(Query{Text: "검색 결과 페이지 개선 수정 추가 검증", Statuses: []Status{StatusApproved}})
	if err != nil || len(res) != 0 {
		t.Fatalf("stopwords must not match: %+v %v", res, err)
	}
	long, short := tokenize("결과 수정 추가 재시도 테스트 로그인 세션")
	if len(long) != 1 || long[0] != "로그인" || len(short) != 1 || short[0] != "세션" {
		t.Fatalf("tokenize: %v %v", long, short)
	}
}

// 거대한 질의도 SQL 식 깊이 한도에 걸리지 않고 상한 토큰만 쓴다.
func TestSearchHugeQueryCapped(t *testing.T) {
	s := openTestStore(t)
	addE(t, s, KindRule, StatusApproved, "에러 래핑", "fmt.Errorf 로 감싼다")
	var b strings.Builder
	for i := 0; i < 5000; i++ {
		fmt.Fprintf(&b, "가%c ", rune(0xAC00+i%11000))
		fmt.Fprintf(&b, "tok%d ", i)
	}
	long, short := tokenize(b.String())
	if len(long)+len(short) != maxQueryTokens {
		t.Fatalf("token cap: %d", len(long)+len(short))
	}
	res, err := s.SearchKeyword(Query{Text: b.String(), Statuses: []Status{StatusApproved}})
	if err != nil {
		t.Fatalf("huge query: %v", err)
	}
	if len(res) > 1 {
		t.Fatalf("sane result count: %d", len(res))
	}
}

// 색인은 Body 가 아니라 SearchText 를 쓴다.
func TestSearchUsesSearchText(t *testing.T) {
	s := openTestStore(t)
	e, _, err := s.Add(Entry{Kind: KindPlan, Status: StatusApproved, Title: "내보내기", Body: "요구사항: 페이지네이션 라벨", SearchText: "CSV 내보내기 날짜 형식"})
	if err != nil {
		t.Fatal(err)
	}
	if res, _ := s.SearchKeyword(Query{Text: "페이지네이션"}); len(res) != 0 {
		t.Fatalf("body must not be indexed: %+v", res)
	}
	res, _ := s.SearchKeyword(Query{Text: "날짜 형식"})
	if len(res) != 1 || res[0].Entry.ID != e.ID || res[0].Entry.SearchText != "CSV 내보내기 날짜 형식" {
		t.Fatalf("search text: %+v", res)
	}
}

func TestSearchExcludeIDs(t *testing.T) {
	s := openTestStore(t)
	a := addE(t, s, KindRule, StatusApproved, "에러 래핑 A", "본문")
	b := addE(t, s, KindRule, StatusApproved, "에러 래핑 B", "본문")
	res, _ := s.SearchKeyword(Query{Text: "에러 래핑", ExcludeIDs: []string{a.ID}})
	if len(res) != 1 || res[0].Entry.ID != b.ID {
		t.Fatalf("%+v", res)
	}
}

func TestSearchLimit(t *testing.T) {
	s := openTestStore(t)
	addE(t, s, KindRule, StatusApproved, "에러 래핑 A", "x")
	addE(t, s, KindRule, StatusApproved, "에러 래핑 B", "x")
	res, _ := s.SearchKeyword(Query{Text: "에러 래핑", Limit: 1})
	if len(res) != 1 {
		t.Fatalf("limit: %d", len(res))
	}
}

func TestSearchEmptyText(t *testing.T) {
	s := openTestStore(t)
	addE(t, s, KindRule, StatusApproved, "에러 래핑", "x")
	for _, txt := range []string{"", "   ", "%.-", "a"} {
		res, err := s.SearchKeyword(Query{Text: txt})
		if err != nil || len(res) != 0 {
			t.Fatalf("%q: res=%v err=%v", txt, res, err)
		}
	}
}

func TestSearchSpecialChars(t *testing.T) {
	s := openTestStore(t)
	addE(t, s, KindRule, StatusApproved, "abc 규칙", "OR bcd")
	if _, err := s.SearchKeyword(Query{Text: `"a" OR (b* -c`}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SearchKeyword(Query{Text: `abc" OR "bcd NEAR(`}); err != nil {
		t.Fatal(err)
	}
}
