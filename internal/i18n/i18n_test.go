package i18n

import (
	"reflect"
	"strings"
	"testing"
)

func TestDefaultLanguageIsKorean(t *testing.T) {
	if got := Current(); got != LangKo {
		t.Fatalf("기본 언어 = %q, want %q (기존 테스트가 한국어를 받아야 한다)", got, LangKo)
	}
}

func TestResolve(t *testing.T) {
	envOf := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	tests := []struct {
		name   string
		config string
		env    map[string]string
		want   Lang
	}{
		{"config ko wins", "ko", map[string]string{"LANG": "en_US.UTF-8"}, LangKo},
		{"config en wins", "en", map[string]string{"LANG": "ko_KR.UTF-8"}, LangEn},
		{"config trimmed and case folded", " EN ", map[string]string{"LANG": "ko_KR.UTF-8"}, LangEn},
		{"config auto falls through", "auto", map[string]string{"LANG": "ko_KR.UTF-8"}, LangKo},
		{"config unknown falls through", "klingon", map[string]string{"LANG": "ko_KR.UTF-8"}, LangKo},
		{"DEV_FLOW_LANG ko", "", map[string]string{"DEV_FLOW_LANG": "ko", "LANG": "en_US.UTF-8"}, LangKo},
		{"DEV_FLOW_LANG en", "", map[string]string{"DEV_FLOW_LANG": "en", "LANG": "ko_KR.UTF-8"}, LangEn},
		{"LC_ALL before LANG", "", map[string]string{"LC_ALL": "ko_KR.UTF-8", "LANG": "en_US.UTF-8"}, LangKo},
		{"LC_MESSAGES before LANG", "", map[string]string{"LC_MESSAGES": "ko_KR.UTF-8", "LANG": "en_US.UTF-8"}, LangKo},
		{"LANG ko", "", map[string]string{"LANG": "ko_KR.UTF-8"}, LangKo},
		{"other locale is en", "", map[string]string{"LANG": "ja_JP.UTF-8"}, LangEn},
		{"no env defaults en", "", nil, LangEn},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Resolve(tt.config, envOf(tt.env)); got != tt.want {
				t.Errorf("Resolve(%q, env) = %q, want %q", tt.config, got, tt.want)
			}
		})
	}
}

func TestSetLangIgnoresUnknown(t *testing.T) {
	t.Cleanup(func() { SetLang(LangKo) })
	SetLang(LangKo)
	SetLang("fr")
	SetLang("")
	if got := Current(); got != LangKo {
		t.Errorf("알 수 없는 값 후 언어 = %q, want %q", got, LangKo)
	}
}

func TestT_Formats(t *testing.T) {
	t.Cleanup(func() { SetLang(LangKo) })
	SetLang(LangKo)
	if got, want := T("button.workNext", 2, 3), "다음 단계 진행 (2/3)"; got != want {
		t.Errorf("ko T = %q, want %q", got, want)
	}
	SetLang(LangEn)
	if got, want := T("button.workNext", 2, 3), "Next step (2/3)"; got != want {
		t.Errorf("en T = %q, want %q", got, want)
	}
}

// en에 없는 키는 ko 값으로, 양쪽에 없는 키는 키 문자열 자체로 폴백한다.
func TestT_Fallback(t *testing.T) {
	t.Cleanup(func() {
		delete(messagesKo, "test.koOnly")
		SetLang(LangKo)
	})
	SetLang(LangEn)

	messagesKo["test.koOnly"] = "한국어 전용"
	if got, want := T("test.koOnly"), "한국어 전용"; got != want {
		t.Errorf("en→ko 폴백 = %q, want %q", got, want)
	}
	if got, want := T("test.missing.everywhere"), "test.missing.everywhere"; got != want {
		t.Errorf("키 폴백 = %q, want %q", got, want)
	}
}

// ko 카탈로그의 모든 키가 en에도 있어야 하고, 포맷 동사의 개수·순서가 같아야 한다.
func TestCatalogParity(t *testing.T) {
	for key, ko := range messagesKo {
		en, ok := messagesEn[key]
		if !ok {
			t.Errorf("en 카탈로그에 키 %q 없음", key)
			continue
		}
		koVerbs, enVerbs := formatVerbs(ko), formatVerbs(en)
		if !reflect.DeepEqual(koVerbs, enVerbs) {
			t.Errorf("%q 포맷 동사 불일치: ko=%v en=%v", key, koVerbs, enVerbs)
		}
	}
	for key := range messagesEn {
		if _, ok := messagesKo[key]; !ok {
			t.Errorf("ko 카탈로그에 키 %q 없음", key)
		}
	}
}

// formatVerbs는 fmt 포맷 문자열의 동사 문자(예: s, d, f)를 등장 순서대로 돌려준다.
// %%는 건너뛰고 플래그·폭·정밀도는 무시한다.
func formatVerbs(s string) []string {
	var verbs []string
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			continue
		}
		j := i + 1
		if j < len(s) && s[j] == '%' {
			i = j
			continue
		}
		for j < len(s) && strings.ContainsRune("+-# 0123456789.", rune(s[j])) {
			j++
		}
		if j < len(s) {
			verbs = append(verbs, string(s[j]))
		}
		i = j
	}
	return verbs
}
