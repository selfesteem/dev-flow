package updatecli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/update"
)

// stubCheck은 runCheck를 대체해 고정 결과를 반환한다.
func stubCheck(res update.CheckResult, err error) func(t *testing.T) {
	return func(t *testing.T) {
		prev := runCheck
		runCheck = func(ctx context.Context, opts update.CheckOptions) (update.CheckResult, error) {
			return res, err
		}
		t.Cleanup(func() { runCheck = prev })
	}
}

func isoTime() time.Time { return time.Unix(1700000000, 0).UTC() }

func TestRunUnknownCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	code := Run([]string{"bogus"}, nil, &out, &errOut, config.DefaultConfig())
	if code != 2 {
		t.Errorf("code = %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "알 수 없는 명령") {
		t.Errorf("stderr = %q", errOut.String())
	}
}

func TestRunVersionPrintsBuildInfo(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	var out, errOut bytes.Buffer
	code := Run([]string{"version"}, nil, &out, &errOut, config.DefaultConfig())
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "dev-flow ") {
		t.Errorf("버전 문자열 없음: %q", out.String())
	}
	if !strings.Contains(out.String(), "저장소:") {
		t.Errorf("저장소 안내 없음: %q", out.String())
	}
}

func TestVersionCheckExitCodes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	cases := []struct {
		name string
		res  update.CheckResult
		err  error
		want int
		out  string
	}{
		{"latest", update.CheckResult{Status: update.StatusLatest, Latest: "abcdef1234567890", Current: "abcdef1234567890", Source: update.SourceGit, CheckedAt: isoTime()}, nil, 0, "최신"},
		{"behind", update.CheckResult{Status: update.StatusBehind, Latest: "bbbbbbb1234", Current: "aaaaaaa1234", UpdateAvailable: true, Source: update.SourceGit, CheckedAt: isoTime()}, nil, 10, "업데이트가 있습니다"},
		{"different", update.CheckResult{Status: update.StatusDifferent, Latest: "b", Current: "a", Source: update.SourceGit, CheckedAt: isoTime()}, nil, 10, "다릅니다"},
		{"unknown", update.CheckResult{Status: update.StatusUnknown, Latest: "bbbbbbb1234", Current: "dev", Source: update.SourceGit, CheckedAt: isoTime()}, nil, 0, "알 수 없어"},
		{"error", update.CheckResult{}, errors.New("network down"), 1, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stubCheck(c.res, c.err)(t)
			var out, errOut bytes.Buffer
			code := Run([]string{"version", "--check"}, nil, &out, &errOut, config.DefaultConfig())
			if code != c.want {
				t.Errorf("code = %d, want %d (stderr=%q)", code, c.want, errOut.String())
			}
			if c.err != nil {
				if !strings.Contains(errOut.String(), "버전 확인 실패") {
					t.Errorf("stderr에 실패 안내 없음: %q", errOut.String())
				}
				return
			}
			if !strings.Contains(out.String(), c.out) {
				t.Errorf("출력에 %q 없음: %q", c.out, out.String())
			}
		})
	}

	// 확인 결과는 캐시에 남는다.
	st, err := update.LoadCache()
	if err != nil || st.CheckedAt.IsZero() {
		t.Logf("캐시 상태: %+v err=%v (마지막 케이스가 error면 비어 있음)", st, err)
	}
}

func TestVersionCheckResultCachedAndReused(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	// --check로 확인해 캐시를 채운다.
	stubCheck(update.CheckResult{Status: update.StatusBehind, Latest: "bbbbbbbbbb", Current: "aaaaaaaaaa", UpdateAvailable: true, Source: update.SourceGit, CheckedAt: isoTime()}, nil)(t)
	var out, errOut bytes.Buffer
	if code := Run([]string{"version", "--check"}, nil, &out, &errOut, config.DefaultConfig()); code != 10 {
		t.Fatalf("code = %d", code)
	}

	// 캐시 없이(확인 없이) version을 실행하면 마지막 확인 결과가 표시된다.
	var out2, errOut2 bytes.Buffer
	if code := Run([]string{"version"}, nil, &out2, &errOut2, config.DefaultConfig()); code != 0 {
		t.Fatalf("code = %d stderr=%q", code, errOut2.String())
	}
	if !strings.Contains(out2.String(), "마지막 확인") || !strings.Contains(out2.String(), "업데이트 있음") {
		t.Errorf("캐시 결과 미표시: %q", out2.String())
	}
}

func TestUpdateCheckOnlyExits10(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	stubCheck(update.CheckResult{Status: update.StatusBehind, Latest: "bbbbbbbbbb", Current: "aaaaaaaaaa", UpdateAvailable: true, Source: update.SourceGit, CheckedAt: isoTime()}, nil)(t)

	var out, errOut bytes.Buffer
	code := Run([]string{"update", "--check"}, nil, &out, &errOut, config.DefaultConfig())
	if code != 10 {
		t.Fatalf("code = %d, want 10", code)
	}
	if !strings.Contains(out.String(), "dev-flow update") {
		t.Errorf("안내 없음: %q", out.String())
	}
}

