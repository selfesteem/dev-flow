package workflow

import "testing"

func TestAdvanceUsageSetsSticky(t *testing.T) {
	var f AgentFallback
	if next, ok := f.Advance("verifier", FallbackUsage, 3); !ok || next != 1 {
		t.Fatalf("Advance = %d,%v want 1,true", next, ok)
	}
	if f.Sticky["verifier"] != 1 || f.Index("verifier") != 1 {
		t.Errorf("sticky=%d current=%d, want 1,1", f.Sticky["verifier"], f.Index("verifier"))
	}
	if next, ok := f.Advance("verifier", FallbackUsage, 3); !ok || next != 2 {
		t.Fatalf("2차 Advance = %d,%v want 2,true", next, ok)
	}
	if next, ok := f.Advance("verifier", FallbackUsage, 3); ok || next != 0 {
		t.Errorf("소진 후 Advance = %d,%v want 0,false", next, ok)
	}
	if f.Sticky["verifier"] != 2 || f.Index("verifier") != 2 {
		t.Errorf("소진 시 상태가 바뀜: sticky=%d current=%d", f.Sticky["verifier"], f.Index("verifier"))
	}
}

func TestAdvanceCapacityKeepsSticky(t *testing.T) {
	var f AgentFallback
	if _, ok := f.Advance("verifier", FallbackCapacity, 3); !ok {
		t.Fatal("capacity Advance 실패")
	}
	if f.Index("verifier") != 1 || f.Sticky["verifier"] != 0 {
		t.Errorf("current=%d sticky=%d, want 1,0", f.Index("verifier"), f.Sticky["verifier"])
	}
	f.BeginStage("verifier")
	if f.Index("verifier") != 0 {
		t.Errorf("BeginStage 후 current=%d, want 0", f.Index("verifier"))
	}
}

func TestCapacityThenUsageStickies(t *testing.T) {
	var f AgentFallback
	f.Advance("verifier", FallbackCapacity, 3)
	f.Advance("verifier", FallbackUsage, 3)
	if f.Sticky["verifier"] != 2 {
		t.Errorf("sticky=%d, want 2", f.Sticky["verifier"])
	}
}

func TestResetRoleOnlyThatRole(t *testing.T) {
	var f AgentFallback
	f.Advance("verifier", FallbackUsage, 3)
	f.Advance("builder", FallbackUsage, 2)
	f.ResetRole("verifier")
	if f.Index("verifier") != 0 || f.Sticky["verifier"] != 0 {
		t.Error("verifier 초기화 안 됨")
	}
	if f.Sticky["builder"] != 1 {
		t.Error("다른 역할 sticky가 지워짐")
	}
	f.Reset()
	if f.Index("builder") != 0 || f.Snapshot() != nil {
		t.Error("Reset 후 상태 남음")
	}
}

func TestSnapshotOmitsZero(t *testing.T) {
	var f AgentFallback
	if f.Snapshot() != nil {
		t.Error("초기 Snapshot != nil")
	}
	f.Advance("verifier", FallbackCapacity, 3) // sticky 불변
	if f.Snapshot() != nil {
		t.Error("capacity 전환은 저장 대상이 아님")
	}
	f.Advance("verifier", FallbackUsage, 3)
	if s := f.Snapshot(); len(s) != 1 || s["verifier"] != 2 {
		t.Errorf("Snapshot = %v, want verifier:2", s)
	}
}

func TestRestoreClamps(t *testing.T) {
	f := RestoreAgentFallback(map[string]int{"verifier": 5}, map[string]int{"verifier": 3})
	if f.Index("verifier") != 0 || f.Snapshot() != nil {
		t.Errorf("범위 밖 인덱스가 복구됨: %d", f.Index("verifier"))
	}
	f = RestoreAgentFallback(map[string]int{"verifier": 2}, map[string]int{"verifier": 3})
	if f.Index("verifier") != 2 || f.Sticky["verifier"] != 2 {
		t.Errorf("복구 = current %d sticky %d, want 2,2", f.Index("verifier"), f.Sticky["verifier"])
	}
	f = RestoreAgentFallback(map[string]int{"gone": 1}, map[string]int{})
	if f.Snapshot() != nil {
		t.Error("설정에 없는 역할이 복구됨")
	}
}
