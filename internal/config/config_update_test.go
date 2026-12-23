package config

import (
	"testing"
)

// T2 — update 섹션: 부분 지정 병합, 기본값, 정규화.

// 글로벌+로컬에서 update 필드를 부분 지정하면 지정한 필드만 덮어쓴다.
func TestLoadConfigUpdatePartialMerge(t *testing.T) {
	chdirTemp(t)
	writeGlobalConfig(t, `{"update": {"checkIntervalHours": 12, "channel": "release"}}`)
	writeFileT(t, LocalConfigFile, `{"update": {"checkOnStartup": false, "sourceDir": "/opt/src/dev-flow"}}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	u := got.Update
	if u.CheckIntervalHours != 12 {
		t.Errorf("CheckIntervalHours = %d, want 12 (global 보존)", u.CheckIntervalHours)
	}
	if u.Channel != UpdateChannelRelease {
		t.Errorf("Channel = %q, want release (global 보존)", u.Channel)
	}
	if u.CheckOnStartup {
		t.Error("CheckOnStartup = true, want false (local 우선)")
	}
	if u.SourceDir != "/opt/src/dev-flow" {
		t.Errorf("SourceDir = %q, want /opt/src/dev-flow (local)", u.SourceDir)
	}
	if !u.Enabled {
		t.Error("Enabled = false, want true (기본값 보존)")
	}
}

// update 섹션이 없는 기존 설정 파일은 기본값으로 로드된다(호환).
func TestLoadConfigUpdateDefaultsCompatible(t *testing.T) {
	chdirTemp(t)
	writeFileT(t, LocalConfigFile, `{"maxRetries": 3}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	want := DefaultConfig().Update
	if got.Update != want {
		t.Errorf("Update = %+v, want %+v", got.Update, want)
	}
}

// 정규화: 0 이하 interval/timeout은 기본값, 알 수 없는 channel은 commit.
func TestNormalizeUpdateInvalidValues(t *testing.T) {
	got := NormalizeUpdate(UpdateConfig{
		Enabled:            true,
		CheckIntervalHours: -1,
		TimeoutMs:          0,
		Channel:            "snapshot",
		Repo:               "  ",
		Branch:             "",
	})
	if got.CheckIntervalHours != 24 {
		t.Errorf("CheckIntervalHours = %d, want 24", got.CheckIntervalHours)
	}
	if got.TimeoutMs != 5000 {
		t.Errorf("TimeoutMs = %d, want 5000", got.TimeoutMs)
	}
	if got.Channel != UpdateChannelCommit {
		t.Errorf("Channel = %q, want commit", got.Channel)
	}
	if got.Repo == "" || got.Branch == "" {
		t.Errorf("빈 repo/branch가 기본값으로 채워지지 않음: %+v", got)
	}

	// release는 정규화 후에도 유지된다.
	if got := NormalizeUpdate(UpdateConfig{Channel: UpdateChannelRelease}); got.Channel != UpdateChannelRelease {
		t.Errorf("release channel이 commit으로 바뀜: %q", got.Channel)
	}
}
