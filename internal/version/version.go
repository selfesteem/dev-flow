// Package version provides the build version of the dev-flow binary.
// install.sh and the release workflow inject the value via
// `-ldflags "-X"`; without injection it falls back to the vcs.* settings of
// runtime/debug.BuildInfo (development builds).
package version

import (
	"fmt"
	"runtime/debug"
	"strings"
)

// Repo는 기본 원격 저장소("owner/name")다.
const Repo = "selfesteem/dev-flow"

// ldflags 주입 변수. 기본값은 "dev"(Commit)·빈 문자열이다.
var (
	// Commit은 빌드 시점 커밋 SHA(전체)다. dirty 빌드면 "-dirty" 접미가 붙는다.
	Commit = "dev"
	// BuildDate는 ISO-8601(UTC) 빌드 시각이다.
	BuildDate string
	// SourceDir은 빌드한 소스 저장소 절대 경로다(update 소스 채널의 기본값).
	SourceDir string
)

// Build는 정규화된 빌드 정보 한 벌이다.
type Build struct {
	Commit    string // 커밋 SHA("-dirty" 제거) 또는 "dev"
	BuildDate string // ISO-8601 문자열(비면 미표시)
	SourceDir string
	Repo      string
	Dirty     bool
}

// Info는 현재 바이너리의 빌드 정보를 반환한다. ldflags가 없는 빌드
// (go run, go build)에서는 debug.ReadBuildInfo의 vcs.revision/vcs.time/
// vcs.modified로 채운다 — 둘 다 없으면 Commit="dev"로 판정된다.
func Info() Build {
	b := Build{
		Commit:    strings.TrimSpace(Commit),
		BuildDate: strings.TrimSpace(BuildDate),
		SourceDir: strings.TrimSpace(SourceDir),
		Repo:      Repo,
	}
	b.Dirty = strings.HasSuffix(b.Commit, "-dirty")
	b.Commit = strings.TrimSuffix(b.Commit, "-dirty")

	if b.Commit == "" || b.Commit == "dev" {
		if bi, ok := debug.ReadBuildInfo(); ok {
			revision, builtAt, modified := "", "", false
			for _, s := range bi.Settings {
				switch s.Key {
				case "vcs.revision":
					revision = s.Value
				case "vcs.time":
					builtAt = s.Value
				case "vcs.modified":
					modified = s.Value == "true"
				}
			}
			if revision != "" {
				b.Commit = revision
				if b.BuildDate == "" {
					b.BuildDate = builtAt
				}
			}
			b.Dirty = b.Dirty || modified
		}
	}
	if b.Commit == "" {
		b.Commit = "dev"
	}
	return b
}

// String은 "dev-flow {commit} ({date})" 형식을 반환한다. dirty면 커밋에
// -dirty 표시를 포함하고, 빌드 시각을 모르면 커밋만 표시한다.
func (b Build) String() string {
	commit := b.Commit
	if b.Dirty {
		commit += "-dirty"
	}
	if b.BuildDate == "" {
		return fmt.Sprintf("dev-flow %s", commit)
	}
	return fmt.Sprintf("dev-flow %s (%s)", commit, b.BuildDate)
}

// Short는 표시용 짧은 커밋(7자)이다. SHA가 아니면 그대로 반환한다.
func (b Build) Short() string { return ShortCommit(b.Commit) }

// ShortCommit은 SHA를 7자로 줄여 반환한다. SHA가 아니거나 짧으면 그대로 둔다.
func ShortCommit(sha string) string {
	sha = strings.TrimSpace(sha)
	if len(sha) > 7 && isHex(sha) {
		return sha[:7]
	}
	return sha
}

func isHex(s string) bool {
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
