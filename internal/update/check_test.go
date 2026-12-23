package update

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
)

const shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

// mockRunner는 명령 호출을 기록하고 미리 정의된 동작을 수행한다.
type mockRunner struct {
	calls    []string
	response func(ctx context.Context, dir, name string, args []string) (string, error)
}

func (m *mockRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
	m.calls = append(m.calls, strings.TrimSpace(name+" "+strings.Join(args, " ")))
	if m.response != nil {
		return m.response(ctx, dir, name, args)
	}
	return "", nil
}

func lsRemoteLine(sha, ref string) string { return sha + "\t" + ref + "\n" }

func writeExecutable(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("스크립트 생성: %v", err)
	}
	return path
}

func TestParseLSRemote(t *testing.T) {
	out := shaA + "\trefs/heads/main\n" + shaB + "\trefs/heads/dev\n"
	if got, ok := parseLSRemote(out, "refs/heads/main"); !ok || got != shaA {
		t.Errorf("parseLSRemote(main) = %q, %v", got, ok)
	}
	if _, ok := parseLSRemote(out, "refs/heads/feature"); ok {
		t.Error("없는 브랜치를 찾았음")
	}
	if _, ok := parseLSRemote("not-a-sha\trefs/heads/main\n", "refs/heads/main"); ok {
		t.Error("SHA 아닌 값을 통과시킴")
	}
	// SHA는 40자 소문자 16진수다.
	if _, ok := parseLSRemote(strings.ToUpper(shaA)+"\trefs/heads/main\n", "refs/heads/main"); ok {
		t.Error("대문자/길이 오만 SHA를 통과시킴")
	}
}

func TestGitRemoteCheckerSameSHA(t *testing.T) {
	run := &mockRunner{response: func(_ context.Context, _, _ string, args []string) (string, error) {
		if args[0] == "ls-remote" {
			return lsRemoteLine(shaA, "refs/heads/main"), nil
		}
		return "", errors.New("unexpected call")
	}}
	res, err := GitRemoteChecker{Repo: "o/r", Branch: "main", Current: shaA, Run: run.Run}.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.Status != StatusLatest || res.UpdateAvailable {
		t.Errorf("동일 SHA: status=%q available=%v, want latest/false", res.Status, res.UpdateAvailable)
	}
	if res.Latest != shaA || res.Current != shaA {
		t.Errorf("SHA 불일치: %+v", res)
	}
	if len(run.calls) != 1 || !strings.Contains(run.calls[0], "ls-remote") {
		t.Errorf("예상 밖의 명령 호출: %v", run.calls)
	}
}

func TestGitRemoteCheckerBehind(t *testing.T) {
	run := &mockRunner{response: func(_ context.Context, _ string, name string, args []string) (string, error) {
		if args[0] == "ls-remote" {
			return lsRemoteLine(shaB, "refs/heads/main"), nil
		}
		if name == "git" && args[0] == "merge-base" {
			return "", nil // is-ancestor 성공(원격이 앞섬)
		}
		return "", errors.New("unexpected call")
	}}
	res, err := GitRemoteChecker{Repo: "o/r", Branch: "main", Current: shaA, SourceDir: "/src", Run: run.Run}.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.Status != StatusBehind || !res.UpdateAvailable {
		t.Errorf("원격이 앞섬: status=%q available=%v, want behind/true", res.Status, res.UpdateAvailable)
	}
	found := false
	for _, c := range run.calls {
		if strings.Contains(c, "merge-base --is-ancestor") {
			found = true
		}
	}
	if !found {
		t.Errorf("merge-base가 호출되지 않음: %v", run.calls)
	}
}

func TestGitRemoteCheckerDifferentWhenAncestryUnknown(t *testing.T) {
	run := &mockRunner{response: func(_ context.Context, _ string, _ string, _ []string) (string, error) {
		return lsRemoteLine(shaB, "refs/heads/main"), nil
	}}
	res, err := GitRemoteChecker{Repo: "o/r", Branch: "main", Current: shaA, Run: run.Run}.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.Status != StatusDifferent || res.UpdateAvailable {
		t.Errorf("소스 저장소 없음: status=%q available=%v, want different/false", res.Status, res.UpdateAvailable)
	}
	if res.Note == "" {
		t.Error("different 상태에 안내 문구가 없음")
	}
	for _, c := range run.calls {
		if strings.Contains(c, "merge-base") {
			t.Errorf("소스 저장소 없이 merge-base 호출: %s", c)
		}
	}
}

