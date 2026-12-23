package update

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/version"
)

// ApplySourceOptions는 소스 채널(commit) 업데이트 적용 옵션이다(T6).
type ApplySourceOptions struct {
	Repo      string // 기대 origin("owner/name")
	Branch    string // 기본 브랜치(main)
	SourceDir string // 소스 저장소 경로
	Yes       bool   // 확인 프롬프트 생략
	Prefix    string // install.sh PREFIX(빈 값이면 실행 파일 위치에서 추론)
	Run       Runner // nil이면 DefaultRunner
	Stdin     io.Reader
	Stdout    io.Writer
	Stderr    io.Writer
}

// ResolveSourceDir은 업데이트 소스 디렉터리를 정한다:
// 설정값(update.sourceDir) > 빌드 시 주입값(version.SourceDir).
func ResolveSourceDir(cfg config.UpdateConfig) string {
	if d := strings.TrimSpace(cfg.SourceDir); d != "" {
		return d
	}
	return strings.TrimSpace(version.Info().SourceDir)
}

// ValidateSourceDir은 후보 디렉터리가 (1)존재 (2)git 저장소 (3)origin이
// 설정의 repo를 가리키는지 검증한다.
func ValidateSourceDir(dir, repo string, run Runner) error {
	if dir == "" {
		return fmt.Errorf("소스 디렉터리를 알 수 없습니다 — update.sourceDir 설정 방법: %s의 update.sourceDir에 이 저장소 경로를 지정하세요(예: \"~/dev-flow\"))", config.GlobalConfigPath())
	}
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return fmt.Errorf("소스 디렉터리가 없습니다: %s", dir)
	}
	if run == nil {
		run = DefaultRunner
	}
	ctx := context.Background()
	if _, err := run(ctx, dir, nil, "git", "rev-parse", "--git-dir"); err != nil {
		return fmt.Errorf("git 저장소가 아닙니다: %s", dir)
	}
	// config --get은 insteadOf 재작성 이전의 원본 URL을 반환한다 — 사용자가
	// ssh<->https 재작성을 쓰더라도 설정 저장소와 정확히 비교된다.
	out, err := run(ctx, dir, nil, "git", "config", "--get", "remote.origin.url")
	if err != nil || strings.TrimSpace(out) == "" {
		return fmt.Errorf("origin 원격 저장소가 없습니다: %s — git remote add origin %s", dir, RemoteURL(repo))
	}
	if !originMatches(strings.TrimSpace(out), repo) {
		return fmt.Errorf("origin이 기대 저장소와 다릅니다: origin=%s (기대: %s)", strings.TrimSpace(out), repo)
	}
	return nil
}

// originMatches는 origin URL이 repo("owner/name")와 같은 저장소를 가리키는지
// 비교한다(https·ssh 형식, .git 접미 관대하게).
func originMatches(url, repo string) bool {
	u := strings.ToLower(strings.TrimSpace(url))
	u = strings.TrimSuffix(u, "/")
	u = strings.TrimSuffix(u, ".git")
	repo = strings.ToLower(strings.TrimSpace(repo))
	return u == "https://github.com/"+repo ||
		u == "git@github.com:"+repo ||
		u == "ssh://git@github.com/"+repo
}

