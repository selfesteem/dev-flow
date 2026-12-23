package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/config"
)

// realGit은 테스트용 git 하위 명령을 실제로 실행한다.
func realGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// newTestRepo는 커밋 하나가 있는 main 브랜치 저장소를 만든다.
func newTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	realGit(t, dir, "init", "-q", "-b", "main")
	writeFile(t, dir, "README.md", "# t\n")
	realGit(t, dir, "add", ".")
	realGit(t, dir, "commit", "-q", "-m", "init")
	return dir
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// withOrigin은 저장소에 origin(https URL)을 추가하고, URL 재작성으로
// 로컬 bare 저장소를 가리키게 한다 — 네트워크 없이 fetch가 동작한다.
func withOrigin(t *testing.T, dir, bare string) {
	t.Helper()
	realGit(t, dir, "remote", "add", "origin", "https://github.com/o/r.git")
	realGit(t, dir, "config", fmt.Sprintf("url.%s.insteadOf", bare), "https://github.com/o/r.git")
}

func TestOriginMatches(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"https://github.com/o/r.git", true},
		{"https://github.com/o/r", true},
		{"git@github.com:o/r.git", true},
		{"ssh://git@github.com/o/r.git", true},
		{"https://github.com/o/r/", true},
		{"https://github.com/other/r.git", false},
		{"https://gitlab.com/o/r.git", false},
	}
	for _, c := range cases {
		if got := originMatches(c.url, "o/r"); got != c.want {
			t.Errorf("originMatches(%q) = %v, want %v", c.url, got, c.want)
		}
	}
}

func TestResolveSourceDir(t *testing.T) {
	if got := ResolveSourceDir(config.UpdateConfig{SourceDir: "/cfg"}); got != "/cfg" {
		t.Errorf("설정값 우선: %q", got)
	}
	// 설정이 비면 빌드 주입값(테스트 바이너리는 비어 있음)을 따른다.
	if got := ResolveSourceDir(config.UpdateConfig{}); got != "" && !filepath.IsAbs(got) {
		t.Errorf("빌드 주입값 폴백: %q", got)
	}
}

func TestValidateSourceDir(t *testing.T) {
	repo := newTestRepo(t)
	withOrigin(t, repo, "/nonexistent/bare")

	if err := ValidateSourceDir(repo, "o/r", nil); err != nil {
		t.Errorf("정상 저장소 검증 실패: %v", err)
	}

	// 빈 값 — sourceDir 설정 안내.
	err := ValidateSourceDir("", "o/r", nil)
	if err == nil || !strings.Contains(err.Error(), "update.sourceDir") {
		t.Errorf("빈 sourceDir 안내 없음: %v", err)
	}
	// 없는 디렉터리.
	if err := ValidateSourceDir(filepath.Join(repo, "nope"), "o/r", nil); err == nil || !strings.Contains(err.Error(), "소스 디렉터리가 없습니다") {
		t.Errorf("없는 디렉터리 에러: %v", err)
	}
	// git 저장소가 아님.
	plain := t.TempDir()
	writeFile(t, plain, "a.txt", "x")
	if err := ValidateSourceDir(plain, "o/r", nil); err == nil || !strings.Contains(err.Error(), "git 저장소가 아닙니다") {
		t.Errorf("비저장소 에러: %v", err)
	}
	// origin 불일치.
	other := newTestRepo(t)
	realGit(t, other, "remote", "add", "origin", "https://github.com/some/other.git")
	if err := ValidateSourceDir(other, "o/r", nil); err == nil || !strings.Contains(err.Error(), "기대 저장소와 다릅니다") {
		t.Errorf("origin 불일치 에러: %v", err)
	}
}

// dirty 상태에서는 아무것도 바꾸지 않고 중단한다.
func TestApplySourceAbortsWhenDirty(t *testing.T) {
	repo := newTestRepo(t)
	withOrigin(t, repo, "/nonexistent/bare")
	headBefore := strings.TrimSpace(realGit(t, repo, "rev-parse", "HEAD"))
	writeFile(t, repo, "dirty.txt", "변경")

	err := ApplyFromSource(context.Background(), ApplySourceOptions{
		Repo: "o/r", Branch: "main", SourceDir: repo, Yes: true,
		Stdout: os.Stdout, Stderr: os.Stderr,
	})
	if err == nil || !strings.Contains(err.Error(), "워킹 트리에 변경이 있습니다") {
		t.Fatalf("dirty 중단 에러: %v", err)
	}
	// HEAD가 바뀌지 않았다.
	if after := strings.TrimSpace(realGit(t, repo, "rev-parse", "HEAD")); after != headBefore {
		t.Errorf("중단했는데 HEAD가 바뀜: %s → %s", headBefore, after)
	}
}

