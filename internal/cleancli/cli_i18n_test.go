package cleancli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/i18n"
)

// Stage 3 i18n: 대표 경로(사용법 오류·미리보기)를 en 모드로 실행해 출력에 한글이
// 없는지 검사한다. 같은 경로를 ko에서 실행하면 기존 문구가 그대로이고 종료 코드는
// 언어와 무관해야 한다.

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

// 사용법 오류(exit 2)와 미리보기(exit 0)의 언어별 출력과 종료 코드를 검증한다.
func TestCleanUsageErrorAndPreviewByLanguage(t *testing.T) {
	root := chdirTemp(t)
	writeLog(t, filepath.Join(execDir(root), "exec_old.log"), 100, 40*24*time.Hour)
	writeLog(t, filepath.Join(execDir(root), "exec_fresh.log"), 100, 1*24*time.Hour)
	cfg := baseCfg()
	cfg.Retention.Executions.KeepRecent = 1

	// 사용법 오류 — en/ko 모두 exit 2, en stderr에는 한글이 없다.
	setLang(t, i18n.LangEn)
	codeEn, _, errEn := runClean(t, cfg, "bogus-arg")
	if codeEn != 2 {
		t.Fatalf("en 종료 코드 = %d, want 2 (stderr=%q)", codeEn, errEn)
	}
	if hasHangul(errEn) {
		t.Errorf("en 사용법 오류에 한글 포함:\n%s", errEn)
	}
	if !strings.Contains(errEn, "Usage: dev-flow clean") {
		t.Errorf("en 사용법 오류에 사용법 안내 없음:\n%s", errEn)
	}

	setLang(t, i18n.LangKo)
	codeKo, _, errKo := runClean(t, cfg, "bogus-arg")
	if codeKo != codeEn {
		t.Errorf("종료 코드가 언어마다 다름: en=%d ko=%d", codeEn, codeKo)
	}
	if !strings.Contains(errKo, "알 수 없는 인자") || !strings.Contains(errKo, "사용법: dev-flow clean") {
		t.Errorf("ko 사용법 오류에 기존 문구 없음:\n%s", errKo)
	}

	// 미리보기 — en 출력에 한글이 없고 항목은 동일하게 나열된다.
	setLang(t, i18n.LangEn)
	code, out, _ := runClean(t, cfg)
	if code != 0 {
		t.Fatalf("en 미리보기 종료 코드 = %d, want 0", code)
	}
	if hasHangul(out) {
		t.Errorf("en 미리보기에 한글 포함:\n%s", out)
	}
	for _, want := range []string{"cleanup preview", "exec_old.log", "execution logs"} {
		if !strings.Contains(out, want) {
			t.Errorf("en 미리보기에 %q 없음:\n%s", want, out)
		}
	}

	setLang(t, i18n.LangKo)
	_, out, _ = runClean(t, cfg)
	for _, want := range []string{"정리 미리보기", "exec_old.log", "실행 로그"} {
		if !strings.Contains(out, want) {
			t.Errorf("ko 미리보기에 %q 없음:\n%s", want, out)
		}
	}
}

// 정리할 항목이 없을 때도 언어별 문구를 따른다(종료 코드는 0으로 동일).
func TestCleanNothingToDoByLanguage(t *testing.T) {
	chdirTemp(t)
	cfg := baseCfg()

	setLang(t, i18n.LangEn)
	codeEn, out, _ := runClean(t, cfg)
	if codeEn != 0 {
		t.Fatalf("en 종료 코드 = %d, want 0", codeEn)
	}
	if !strings.Contains(out, "Nothing to clean.") {
		t.Errorf("en 빈 미리보기 문구 없음: %q", out)
	}
	if hasHangul(out) {
		t.Errorf("en 빈 미리보기에 한글 포함: %q", out)
	}

	setLang(t, i18n.LangKo)
	codeKo, out, _ := runClean(t, cfg)
	if codeKo != codeEn {
		t.Errorf("종료 코드가 언어마다 다름: en=%d ko=%d", codeEn, codeKo)
	}
	if !strings.Contains(out, "정리할 항목이 없습니다.") {
		t.Errorf("ko 빈 미리보기 문구 없음: %q", out)
	}
}
