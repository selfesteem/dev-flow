package updatecli

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/update"
)

// Stage 3 i18n: 대표 경로(사용법 오류·버전 출력·체크 결과)를 en 모드로 실행해
// 출력에 한글이 없는지 검증한다. ko는 기존 문구를 유지하고 종료 코드는 언어와
// 무관해야 한다(0/1/2/10 데이터 계약).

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

// 알 수 없는 명령 — en/ko 모두 exit 2, en stderr에는 한글이 없다.
func TestUpdateUnknownCommandByLanguage(t *testing.T) {
	setLang(t, i18n.LangEn)
	var out, errOut bytes.Buffer
	codeEn := Run([]string{"bogus"}, nil, &out, &errOut, config.DefaultConfig())
	if codeEn != 2 {
		t.Fatalf("en 종료 코드 = %d, want 2 (stderr=%q)", codeEn, errOut.String())
	}
	if hasHangul(errOut.String()) {
		t.Errorf("en 사용법 오류에 한글 포함:\n%s", errOut.String())
	}
	if !strings.Contains(errOut.String(), "Unknown command: bogus") || !strings.Contains(errOut.String(), "Usage: dev-flow version") {
		t.Errorf("en 사용법 오류에 안내 문구 없음:\n%s", errOut.String())
	}

	setLang(t, i18n.LangKo)
	out.Reset()
	errOut.Reset()
	codeKo := Run([]string{"bogus"}, nil, &out, &errOut, config.DefaultConfig())
	if codeKo != codeEn {
		t.Errorf("종료 코드가 언어마다 다름: en=%d ko=%d", codeEn, codeKo)
	}
	if !strings.Contains(errOut.String(), "알 수 없는 명령") || !strings.Contains(errOut.String(), "사용법: dev-flow version") {
		t.Errorf("ko 사용법 오류에 기존 문구 없음:\n%s", errOut.String())
	}
}

// version 출력 — en은 저장소 안내가 영문이고 한글이 없다. ko는 기존 문구.
func TestUpdateVersionInfoByLanguage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	setLang(t, i18n.LangEn)
	var out, errOut bytes.Buffer
	codeEn := Run([]string{"version"}, nil, &out, &errOut, config.DefaultConfig())
	if codeEn != 0 {
		t.Fatalf("en 종료 코드 = %d, want 0 (stderr=%q)", codeEn, errOut.String())
	}
	if hasHangul(out.String()) {
		t.Errorf("en 버전 출력에 한글 포함:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "repo:") {
		t.Errorf("en 버전 출력에 저장소 안내 없음:\n%s", out.String())
	}

	setLang(t, i18n.LangKo)
	out.Reset()
	errOut.Reset()
	codeKo := Run([]string{"version"}, nil, &out, &errOut, config.DefaultConfig())
	if codeKo != codeEn {
		t.Errorf("종료 코드가 언어마다 다름: en=%d ko=%d", codeEn, codeKo)
	}
	if !strings.Contains(out.String(), "저장소:") {
		t.Errorf("ko 버전 출력에 기존 문구 없음:\n%s", out.String())
	}
}

// version --check 결과(behind) — en exit 10 + 영문 안내, ko exit 10 + 기존 문구.
func TestUpdateCheckBehindByLanguage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	res := update.CheckResult{Status: update.StatusBehind, Latest: "bbbbbbbbbb", Current: "aaaaaaaaaa", UpdateAvailable: true, Source: update.SourceGit, CheckedAt: isoTime()}
	stubCheck(res, nil)(t)

	setLang(t, i18n.LangEn)
	var out, errOut bytes.Buffer
	codeEn := Run([]string{"version", "--check"}, nil, &out, &errOut, config.DefaultConfig())
	if codeEn != 10 {
		t.Fatalf("en 종료 코드 = %d, want 10 (out=%q)", codeEn, out.String())
	}
	if hasHangul(out.String()) {
		t.Errorf("en 체크 결과에 한글 포함:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "Update available:") {
		t.Errorf("en 체크 결과에 안내 문구 없음:\n%s", out.String())
	}

	setLang(t, i18n.LangKo)
	out.Reset()
	errOut.Reset()
	codeKo := Run([]string{"version", "--check"}, nil, &out, &errOut, config.DefaultConfig())
	if codeKo != codeEn {
		t.Errorf("종료 코드가 언어마다 다름: en=%d ko=%d", codeEn, codeKo)
	}
	if !strings.Contains(out.String(), "업데이트가 있습니다") {
		t.Errorf("ko 체크 결과에 기존 문구 없음:\n%s", out.String())
	}
}

// 체크 실패 — en exit 1 + 영문 오류, ko exit 1 + 기존 문구. (update 패키지 자체
// 오류 문자열은 CLI i18n 범위 밖이므로 언어 중립 에러로 래퍼 문구를 검증한다.)
func TestUpdateCheckFailByLanguage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	stubCheck(update.CheckResult{}, errors.New("boom"))(t)

	setLang(t, i18n.LangEn)
	var out, errOut bytes.Buffer
	codeEn := Run([]string{"version", "--check"}, nil, &out, &errOut, config.DefaultConfig())
	if codeEn != 1 {
		t.Fatalf("en 종료 코드 = %d, want 1 (stderr=%q)", codeEn, errOut.String())
	}
	if hasHangul(errOut.String()) {
		t.Errorf("en 오류 출력에 한글 포함:\n%s", errOut.String())
	}
	if !strings.Contains(errOut.String(), "Version check failed: boom") {
		t.Errorf("en 오류 출력에 안내 문구 없음:\n%s", errOut.String())
	}

	setLang(t, i18n.LangKo)
	out.Reset()
	errOut.Reset()
	codeKo := Run([]string{"version", "--check"}, nil, &out, &errOut, config.DefaultConfig())
	if codeKo != codeEn {
		t.Errorf("종료 코드가 언어마다 다름: en=%d ko=%d", codeEn, codeKo)
	}
	if !strings.Contains(errOut.String(), "버전 확인 실패") {
		t.Errorf("ko 오류 출력에 기존 문구 없음:\n%s", errOut.String())
	}
}
