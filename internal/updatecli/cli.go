// Package updatecli implements the `dev-flow version` / `dev-flow update`
// subcommands (no TUI). Exit codes: 0 = up to date or success,
// 10 = update available (--check), 1 = error, 2 = usage error.
package updatecli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/update"
	"github.com/selfesteem/dev-flow/internal/version"
)

// runCheck/runApplySource/runApplyRelease은 실행 지점이다(테스트 주입용 변수).
var (
	runCheck        = update.RunCheck
	runApplySource  = update.ApplyFromSource
	runApplyRelease = update.ApplyRelease
)

// Run은 version/update 서브커맨드를 실행하고 종료 코드를 돌려준다.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer, cfg config.Config) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, i18n.T("update.usage"))
		return 2
	}
	switch args[0] {
	case "version":
		return runVersion(args[1:], stdout, stderr, cfg)
	case "update":
		return runUpdate(args[1:], stdin, stdout, stderr, cfg)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, i18n.T("update.versionUsage")+"\n\n"+i18n.T("update.usage")+"\n")
		return 0
	default:
		fmt.Fprint(stderr, i18n.T("update.unknownCommand", args[0], i18n.T("update.versionUsage"), i18n.T("update.usage")))
		return 2
	}
}

// checkTimeout은 확인용 컨텍스트 제한시간이다(적용 단계는 무제한 — 빌드가 길다).
func checkTimeout(cfg config.UpdateConfig) time.Duration {
	u := config.NormalizeUpdate(cfg)
	return time.Duration(u.TimeoutMs) * time.Millisecond
}

func runVersion(args []string, stdout, stderr io.Writer, cfg config.Config) int {
	fs := flag.NewFlagSet("dev-flow version", flag.ContinueOnError)
	fs.SetOutput(stderr)
	check := fs.Bool("check", false, i18n.T("update.flagCheck"))
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprint(stderr, i18n.T("update.unknownArg", strings.Join(fs.Args(), " "), i18n.T("update.versionUsage")))
		return 2
	}

	b := version.Info()
	fmt.Fprintln(stdout, b.String())
	if b.SourceDir != "" {
		fmt.Fprint(stdout, i18n.T("update.sourceLabel", b.SourceDir))
	}
	uCfg := config.NormalizeUpdate(cfg.Update)
	fmt.Fprint(stdout, i18n.T("update.repoLabel", uCfg.Repo, uCfg.Branch, uCfg.Channel))

	if !*check {
		if st, err := update.LoadCache(); err == nil && !st.CheckedAt.IsZero() {
			fmt.Fprint(stdout, i18n.T("update.lastChecked",
				st.CheckedAt.Format("2006-01-02 15:04"),
				version.ShortCommit(st.Current), version.ShortCommit(st.Latest),
				update.StatusText(st.Status)))
		}
		return 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout(cfg.Update))
	defer cancel()
	res, err := runCheck(ctx, update.CheckOptions{Config: uCfg, Current: b.Commit})
	if err != nil {
		fmt.Fprint(stderr, i18n.T("update.checkFail", err))
		return 1
	}
	_ = update.SaveCache(update.ResultToState(res))
	return printCheckResult(res, stdout)
}

// printCheckResult는 확인 결과를 출력하고 종료 코드를 돌려준다.
func printCheckResult(res update.CheckResult, stdout io.Writer) int {
	switch res.Status {
	case update.StatusLatest:
		fmt.Fprint(stdout, i18n.T("update.statusLatest", version.ShortCommit(res.Latest), res.Source))
		return 0
	case update.StatusBehind:
		fmt.Fprint(stdout, i18n.T("update.statusBehind", version.ShortCommit(res.Current), version.ShortCommit(res.Latest)))
		fmt.Fprint(stdout, i18n.T("update.statusBehindHint"))
		return 10
	case update.StatusDifferent:
		fmt.Fprint(stdout, i18n.T("update.statusDifferent",
			version.ShortCommit(res.Current), version.ShortCommit(res.Latest)))
		fmt.Fprint(stdout, i18n.T("update.statusDifferentHint"))
		return 10
	default: // unknown — 업데이트 있음으로 단정하지 않는다
		fmt.Fprintln(stdout, i18n.T("update.statusUnknown"))
		fmt.Fprint(stdout, i18n.T("update.statusUnknownLatest", version.ShortCommit(res.Latest), res.Source))
		return 0
	}
}

func runUpdate(args []string, stdin io.Reader, stdout, stderr io.Writer, cfg config.Config) int {
	uCfg := config.NormalizeUpdate(cfg.Update)
	fs := flag.NewFlagSet("dev-flow update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	check := fs.Bool("check", false, i18n.T("update.flagCheckOnly"))
	yes := fs.Bool("yes", false, i18n.T("update.flagYes"))
	channel := fs.String("channel", uCfg.Channel, "commit | release")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprint(stderr, i18n.T("update.unknownArg", strings.Join(fs.Args(), " "), i18n.T("update.usage")))
		return 2
	}
	if *channel != config.UpdateChannelCommit && *channel != config.UpdateChannelRelease {
		fmt.Fprint(stderr, i18n.T("update.unknownChannel", *channel, i18n.T("update.usage")))
		return 2
	}
	uCfg.Channel = *channel

	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout(uCfg))
	defer cancel()
	res, err := runCheck(ctx, update.CheckOptions{Config: uCfg, Current: version.Info().Commit})
	if err != nil {
		if errors.Is(err, update.ErrNoRelease) {
			fmt.Fprintln(stderr, i18n.T("update.noRelease"))
			return 1
		}
		fmt.Fprint(stderr, i18n.T("update.checkFail", err))
		return 1
	}
	_ = update.SaveCache(update.ResultToState(res))
	code := printCheckResult(res, stdout)
	if *check {
		return code
	}
	if res.Status == update.StatusLatest {
		return code // 0 — 확인만으로 끝
	}
	// behind/different/unknown 모두 적용을 시도한다. ApplyFromSource는
	// fetch 후 dirty·브랜치·ff 가능 여부를 다시 검사하고 같은 커밋이면
	// '이미 최신'으로 무해하게 끝난다(사전 확인의 merge-base 실패는
	// 아직 fetch되지 않은 원격 객체 때문일 수 있다).

	applyCtx := context.Background()
	switch uCfg.Channel {
	case config.UpdateChannelRelease:
		err = runApplyRelease(applyCtx, update.ApplyReleaseOptions{
			Repo:   uCfg.Repo,
			Stdout: stdout,
			Stderr: stderr,
		})
	default:
		err = runApplySource(applyCtx, update.ApplySourceOptions{
			Repo:      uCfg.Repo,
			Branch:    uCfg.Branch,
			SourceDir: update.ResolveSourceDir(uCfg),
			Yes:       *yes,
			Stdin:     stdin,
			Stdout:    stdout,
			Stderr:    stderr,
		})
	}
	if err != nil {
		fmt.Fprint(stderr, i18n.T("update.applyFail", err))
		return 1
	}
	return 0
}
