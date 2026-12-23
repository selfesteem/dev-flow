package main

import (
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/git"
	"github.com/selfesteem/dev-flow/internal/model"
)

// 커밋 검토: 런타임 산출물은 변경 목록에 다시 찍지 않고 요약 한 줄로만 표시한다.
func TestReviewChangeLinesExcludesRuntime(t *testing.T) {
	got := reviewChangeLines([]git.FileChange{
		{Status: "??", Path: "hello.txt"},
		{Status: "??", Path: ".dev-flow/state.json"},
		{Status: " M", Path: "main.go"},
	}, []string{".dev-flow/state.json"})
	want := []string{"?? hello.txt", " M main.go"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("reviewChangeLines = %q, want %q", got, want)
	}
}

func TestRuntimeSummaryLine(t *testing.T) {
	if s := runtimeSummaryLine(nil); s != "" {
		t.Errorf("빈 목록 요약 = %q, want 빈 문자열", s)
	}
	one := runtimeSummaryLine([]string{".dev-flow/state.json"})
	if one != "⏭️ dev-flow 런타임 파일 1개 — 커밋에서 자동 제외: .dev-flow/state.json" {
		t.Errorf("1개 요약 = %q", one)
	}
	many := runtimeSummaryLine([]string{"a", "b", "c", "d", "e"})
	if !strings.Contains(many, "5개") || !strings.HasSuffix(many, ": a, b, c 외 2개") {
		t.Errorf("5개 요약 = %q", many)
	}
}

func TestCommitReviewPrintsRuntimeOnce(t *testing.T) {
	m := setupPipelineTest(t)
	runtime := []string{".dev-flow/state.json", ".dev-flow/logs/events.jsonl", ".dev-flow/knowledge.db", ".dev-flow/logs/x.log"}
	out, _ := m.Update(model.CommitReviewMsg{Changes: []string{"?? hello.txt"}, Runtime: runtime})
	m2 := out.(MainModel)
	n := 0
	for _, l := range m2.layout.LogPanel.Content() {
		if strings.Contains(l, "런타임 파일") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("런타임 안내 줄 수 = %d, want 1: %v", n, m2.layout.LogPanel.Content())
	}
}

// 커밋 완료 뒤 Push 확인 단계에서 "커밋 완료" 문구를 중복 출력하지 않는다.
func TestConfirmPushDoesNotRepeatCommitDone(t *testing.T) {
	m := setupPipelineTest(t)
	m.cfg.GitAutoPush = false
	out, cmd := m.Update(model.GitCommitDoneMsg{Success: true})
	m = out.(MainModel)
	if cmd == nil {
		t.Fatal("Push 확인 단계 전환 cmd 없음")
	}
	phase, ok := cmd().(model.PhaseStartMsg)
	if !ok {
		t.Fatalf("cmd 결과 = %#v, want PhaseStartMsg", cmd())
	}
	out, _ = m.Update(phase)
	m = out.(MainModel)
	n := 0
	for _, l := range m.layout.LogPanel.Content() {
		if strings.Contains(l, "커밋 완료") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("'커밋 완료' 줄 수 = %d, want 1: %v", n, m.layout.LogPanel.Content())
	}
	if m.state.Stage != model.StageConfirmPush {
		t.Errorf("stage = %v, want CONFIRM_PUSH", m.state.Stage)
	}
}
