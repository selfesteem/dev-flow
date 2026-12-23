package config

import (
	"strings"
	"testing"
)

// T1 — retention 섹션: 기본값, 부분 지정 병합, 정규화, 환경변수 스위치.

// 설정에 retention이 없으면 기본값으로 로드된다.
func TestRetentionDefaults(t *testing.T) {
	r := DefaultConfig().Retention
	want := RetentionConfig{
		Enabled:       true,
		OnStartup:     true,
		Executions:    ExecutionsRetentionConfig{MaxAgeDays: 30, MaxCount: 200, MaxTotalMB: 200, KeepRecent: 20},
		TempPlans:     TempPlansRetentionConfig{MaxAgeDays: 14},
		ErrorLogMaxMB: 5,
	}
	if r != want {
		t.Fatalf("Retention = %+v, want %+v", r, want)
	}
}

// retention 섹션이 없는 기존 설정 파일은 기본값으로 로드된다(호환).
func TestLoadConfigRetentionDefaultsCompatible(t *testing.T) {
	chdirTemp(t)
	writeFileT(t, LocalConfigFile, `{"maxRetries": 3}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if got.Retention != DefaultConfig().Retention {
		t.Errorf("Retention = %+v, want 기본값 %+v", got.Retention, DefaultConfig().Retention)
	}
}

// 글로벌+로컬에서 retention 필드를 부분 지정하면 지정한 필드만 덮어쓴다
// (timeouts·update와 같은 필드 단위 병합).
func TestLoadConfigRetentionPartialMerge(t *testing.T) {
	chdirTemp(t)
	writeGlobalConfig(t, `{"retention": {"executions": {"maxCount": 50, "keepRecent": 7}, "errorLogMaxMB": 2}}`)
	writeFileT(t, LocalConfigFile, `{"retention": {"executions": {"maxAgeDays": 7}, "tempPlans": {"maxAgeDays": 3}, "enabled": false}}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	r := got.Retention
	if r.Executions.MaxAgeDays != 7 {
		t.Errorf("MaxAgeDays = %d, want 7 (local 우선)", r.Executions.MaxAgeDays)
	}
	if r.Executions.MaxCount != 50 {
		t.Errorf("MaxCount = %d, want 50 (global 보존)", r.Executions.MaxCount)
	}
	if r.Executions.KeepRecent != 7 {
		t.Errorf("KeepRecent = %d, want 7 (global 보존)", r.Executions.KeepRecent)
	}
	if r.Executions.MaxTotalMB != 200 {
		t.Errorf("MaxTotalMB = %d, want 200 (기본값 보존)", r.Executions.MaxTotalMB)
	}
	if r.TempPlans.MaxAgeDays != 3 {
		t.Errorf("TempPlans.MaxAgeDays = %d, want 3 (local 우선)", r.TempPlans.MaxAgeDays)
	}
	if r.ErrorLogMaxMB != 2 {
		t.Errorf("ErrorLogMaxMB = %d, want 2 (global 보존)", r.ErrorLogMaxMB)
	}
	if r.Enabled {
		t.Error("Enabled = true, want false (local 우선)")
	}
	if !r.OnStartup {
		t.Error("OnStartup = false, want true (기본값 보존)")
	}
}

// 로컬 레이어가 executions.maxAgeDays만 명시하면 나머지 필드는 상위 레이어 값을 유지한다.
func TestLoadConfigRetentionExecutionsSingleField(t *testing.T) {
	chdirTemp(t)
	writeFileT(t, LocalConfigFile, `{"retention": {"executions": {"maxAgeDays": 90}}}`)

	got, err := LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	e := got.Retention.Executions
	if e.MaxAgeDays != 90 {
		t.Errorf("MaxAgeDays = %d, want 90 (local)", e.MaxAgeDays)
	}
	if e.MaxCount != 200 || e.MaxTotalMB != 200 || e.KeepRecent != 20 {
		t.Errorf("나머지 필드가 유지되지 않음: %+v", e)
	}
}

// 정규화: 음수는 0(기준 끔)으로, KeepRecent 0 이하는 1로. 경고가 남는다.
func TestNormalizeRetentionInvalidValues(t *testing.T) {
	got, warns := NormalizeRetention(RetentionConfig{
		Enabled:       true,
		OnStartup:     true,
		Executions:    ExecutionsRetentionConfig{MaxAgeDays: -5, MaxCount: -1, MaxTotalMB: -2, KeepRecent: 0},
		TempPlans:     TempPlansRetentionConfig{MaxAgeDays: -3},
		ErrorLogMaxMB: -4,
	})
	e := got.Executions
	if e.MaxAgeDays != 0 || e.MaxCount != 0 || e.MaxTotalMB != 0 {
		t.Errorf("음수가 0으로 정규화되지 않음: %+v", e)
	}
	if e.KeepRecent != 1 {
		t.Errorf("KeepRecent = %d, want 1 (최소 보존)", e.KeepRecent)
	}
	if got.TempPlans.MaxAgeDays != 0 {
		t.Errorf("TempPlans.MaxAgeDays = %d, want 0", got.TempPlans.MaxAgeDays)
	}
	if got.ErrorLogMaxMB != 0 {
		t.Errorf("ErrorLogMaxMB = %d, want 0", got.ErrorLogMaxMB)
	}
	for _, want := range []string{"maxAgeDays", "maxCount", "maxTotalMB", "keepRecent"} {
		found := false
		for _, w := range warns {
			if strings.Contains(w, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("경고에 %s 언급 없음: %v", want, warns)
		}
	}

	// 정상값은 그대로다(0은 '기준 끔'이지 경고가 아니다).
	got2, warns2 := NormalizeRetention(RetentionConfig{
		Executions: ExecutionsRetentionConfig{MaxAgeDays: 0, MaxCount: 0, MaxTotalMB: 0, KeepRecent: 5},
	})
	if got2.Executions.KeepRecent != 5 || len(warns2) != 0 {
		t.Errorf("정상값이 변경됨: %+v %v", got2.Executions, warns2)
	}
}

// DEV_FLOW_NO_CLEANUP=1이면 시작 시 자동 정리가 꺼진다.
func TestNormalizeRetentionNoCleanupEnv(t *testing.T) {
	t.Setenv("DEV_FLOW_NO_CLEANUP", "1")
	got, _ := NormalizeRetention(RetentionConfig{Enabled: true, OnStartup: true})
	if got.OnStartup {
		t.Error("OnStartup = true, want false (DEV_FLOW_NO_CLEANUP=1)")
	}
	if !got.Enabled {
		t.Error("Enabled는 유지되어야 한다(수동 clean은 가능)")
	}

	t.Setenv("DEV_FLOW_NO_CLEANUP", "")
	got, _ = NormalizeRetention(RetentionConfig{Enabled: true, OnStartup: true})
	if !got.OnStartup {
		t.Error("OnStartup = false, want true (환경변수 미설정)")
	}
}

// 위자드 저장(cfg 전체 직렬화)·재로드해도 retention 수치가 유지된다.
func TestRetentionRoundTrip(t *testing.T) {
	chdirTemp(t)
	cfg := DefaultConfig()
	cfg.Retention.Executions.MaxAgeDays = 7
	cfg.Retention.TempPlans.MaxAgeDays = 3
	if err := WriteLocalConfig(cfg); err != nil {
		t.Fatalf("WriteLocalConfig: %v", err)
	}
	got, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got.Retention.Executions.MaxAgeDays != 7 || got.Retention.TempPlans.MaxAgeDays != 3 ||
		got.Retention.Executions.KeepRecent != 20 || !got.Retention.Enabled {
		t.Fatalf("round trip 유지 실패: %+v", got.Retention)
	}
}
