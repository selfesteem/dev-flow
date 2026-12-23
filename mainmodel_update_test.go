package main

import (
	"os"
	"strings"
	"testing"

	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/model"
	"github.com/selfesteem/dev-flow/internal/update"
)

// T4 — 시작 시 백그라운드 버전 확인 결과(UpdateAvailableMsg) 처리.

// 새 버전이 있으면 Idle에서 로그 한 줄 + 제목 배지가 표시된다.
func TestUpdateAvailableMsgIdleShowsLogAndBadge(t *testing.T) {
	m := setupPipelineTest(t)
	m.setIdleTitle()
	before := m.layout.LogPanel.Title()

	out, _ := m.Update(model.UpdateAvailableMsg{
		Current: "aaaaaaaaaa", Latest: "bbbbbbbbbb",
		Status: update.StatusBehind, Source: update.SourceGit, UpdateAvailable: true,
	})
	m2 := out.(MainModel)

	logs := m2.layout.LogPanel.Content()
	found := false
	for _, l := range logs {
		if strings.Contains(l, "새 버전이 있습니다") && strings.Contains(l, "aaaaaaa → bbbbbbb") && strings.Contains(l, "dev-flow update") {
			found = true
		}
	}
	if !found {
		t.Errorf("업데이트 로그 없음: %v", logs)
	}
	title := m2.layout.LogPanel.Title()
	if !strings.Contains(title, "⬆ 업데이트 있음") {
		t.Errorf("제목 배지 없음: %q (before=%q)", title, before)
	}
	if !m2.updateAvailable {
		t.Error("updateAvailable 플래그 미설정")
	}
}

// 실행 중인 단계에서는 로그만 남기고 제목/흐름을 바꾸지 않는다.
func TestUpdateAvailableMsgRunningStageLogOnly(t *testing.T) {
	m := setupPipelineTest(t)
	m.state.Stage = model.StageBuilder
	m.state.SpinnerActive = true

	out, _ := m.Update(model.UpdateAvailableMsg{
		Current: "aaaaaaaaaa", Latest: "bbbbbbbbbb",
		Status: update.StatusBehind, Source: update.SourceGit, UpdateAvailable: true,
	})
	m2 := out.(MainModel)

	if m2.state.Stage != model.StageBuilder || m2.updateAvailable {
		t.Errorf("단계/플래그가 바뀜: stage=%v updateAvailable=%v", m2.state.Stage, m2.updateAvailable)
	}
	logs := m2.layout.LogPanel.Content()
	found := false
	for _, l := range logs {
		if strings.Contains(l, "새 버전이 있습니다") {
			found = true
		}
	}
	if !found {
		t.Errorf("로그 한 줄 없음: %v", logs)
	}
}

// 업데이트가 없으면 화면 표시 없이 이벤트만 기록된다.
func TestUpdateAvailableMsgNoUpdateSilent(t *testing.T) {
	m := setupPipelineTest(t)

	out, _ := m.Update(model.UpdateAvailableMsg{
		Current: "aaaaaaaaaa", Latest: "aaaaaaaaaa",
		Status: update.StatusLatest, Source: update.SourceGit,
	})
	m2 := out.(MainModel)

	if m2.updateAvailable {
		t.Error("updateAvailable이 설정됨")
	}
	for _, l := range m2.layout.LogPanel.Content() {
		if strings.Contains(l, "새 버전") {
			t.Errorf("업데이트 없는데 표시됨: %q", l)
		}
	}
}

// update_check 이벤트가 events.jsonl에 기록된다.
func TestUpdateAvailableMsgEmitsEvent(t *testing.T) {
	m := setupPipelineTest(t)

	out, _ := m.Update(model.UpdateAvailableMsg{
		Current: "aaaaaaaaaa", Latest: "bbbbbbbbbb",
		Status: update.StatusBehind, Source: update.SourceGit, UpdateAvailable: true,
	})
	m2 := out.(MainModel)
	_ = m2

	data, err := os.ReadFile(".dev-flow/logs/events.jsonl")
	if err != nil {
		t.Fatalf("events.jsonl 읽기: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, events.EventUpdateCheck) {
		t.Errorf("update_check 이벤트 없음: %s", text)
	}
	for _, want := range []string{`"current":"aaaaaaaaaa"`, `"latest":"bbbbbbbbbb"`, `"available":"true"`, `"source":"git"`} {
		if !strings.Contains(text, want) {
			t.Errorf("페이로드 %s 없음: %s", want, text)
		}
	}
}
