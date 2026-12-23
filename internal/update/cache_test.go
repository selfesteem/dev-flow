package update

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 캐시 경로는 전역 설정 디렉터리를 따른다.
func TestCachePathUnderGlobalConfigDir(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/tmp/xdg-test")
	if got := CachePath(); got != filepath.Join("/tmp/xdg-test", "dev-flow", "update-check.json") {
		t.Errorf("CachePath() = %q", got)
	}
}

func TestCacheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	if _, err := os.Stat(CachePath()); !os.IsNotExist(err) {
		t.Fatalf("캐시 파일이 이미 있음: %v", err)
	}

	// 파일 없음: 빈 상태, 에러 없음.
	st, err := LoadCache()
	if err != nil || st != (CheckState{}) {
		t.Fatalf("LoadCache(없음) = %+v, %v", st, err)
	}

	want := CheckState{
		CheckedAt:       time.Now().Truncate(time.Second),
		Current:         "aaaa",
		Latest:          "bbbb",
		Status:          StatusBehind,
		Source:          SourceGit,
		UpdateAvailable: true,
	}
	if err := SaveCache(want); err != nil {
		t.Fatalf("SaveCache: %v", err)
	}
	got, err := LoadCache()
	if err != nil {
		t.Fatalf("LoadCache: %v", err)
	}
	if !got.CheckedAt.Equal(want.CheckedAt) || got.Status != want.Status || !got.UpdateAvailable {
		t.Errorf("라운드트립 불일치: %+v want %+v", got, want)
	}
	// tmp 파일이 남지 않는다.
	if _, err := os.Stat(CachePath() + ".tmp"); !os.IsNotExist(err) {
		t.Error("tmp 파일이 남아 있음")
	}
}

func TestLoadCacheCorruptFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Dir(CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(CachePath(), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCache(); err == nil {
		t.Error("파손된 캐시인데 에러 없음")
	}
}

func TestFresh(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name  string
		state CheckState
		hours int
		want  bool
	}{
		{"최근 확인", CheckState{CheckedAt: now.Add(-1 * time.Hour)}, 24, true},
		{"만료", CheckState{CheckedAt: now.Add(-25 * time.Hour)}, 24, false},
		{"기록 없음", CheckState{}, 24, false},
		{"interval 0", CheckState{CheckedAt: now}, 0, false},
		{"interval 음수", CheckState{CheckedAt: now}, -1, false},
	}
	for _, c := range cases {
		if got := c.state.Fresh(c.hours); got != c.want {
			t.Errorf("%s: Fresh(%d) = %v, want %v", c.name, c.hours, got, c.want)
		}
	}
}

func TestResultToState(t *testing.T) {
	ts := time.Unix(1700000000, 0)
	res := CheckResult{Current: "a", Latest: "b", Status: StatusBehind, Source: SourceGit, CheckedAt: ts, UpdateAvailable: true}
	st := ResultToState(res)
	if st.Current != "a" || st.Latest != "b" || st.Status != StatusBehind || !st.UpdateAvailable || !st.CheckedAt.Equal(ts) {
		t.Errorf("ResultToState 불일치: %+v", st)
	}
}

// config.GlobalConfigDir는 XDG_CONFIG_HOME → DEV_FLOW_CONFIG_HOME → ~/.config 순.
func TestCachePathRespectsCustomHome(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("DEV_FLOW_CONFIG_HOME", "/custom/home")
	if got := CachePath(); got != filepath.Join("/custom/home", "update-check.json") {
		t.Errorf("CachePath() = %q", got)
	}
}