func TestGitRemoteCheckerDevBuildUnknown(t *testing.T) {
	run := &mockRunner{response: func(_ context.Context, _, _ string, _ []string) (string, error) {
		return lsRemoteLine(shaB, "refs/heads/main"), nil
	}}
	for _, cur := range []string{"dev", ""} {
		res, err := GitRemoteChecker{Repo: "o/r", Branch: "main", Current: cur, Run: run.Run}.Check(context.Background())
		if err != nil {
			t.Fatalf("Check(%q): %v", cur, err)
		}
		if res.Status != StatusUnknown || res.UpdateAvailable {
			t.Errorf("dev 빌드(%q): status=%q available=%v, want unknown/false", cur, res.Status, res.UpdateAvailable)
		}
	}
	// dirty 접미가 붙은 실제 커밋은 정규화되어 비교된다.
	res, err := GitRemoteChecker{Repo: "o/r", Branch: "main", Current: shaA + "-dirty", SourceDir: "/src", Run: (&mockRunner{
		response: func(_ context.Context, _ string, name string, args []string) (string, error) {
			if args[0] == "ls-remote" {
				return lsRemoteLine(shaB, "refs/heads/main"), nil
			}
			if name == "git" && args[0] == "merge-base" {
				return "", nil
			}
			return "", errors.New("unexpected")
		},
	}).Run}.Check(context.Background())
	if err != nil || res.Status != StatusBehind || res.Current != shaA {
		t.Errorf("dirty 정규화: res=%+v err=%v", res, err)
	}
}

func TestNormalizeCommitDirty(t *testing.T) {
	if got := NormalizeCommit(shaA + "-dirty"); got != shaA {
		t.Errorf("NormalizeCommit(dirty) = %q, want %q", got, shaA)
	}
	if got := NormalizeCommit("  " + shaA + " "); got != shaA {
		t.Errorf("NormalizeCommit(trim) = %q", got)
	}
}

func TestGitRemoteCheckerCommandFailure(t *testing.T) {
	run := &mockRunner{response: func(_ context.Context, _, _ string, _ []string) (string, error) {
		return "fatal: Authentication failed", errors.New("exit 128")
	}}
	_, err := GitRemoteChecker{Repo: "o/r", Branch: "main", Current: shaA, Run: run.Run}.Check(context.Background())
	if err == nil {
		t.Fatal("인증 실패(exit≠0)인데 에러 없음")
	}
	if !strings.Contains(err.Error(), "ls-remote") {
		t.Errorf("에러에 실패 명령이 포함되지 않음: %v", err)
	}
}

func TestGitRemoteCheckerContextCancelled(t *testing.T) {
	run := &mockRunner{response: func(ctx context.Context, _, _ string, _ []string) (string, error) {
		<-ctx.Done() // 취소/타임아웃까지 정지
		return "", ctx.Err()
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := GitRemoteChecker{Repo: "o/r", Branch: "main", Current: shaA, Run: run.Run}.Check(ctx)
	if err == nil {
		t.Fatal("타임아웃인데 에러 없음")
	}
}

func TestGitRemoteCheckerBranchNotFound(t *testing.T) {
	run := &mockRunner{response: func(_ context.Context, _, _ string, _ []string) (string, error) {
		return "", nil // 빈 출력 = 브랜치 없음
	}}
	_, err := GitRemoteChecker{Repo: "o/r", Branch: "feature", Current: shaA, Run: run.Run}.Check(context.Background())
	if err == nil || !strings.Contains(err.Error(), "feature") {
		t.Fatalf("브랜치 없음 에러가 없거나 브랜치명 미포함: %v", err)
	}
}

func TestDefaultRunnerSetsTerminalPromptOff(t *testing.T) {
	// GIT_TERMINAL_PROMPT=0 검증: 러너가 붙인 환경변수를 출력하는 스크립트로 확인.
	path := writeExecutable(t, t.TempDir(), "printprompt.sh", "#!/bin/sh\nprintf '%s' \"$GIT_TERMINAL_PROMPT\"\n")
	out, err := DefaultRunner(context.Background(), "", nil, path)
	if err != nil {
		t.Fatalf("DefaultRunner: %v", err)
	}
	if strings.TrimSpace(out) != "0" {
		t.Errorf("GIT_TERMINAL_PROMPT = %q, want 0", out)
	}
}

func TestDefaultRunnerReportsFailure(t *testing.T) {
	path := writeExecutable(t, t.TempDir(), "fail.sh", "#!/bin/sh\necho boom >&2\nexit 3\n")
	out, err := DefaultRunner(context.Background(), "", nil, path)
	if err == nil {
		t.Fatal("exit 3인데 에러 없음")
	}
	if !strings.Contains(err.Error(), "boom") || !strings.Contains(out, "boom") {
		t.Errorf("출력이 에러에 포함되지 않음: %v / %q", err, out)
	}
}

func TestGitHubAPICheckerViaMockServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/releases/latest" {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("User-Agent"); got != "dev-flow-updater" {
			t.Errorf("User-Agent = %q, want dev-flow-updater", got)
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("Authorization = %q, want Bearer tok", r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, `{"tag_name":"v1.2.3","assets":[{"name":"dev-flow_linux_amd64.tar.gz","url":"http://example.invalid/a","size":10}]}`)
	}))
	defer srv.Close()

	res, err := GitHubAPIChecker{Repo: "o/r", Current: "v1.0.0", Token: "tok", APIBase: srv.URL, Client: srv.Client()}.Check(context.Background())
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.Status != StatusBehind || !res.UpdateAvailable {
		t.Errorf("태그 다름: status=%q available=%v", res.Status, res.UpdateAvailable)
	}
	if res.Tag != "v1.2.3" || len(res.Assets) != 1 {
		t.Errorf("릴리스 필드 파싱 오류: %+v", res)
	}

	// 동일 태그는 최신이다.
	res, err = GitHubAPIChecker{Repo: "o/r", Current: "v1.2.3", Token: "tok", APIBase: srv.URL, Client: srv.Client()}.Check(context.Background())
	if err != nil || res.Status != StatusLatest || res.UpdateAvailable {
		t.Errorf("동일 태그: res=%+v err=%v", res, err)
	}

	// dev 빌드는 비교하지 않는다.
	res, err = GitHubAPIChecker{Repo: "o/r", Current: "dev", Token: "tok", APIBase: srv.URL, Client: srv.Client()}.Check(context.Background())
	if err != nil || res.Status != StatusUnknown || res.UpdateAvailable {
		t.Errorf("dev 빌드: res=%+v err=%v", res, err)
	}
}

