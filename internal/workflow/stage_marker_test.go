package workflow

import "testing"

// TestParseStageMarker는 ko '전체 N단계 중 K단계'와 en 'Stage K of N' 표기를
// 모두 해석하는지 표로 고정한다(공백 변형·대소문자·불일치 입력 포함).
func TestParseStageMarker(t *testing.T) {
	cases := []struct {
		name    string
		summary string
		k, n    int
		ok      bool
	}{
		{"ko 기본", "요약입니다. 전체 3단계 중 2단계", 2, 3, true},
		{"ko 공백 없음", "전체3단계중1단계", 1, 3, true},
		{"ko 두 자리", "전체 12단계 중 10단계를 진행", 10, 12, true},
		{"en 기본", "Summary. Stage 2 of 5", 2, 5, true},
		{"en 소문자", "stage 1 of 4", 1, 4, true},
		{"en 대문자", "STAGE 3 OF 4", 3, 4, true},
		{"en 공백 변형", "Stage  2  of   5", 2, 5, true},
		{"en 줄바꿈", "Stage 2\nof 5", 2, 5, true},
		{"표기 없음", "그냥 요약", 0, 0, false},
		{"빈 문자열", "", 0, 0, false},
		{"숫자 없음", "Stage of five", 0, 0, false},
		{"단어만", "전체 단계 중 단계", 0, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			k, n, ok := ParseStageMarker(c.summary)
			if k != c.k || n != c.n || ok != c.ok {
				t.Errorf("ParseStageMarker(%q) = (%d, %d, %v), want (%d, %d, %v)",
					c.summary, k, n, ok, c.k, c.n, c.ok)
			}
		})
	}
}