// ApplyFromSource는 소스 채널 업데이트를 적용한다:
// 안전 검사 → fetch → 변경 목록 → 확인 → ff-only 병합 → install.sh → 검증.
// 안전 검사 하나라도 실패하면 아무것도 바꾸지 않고 에러를 반환한다.
func ApplyFromSource(ctx context.Context, opts ApplySourceOptions) error {
	run := opts.Run
	if run == nil {
		run = DefaultRunner
	}
	if err := ValidateSourceDir(opts.SourceDir, opts.Repo, run); err != nil {
		return err
	}
	dir := opts.SourceDir
	out := func(format string, a ...any) {
		if opts.Stdout != nil {
			fmt.Fprintf(opts.Stdout, format, a...)
		}
	}
	warnRunningInstances(ctx, run, opts.Stderr)

	// 안전 검사 1: 워킹 트리가 dirty면 중단.
	if status, err := run(ctx, dir, nil, "git", "status", "--porcelain"); err != nil {
		return fmt.Errorf("작업 상태 확인 실패: %w", err)
	} else if strings.TrimSpace(status) != "" {
		return fmt.Errorf("워킹 트리에 변경이 있습니다 — 커밋하거나 스태시한 뒤 다시 시도하세요:\n%s", limitLines(status, 10))
	}
	// 안전 검사 2: 현재 브랜치가 설정 브랜치여야 한다.
	branchOut, err := run(ctx, dir, nil, "git", "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return fmt.Errorf("현재 브랜치를 확인할 수 없습니다(detached HEAD 상태일 수 있음) — git checkout %s 후 다시 시도하세요", opts.Branch)
	}
	if cur := strings.TrimSpace(branchOut); cur != opts.Branch {
		return fmt.Errorf("현재 브랜치가 %s이(가) 아닙니다(현재: %s) — git checkout %s 후 다시 시도하세요", opts.Branch, cur, opts.Branch)
	}

	// fetch 후 fast-forward 가능성 검사·변경 목록.
	if _, err := run(ctx, dir, nil, "git", "fetch", "origin", opts.Branch); err != nil {
		return fmt.Errorf("git fetch origin %s 실패: %w", opts.Branch, err)
	}
	remoteRef := "origin/" + opts.Branch
	// 안전 검사 3: HEAD가 origin/branch의 조상이면 ff 가능하다. 아니면 로컬에
	// push되지 않은 커밋이 있어 분기된 상태다.
	if _, err := run(ctx, dir, nil, "git", "merge-base", "--is-ancestor", "HEAD", remoteRef); err != nil {
		return fmt.Errorf("로컬에 push되지 않은 커밋이 있어 fast-forward가 불가능합니다 — git push 또는 git pull --rebase 후 다시 시도하세요")
	}
	commits, err := run(ctx, dir, nil, "git", "log", "--oneline", "HEAD.."+remoteRef)
	if err != nil {
		return fmt.Errorf("변경 목록 조회 실패: %w", err)
	}
	if strings.TrimSpace(commits) == "" {
		out("이미 최신입니다 (%s).\n", remoteRef)
		return nil
	}
	out("다음 %d개 커밋을 적용합니다:\n%s\n", len(strings.Split(strings.TrimSpace(commits), "\n")), strings.TrimSpace(commits))

	if !opts.Yes && !confirmFrom(opts.Stdin, opts.Stdout, "업데이트를 적용할까요?") {
		out("취소했습니다.\n")
		return nil
	}

	if merged, err := run(ctx, dir, nil, "git", "merge", "--ff-only", remoteRef); err != nil {
		return fmt.Errorf("git merge --ff-only %s 실패: %w\n출력:\n%s", remoteRef, err, limitLines(merged, 20))
	}

	// install.sh 실행 — PREFIX는 현재 실행 파일 위치에서 추론한다.
	prefix := opts.Prefix
	if prefix == "" {
		prefix = inferPrefix()
	}
	out("설치 스크립트 실행 중(PREFIX=%s)...\n", prefix)
	env := []string{}
	if prefix != "" {
		env = append(env, "PREFIX="+prefix)
	}
	if installOut, err := run(ctx, dir, env, "./install.sh"); err != nil {
		return fmt.Errorf("install.sh 실패: %w\n출력:\n%s", err, limitLines(installOut, 30))
	}

	// 설치된 바이너리 검증: 새 커밋이 반영됐는지 version 출력으로 확인한다.
	target := installTarget(prefix)
	verOut, err := run(ctx, "", nil, target, "version")
	if err != nil {
		return fmt.Errorf("설치된 바이너리 검증 실패(%s version): %w", target, err)
	}
	headOut, err := run(ctx, dir, nil, "git", "rev-parse", "HEAD")
	if err != nil {
		return fmt.Errorf("병합 후 HEAD 조회 실패: %w", err)
	}
	head := strings.TrimSpace(headOut)
	if !strings.Contains(verOut, head) {
		return fmt.Errorf("설치된 바이너리(%s)가 새 커밋 %s을(를) 반영하지 않았습니다:\n%s", target, version.ShortCommit(head), limitLines(verOut, 5))
	}
	out("업데이트 완료: %s (%s)\n", target, version.ShortCommit(head))
	return nil
}

// inferPrefix는 현재 실행 파일 경로에서 install.sh PREFIX를 추론한다.
// {prefix}/bin/dev-flow 형태일 때 {prefix}를 돌려주고, 추론이 안 되면
// 빈 문자열(기본값 /usr/local)이다.
func inferPrefix() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	binDir := filepath.Dir(exe)
	if filepath.Base(binDir) != "bin" {
		return ""
	}
	return filepath.Dir(binDir)
}

// installTarget은 PREFIX의 설치 경로를 계산한다.
func installTarget(prefix string) string {
	if prefix == "" {
		prefix = "/usr/local"
	}
	return filepath.Join(prefix, "bin", "dev-flow")
}

// warnRunningInstances는 실행 중인 다른 dev-flow 프로세스가 있으면 경고만
// 남긴다(차단하지 않는다). pgrep이 없으면 조용히 건너뛴다.
func warnRunningInstances(ctx context.Context, run Runner, stderr io.Writer) {
	if stderr == nil {
		return
	}
	out, err := run(ctx, "", nil, "pgrep", "-x", "dev-flow")
	if err != nil {
		return
	}
	var pids []string
	for _, f := range strings.Fields(out) {
		if p, err := strconv.Atoi(f); err == nil && p != os.Getpid() {
			pids = append(pids, f)
		}
	}
	if len(pids) > 0 {
		fmt.Fprintf(stderr, "⚠️ 실행 중인 dev-flow 프로세스가 있습니다(pid %s) — 업데이트 후 해당 프로세스를 재시작하세요.\n", strings.Join(pids, ", "))
	}
}

// confirmFrom은 y/N 질문에 대한 답을 읽는다(빈 답·그 외 = 거절).
func confirmFrom(stdin io.Reader, stdout io.Writer, question string) bool {
	if stdout == nil {
		stdout = os.Stdout
	}
	if stdin == nil {
		stdin = os.Stdin
	}
	fmt.Fprintf(stdout, "%s (y/N): ", question)
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && line == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	}
	return false
}

// limitLines는 출력 꼬리(마지막 n줄)로 자른다 — 실패 안내가 화면을 덮지 않게.
func limitLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = append([]string{fmt.Sprintf("... (%d줄 생략)", len(lines)-n)}, lines[len(lines)-n:]...)
	}
	return strings.Join(lines, "\n")
}
