package model

import (
	"strings"
	"testing"
	"time"
)

func TestFormatElapsed(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0s"},
		{-5 * time.Second, "0s"},
		{45*time.Second + 900*time.Millisecond, "45s"},
		{3*time.Minute + 12*time.Second, "3m12s"},
		{time.Hour + 2*time.Minute + 3*time.Second, "1h02m03s"},
	}
	for _, c := range cases {
		if got := FormatElapsed(c.d); got != c.want {
			t.Errorf("FormatElapsed(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

func TestProgressInactiveByDefault(t *testing.T) {
	var p Progress
	if p.Active() {
		t.Fatal("zero Progress는 비활성이어야 함")
	}
	if p.HeartbeatDue(time.Now(), 30*time.Second) {
		t.Fatal("비활성 상태에서는 heartbeat가 발생하면 안 됨")
	}
	if s := p.Status(time.Now()); s != "" {
		t.Fatalf("비활성 Status = %q, want empty", s)
	}
}

func TestProgressStatusNoOutputYet(t *testing.T) {
	t0 := time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)
	var p Progress
	p.Start(t0)
	got := p.Status(t0.Add(3*time.Minute + 12*time.Second))
	if !strings.Contains(got, "경과 3m12s") || !strings.Contains(got, "출력 없음") {
		t.Fatalf("Status = %q", got)
	}
}

func TestProgressStatusSinceLastOutput(t *testing.T) {
	t0 := time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)
	var p Progress
	p.Start(t0)
	p.MarkOutput(t0.Add(time.Minute))
	got := p.Status(t0.Add(3 * time.Minute))
	if !strings.Contains(got, "경과 3m00s") || !strings.Contains(got, "마지막 출력 2m00s 전") {
		t.Fatalf("Status = %q", got)
	}
}

func TestProgressHeartbeatOnlyWhenSilent(t *testing.T) {
	t0 := time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)
	iv := 30 * time.Second
	var p Progress
	p.Start(t0)

	if p.HeartbeatDue(t0.Add(29*time.Second), iv) {
		t.Fatal("간격 전에는 heartbeat 없음")
	}
	if !p.HeartbeatDue(t0.Add(30*time.Second), iv) {
		t.Fatal("무출력 30초 경과 시 heartbeat 발생")
	}
	// 직후에는 다시 발생하지 않음(heartbeat 시점이 기준점이 됨)
	if p.HeartbeatDue(t0.Add(31*time.Second), iv) {
		t.Fatal("heartbeat 직후 중복 발생 금지")
	}
	if !p.HeartbeatDue(t0.Add(60*time.Second), iv) {
		t.Fatal("다음 간격에 다시 발생")
	}
	// 출력이 들어오면 기준점이 출력 시각으로 이동
	p.MarkOutput(t0.Add(80 * time.Second))
	if p.HeartbeatDue(t0.Add(100*time.Second), iv) {
		t.Fatal("최근 출력이 있으면 heartbeat 없음")
	}
	if !p.HeartbeatDue(t0.Add(110*time.Second), iv) {
		t.Fatal("출력 후 30초 무출력이면 heartbeat 발생")
	}
}

// P2-2 Stall 감지: threshold 직전 false, 도달 시 1회 true, 출력 후 재알림.
func TestProgressStallDueOnceUntilOutput(t *testing.T) {
	t0 := time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)
	threshold := 10 * time.Second
	var p Progress
	p.Start(t0)

	if p.StallDue(t0.Add(9*time.Second), threshold) {
		t.Fatal("임계값 직전에 Stall 감지됨")
	}
	if !p.StallDue(t0.Add(10*time.Second), threshold) {
		t.Fatal("임계값 도달 시 Stall 감지 실패")
	}
	if p.StallDue(t0.Add(11*time.Second), threshold) || p.StallDue(t0.Add(30*time.Second), threshold) {
		t.Fatal("같은 무응답 구간에서 중복 알림")
	}

	p.MarkOutput(t0.Add(30 * time.Second))
	if p.StallDue(t0.Add(35*time.Second), threshold) {
		t.Fatal("출력 직후에는 Stall 없음")
	}
	if !p.StallDue(t0.Add(40*time.Second), threshold) {
		t.Fatal("출력 후 임계값 경과 시 재알림 실패")
	}
}

// [계속 대기]는 기준 시각만 갱신하고 전체 경과(Exceeded)는 유지한다.
func TestProgressResetStallKeepsElapsed(t *testing.T) {
	t0 := time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)
	var p Progress
	p.Start(t0)
	if !p.StallDue(t0.Add(5*time.Second), 5*time.Second) {
		t.Fatal("첫 Stall 감지 실패")
	}
	p.ResetStall(t0.Add(6 * time.Second))
	if p.StallDue(t0.Add(7*time.Second), 5*time.Second) {
		t.Fatal("계속 대기 직후 재알림")
	}
	if !p.StallDue(t0.Add(11*time.Second), 5*time.Second) {
		t.Fatal("갱신 기준에서 임계값 경과 시 재알림 실패")
	}
	if !p.Exceeded(t0.Add(20*time.Second), 15*time.Second) {
		t.Fatal("Stall 기준 갱신이 단계 제한시간을 초기화하면 안 됨")
	}
}

// Stall/Exceeded는 설정 꺼짐(<=0)과 비활성 상태에서 동작하지 않는다.
func TestProgressStallAndExceededDisabled(t *testing.T) {
	t0 := time.Now()
	var inactive Progress
	if inactive.StallDue(t0.Add(time.Hour), time.Second) || inactive.Exceeded(t0.Add(time.Hour), time.Second) {
		t.Fatal("비활성 상태에서 감지되면 안 됨")
	}
	var p Progress
	p.Start(t0)
	if p.StallDue(t0.Add(time.Hour), 0) {
		t.Fatal("StallSeconds=0인데 감지됨")
	}
	if p.Exceeded(t0.Add(time.Hour), 0) {
		t.Fatal("limit=0인데 제한시간 초과로 감지됨")
	}
	if !p.Exceeded(t0.Add(10*time.Second), 10*time.Second) {
		t.Fatal("경계값(정확히 10초)에서 초과여야 함")
	}
	if p.Exceeded(t0.Add(9*time.Second), 10*time.Second) {
		t.Fatal("경계 직전에 초과로 감지됨")
	}
}

func TestProgressStop(t *testing.T) {
	var p Progress
	p.Start(time.Now())
	p.Stop()
	if p.Active() {
		t.Fatal("Stop 후 비활성이어야 함")
	}
}
