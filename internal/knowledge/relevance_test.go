package knowledge

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/rag"
)

// 스펙 §2 안티골: "관련 없는 과거 내용이 섞여 구현이 엉뚱해지는 것 … 애매하면 0건 주입이 정답".
// 실제 IngestCompleted 출력(라벨·상투 문구 포함 본문)과 기본 MinScore 로 검증한다(C2-e).

func relevanceStores(t *testing.T) *Stores {
	t.Helper()
	cfg := config.DefaultConfig().RAG // 기본 MinScore 그대로
	s, warns := OpenStores(cfg, t.TempDir()+"/p/knowledge.db", t.TempDir()+"/g/knowledge.db")
	if len(warns) != 0 || s.Project == nil || s.Global == nil {
		t.Fatalf("open: %v", warns)
	}
	t.Cleanup(s.Close)

	tasks := []CompletedTask{
		{
			PlanPath:    "/p/.dev-flow/plans/AI_PLAN_20260101_csv_export_date_format.json",
			PlanContent: `{"title":"CSV 내보내기 날짜 형식 옵션","summary":"export 명령에 --date-format 플래그를 추가해 CSV 날짜 열 형식을 고른다","tasks":[{"title":"플래그 파싱 추가"},{"title":"날짜 포맷터 구현"},{"title":"테스트 작성"}]}`,
			Requirement: "CSV 내보내기 기능에 날짜 형식 옵션 추가",
			Attempts:    1,
			Verdict:     agent.Verdict{Passed: true, Evidence: "go test ./... 통과"},
		},
		{
			PlanPath:    "/p/.dev-flow/plans/AI_PLAN_20260102_config_env_substitution.json",
			PlanContent: `{"title":"설정 파일 환경변수 치환","summary":"config.json 로드 시 ${VAR} 형태를 환경변수 값으로 치환한다","tasks":[{"title":"치환 함수 작성"},{"title":"로더에 연결"}]}`,
			Requirement: "설정 파일 로드 시 환경변수 치환 지원",
			Attempts:    2,
			Verdict:     agent.Verdict{Passed: true, Issues: []string{"정의되지 않은 환경변수가 빈 문자열로 치환됨"}, Evidence: "치환 테스트 통과"},
			Failures: []string{agent.Verdict{
				Issues:      []string{"정의되지 않은 환경변수가 빈 문자열로 치환됨"},
				FixRequests: []string{"미정의 변수는 원문 유지하고 경고 로그 남기기"},
				Evidence:    "TestEnvSubst 실패",
			}.FeedbackBody()},
		},
		{
			PlanPath:    "/p/.dev-flow/plans/AI_PLAN_20260103_mail_retry_backoff.json",
			PlanContent: `{"title":"알림 메일 발송 재시도","summary":"SMTP 일시 장애 시 지수 백오프로 메일 발송을 재시도한다","tasks":[{"title":"백오프 정책 구현"},{"title":"발송 큐 연결"}]}`,
			Requirement: "알림 메일 발송 실패 시 재시도 로직 추가",
			Attempts:    3,
			Verdict:     agent.Verdict{Passed: true},
			Failures: []string{
				agent.Verdict{Issues: []string{"백오프 상한이 없음"}, FixRequests: []string{"최대 대기 시간 설정"}}.FeedbackBody(),
				agent.Verdict{Issues: []string{"재시도 횟수 설정이 무시됨"}}.FeedbackBody(),
			},
		},
	}
	for i, tk := range tasks {
		tk.At = time.Unix(1700000000+int64(i), 0)
		if _, err := IngestCompleted(s.Project, tk, tk.Attempts > 1); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []rag.Entry{
		{Kind: rag.KindBuildFix, Title: "composer install 메모리 부족", Body: "증상: composer 의존성 설치 중 메모리 부족 → 원인: memory_limit → 해결: COMPOSER_MEMORY_LIMIT=-1"},
		{Kind: rag.KindRule, Title: "Go 에러는 %w 로 감싼다", Body: "fmt.Errorf 로 원인 에러를 래핑해 errors.Is 로 판별 가능하게 한다", Tags: []string{"go"}},
		{Kind: rag.KindBuildFix, Title: "go.sum 누락으로 빌드 실패", Body: "증상: missing go.sum entry → 해결: go mod tidy", Tags: []string{"go"}},
	} {
		g.Status = rag.StatusApproved
		g.SearchText = g.Title + "\n" + g.Body
		if _, _, err := s.Global.Add(g); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func logItems(t *testing.T, label string, r Retrieval) {
	t.Helper()
	var parts []string
	for _, it := range r.Items {
		parts = append(parts, fmt.Sprintf("%s:%s=%.3f", it.Ref.Kind, it.Ref.Title, it.Ref.Score))
	}
	t.Logf("%s → %d건 %v", label, len(r.Items), parts)
}

var stack = []string{"go"}

func TestRelevanceUnrelatedInitialGetsNothing(t *testing.T) {
	s := relevanceStores(t)
	for _, req := range []string{"입력값 검증 추가", "검색 결과 페이지 개선", "로그인 버그 수정", "회원 가입 화면 문구 수정"} {
		r, err := s.RetrieveInitial(req, stack)
		if err != nil {
			t.Fatal(err)
		}
		logItems(t, "initial "+req, r)
		if len(r.Items) != 0 {
			t.Errorf("%q: 무관한 지식 %d건 주입", req, len(r.Items))
		}
	}
}

func TestRelevanceUnrelatedRetryGetsNothing(t *testing.T) {
	s := relevanceStores(t)
	cases := []struct {
		req string
		v   agent.Verdict
	}{
		{"로그인 버그 수정", agent.Verdict{Issues: []string{"로그인 실패 시 안내 문구가 표시되지 않음"}, FixRequests: []string{"실패 문구 추가"}}},
		{"입력값 검증 추가", agent.Verdict{Issues: []string{"이메일 형식 검증 누락"}, FixRequests: []string{"정규식 검증 추가", "테스트 추가"}}},
		{"검색 결과 페이지 개선", agent.Verdict{}}, // 문자열 폴백 판정 — 요구사항만으로 검색
	}
	for _, c := range cases {
		r, err := s.RetrieveRetry(c.req, RetryFeedback(c.v), stack, nil)
		if err != nil {
			t.Fatal(err)
		}
		logItems(t, "retry "+c.req, r)
		if len(r.Items) != 0 {
			t.Errorf("%q: 무관한 재시도 지식 %d건 주입", c.req, len(r.Items))
		}
	}
}

func TestRelevanceRelatedInitialFound(t *testing.T) {
	s := relevanceStores(t)
	for _, c := range []struct{ req, wantTitle string }{
		{"CSV 내보내기에 시간대 옵션 추가", "CSV 내보내기 날짜 형식 옵션"},
		{"환경변수 치환 시 기본값 문법 지원", "설정 파일 환경변수 치환"},
		{"메일 발송 백오프 간격 조정", "알림 메일 발송 재시도"},
	} {
		r, err := s.RetrieveInitial(c.req, stack)
		if err != nil {
			t.Fatal(err)
		}
		logItems(t, "initial "+c.req, r)
		found := false
		for _, it := range r.Items {
			if it.Ref.Title == c.wantTitle {
				found = true
			}
			if strings.Contains(it.Ref.Title, "composer") {
				t.Errorf("%q: PHP build_fix 가 섞임", c.req)
			}
		}
		if !found {
			t.Errorf("%q: 관련 기획(%s) 미검색", c.req, c.wantTitle)
		}
	}
}

func TestRelevanceRelatedRetryFound(t *testing.T) {
	s := relevanceStores(t)
	r, err := s.RetrieveRetry("설정 파일 환경변수 기본값 지원",
		RetryFeedback(agent.Verdict{Issues: []string{"정의되지 않은 환경변수 처리 누락"}, FixRequests: []string{"미정의 변수는 원문 유지"}}), stack, nil)
	if err != nil {
		t.Fatal(err)
	}
	logItems(t, "retry related", r)
	if count(r.Items, scopeProject, "failure_fix") < 1 {
		t.Fatalf("관련 failure_fix 미검색: %+v", r.Items)
	}
	r, err = s.RetrieveRetry("go 빌드 깨짐", RetryFeedback(agent.Verdict{Issues: []string{"missing go.sum entry 로 빌드 실패"}}), stack, nil)
	if err != nil {
		t.Fatal(err)
	}
	logItems(t, "retry build_fix", r)
	if count(r.Items, scopeGlobal, "build_fix") < 1 {
		t.Fatalf("관련 build_fix 미검색: %+v", r.Items)
	}
	for _, it := range r.Items {
		if strings.Contains(it.Ref.Title, "composer") {
			t.Errorf("PHP build_fix 가 섞임")
		}
	}
}

func TestRetryFeedbackUsesIssuesOnly(t *testing.T) {
	v := agent.Verdict{Issues: []string{"이슈 A"}, FixRequests: []string{"요청 B"}, Evidence: "근거 C"}
	if got := RetryFeedback(v); got != "이슈 A\n요청 B" {
		t.Fatalf("%q", got)
	}
	if RetryFeedback(agent.Verdict{Evidence: "x"}) != "" {
		t.Fatal("no issues → empty")
	}
}

func TestIngestSearchTextHasNoLabels(t *testing.T) {
	s := relevanceStores(t)
	es, err := s.Project.List(rag.ListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range es {
		for _, label := range []string{"요구사항:", "요약:", "작업:", "결과:", "검증 통과", "이슈 없음", "발견된 이슈:", "수정 요청:", "근거:"} {
			if strings.Contains(e.SearchText, label) {
				t.Errorf("%s %q search_text 에 라벨 %q: %q", e.Kind, e.Title, label, e.SearchText)
			}
		}
	}
}