func TestGitHubAPICheckerNoRelease(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	_, err := GitHubAPIChecker{Repo: "o/r", Current: "v1.0.0", APIBase: srv.URL, Client: srv.Client()}.Check(context.Background())
	if !errors.Is(err, ErrNoRelease) {
		t.Fatalf("404 → ErrNoRelease여야 함: %v", err)
	}
}

func TestRunCheckCommitChannelUsesInjectedRunner(t *testing.T) {
	run := &mockRunner{response: func(_ context.Context, _, _ string, args []string) (string, error) {
		if args[0] == "ls-remote" {
			return lsRemoteLine(shaB, "refs/heads/main"), nil
		}
		if args[0] == "merge-base" {
			return "", nil
		}
		return "", errors.New("unexpected")
	}}
	res, err := RunCheck(context.Background(), CheckOptions{
		Config:    config.UpdateConfig{Repo: "o/r", Branch: "main", TimeoutMs: 1000},
		Current:   shaA,
		SourceDir: "/src",
		Run:       run.Run,
	})
	if err != nil {
		t.Fatalf("RunCheck(commit): %v", err)
	}
	if res.Source != SourceGit || res.Status != StatusBehind || !res.UpdateAvailable {
		t.Errorf("commit 채널 결과: %+v", res)
	}
}

func TestRunCheckReleaseChannelUsesAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v2.0.0","assets":[]}`)
	}))
	defer srv.Close()
	res, err := RunCheck(context.Background(), CheckOptions{
		Config:  config.UpdateConfig{Repo: "o/r", Channel: config.UpdateChannelRelease, TimeoutMs: 1000},
		Current: "v1.0.0",
		APIBase: srv.URL,
		Client:  srv.Client(),
	})
	if err != nil {
		t.Fatalf("RunCheck(release): %v", err)
	}
	if res.Source != SourceGitHubAPI || res.Status != StatusBehind || res.Tag != "v2.0.0" {
		t.Errorf("release 채널 결과: %+v", res)
	}
}

func TestResolveTokenEnvPriority(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GH_TOKEN", "from-gh")
	if got := ResolveToken(); got != "from-gh" {
		t.Errorf("GH_TOKEN 우선: %q", got)
	}
	t.Setenv("GITHUB_TOKEN", "from-github")
	if got := ResolveToken(); got != "from-github" {
		t.Errorf("GITHUB_TOKEN 우선: %q", got)
	}
}

func TestStatusText(t *testing.T) {
	if StatusText(StatusLatest) != "최신" {
		t.Error("StatusText(latest)")
	}
	if StatusText("weird") != "weird" {
		t.Error("StatusText(unknown value)는 원문 반환")
	}
}
