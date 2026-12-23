package main

import (
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/layout"
	"github.com/selfesteem/dev-flow/internal/model"
)

// [기획수정] 후 새 요구사항 제출 시 이전 TEMP 기획서(와 .raw.txt)를 정리한다.

func seedHITLWithPlan(t *testing.T, name string) MainModel {
	t.Helper()
	m := setupPipelineTest(t)
	if err := os.MkdirAll(config.PlansDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(config.PlansDir, name)
	writeFile(t, path, `{"title":"old"}`)
	m.state.Stage, m.wf.Stage = model.StageHITL, model.StageHITL
	m.state.Requirement, m.wf.Requirement = "이전 요구", "이전 요구"
	m.state.Filename, m.wf.Filename = path, path
	m.layout.InputPanel.ShowHITLButtons()
	return m
}

func modifyAndResubmit(t *testing.T, m MainModel, req string) MainModel {
	t.Helper()
	m.handleButtonAction(layout.ButtonModify)
	m.layout.InputPanel.SetValue(req)
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return out.(MainModel)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestReviseRemovesPreviousTempPlan(t *testing.T) {
	m := seedHITLWithPlan(t, "AI_PLAN_20261111_abc1234_TEMP.json")
	old := m.state.Filename
	writeFile(t, old+".raw.txt", "broken")

	m.handleButtonAction(layout.ButtonModify)
	if !exists(old) {
		t.Fatal("[기획수정] 직후에는 이전 기획서를 지우면 안 됨(재제출 전 세션 복구 대비)")
	}

	m.layout.InputPanel.SetValue("수정된 요구")
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m2 := out.(MainModel)

	if m2.state.Filename == old {
		t.Fatalf("새 요구사항인데 같은 파일명: %s", old)
	}
	if exists(old) || exists(old+".raw.txt") {
		t.Errorf("이전 TEMP 기획서/원문이 남아 있음: plan=%v raw=%v", exists(old), exists(old+".raw.txt"))
	}
}

func TestReviseKeepsNonTempPlan(t *testing.T) {
	// 안전장치: TEMP 형식이 아닌(완료된) 기획서는 절대 지우지 않는다.
	m := seedHITLWithPlan(t, "AI_PLAN_20261111_finished.json")
	old := m.state.Filename
	m2 := modifyAndResubmit(t, m, "수정된 요구")
	if !exists(old) {
		t.Error("TEMP가 아닌 기획서가 삭제됨")
	}
	_ = m2
}

func TestReviseSameRequirementKeepsFile(t *testing.T) {
	// 같은 요구사항 재제출 → 같은 TEMP 경로를 Architect가 다시 쓴다. 미리 지울 필요 없음.
	m := setupPipelineTest(t)
	os.MkdirAll(config.PlansDir, 0o755)
	m.layout.InputPanel.SetValue("같은 요구")
	out, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(MainModel)
	path := m.state.Filename
	writeFile(t, path, `{"title":"x"}`)
	m.state.Stage, m.wf.Stage = model.StageHITL, model.StageHITL
	m.layout.InputPanel.ShowHITLButtons()

	m2 := modifyAndResubmit(t, m, "같은 요구")
	if m2.state.Filename != path || !exists(path) {
		t.Errorf("같은 요구사항 재제출 시 파일 처리 이상: filename=%s exists=%v", m2.state.Filename, exists(path))
	}
}