func TestUpdateNoReleaseAdvisesCommitChannel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stubCheck(update.CheckResult{}, update.ErrNoRelease)(t)

	var out, errOut bytes.Buffer
	code := Run([]string{"update", "--check"}, nil, &out, &errOut, config.DefaultConfig())
	if code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "channel=commit") {
		t.Errorf("안내 없음: %q", errOut.String())
	}
}

func TestUnknownOptionPrintsUsageExit2(t *testing.T) {
	cases := [][]string{
		{"version", "--bogus"},
		{"update", "--bogus"},
		{"update", "--channel", "weird"},
	}
	for _, args := range cases {
		var out, errOut bytes.Buffer
		code := Run(args, nil, &out, &errOut, config.DefaultConfig())
		if code != 2 {
			t.Errorf("%v: code = %d, want 2", args, code)
		}
		// flag 패키지 오류(정의되지 않은 옵션) 또는 사용법/채널 안내가 stderr에 남는다.
		if errOut.String() == "" {
			t.Errorf("%v: stderr가 비어 있음", args)
		}
	}
}

func TestUpdateAppliesViaSourceChannel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stubCheck(update.CheckResult{Status: update.StatusBehind, Latest: "bbbbbbbbbb", Current: "aaaaaaaaaa", UpdateAvailable: true, Source: update.SourceGit, CheckedAt: isoTime()}, nil)(t)

	prevSource, prevRelease := runApplySource, runApplyRelease
	var gotOpts update.ApplySourceOptions
	releaseCalled := false
	runApplySource = func(ctx context.Context, opts update.ApplySourceOptions) error {
		gotOpts = opts
		return nil
	}
	runApplyRelease = func(ctx context.Context, opts update.ApplyReleaseOptions) error {
		releaseCalled = true
		return nil
	}
	t.Cleanup(func() { runApplySource, runApplyRelease = prevSource, prevRelease })

	var out, errOut bytes.Buffer
	code := Run([]string{"update", "--yes"}, strings.NewReader("y\n"), &out, &errOut, config.DefaultConfig())
	if code != 0 {
		t.Fatalf("code = %d stderr=%q out=%q", code, errOut.String(), out.String())
	}
	if !gotOpts.Yes || gotOpts.Repo == "" || gotOpts.Branch == "" {
		t.Errorf("apply 옵션 = %+v", gotOpts)
	}
	if releaseCalled {
		t.Error("release 채널이 호출됨")
	}
}

func TestUpdateReleaseChannelDispatch(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stubCheck(update.CheckResult{Status: update.StatusBehind, Latest: "v9.9.9", Current: "v1.0.0", UpdateAvailable: true, Source: update.SourceGitHubAPI, CheckedAt: isoTime()}, nil)(t)

	prevRelease := runApplyRelease
	var gotRepo string
	runApplyRelease = func(ctx context.Context, opts update.ApplyReleaseOptions) error {
		gotRepo = opts.Repo
		return nil
	}
	t.Cleanup(func() { runApplyRelease = prevRelease })

	var out, errOut bytes.Buffer
	code := Run([]string{"update", "--yes", "--channel", "release"}, strings.NewReader("y\n"), &out, &errOut, config.DefaultConfig())
	if code != 0 {
		t.Fatalf("code = %d stderr=%q", code, errOut.String())
	}
	if gotRepo == "" {
		t.Error("release 적용이 호출되지 않음")
	}
}

func TestUpdateDifferentStatusStillApplies(t *testing.T) {
	// 사전 확인이 '다름'(merge-base 검증 불가)이어도 적용을 시도한다 —
	// ApplyFromSource가 fetch 후 안전 검사를 다시 수행한다.
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stubCheck(update.CheckResult{Status: update.StatusDifferent, Latest: "bbbbbbbbbb", Current: "aaaaaaaaaa", Source: update.SourceGit, CheckedAt: isoTime()}, nil)(t)

	prev := runApplySource
	called := false
	runApplySource = func(ctx context.Context, opts update.ApplySourceOptions) error {
		called = true
		return nil
	}
	t.Cleanup(func() { runApplySource = prev })

	var out, errOut bytes.Buffer
	code := Run([]string{"update", "--yes"}, strings.NewReader("y\n"), &out, &errOut, config.DefaultConfig())
	if code != 0 {
		t.Fatalf("code = %d stderr=%q", code, errOut.String())
	}
	if !called {
		t.Error("different 상태인데 적용이 시도되지 않음")
	}
}

func TestHelpSubcommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Run([]string{"help"}, nil, &out, &errOut, config.DefaultConfig()); code != 0 {
		t.Errorf("code = %d", code)
	}
	if !strings.Contains(out.String(), "dev-flow version") || !strings.Contains(out.String(), "dev-flow update") {
		t.Errorf("사용법 미포함: %q", out.String())
	}
}

// 실제 캐시 파일이 전역 설정 디렉터리에 기록된다.
func TestCheckWritesCacheFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	stubCheck(update.CheckResult{Status: update.StatusLatest, Latest: "x", Current: "x", Source: update.SourceGit, CheckedAt: isoTime()}, nil)(t)

	var out, errOut bytes.Buffer
	Run([]string{"version", "--check"}, nil, &out, &errOut, config.DefaultConfig())

	path := filepath.Join(dir, "dev-flow", "update-check.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("캐시 파일 없음: %v", err)
	}
}
