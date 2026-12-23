package model

import "testing"

func TestStageConfirmCommitString(t *testing.T) {
	if got := StageConfirmCommit.String(); got != "CONFIRM_COMMIT" {
		t.Errorf("StageConfirmCommit.String() = %q, 기대 \"CONFIRM_COMMIT\"", got)
	}
}

func TestStageConfirmCommitPrecedesConfirmPush(t *testing.T) {
	if StageConfirmCommit >= StageConfirmPush {
		t.Errorf("StageConfirmCommit(%d)은 StageConfirmPush(%d)보다 앞서야 한다",
			StageConfirmCommit, StageConfirmPush)
	}
}
