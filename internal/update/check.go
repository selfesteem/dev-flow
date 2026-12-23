// Package update compares versions against the remote GitHub repository and
// self-updates the dev-flow binary.
//
// There are two check channels:
//   - commit channel (default): queries the remote branch HEAD with
//     git ls-remote. Private repositories keep working through the user's
//     git credentials (credential helper), and GIT_TERMINAL_PROMPT=0 keeps
//     the check from stalling on a credential prompt.
//   - release channel: queries tags and assets via the GitHub API
//     releases/latest. Private repositories need one of
//     GITHUB_TOKEN/GH_TOKEN/gh auth token.
//
// Updates are applied only when the user runs them explicitly (T6·T7).
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/version"
)

// 비교 상태(T3).
const (
	StatusLatest    = "latest"    // 원격과 동일
	StatusBehind    = "behind"    // 원격이 앞서 있음(업데이트 있음)
	StatusDifferent = "different" // 커밋이 다르나 앞섬 여부 확인 불가
	StatusUnknown   = "unknown"   // 로컬 빌드 버전을 알 수 없음(dev)
)

// 확인 결과 출처.
const (
	SourceGit       = "git"
	SourceGitHubAPI = "github-api"
)

// ErrNoRelease는 저장소에 릴리스가 없을 때(404) 반환된다.
var ErrNoRelease = errors.New("릴리스가 없습니다")

// CheckResult는 원격 버전 확인 결과다.
type CheckResult struct {
	Current         string    `json:"current"` // 로컬 커밋 SHA(또는 "dev")
	Latest          string    `json:"latest"`  // 원격 커밋 SHA 또는 릴리스 태그
	Status          string    `json:"status"`  // Status* 상수
	UpdateAvailable bool      `json:"updateAvailable"`
	Source          string    `json:"source"` // Source* 상수
	CheckedAt       time.Time `json:"checkedAt"`
	Note            string    `json:"note,omitempty"` // 부가 안내(다름·알 수 없음 사유)

	Tag    string  `json:"tag,omitempty"`    // release 채널 최신 태그
	Assets []Asset `json:"assets,omitempty"` // release 채널 에셋
}

// Asset은 GitHub Release 에셋 한 건이다.
type Asset struct {
	Name string `json:"name"`
	// APIURL은 octet-stream 다운로드용 API 엔드포인트다(비공개 저장소는
	// 토큰을 붙여 이 경로로 받는다).
	APIURL string `json:"url"`
	Size   int64  `json:"size"`
}

// Checker는 원격 최신 버전 조회 계약이다.
type Checker interface {
	Check(ctx context.Context) (CheckResult, error)
}

// Runner는 외부 명령 실행 계약이다(테스트는 목을 주입해 호출·출력을 검증).
// dir이 빈 값이면 프로세스 cwd에서 실행한다. env는 추가 환경변수다.
// 실패(0이 아닌 exit)면 출력을 포함한 에러를 반환한다.
type Runner func(ctx context.Context, dir string, env []string, name string, args ...string) (string, error)

// DefaultRunner는 실제 구현이다. GIT_TERMINAL_PROMPT=0을 항상 붙여
// 자격 증명 프롬프트에서 멈추지 않게 하고, stdout+stderr를 합쳐 반환한다.
func DefaultRunner(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	cmd.Env = append(cmd.Env, env...)
	var combined strings.Builder
	cmd.Stdout = &combined
	cmd.Stderr = &combined
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(combined.String())
		if msg == "" {
			msg = err.Error()
		}
		return combined.String(), fmt.Errorf("%s %s 실패: %s", name, strings.Join(args, " "), msg)
	}
	return combined.String(), nil
}

// RemoteURL은 repo("owner/name")의 https 원격 URL을 반환한다.
func RemoteURL(repo string) string {
	return fmt.Sprintf("https://github.com/%s.git", repo)
}

// NormalizeCommit은 "-dirty" 접미를 제거하고 소문자로 정규화한다.
func NormalizeCommit(c string) string {
	c = strings.ToLower(strings.TrimSpace(c))
	return strings.TrimSuffix(c, "-dirty")
}

// GitRemoteChecker는 git ls-remote로 원격 브랜치 HEAD를 조회한다.
type GitRemoteChecker struct {
	Repo      string        // "owner/name"
	Branch    string        // 기본 main
	Current   string        // 로컬 커밋(빈 값/"dev"면 알 수 없음)
	SourceDir string        // merge-base 검증용 소스 저장소(선택)
	Timeout   time.Duration // 0이면 상위 ctx 제한을 따름
	Run       Runner        // nil이면 DefaultRunner
}

