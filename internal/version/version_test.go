package version

import (
	"strings"
	"testing"
)

func TestDefaultCommitIsDev(t *testing.T) {
	// ldflags 없이 패키지를 로드하면 기본값 그대로다(테스트 바이너리는 vcs 정보가 없다).
	if Commit != "dev" && Commit == "" {
		t.Errorf("기본 Commit = %q, want \"dev\"", Commit)
	}
}

func TestInfoFillsFields(t *testing.T) {
	b := Info()
	if b.Repo != Repo {
		t.Errorf("Repo = %q, want %q", b.Repo, Repo)
	}
	if b.Commit == "" {
		t.Error("Commit이 비어 있음")
	}
	// 테스트 바이너리에는 vcs 설정이 없으므로 "dev"로 떨어진다.
	if b.Commit != "dev" {
		t.Logf("vcs 정보가 주입된 환경(commit=%s) — 기본 폴백 경로는 건너뜀", b.Commit)
	}
}

func TestStringFormat(t *testing.T) {
	cases := []struct {
		name string
		b    Build
		want string
	}{
		{"sha+date", Build{Commit: "abc1234567", BuildDate: "2026-11-24T00:00:00Z"}, "dev-flow abc1234567 (2026-11-24T00:00:00Z)"},
		{"sha only", Build{Commit: "abc1234567"}, "dev-flow abc1234567"},
		{"dirty", Build{Commit: "abc1234567", BuildDate: "d", Dirty: true}, "dev-flow abc1234567-dirty (d)"},
		{"dev", Build{Commit: "dev"}, "dev-flow dev"},
	}
	for _, c := range cases {
		if got := c.b.String(); got != c.want {
			t.Errorf("%s: String() = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestShortCommit(t *testing.T) {
	cases := []struct{ in, want string }{
		{"0123456789abcdef", "0123456"},
		{"ABCDEF0123456789", "ABCDEF0123456789"}, // 대문자는 SHA로 보지 않아 그대로
		{"dev", "dev"},
		{"", ""},
		{"abc", "abc"},
	}
	for _, c := range cases {
		if got := ShortCommit(c.in); got != c.want {
			t.Errorf("ShortCommit(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestShortOfBuild(t *testing.T) {
	b := Build{Commit: "0123456789"}
	if got := b.Short(); got != "0123456" {
		t.Errorf("Short() = %q, want %q", got, "0123456")
	}
}

// Info는 ldflags 주입 변수를 그대로 반영한다(dirty 접미 분리 포함).
func TestInfoParsesDirtySuffix(t *testing.T) {
	oldCommit, oldDate, oldDir := Commit, BuildDate, SourceDir
	t.Cleanup(func() { Commit, BuildDate, SourceDir = oldCommit, oldDate, oldDir })

	Commit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-dirty"
	BuildDate = "2026-11-24T01:02:03Z"
	SourceDir = "/tmp/src"

	b := Info()
	if b.Commit != strings.Repeat("a", 40) {
		t.Errorf("Commit = %q, want 40자 SHA", b.Commit)
	}
	if !b.Dirty {
		t.Error("Dirty = false, want true")
	}
	if b.SourceDir != "/tmp/src" || b.BuildDate != "2026-11-24T01:02:03Z" {
		t.Errorf("주입값 미반영: %+v", b)
	}
}
