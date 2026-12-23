package knowledgecli

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/rag"
)

// Stage 3 i18n: 대표 경로(사용법 오류·list 빈 목록/항목·add·review 렌더링)를 en
// 모드로 실행해 출력에 한글이 없는지 검증한다. ko는 기존 문구를 유지하고 종료
// 코드는 언어와 무관해야 한다. 목록 표 헤더·flag 기술어(예: "rule|build_fix")와
// 항목 데이터는 원래 ASCII다.

func hasHangul(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r >= '가' && r <= '힣' })
}

// setLang은 언어를 바꾸고 테스트 종료 시 이전 값을 복원한다.
func setLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	prev := i18n.Current()
	i18n.SetLang(l)
	t.Cleanup(func() { i18n.SetLang(prev) })
}

// seedASCII는 en 모드 no-Hangul 검증에 쓰는 순수 ASCII 항목을 심는다.
// (seed 헬퍼가 본문에 "본문" 접미사를 붙이므로 별도로 만든다.)
func seedASCII(t *testing.T, s *rag.Store, title string) rag.Entry {
	t.Helper()
	e, _, err := s.Add(rag.Entry{Kind: rag.KindRule, Status: rag.StatusPending, Title: title, Body: title + " body"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// 알 수 없는 명령 — en/ko 모두 exit 2, en stderr에는 한글이 없다.
func TestKbcliUnknownCommandByLanguage(t *testing.T) {
	cfg := setup(t)

	setLang(t, i18n.LangEn)
	codeEn, _, errEn := run(cfg, "bogus")
	if codeEn != 2 {
		t.Fatalf("en 종료 코드 = %d, want 2 (stderr=%q)", codeEn, errEn)
	}
	if hasHangul(errEn) {
		t.Errorf("en 사용법 오류에 한글 포함:\n%s", errEn)
	}
	if !strings.Contains(errEn, "Unknown command: bogus") || !strings.Contains(errEn, "Usage: dev-flow knowledge") {
		t.Errorf("en 사용법 오류에 안내 문구 없음:\n%s", errEn)
	}

	setLang(t, i18n.LangKo)
	codeKo, _, errKo := run(cfg, "bogus")
	if codeKo != codeEn {
		t.Errorf("종료 코드가 언어마다 다름: en=%d ko=%d", codeEn, codeKo)
	}
	if !strings.Contains(errKo, "알 수 없는 명령") || !strings.Contains(errKo, "사용법: dev-flow knowledge") {
		t.Errorf("ko 사용법 오류에 기존 문구 없음:\n%s", errKo)
	}
}

// list 빈 목록 — 표 헤더만 나오며 en에는 한글이 없다. ko는 종료 코드만 동일.
func TestKbcliListEmptyByLanguage(t *testing.T) {
	cfg := setup(t)

	setLang(t, i18n.LangEn)
	codeEn, out, errOut := run(cfg, "list")
	if codeEn != 0 {
		t.Fatalf("en 종료 코드 = %d, want 0 (stderr=%q)", codeEn, errOut)
	}
	if hasHangul(out) || hasHangul(errOut) {
		t.Errorf("en 빈 목록 출력에 한글 포함: out=%q err=%q", out, errOut)
	}
	for _, want := range []string{"ID", "SCOPE", "KIND", "STATUS", "TITLE"} {
		if !strings.Contains(out, want) {
			t.Errorf("en 빈 목록에 표 헤더 %q 없음:\n%s", want, out)
		}
	}

	setLang(t, i18n.LangKo)
	codeKo, _, _ := run(cfg, "list")
	if codeKo != codeEn {
		t.Errorf("종료 코드가 언어마다 다름: en=%d ko=%d", codeEn, codeKo)
	}
}

// add + list — en은 성공·목록 출력에 한글이 없다. ko는 기존 문구를 유지한다.
func TestKbcliAddListByLanguage(t *testing.T) {
	cfg := setup(t)

	setLang(t, i18n.LangEn)
	code, out, errOut := run(cfg, "add", "--kind", "rule", "--tags", "go,sql", "--title", "Error wrapping", "--body", "use %w")
	if code != 0 {
		t.Fatalf("en add 종료 코드 = %d, want 0 (stderr=%q)", code, errOut)
	}
	if !strings.Contains(out, "Added: ") {
		t.Errorf("en add 출력에 성공 문구 없음: %q", out)
	}
	code, out, errOut = run(cfg, "list")
	if code != 0 {
		t.Fatalf("en list 종료 코드 = %d, want 0 (stderr=%q)", code, errOut)
	}
	if hasHangul(out) {
		t.Errorf("en 목록 출력에 한글 포함:\n%s", out)
	}
	for _, want := range []string{"Error wrapping", "approved", "global"} {
		if !strings.Contains(out, want) {
			t.Errorf("en 목록에 %q 없음:\n%s", want, out)
		}
	}

	setLang(t, i18n.LangKo)
	code, out, errOut = run(cfg, "add", "--kind", "rule", "--title", "에러 래핑", "--body", "%w 사용")
	if code != 0 {
		t.Fatalf("ko add 종료 코드 = %d, want 0 (stderr=%q)", code, errOut)
	}
	if !strings.Contains(out, "추가했습니다: ") {
		t.Errorf("ko add 출력에 기존 문구 없음: %q", out)
	}
	code, out, _ = run(cfg, "list")
	if code != 0 || !strings.Contains(out, "에러 래핑") {
		t.Errorf("ko 목록 출력 이상: code=%d out=%q", code, out)
	}
}

// add 검증 오류 — en exit 1 + 영문 안내, ko exit 1 + 기존 문구.
func TestKbcliAddValidationByLanguage(t *testing.T) {
	cfg := setup(t)

	setLang(t, i18n.LangEn)
	codeEn, _, errEn := run(cfg, "add", "--kind", "nope", "--title", "T", "--body", "B")
	if codeEn != 1 {
		t.Fatalf("en 종료 코드 = %d, want 1 (stderr=%q)", codeEn, errEn)
	}
	if hasHangul(errEn) {
		t.Errorf("en 검증 오류에 한글 포함:\n%s", errEn)
	}
	if !strings.Contains(errEn, "--kind must be rule or build_fix") {
		t.Errorf("en 검증 오류에 안내 문구 없음:\n%s", errEn)
	}

	setLang(t, i18n.LangKo)
	codeKo, _, errKo := run(cfg, "add", "--kind", "nope", "--title", "T", "--body", "B")
	if codeKo != codeEn {
		t.Errorf("종료 코드가 언어마다 다름: en=%d ko=%d", codeEn, codeKo)
	}
	if !strings.Contains(errKo, "--kind 는 rule 또는 build_fix 여야 합니다") {
		t.Errorf("ko 검증 오류에 기존 문구 없음:\n%s", errKo)
	}
}

// review 렌더링 — en View에는 라벨을 포함해 한글이 없고 ko는 기존 문구를 유지한다.
func TestReviewViewByLanguage(t *testing.T) {
	// 빈 목록 화면.
	setLang(t, i18n.LangEn)
	m, err := NewReviewModel(reviewStore(t), 3)
	if err != nil {
		t.Fatal(err)
	}
	if v := m.View(); !strings.Contains(v, "No candidates to review") || hasHangul(v) {
		t.Errorf("en 빈 검토 화면 이상:\n%s", m.View())
	}

	setLang(t, i18n.LangKo)
	if v := m.View(); !strings.Contains(v, "검토할 후보가 없습니다") {
		t.Errorf("ko 빈 검토 화면에 기존 문구 없음:\n%s", v)
	}

	// 항목 렌더링(ASCII 데이터) — 메타·출처 라벨이 언어를 따른다.
	s := reviewStore(t)
	seedASCII(t, s, "A rule")
	seedASCII(t, s, "B rule")
	m, err = NewReviewModel(s, 3)
	if err != nil {
		t.Fatal(err)
	}
	setLang(t, i18n.LangEn)
	if v := m.View(); hasHangul(v) {
		t.Errorf("en 항목 화면에 한글 포함:\n%s", v)
	}
	if !strings.Contains(m.View(), "kind rule · status pending") {
		t.Errorf("en 항목 화면에 메타 라벨 없음:\n%s", m.View())
	}

	setLang(t, i18n.LangKo)
	if v := m.View(); !strings.Contains(v, "종류 rule · 상태 pending") {
		t.Errorf("ko 항목 화면에 기존 메타 라벨 없음:\n%s", v)
	}

	// 전부 검토한 뒤의 종료 화면도 언어를 따른다.
	setLang(t, i18n.LangEn)
	mm := m
	mm = updateReview(mm, "d")
	mm = updateReview(mm, "d")
	if v := mm.View(); !strings.Contains(v, "Reviewed all candidates (2)") || hasHangul(v) {
		t.Errorf("en 완료 화면 이상:\n%s", v)
	}

	setLang(t, i18n.LangKo)
	if v := mm.View(); !strings.Contains(v, "모든 후보를 검토했습니다 (2건)") {
		t.Errorf("ko 완료 화면에 기존 문구 없음:\n%s", v)
	}
}

// updateReview는 키 입력을 적용한 새 모델을 돌려준다(기존 runes 헬퍼 재사용).
func updateReview(m ReviewModel, s string) ReviewModel {
	return key(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
}