// Check는 원격 브랜치 HEAD SHA를 조회해 로컬 커밋과 비교한다.
func (c GitRemoteChecker) Check(ctx context.Context) (CheckResult, error) {
	res := CheckResult{
		Current:   NormalizeCommit(c.Current),
		Source:    SourceGit,
		CheckedAt: time.Now(),
	}
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}
	out, err := c.run(ctx, "", "git", "ls-remote", RemoteURL(c.Repo), "refs/heads/"+c.Branch)
	if err != nil {
		return res, fmt.Errorf("원격 조회 실패(git ls-remote): %w", err)
	}
	latest, ok := parseLSRemote(out, "refs/heads/"+c.Branch)
	if !ok {
		return res, fmt.Errorf("원격 브랜치 %s(%s)를 찾을 수 없습니다", c.Branch, c.Repo)
	}
	res.Latest = latest
	res.Status, res.UpdateAvailable, res.Note = compareCommits(res.Current, latest, c.SourceDir, c.run)
	return res, nil
}

func (c GitRemoteChecker) run(ctx context.Context, dir string, name string, args ...string) (string, error) {
	run := c.Run
	if run == nil {
		run = DefaultRunner
	}
	return run(ctx, dir, nil, name, args...)
}

// GitHubAPIChecker는 releases/latest로 최신 릴리스 태그·에셋을 조회한다.
type GitHubAPIChecker struct {
	Repo    string
	Current string // 릴리스 빌드는 Commit에 태그가 주입된다
	Timeout time.Duration
	Client  *http.Client
	Token   string // 비어 있으면 ResolveToken()으로 탐색
	// APIBase는 API 루트 URL이다(기본 https://api.github.com, 테스트 주입).
	APIBase string
}

// ghRelease는 releases/latest 응답에서 쓰는 필드만 담는다.
type ghRelease struct {
	TagName string  `json:"tag_name"`
	Assets  []Asset `json:"assets"`
}

func (c GitHubAPIChecker) Check(ctx context.Context) (CheckResult, error) {
	res := CheckResult{
		Current:   NormalizeCommit(c.Current),
		Source:    SourceGitHubAPI,
		CheckedAt: time.Now(),
	}
	if c.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.Timeout)
		defer cancel()
	}
	token := c.Token
	if token == "" {
		token = ResolveToken()
	}
	rel, err := FetchLatestRelease(ctx, c.client(), c.APIBase, c.Repo, token)
	if err != nil {
		return res, err
	}
	res.Tag = rel.TagName
	res.Latest = rel.TagName
	res.Assets = rel.Assets

	switch cur := res.Current; {
	case cur == "" || cur == "dev":
		res.Status = StatusUnknown
		res.Note = "로컬 빌드 버전을 알 수 없어 비교를 건너뜁니다"
	case cur == rel.TagName:
		res.Status = StatusLatest
	default:
		res.Status = StatusBehind
		res.UpdateAvailable = true
	}
	return res, nil
}

func (c GitHubAPIChecker) client() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return &http.Client{Timeout: c.Timeout}
}

// FetchLatestRelease는 GET {apiBase}/repos/{repo}/releases/latest를 호출한다.
// 404면 ErrNoRelease를 반환한다. User-Agent는 클라이언트 이름만 쓰고 사용자
// 정보를 보내지 않는다.
func FetchLatestRelease(ctx context.Context, client *http.Client, apiBase, repo, token string) (*ghRelease, error) {
	if apiBase == "" {
		apiBase = "https://api.github.com"
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	url := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimSuffix(apiBase, "/"), repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "dev-flow-updater")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub API 호출 실패: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNoRelease
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, errors.New("GitHub 인증 실패(401) — GITHUB_TOKEN/GH_TOKEN 또는 gh auth login을 확인하세요")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("GitHub API 응답 오류: status %d", resp.StatusCode)
	}
	var rel ghRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, fmt.Errorf("릴리스 응답 파싱 실패: %w", err)
	}
	if rel.TagName == "" {
		return nil, errors.New("릴리스 응답에 tag_name이 없습니다")
	}
	return &rel, nil
}