// 설정 브랜치가 아니면 중단한다.
func TestApplySourceAbortsOnWrongBranch(t *testing.T) {
	repo := newTestRepo(t)
	withOrigin(t, repo, "/nonexistent/bare")
	realGit(t, repo, "checkout", "-q", "-b", "dev")

	err := ApplyFromSource(context.Background(), ApplySourceOptions{
		Repo: "o/r", Branch: "main", SourceDir: repo, Yes: true,
	})
	if err == nil || !strings.Contains(err.Error(), "브랜치가 main이(가) 아닙니다") {
		t.Fatalf("브랜치 불일치 중단 에러: %v", err)
	}
}

// push되지 않은 로컬 커밋이 있으면(HEAD가 origin/main의 조상이 아니면) 중단한다.
func TestApplySourceAbortsWhenLocalAhead(t *testing.T) {
	bare := t.TempDir()
	realGit(t, bare, "init", "-q", "--bare", "-b", "main")
	repo := newTestRepo(t)
	withOrigin(t, repo, bare)
	realGit(t, repo, "push", "-q", "origin", "main") // origin == HEAD
	headBefore := strings.TrimSpace(realGit(t, repo, "rev-parse", "HEAD"))
	// 로컬 전용 커밋 — HEAD가 origin/main의 조상이 아니게 된다.
	writeFile(t, repo, "local.txt", "x")
	realGit(t, repo, "add", ".")
	realGit(t, repo, "commit", "-q", "-m", "local only")

	err := ApplyFromSource(context.Background(), ApplySourceOptions{
		Repo: "o/r", Branch: "main", SourceDir: repo, Yes: true,
	})
	if err == nil || !strings.Contains(err.Error(), "fast-forward가 불가능") {
		t.Fatalf("미푸시 커밋 중단 에러: %v", err)
	}
	if after := strings.TrimSpace(realGit(t, repo, "rev-parse", "HEAD")); after == headBefore {
		t.Log("로컬 커밋으로 HEAD가 앞서 있음(정상)")
	}
}

// 정상 경로: ff-only 병합 후 install.sh를 호출한다(호출 순서 검증).
func TestApplySourceNormalPathCallOrder(t *testing.T) {
	const newSHA = "cccccccccccccccccccccccccccccccccccccccc"
	var calls []string
	var installEnv []string
	run := func(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
		cmd := strings.TrimSpace(name + " " + strings.Join(args, " "))
		calls = append(calls, cmd)
		switch {
		case strings.HasPrefix(cmd, "git rev-parse --git-dir"):
			return "", nil
		case strings.HasPrefix(cmd, "git config --get remote.origin.url"):
			return "https://github.com/o/r.git", nil
		case strings.HasPrefix(cmd, "git status --porcelain"):
			return "", nil
		case strings.HasPrefix(cmd, "git symbolic-ref"):
			return "main", nil
		case strings.HasPrefix(cmd, "git fetch origin main"):
			return "", nil
		case strings.HasPrefix(cmd, "git merge-base --is-ancestor HEAD origin/main"):
			return "", nil
		case strings.HasPrefix(cmd, "git log --oneline HEAD..origin/main"):
			return newSHA + " 새 커밋\n", nil
		case strings.HasPrefix(cmd, "git merge --ff-only origin/main"):
			return "", nil
		case name == "./install.sh":
			installEnv = env
			return "installed", nil
		case strings.HasPrefix(cmd, "/opt/prefix/bin/dev-flow version"):
			return "dev-flow " + newSHA + " (2026-11-24T00:00:00Z)", nil
		case strings.HasPrefix(cmd, "git rev-parse HEAD"):
			return newSHA + "\n", nil
		case strings.HasPrefix(cmd, "pgrep"):
			return "", errors.New("no pgrep")
		}
		return "", fmt.Errorf("unexpected command: %s", cmd)
	}

	err := ApplyFromSource(context.Background(), ApplySourceOptions{
		Repo: "o/r", Branch: "main", SourceDir: t.TempDir(), Yes: true, Prefix: "/opt/prefix",
		Run: run, Stdout: os.Stdout, Stderr: os.Stderr,
	})
	if err != nil {
		t.Fatalf("ApplyFromSource: %v", err)
	}

	idx := func(needle string) int {
		for i, c := range calls {
			if strings.HasPrefix(c, needle) {
				return i
			}
		}
		return -1
	}
	for _, needle := range []string{"git fetch origin main", "git log --oneline HEAD..origin/main", "git merge --ff-only origin/main", "./install.sh", "/opt/prefix/bin/dev-flow version"} {
		if idx(needle) < 0 {
			t.Errorf("호출되지 않음: %s (calls=%v)", needle, calls)
		}
	}
	if !(idx("git fetch origin main") < idx("git merge --ff-only origin/main") && idx("git merge --ff-only origin/main") < idx("./install.sh") && idx("./install.sh") < idx("/opt/prefix/bin/dev-flow version")) {
		t.Errorf("호출 순서 오류: %v", calls)
	}
	if len(installEnv) != 1 || installEnv[0] != "PREFIX=/opt/prefix" {
		t.Errorf("install.sh PREFIX env = %v", installEnv)
	}
}

