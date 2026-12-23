package workflow

import "testing"

// 기본값은 한국어 — SetPromptLang을 호출하지 않는 호출자(기존 스냅샷 테스트
// 포함)는 기존 프롬프트를 그대로 받는다.
func TestPromptLangDefaultKo(t *testing.T) {
	if got := CurrentPromptLang(); got != PromptKo {
		t.Fatalf("기본 프롬프트 언어 = %q, want %q", got, PromptKo)
	}
}

// setter는 이전 값을 돌려주고(테스트 격리), 빈 값·알 수 없는 값은 무시한다.
func TestSetPromptLang(t *testing.T) {
	prev := SetPromptLang(PromptEn)
	defer SetPromptLang(prev)

	if prev != PromptKo {
		t.Fatalf("이전 값 = %q, want %q", prev, PromptKo)
	}
	if got := CurrentPromptLang(); got != PromptEn {
		t.Fatalf("설정 후 = %q, want %q", got, PromptEn)
	}

	SetPromptLang(PromptLang(""))
	if got := CurrentPromptLang(); got != PromptEn {
		t.Errorf("빈 값 무시 실패: %q, want %q", got, PromptEn)
	}
	SetPromptLang(PromptLang("klingon"))
	if got := CurrentPromptLang(); got != PromptEn {
		t.Errorf("알 수 없는 값 무시 실패: %q, want %q", got, PromptEn)
	}

	restored := SetPromptLang(PromptKo)
	if restored != PromptEn {
		t.Errorf("복원 시 이전 값 = %q, want %q", restored, PromptEn)
	}
	if got := CurrentPromptLang(); got != PromptKo {
		t.Errorf("복원 후 = %q, want %q", got, PromptKo)
	}
}