// ResolveToken은 GitHub API 토큰을 GITHUB_TOKEN, GH_TOKEN, `gh auth token`
// 순서로 찾는다. 없으면 빈 문자열이다(무인증 — 비공개 저장소는 404).
func ResolveToken() string {
	for _, k := range []string{"GITHUB_TOKEN", "GH_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	gh, err := exec.LookPath("gh")
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// gh는 토큰을 stdout에만 출력한다 — 경고가 섞이지 않게 stdout을 따로 받는다.
	cmd := exec.CommandContext(ctx, gh, "auth", "token")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// CheckOptions는 설정 기반 버전 확인 옵션이다.
type CheckOptions struct {
	Config    config.UpdateConfig
	Current   string // 로컬 커밋(보통 version.Info().Commit)
	SourceDir string // merge-base 검증용(우선순위: 이 값 > Config.SourceDir > 빌드 주입값)
	Run       Runner // nil이면 DefaultRunner(테스트 주입)
	APIBase   string // release 채널 API 루트(기본 https://api.github.com, 테스트 주입)
	Client    *http.Client
}

// RunCheck는 설정 채널에 맞는 Checker로 원격 버전을 확인한다.
func RunCheck(ctx context.Context, opts CheckOptions) (CheckResult, error) {
	cfg := config.NormalizeUpdate(opts.Config)
	current := NormalizeCommit(opts.Current)
	sourceDir := firstNonEmpty(opts.SourceDir, cfg.SourceDir, version.Info().SourceDir)
	if cfg.Channel == config.UpdateChannelRelease {
		return GitHubAPIChecker{
			Repo:    cfg.Repo,
			Current: current,
			Timeout: timeoutOf(cfg),
			Client:  opts.Client,
			APIBase: opts.APIBase,
		}.Check(ctx)
	}
	return GitRemoteChecker{
		Repo:      cfg.Repo,
		Branch:    cfg.Branch,
		Current:   current,
		SourceDir: sourceDir,
		Timeout:   timeoutOf(cfg),
		Run:       opts.Run,
	}.Check(ctx)
}

func timeoutOf(cfg config.UpdateConfig) time.Duration {
	return time.Duration(cfg.TimeoutMs) * time.Millisecond
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// parseLSRemote는 ls-remote 출력에서 ref의 SHA를 찾는다.
// 출력 형식은 한 줄에 "<sha>\t<ref>"다.
func parseLSRemote(out, ref string) (string, bool) {
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) == 2 && fields[1] == ref && isHex40(fields[0]) {
			return fields[0], true
		}
	}
	return "", false
}

func isHex40(s string) bool {
	if len(s) != 40 {
		return false
	}
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		default:
			return false
		}
	}
	return true
}

// compareCommits는 로컬·원격 커밋을 비교한다.
//   - 같으면 latest
//   - 다르면 소스 저장소가 있을 때 git merge-base --is-ancestor로 원격이
//     앞서 있는지 확인해 behind를 가리고, 확인할 수 없으면 '다름'으로 표시한다
//   - 로컬을 알 수 없으면 unknown(업데이트 있음으로 단정하지 않는다)
func compareCommits(current, latest, sourceDir string, run func(ctx context.Context, dir, name string, args ...string) (string, error)) (status string, available bool, note string) {
	switch {
	case current == "" || current == "dev":
		return StatusUnknown, false, "로컬 빌드 버전을 알 수 없어 비교를 건너뜁니다(ldflags 미주입 빌드)"
	case current == latest:
		return StatusLatest, false, ""
	}
	if sourceDir != "" {
		// 원격 SHA가 로컬 객체 저장소에 있어야 판정된다. fetch 없이 시도해
		// 실패하면(객체 없음·저장소 아님) 단정하지 않고 '다름'으로 표시한다.
		if _, err := run(context.Background(), sourceDir, "git", "merge-base", "--is-ancestor", current, latest); err == nil {
			return StatusBehind, true, ""
		}
	}
	return StatusDifferent, false, "커밋이 다릅니다(원격이 앞서 있는지 확인 불가 — update.sourceDir 설정 권장)"
}

// StatusText는 상수의 한국어 표기를 반환한다(화면·문서 표시용).
func StatusText(status string) string {
	switch status {
	case StatusLatest:
		return "최신"
	case StatusBehind:
		return "업데이트 있음"
	case StatusDifferent:
		return "다름(앞섬 여부 확인 불가)"
	case StatusUnknown:
		return "알 수 없음"
	}
	return status
}