// 확인 프롬프트에서 거절하면 아무것도 적용하지 않는다.
func TestApplySourceConfirmDeclined(t *testing.T) {
	var calls []string
	run := func(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
		cmd := strings.TrimSpace(name + " " + strings.Join(args, " "))
		calls = append(calls, cmd)
		switch {
		case strings.HasPrefix(cmd, "git rev-parse --git-dir"), strings.HasPrefix(cmd, "git status --porcelain"):
			return "", nil
		case strings.HasPrefix(cmd, "git config --get remote.origin.url"):
			return "https://github.com/o/r.git", nil
		case strings.HasPrefix(cmd, "git symbolic-ref"):
			return "main", nil
		case strings.HasPrefix(cmd, "git fetch origin main"):
			return "", nil
		case strings.HasPrefix(cmd, "git merge-base --is-ancestor HEAD origin/main"):
			return "", nil
		case strings.HasPrefix(cmd, "git log --oneline HEAD..origin/main"):
			return "aaaaaaaaa 커밋\n", nil
		case strings.HasPrefix(cmd, "pgrep"):
			return "", errors.New("no pgrep")
		}
		return "", fmt.Errorf("unexpected command: %s", cmd)
	}

	var out strings.Builder
	err := ApplyFromSource(context.Background(), ApplySourceOptions{
		Repo: "o/r", Branch: "main", SourceDir: t.TempDir(),
		Run: run, Stdin: strings.NewReader("n\n"), Stdout: &out, Stderr: os.Stderr,
	})
	if err != nil {
		t.Fatalf("거절 시 에러 없어야 함: %v", err)
	}
	if !strings.Contains(out.String(), "취소했습니다") {
		t.Errorf("취소 안내 없음: %q", out.String())
	}
	for _, c := range calls {
		if strings.HasPrefix(c, "git merge --ff-only") || c == "./install.sh" {
			t.Errorf("거절했는데 적용 단계 실행: %s", c)
		}
	}
}

// 변경 사항이 없으면 최신 안내만 한다.
func TestApplySourceAlreadyUpToDate(t *testing.T) {
	run := func(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
		cmd := strings.TrimSpace(name + " " + strings.Join(args, " "))
		switch {
		case strings.HasPrefix(cmd, "git rev-parse --git-dir"), strings.HasPrefix(cmd, "git status --porcelain"),
			strings.HasPrefix(cmd, "git fetch origin main"),
			strings.HasPrefix(cmd, "git merge-base --is-ancestor HEAD origin/main"),
			strings.HasPrefix(cmd, "pgrep"):
			return "", nil
		case strings.HasPrefix(cmd, "git config --get remote.origin.url"):
			return "https://github.com/o/r.git", nil
		case strings.HasPrefix(cmd, "git symbolic-ref"):
			return "main", nil
		case strings.HasPrefix(cmd, "git log --oneline HEAD..origin/main"):
			return "", nil
		}
		return "", fmt.Errorf("unexpected command: %s", cmd)
	}
	var out strings.Builder
	if err := ApplyFromSource(context.Background(), ApplySourceOptions{
		Repo: "o/r", Branch: "main", SourceDir: t.TempDir(), Yes: true,
		Run: run, Stdout: &out,
	}); err != nil {
		t.Fatalf("이미 최신 에러: %v", err)
	}
	if !strings.Contains(out.String(), "이미 최신") {
		t.Errorf("최신 안내 없음: %q", out.String())
	}
}

func TestInstallTarget(t *testing.T) {
	if got := installTarget(""); got != "/usr/local/bin/dev-flow" {
		t.Errorf("기본 PREFIX 목표 = %q", got)
	}
	if got := installTarget("/opt"); got != "/opt/bin/dev-flow" {
		t.Errorf("PREFIX 목표 = %q", got)
	}
}

func TestLimitLines(t *testing.T) {
	in := strings.Repeat("a\n", 30)
	out := limitLines(in, 5)
	if lines := strings.Split(out, "\n"); len(lines) != 6 { // 생략 안내 + 5줄
		t.Errorf("줄 수 = %d: %q", len(lines), out)
	}
}
