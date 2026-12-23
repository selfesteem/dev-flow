package model

import (
	"fmt"
	"time"

	"github.com/selfesteem/dev-flow/internal/i18n"
)

// HeartbeatInterval is how long an agent may show nothing before one status
// line is added to the log panel. Long thinking, long commands and CLIs that
// print only at the end would otherwise look like a frozen screen.
const HeartbeatInterval = 30 * time.Second

// Progress는 실행 중 에이전트 단계의 경과·무출력 시간을 추적한다.
// 시각은 호출자가 주입한다(순수 계산 — 테스트 용이).
type Progress struct {
	StartedAt       time.Time
	LastOutputAt    time.Time // 마지막 에이전트 출력 시각(없으면 zero)
	LastActivityAt  time.Time // last event without a visible line (zero if none); stall detection only
	LastHeartbeatAt time.Time // 마지막 heartbeat 기록 시각(없으면 zero)
	StallNotified   bool      // 무응답을 한 번 알렸는가(출력이 오면 해제, P2-2)
}

// Start는 새 단계 실행의 추적을 시작한다(이전 기록 초기화).
func (p *Progress) Start(now time.Time) {
	*p = Progress{StartedAt: now}
}

// Stop은 추적을 종료한다.
func (p *Progress) Stop() {
	*p = Progress{}
}

// Active는 추적 중인지 반환한다.
func (p Progress) Active() bool {
	return !p.StartedAt.IsZero()
}

// MarkOutput은 에이전트 출력 수신을 기록한다. 무응답 알림도 해제한다(P2-2).
func (p *Progress) MarkOutput(now time.Time) {
	if p.Active() {
		p.LastOutputAt = now
		p.StallNotified = false
	}
}

// MarkActivity records that the agent is responding without a visible line. The
// heartbeat ignores it: the user still has nothing new to read.
func (p *Progress) MarkActivity(now time.Time) {
	if p.Active() {
		p.LastActivityAt = now
		p.StallNotified = false
	}
}

// ResetStall은 사용자가 [계속 대기]를 선택했을 때 무응답 기준 시각을 지금으로
// 옮긴다. StartedAt은 건드리지 않으므로 단계 제한시간(Exceeded)은 그대로 적용된다.
func (p *Progress) ResetStall(now time.Time) {
	if p.Active() {
		p.LastOutputAt = now
		p.StallNotified = false
	}
}

// StallDue는 마지막 출력(없으면 시작) 이후 threshold 이상 조용했고 아직 알리지
// 않았을 때 한 번만 true를 반환한다(HeartbeatDue와 같은 방식으로 플래그 갱신).
// threshold<=0이면 기능 꺼짐.
func (p *Progress) StallDue(now time.Time, threshold time.Duration) bool {
	if !p.Active() || threshold <= 0 || p.StallNotified {
		return false
	}
	ref := p.StartedAt
	if p.LastOutputAt.After(ref) {
		ref = p.LastOutputAt
	}
	if p.LastActivityAt.After(ref) {
		ref = p.LastActivityAt
	}
	if now.Sub(ref) < threshold {
		return false
	}
	p.StallNotified = true
	return true
}

// Exceeded는 단계 시작 후 limit 이상 경과했는지 반환한다(limit<=0이면 무제한).
func (p Progress) Exceeded(now time.Time, limit time.Duration) bool {
	return p.Active() && limit > 0 && now.Sub(p.StartedAt) >= limit
}

// HeartbeatDue는 마지막 출력·heartbeat·시작 시각 중 가장 늦은 시점부터
// interval 이상 조용했으면 true를 반환하고 heartbeat 시각을 갱신한다.
func (p *Progress) HeartbeatDue(now time.Time, interval time.Duration) bool {
	if !p.Active() {
		return false
	}
	ref := p.StartedAt
	if p.LastOutputAt.After(ref) {
		ref = p.LastOutputAt
	}
	if p.LastHeartbeatAt.After(ref) {
		ref = p.LastHeartbeatAt
	}
	if now.Sub(ref) < interval {
		return false
	}
	p.LastHeartbeatAt = now
	return true
}

// Status는 "경과 3m12s · 마지막 출력 2m05s 전" 형식의 상태 문구를 반환한다
// (비활성이면 빈 문자열).
func (p Progress) Status(now time.Time) string {
	if !p.Active() {
		return ""
	}
	s := i18n.T("progress.statusElapsed", FormatElapsed(now.Sub(p.StartedAt)))
	if p.LastOutputAt.IsZero() {
		return i18n.T("progress.statusNoOutput", s)
	}
	return i18n.T("progress.statusLastOutput", s, FormatElapsed(now.Sub(p.LastOutputAt)))
}

// FormatElapsed는 초 단위로 절삭한 경과 시간을 45s / 3m12s / 1h02m03s 형식으로 만든다.
func FormatElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	total := int(d / time.Second)
	h, m, s := total/3600, (total%3600)/60, total%60
	switch {
	case h > 0:
		return fmt.Sprintf("%dh%02dm%02ds", h, m, s)
	case m > 0:
		return fmt.Sprintf("%dm%02ds", m, s)
	default:
		return fmt.Sprintf("%ds", s)
	}
}
