package agent

import (
	"reflect"
	"testing"
)

// ChildLocaleEnv 표 테스트 — force(기본), inherit+UTF-8, inherit+C/POSIX, 빈 값.
// 빈 로케일은 UTF-8이 아니므로 강제 값으로 돌아간다(ASCII 환경 안전망).
func TestChildLocaleEnv(t *testing.T) {
	forced := []string{"LANG=ko_KR.UTF-8", "LC_ALL=ko_KR.UTF-8"}
	tests := []struct {
		name               string
		policy             string
		lcAll, lcMsg, lang string
		want               []string
	}{
		{"force 기본", "force", "", "", "en_US.UTF-8", forced},
		{"빈 정책은 force", "", "", "", "en_US.UTF-8", forced},
		{"알 수 없는 정책은 force", "klingon", "", "", "en_US.UTF-8", forced},
		{"inherit+UTF-8 LANG", "inherit", "", "", "en_US.UTF-8", []string{"LANG=en_US.UTF-8"}},
		{"inherit+UTF-8 LC_ALL 우선", "inherit", "de_DE.UTF-8", "fr_FR.UTF-8", "en_US.UTF-8", []string{"LC_ALL=de_DE.UTF-8", "LC_MESSAGES=fr_FR.UTF-8", "LANG=en_US.UTF-8"}},
		{"inherit+utf8 소문자", "inherit", "", "", "ko_KR.utf8", []string{"LANG=ko_KR.utf8"}},
		{"inherit+C", "inherit", "", "", "C", forced},
		{"inherit+POSIX", "inherit", "", "", "POSIX", forced},
		{"inherit+빈 로케일", "inherit", "", "", "", forced},
		{"inherit+공백 로케일", "inherit", "  ", "  ", "  ", forced},
	}
	for _, tt := range tests {
		got := ChildLocaleEnv(tt.policy, tt.lcAll, tt.lcMsg, tt.lang)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: ChildLocaleEnv(%q, %q, %q, %q) = %v, want %v", tt.name, tt.policy, tt.lcAll, tt.lcMsg, tt.lang, got, tt.want)
		}
	}
}

// SetChildLocale은 상태를 바꾸고 ChildEnv이 그 값을 적용한다. 빈 값은 강제 값으로
// 돌아간다. 로케일 변수(LANG·LC_ALL·LC_MESSAGES)는 기존 프로세스 환경 값 대신
// childLocale 항목이 이긴다(강제된 LC_ALL을 되돌리려면 걷어내야 하므로).
func TestChildEnvAppliesChildLocale(t *testing.T) {
	orig := append([]string(nil), childLocale...)
	defer SetChildLocale(orig)

	forced := []string{"LANG=ko_KR.UTF-8", "LC_ALL=ko_KR.UTF-8"}
	if got := ChildEnv(nil); !hasAll(got, forced) {
		t.Errorf("기본 ChildEnv에 강제 로케일 없음: %v", got)
	}

	SetChildLocale([]string{"LC_ALL=en_US.UTF-8", "LANG=en_US.UTF-8"})
	got := ChildEnv([]string{"DEV_FLOW_PROMPT=x"})
	for _, want := range []string{"LC_ALL=en_US.UTF-8", "LANG=en_US.UTF-8", "DEV_FLOW_PROMPT=x"} {
		if !contains(got, want) {
			t.Errorf("ChildEnv에 %q 없음: %v", want, got)
		}
	}
	if contains(got, "LC_MESSAGES") {
		t.Errorf("ChildEnv에 LC_MESSAGES 잔존: %v", got)
	}
	// 중복 키는 마지막 항목이 이긴다(exec 규칙) — childLocale 뒤에 오는 extra가 우선한다.
	got = ChildEnv([]string{"LANG=ko_KR.UTF-8"})
	if last := lastValue(got, "LANG"); last != "ko_KR.UTF-8" {
		t.Errorf("extra의 LANG이 childLocale을 덮어쓰지 못함: last=%q, env=%v", last, got)
	}

	SetChildLocale(nil)
	if got := ChildEnv(nil); !hasAll(got, forced) {
		t.Errorf("빈 SetChildLocale 후 강제 로케일 없음: %v", got)
	}
}

func hasAll(env, want []string) bool {
	for _, w := range want {
		if !contains(env, w) {
			return false
		}
	}
	return true
}

func contains(env []string, kv string) bool {
	for _, e := range env {
		if e == kv {
			return true
		}
	}
	return false
}

func lastValue(env []string, key string) string {
	v := ""
	for _, e := range env {
		if len(e) > len(key) && e[:len(key)] == key && e[len(key)] == '=' {
			v = e[len(key)+1:]
		}
	}
	return v
}
