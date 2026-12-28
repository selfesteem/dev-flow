package i18n

// messagesKo is the Korean message catalog and the reference for every key.
// Keys are area.semantic (for example button.approve or help.attach). New
// user-visible strings must be added here and to messages_en.go with the same
// format verbs.
var messagesKo = map[string]string{
	// Input panel (internal/layout/inputpanel.go).
	"input.placeholder": "요구사항을 입력하세요...",
	"input.label":       "💬 시스템 제어 센터",
	"input.hint":        "  Tab=이동  Enter=선택  마우스 클릭 가능",
	"input.newline":     "줄바꿈",

	// Buttons.
	"button.approveRun":   "실행/승인",
	"button.approve":      "승인",
	"button.modify":       "기획수정",
	"button.abort":        "작업중단",
	"button.push":         "Push to remote",
	"button.skip":         "Skip",
	"button.commit":       "커밋 진행",
	"button.commitEdit":   "메시지 수정",
	"button.commitSkip":   "커밋 생략",
	"button.resume":       "이어서 진행",
	"button.discard":      "초기화하고 새로 시작",
	"button.retry":        "다시 시도",
	"button.stop":         "중단",
	"button.takeover":     "%s로 이어서 진행",
	"button.planFinish":   "완료",
	"button.planBuild":    "이어서 구현 (BUILD)",
	"button.workNext":     "다음 단계 진행 (%d/%d)",
	"button.workFinish":   "나중에",
	"button.workComplete": "업무 완료 처리",
	"button.rollback":     "작업 롤백",
	"button.keepChanges":  "변경 유지",
	"button.stallWait":    "계속 대기",
	"button.stallKill":    "강제 종료 후 재시도",

	// Idle title and mode badges (internal/layout/layout.go, mainmodel_knowledge.go).
	"idle.title":              "💬 대기 중...",
	"idle.reviewCount":        "%s · 📚 검토 대기 %d건",
	"idle.updateSuffix":       " · ⬆ 업데이트 있음",
	"idle.badgePlan":          "[PLAN] ",
	"idle.badgeBuild":         "[BUILD] ",
	"idle.badgeOneShotAttach": "[BUILD · 이번 작업만] 📎 첨부: ",
	"idle.badgeAttach":        "📎 첨부: ",
	"log.hintShortcuts":       "alt+h 단축키",
	"layout.initializing":     "초기화 중...",

	// Shortcut help panel.
	"help.panelTitle":        "⌨️ 단축키 (alt+h 닫기)",
	"help.submitAnswer":      "답변 제출",
	"help.quit":              "종료",
	"help.moveSelection":     "선택 이동",
	"help.nextStep":          "다음 단계 진행",
	"help.workPickerEnter":   "선택 업무 진행 (중단 업무는 재개)",
	"help.finishWork":        "업무 종료 (두 번)",
	"help.completeWork":      "업무 완료 처리 (두 번)",
	"help.close":             "닫기",
	"help.attach":            "첨부",
	"help.save":              "저장",
	"help.back":              "뒤로",
	"help.next":              "다음",
	"help.submitRequirement": "요구사항 제출",
	"help.toggleKnowledge":   "지식 끄기/켜기",
	"help.cancelOneShot":     "이번 BUILD 취소",
	"help.toggleMode":        "BUILD/PLAN 전환",
	"help.attachPlan":        "기획서 첨부",
	"help.chooseAgents":      "역할별 CLI 선택",
	"help.saveMessage":       "메시지 저장",
	"help.newline":           "줄바꿈",
	"help.cancelEdit":        "편집 취소",
	"help.moveButtons":       "버튼 이동",
	"help.selectButton":      "버튼 선택",
	"help.keyClick":          "클릭",
	"help.toggleDiff":        "diff 보기/닫기",
	"help.editCommitMessage": "커밋 메시지 편집",
	"help.rollback":          "작업 시작 시점으로 되돌리기",
	"help.keepChanges":       "Builder 변경을 두고 중단",
	"help.workLater":         "업무를 열어 둔 채 대기로 돌아가기",
	"help.workComplete":      "남은 단계를 건너뛰고 업무 완료",
	"help.stallWait":         "프로세스 유지, 무응답 기준 갱신",
	"help.stallKill":         "프로세스 종료 후 같은 단계 재시도",
	"help.takeover":          "이번 작업만 이 에이전트로 이어서 구현",
	"help.knowledgeExclude":  "지식 제외/복귀",
	"help.mouseSelect":       "마우스 선택 모드",
	"help.closePanel":        "안내 닫기",

	// Phase 2 Builder stage titles and labels (mainmodel.go).
	// 첫 구현 문구는 기존 하드코딩과 바이트 단위로 같아야 한다(렌더링 결과 불변).
	"builder.title":         "🛠️ Phase 2: Builder (%s)",
	"builder.startLog":      "🛠️ Phase 2: 코드 구현 시작...",
	"builder.progressLabel": "%s Phase 2: 코드 구현 중...%s",
	"builder.stopLabel":     "🛠️ Phase 2: 코드 구현",

	// 재시도 재진입(검증 실패 등으로 Builder로 되돌아온 실행) 문구.
	"builder.retryTitle":          "🔁 Phase 2: Builder 재시도 %d/%d — %s (%s)",
	"builder.retryTitleExtra":     "🔁 Phase 2: Builder 추가 재시도 %d — %s (%s)",
	"builder.retryStartLog":       "🔁 Phase 2: %s 재구현 시작 (재시도 %d/%d)...",
	"builder.retryStartLogExtra":  "🔁 Phase 2: %s 재구현 시작 (추가 재시도 %d)...",
	"builder.retryProgressLabel":  "%s Phase 2: %s 중 (재시도 %d/%d)...%s",
	"builder.retryProgressExtra":  "%s Phase 2: %s 중 (추가 재시도 %d)...%s",
	"builder.retryStopLabel":      "🔁 Phase 2: %s (재시도 %d/%d)",
	"builder.retryStopLabelExtra": "🔁 Phase 2: %s (추가 재시도 %d)",

	// 재시도 이유 라벨 — 마지막 AttemptHistory 항목의 Kind(알 수 없으면 일반 재시도).
	"builder.reasonVerify":    "검증 실패 수정",
	"builder.reasonPreVerify": "로컬 검증 실패 수정",
	"builder.reasonCrash":     "실행 오류 후 재시도",
	"builder.reasonTimeout":   "시간 초과 후 재시도",
	"builder.reasonUnknown":   "재시도",

	// Slash commands (mainmodel_command.go).
	"cmd.exitDesc":    "종료 (/quit)",
	"cmd.planDesc":    "PLAN 모드로",
	"cmd.buildDesc":   "BUILD 모드로",
	"cmd.attachDesc":  "기획서 첨부 (BUILD)",
	"cmd.nextDesc":    "업무 다음 단계 진행",
	"cmd.worksDesc":   "업무 목록 열기(완료 처리)",
	"cmd.kbDesc":      "지식 끄기/켜기",
	"cmd.versionDesc": "버전·업데이트 확인",
	"cmd.updateDesc":  "업데이트 안내",
	"cmd.agentsDesc":  "역할별 CLI 선택",
	"cmd.helpDesc":    "단축키 안내",

	"cmd.alreadyPlan":         "ℹ️ 이미 PLAN 모드입니다.",
	"cmd.alreadyOneShotBuild": "ℹ️ 이미 BUILD(이번 작업만) 대기 중입니다.",
	"cmd.alreadyBuild":        "ℹ️ 이미 BUILD 모드입니다.",
	"cmd.attachBuildOnly":     "ℹ️ 기획서 첨부는 BUILD 모드에서만 됩니다 (/build).",
	"cmd.versionSource":       "   소스: %s",
	"cmd.versionLastCheck":    "   마지막 확인: %s — %s → %s (%s)",
	"cmd.versionNoCheck":      "   마지막 확인 결과 없음 — 종료 후 'dev-flow version --check'로 즉시 확인하세요.",
	"cmd.updateAvailable":     "⬆️ 새 버전: %s → %s (%s 뒤)",
	"cmd.updateNone":          "ℹ️ 확인된 업데이트가 없습니다 — 종료 후 'dev-flow version --check'로 다시 확인하세요.",
	"cmd.updateNoDirect":      "   TUI 안에서는 직접 업데이트하지 않습니다(실행 중 바이너리 교체·세션 충돌 방지).",
	"cmd.updateRunCLI":        "   종료 후 'dev-flow update'를 실행하세요.",

	// Durations used by the /version and /update responses.
	"duration.hours":   "%.0f시간",
	"duration.minutes": "%.0f분",
	"duration.justNow": "방금",

	// Continuing a stopped task at its stage (mainmodel_resume.go).
	"resume.stageApproval":   "승인",
	"resume.stagePreVerify":  "로컬 사전 검증",
	"resume.stageCommit":     "커밋 검토",
	"resume.preservedAt":     "📌 승인된 기획서를 보존했습니다 — 다시 켜거나 /works에서 고르면 %s 단계부터 이어서 진행합니다",
	"resume.banner":          "📌 중단된 업무: %s (%s 단계에서 멈춤) — /works로 이어서 진행",
	"resume.offer":           "⏸ 멈춘 작업이 있습니다: %s — [이어서 진행]을 고르면 기획 없이 %s 단계부터 시작합니다.",
	"resume.offerLater":      "💬 다음 요구사항을 입력하세요. 멈춘 작업은 /works에서 이어서 진행할 수 있습니다.",
	"resume.continueAt":      "🔁 중단된 업무 재개 — %s 단계부터",
	"resume.rollbackHint":    "   [이어서 진행]은 바뀐 파일을 그대로 두고 %s 단계부터 시작합니다.",
	"resume.quitHint":        "   [변경 유지]를 고르면 종료하고, 다음에 켤 때 %s 단계부터 이어서 진행할 수 있습니다.",
	"resume.planMissing":     "⚠️ 승인된 기획서 파일(%s)이 없어 이어서 진행할 수 없습니다. 파일을 되돌린 뒤 다시 고르거나, 초기화하고 새로 시작하세요.",
	"resume.alreadyVerified": "✅ 검증을 통과한 작업입니다 — 커밋 검토부터 이어갑니다.",
	"resume.saveFail":        "⚠️ 멈춘 단계를 저장하지 못했습니다: %v",

	// Interrupted TEMP work resume guidance (mainmodel.go abort paths).
	"work.resumablePreserved": "📌 승인된 기획서를 보존했습니다 — /works에서 골라 이어서 진행할 수 있습니다",

	// Interrupted TEMP work resume UX (mainmodel_work.go — banner·picker·HITL 재진입).
	"work.bannerInterrupted":     "📌 중단된 업무: %s (1단계 승인됨) — /works로 이어서 진행",
	"work.bannerInterruptedMore": " (외 %d건)",
	"work.resumeLog":             "🔁 중단된 업무 재개 — 보존된 기획서로 승인 단계부터",
	"work.completeNotStages":     "ℹ️ 중단된 업무는 완료 처리할 단계가 없습니다",

	// Commit review skip when there is nothing to commit (mainmodel.go).
	"opencodeWatch.detected": "⚠️ opencode 세션 실패 감지 (%s): %s — 프로세스를 종료합니다",
	"commit.nothingToCommit": "ℹ️ 커밋할 변경이 없어 커밋 검토를 건너뜁니다 (이미 커밋되었거나 런타임 산출물·민감 파일만 변경됨)",
	"commit.pushWaiting":     "📤 push 대기 커밋 %d개",

	// Stage 2: session recovery preview and resume lines (mainmodel.go).
	// The ko values are byte-identical to the literals they replace.
	"log.sessionPrevFound":        "📂 [이전 세션 발견]",
	"log.sessionPrevRequirement":  "   요구사항: %s",
	"log.sessionPrevStage":        "   단계: %s / 재시도: %d회",
	"log.sessionPrevAlive":        "⚠️ 이전 실행이 아직 살아 있을 수 있습니다 (PID %d). 종료 확인 후 재개하세요.",
	"log.sessionPrevUsageLimit":   "⏸ 이전 실행이 사용량 한도 초과로 중단되었습니다 (%s 단계). [다시 시도]로 해당 단계부터 이어서 진행합니다.",
	"log.sessionPrevCrashed":      "⏸ 이전 실행이 비정상 종료로 중단되었습니다 (%s 단계). [다시 시도]로 해당 단계부터 이어서 진행합니다.",
	"log.sessionPrevRollbackWait": "⏸ 이전 작업이 중단되어 롤백 선택을 기다리고 있습니다. [작업 롤백]으로 시작 시점을 되돌릴 수 있습니다.",
	"log.sessionPrevNoCheckpoint": "⚠️ 체크포인트 기록이 없어 롤백할 수 없습니다 — [변경 유지]로 진행하세요.",
	"log.sessionPrevRetryWait":    "⏸ 이전 실행이 재시도 선택을 기다리고 있습니다.",
	"log.sessionResuming":         "▶️ 이전 세션을 재개합니다 (새 실행).",
	"log.sessionUnknownStage":     "⚠️ 기록된 단계(%s)를 알 수 없어 Idle로 복귀합니다.",
	"log.sessionDiscarded":        "🧹 이전 세션을 초기화했습니다. 새 요구사항을 입력하세요.",
	"log.resumeUsageLimit":        "🔁 사용량 한도 초과로 멈췄던 %s 단계를 다시 실행합니다.",
	"log.resumeCrashed":           "🔁 비정상 종료로 멈췄던 %s 단계를 다시 실행합니다.",
	"log.resumeRetryExtended":     "🔁 재시도를 선택했습니다 (시도 예산 → %d회). %s 단계를 다시 실행합니다.",
	"log.resumeUnknownPending":    "⚠️ 대기 단계(%s)를 알 수 없어 선택을 해제합니다.",

	// Stage 2: config wizard prompts and config save results (mainmodel.go).
	// The prompts are display-only; answer parsing stays in workflow.ParseWizardAnswer.
	"log.wizardQMaxRetries":        "⚙️ [위자드 1/4] 검증 실패 시 최대 재시도 횟수를 입력하세요.\n기본값: 3 (빈 입력 = 기본값 사용)",
	"log.wizardQGitAutoCommit":     "⚙️ [위자드 2/4] 완료 후 자동으로 git commit하시겠습니까?\n(y=예 / n=아니오 / 기본값: y)",
	"log.wizardQGitAutoPush":       "⚙️ [위자드 3/4] 완료 후 자동으로 git push하시겠습니까?\n(y=예 / n=아니오 / 기본값: n)",
	"log.wizardQIncludeGitContext": "⚙️ [위자드 4/4] git 컨텍스트를 기획 프롬프트에 포함하시겠습니까?\n(y=예 / n=아니오 / 기본값: n)",
	"log.wizardSummary":            "✅ 설정 요약:\n  maxRetries: %s\n  gitAutoCommit: %s\n  gitAutoPush: %s\n  includeGitContext: %s\n\nEnter 키로 저장, Ctrl+C로 취소",
	"input.wizardConfirmHint":      "Enter=확인",
	"input.wizardSaveHint":         "Enter=저장 / Ctrl+C=취소",
	"log.configCastFail":           "❌ Config 타입 변환 실패",
	"log.configSaveFail":           "❌ Config 저장 실패: %v",
	"log.configSaved":              "✅ Config 저장 완료!",
	"log.configSetupDone":          "🎉 dev-flow가 설정되었습니다. 요구사항을 입력하세요.",

	// Stage 2: phase start/done log lines (mainmodel.go).
	"log.architectStart":        "🧠 Phase 1: 기획서 생성 시작...",
	"log.verifierStart":         "🔍 Phase 3: 구현 검증 시작...",
	"log.verifierRetryBugfix":   "⚠️ 검증 실패! 버그 수정 루프 가동 [%d/%d]",
	"log.verifierRetryFeedback": "⚠️ 검증 실패! 피드백 루프 가동 [%d/%d]",
	"log.verifierRetryFix":      "⚠️ 검증 실패! 수정 루프 가동 [%d/%d]",
	"log.verifierDone":          "✅ Phase 3 검증 완료!",
	"log.pipelineDoneNoGit":     "🎉 파이프라인 완료 (gitAutoCommit=false — Git 작업 생략). 기획서: %s",
	"log.identicalFailures":     "🔁 동일한 실패가 %d회 반복되었습니다 — 조기 중단을 검토하세요.",

	// Stage 2: plan HITL preview and PLAN-mode titles (mainmodel.go).
	"plan.logTitlePlanner":  "📝 PLAN: 기획서 작성 (%s)",
	"plan.startLogPlanner":  "📝 PLAN: 기획서 작성 시작...",
	"plan.schemaFailedHITL": "⚠️ 기획서가 스키마 검증을 통과하지 못했습니다. [기획수정]으로 재기획하세요. (Tab으로 [%s] 강제 진행 가능)",
	"plan.createdDone":      "✅ 기획서 생성 완료. 검토 후 버튼을 선택하세요.",
	"plan.previewTitle":     "📋 기획서: %s",
	"plan.previewSummary":   "   요약: %s",

	// Stage 2: plan schema failure and regeneration loop (mainmodel.go).
	"log.prevPlanCleanupFail": "⚠️ 이전 기획서 정리 실패: %v",
	"log.planEditCleanup":     "🧹 기획수정 — 이전 기획서 정리: %s",
	"log.rawSaveFail":         "🚨 원문 보존 실패: %v — 원문이 유실될 수 있으니 파일을 확인하세요.",
	"log.rawSaveSkip":         "⚠️ 기획서 파일을 읽을 수 없어 원문 보존을 건너뜁니다.",
	"log.planSchemaFail":      "❌ 기획서 스키마 검증 실패: %v",
	"log.planRegenLoop":       "⚠️ 기획서 재생성 루프 가동 [%d/%d]",
	"log.planInvalidRepeated": "🔁 기획서가 반복적으로 유효하지 않습니다. [기획수정]으로 요구사항을 다시 제출해 재기획하세요.",

	// Stage 2: finalize — rename, work dir confirmation, result saving (mainmodel.go).
	"log.finalizeReadFail":  "⚠️ 기획서를 읽을 수 없어 리네임·결과 저장을 건너뜁니다: %v",
	"log.workDirRenameFail": "⚠️ 업무 폴더 리네임 실패(기존 이름 유지): %v",
	"log.workDirFinalized":  "🚚 업무 폴더 확정: %s",
	"log.planRenameFail":    "⚠️ 기획서 리네임 실패(기존 이름 유지): %v",
	"log.planRenamed":       "🚚 리네임 완료: %s",
	"log.tokenUsage":        "📊 토큰 사용량: %s",
	"log.resultSaveFail":    "⚠️ 검증 결과 저장 실패: %v (원문: %s)",
	"log.resultSaved":       "📝 검증 결과 저장: %s",

	// Stage 2: fatal abort and pending-decision reasons (mainmodel.go). Display-only.
	"log.fatalVerifierConfig":     "복구 불가능한 검증 실행 오류(에이전트 구성 문제)입니다.",
	"log.fatalBuilderConfig":      "복구 불가능한 빌더 실행 오류(에이전트 구성 문제)입니다.",
	"log.fatalPreVerify":          "복구 불가능한 로컬 사전 검증 오류입니다.",
	"log.fatalTimeout":            "복구 불가능한 실행 시간 초과 오류입니다.",
	"log.fatalSpawnFail":          "%s 에이전트를 실행할 수 없습니다(명령 설치·설정 확인).",
	"log.pendingVerifierRepeated": "검증에 반복 실패했습니다.",
	"log.pendingBuilderRepeated":  "빌더 실행이 반복 실패했습니다.",
	"log.pendingVerifierRun":      "검증 실행이 반복 실패했습니다.",
	"log.pendingPreVerify":        "로컬 사전 검증에 반복 실패했습니다.",
	"log.pendingTimeoutBudget":    "실행 시간 초과로 재시도 예산을 소진했습니다.",

	// Stage 2: retry budget exhausted pause (mainmodel.go).
	"log.maxRetriesExceeded": "❌ 최대 재시도 횟수 초과 — %s",
	"log.retryChoicePrompt":  "⏸ [다시 시도] 또는 [중단]을 선택하세요.",
	"log.plannerStageLabel":  "기획서 작성",

	// Stage 2: usage-limit pause (mainmodel.go).
	"log.usageLimitPaused":       "🚫 사용량 한도 초과로 %s 단계가 중단되었습니다: %s",
	"log.usageLimitLogKept":      "📝 실행 로그 보존: %s",
	"log.usageLimitSessionSaved": "💾 세션을 저장했습니다. 한도가 초기화된 뒤 [다시 시도]를 누르거나, 종료 후 다시 실행하면 이 단계부터 이어서 진행합니다.",
	"log.usageLimitTitle":        "⏸ 사용량 한도 초과 — 일시 정지",

	// Stage 2: crash pause (mainmodel.go).
	"log.crashedExit":         "❌ %s 단계가 비정상 종료했습니다 (exit %d).",
	"log.crashedChoicePrompt": "⏸ 원인을 확인한 뒤 [다시 시도] 또는 [중단]을 선택하세요.",
	"log.crashedTitle":        "⏸ 비정상 종료 — 일시 정지",

	// Stage 2: local pre-verification (P2-1) display lines (mainmodel.go).
	// The feedback sent to the Builder prompt stays a hardcoded constant (data contract).
	"log.preverifyItemTimeout": "   %s 시간 초과 %s · %s",
	"log.preverifyPassed":      "✅ 로컬 사전 검증 통과 — Phase 3 검증으로 진행합니다.",
	"log.preverifyFailed":      "❌ 로컬 사전 검증 실패: %s",
	"log.preverifyRetry":       "⚠️ 로컬 사전 검증 실패! Builder 재시도 [%d/%d]",
	"log.preverifyTitle":       "🔎 로컬 사전 검증",
	"log.preverifyCommand":     "🔎 로컬 사전 검증 (%d/%d): %s",
	"log.preverifyTimeoutNote": "(시간 초과)",

	// Stage 2: stall detection and stage timeout (P2-2, mainmodel.go).
	"log.stallDetected":     "⚠️ 무응답 %d초 — [계속 대기] / [강제 종료 후 재시도]를 선택하세요. 프로세스는 계속 실행 중입니다.",
	"log.stallTitle":        "⏸ 무응답 감지 — 선택 대기",
	"log.stallWaitChosen":   "▶️ 계속 대기 — 무응답 감지 기준을 지금부터 다시 시작합니다.",
	"log.stallForceKilled":  "🛑 사용자가 강제 종료를 선택했습니다 (%s 단계) — 같은 단계를 재시도합니다.",
	"log.stageTimeout":      "⏰ [실행 시간 초과 — %s %d초]",
	"log.stageTimeoutKill":  "⏰ %s 단계 실행 시간 초과(%d초) — 프로세스를 종료합니다.",
	"log.stageTimeoutRetry": "⚠️ 실행 시간 초과! %s 단계를 다시 실행합니다 [%d/%d]",

	// Stage 2: commit review and git results (mainmodel.go).
	"commit.pushChoice":         "📤 원격 저장소로 Push할지 선택하세요.",
	"commit.reviewHeader":       "📋 커밋 전 변경 파일 검토:",
	"commit.sensitiveDetected":  "⚠️ 민감 파일 감지 — 커밋에서 제외 대상: %s",
	"commit.excludedFromCommit": "⏭️ 커밋에 포함되지 않음: %s",
	"commit.statErr":            "⚠️ 변경 요약 계산 실패: %s",
	"commit.reviewTitle":        "📋 커밋 검토",
	"commit.diffErr":            "⚠️ diff 계산 실패: %s",
	"commit.skipped":            "⏭️ 커밋을 생략합니다.",
	"commit.pushSkipErr":        "⚠️ push 대기 커밋 확인 실패 — push를 생략합니다: %s",
	"commit.gitCommitDone":      "✅ Git 커밋 완료!",
	"commit.gitCommitFail":      "❌ Git 커밋 실패: %s",
	"commit.gitPushDone":        "🚀 Git 푸시 완료!",
	"commit.gitPushFail":        "❌ Git 푸시 실패: %s",
	"commit.gitPushSkipped":     "⏭️ Git 푸시 건너뜀 (커밋만 완료)",

	// Stage 2: work checkpoint and rollback (P1-2, mainmodel.go).
	"log.checkpointFail":          "⚠️ 작업 체크포인트 생성 실패(롤백 없이 진행): %v",
	"log.checkpointCreated":       "🔒 작업 체크포인트 생성 — 중단 시 [작업 롤백]으로 시작 시점을 되돌릴 수 있습니다.",
	"log.rollbackPrompt":          "⚠️ 작업 중단 — Builder가 남긴 변경을 되돌릴지 선택하세요.",
	"log.rollbackStat":            "변경 요약(git diff --stat):\n%s",
	"log.rollbackTitle":           "↩️ 작업 롤백 여부 선택",
	"log.checkpointRefDeleteFail": "⚠️ 체크포인트 ref 삭제 실패: %v",
	"log.rollbackKeepChanges":     "↩️ 변경을 그대로 두고 작업을 중단합니다.",
	"log.rollbackError":           "⚠️ 롤백 중 오류(부분 복원일 수 있음): %v",
	"log.rollbackDeletedFile":     "   삭제: %s",
	"log.rollbackDone":            "↩️ 작업을 시작 시점으로 되돌렸습니다.",

	// Stage 2: idle re-entry prompts and abort (mainmodel.go).
	"log.newRequirementPrompt":  "💬 새 요구사항을 입력하세요.",
	"log.nextRequirementPrompt": "💬 다음 요구사항을 입력하세요.",
	"log.workAborted":           "⚠️ 작업이 중단되었습니다. 새 요구사항을 입력하세요.",
	"log.abortedWorkRecordFail": "⚠️ 중단 업무 기록 실패: %v",
	"log.abortPipeline":         "❌ %s 파이프라인을 중단합니다.",

	// Stage 2: desktop notifications (beeep, mainmodel.go).
	"log.notifyDoneTitle":         "dev-flow 완료",
	"log.notifyDoneBody":          "성공! 파일 보존: %s",
	"log.notifyFailTitle":         "dev-flow 실패",
	"log.notifyGitCommitFailBody": "Git 커밋에 실패했습니다.",
	"log.notifyPauseTitle":        "dev-flow 일시 정지",
	"log.notifyMaxRetriesBody":    "최대 재시도 횟수를 초과했습니다. 계속 진행할지 선택하세요.",
	"log.notifyUsageLimitBody":    "에이전트 사용량 한도를 초과했습니다. 세션이 저장되었습니다.",
	"log.notifyCrashedBody":       "%s 단계가 비정상 종료했습니다.",
	"log.notifyRollbackTitle":     "dev-flow 롤백",
	"log.notifyRollbackBody":      "작업 변경을 시작 시점으로 되돌렸습니다.",
	"log.notifyAbortedTitle":      "dev-flow 중단",

	// Stage 2: TEMP work discard reasons — display-only arguments (mainmodel.go).
	"work.discardReasonPlanEdit":    "기획수정",
	"work.discardReasonSessionInit": "세션 초기화",

	// Stage 2: startup housekeeping summary and update banner (mainmodel.go).
	"log.updateBanner":     "⬆️ 새 버전이 있습니다: %s → %s — 'dev-flow update'로 업데이트",
	"log.cleanupExecLogs":  "실행 로그 %d개",
	"log.cleanupTempPlans": "임시 기획서 %d개",
	"log.cleanupLine":      "🧹 정리: %s (%s)",
	"log.cleanupRotated":   " · 에러 로그 회전",

	// Stage 2: status bar labels per stage (mainmodel.go View).
	"log.labelConfigWizard":     "⚙️ Config 설정 중... [%d/%d]",
	"log.labelIdle":             "💬 시스템 제어 센터 - 요구사항을 입력하세요 (Enter=제출)",
	"log.labelArchitectRunning": "%s Phase 1: 기획서 생성 중...%s",
	"log.labelArchitectStop":    "🧠 Phase 1: 기획서 생성",
	"log.labelHITL":             "✅ 기획 완료 - 버튼 선택 (Tab=이동 / Enter=선택 / 마우스 클릭)",
	"log.labelVerifierRunning":  "%s Phase 3: 검증 중...%s",
	"log.labelVerifierStop":     "🔍 Phase 3: 검증",
	"log.labelCommitEdit":       "✏️ 커밋 메시지 편집 (Enter=저장 / alt+enter=줄바꿈 / Esc=취소)",
	"log.labelCommitReview":     "📋 커밋 검토 - 변경 파일 확인 후 선택 (Tab=이동 / Enter=선택 / alt+d=diff / 마우스 클릭)",
	"log.labelConfirmPush":      "📤 Git 커밋 완료 - Push 여부 선택 (Tab=이동 / Enter=선택 / 마우스 클릭)",
	"log.labelMouseSelect":      "📋 [텍스트 선택 모드] Ctrl+\\ 로 스크롤 모드 복귀  |  %s",
	"log.labelPreverifyRunning": "%s 🔎 로컬 사전 검증 중...%s",

	// Stage 2: runtime artifacts excluded from the commit (mainmodel.go).
	"log.runtimeFilesSummary": "⏭️ dev-flow 런타임 파일 %d개 — 커밋에서 자동 제외: %s",
	"log.runtimeFilesMore":    " 외 %d개",

	// Live progress of Claude Code runs (internal/agent/claudestream.go).
	"live.read":        "📖 읽기 %s",
	"live.edit":        "📝 수정 %s",
	"live.write":       "🆕 작성 %s",
	"live.run":         "💻 실행 %s",
	"live.search":      "🔍 검색 %s",
	"live.web":         "🌐 웹 %s",
	"live.agent":       "🤖 하위 작업 %s",
	"live.tool":        "🔧 %s %s",
	"live.retry":       "  ⏳ API 재시도 %d/%d (%s)",
	"live.unreadable":  "  해석하지 못한 출력: %s",
	"live.unsupported": "ℹ️ 이 claude는 실시간 출력을 지원하지 않아 기존 방식으로 다시 실행합니다 (끝날 때까지 출력이 없을 수 있음)",

	// Stage 2: progress suffix and heartbeat lines (mainmodel.go progressSuffix/heartbeatLine).
	"progress.pidExitedAwait":       " · PID %d 종료됨(결과 수신 대기)",
	"progress.heartbeatRunning":     "⏳ 진행 중 — %s",
	"progress.heartbeatRunningPid":  "⏳ 진행 중 — %s · PID %d 실행 중",
	"progress.heartbeatExitedAwait": "⚠️ 에이전트 프로세스(PID %d)는 종료되었으나 결과 수신 대기 중 — %s",

	// Stage 2: work folder lifecycle and resume log messages (mainmodel_work.go).
	"work.attachCopyFail":        "⚠️ 첨부 기획서를 업무 폴더에 복사하지 못했습니다: %v",
	"work.dirCreateFail":         "⚠️ 업무 폴더 생성 실패 — 기존 기획서 경로로 진행합니다: %v",
	"work.cleanupFail":           "⚠️ 업무 폴더 정리 실패: %v",
	"work.cleanupDone":           "🧹 %s — 업무 폴더 정리: %s",
	"work.cleanupKeepFinal":      "⚠️ 확정 파일이 든 TEMP 업무 폴더는 남겨 둡니다(임시 파일만 정리): %s",
	"work.stateReadFail":         "⚠️ work.json을 읽을 수 없어 단계 완료 기록을 건너뜁니다: %v",
	"work.nextStagesIgnored":     "ℹ️ 이번 단계 기획서의 next_stages는 업무 단계 목록에 반영하지 않습니다",
	"work.stateSaveFail":         "⚠️ work.json 저장 실패: %v",
	"work.finalizeFail":          "⚠️ 업무 폴더 확정 실패(TEMP 이름 유지): %v",
	"work.renameFail":            "⚠️ 기획서 리네임 실패(기존 이름 유지): %v",
	"work.stateUpdateFail":       "⚠️ work.json 갱신 실패: %v",
	"work.resumeLink":            "🔗 업무 이어가기: %s — 입력한 내용은 [추가 지시]로 붙습니다.",
	"work.resumeFail":            "⚠️ 업무를 이어갈 수 없습니다: %v",
	"work.alreadyDone":           "⚠️ 이미 끝난 업무입니다: %s",
	"work.noRemainingStages":     "⚠️ 남은 단계가 없는 업무입니다: %s",
	"work.resumeStartK":          "▶️ 업무 이어가기: %s — %d/%d단계",
	"work.resumeStart1":          "▶️ 업무 이어가기: %s — 1단계",
	"work.stageDone":             "✅ %d/%d단계 완료: %s",
	"work.nextStage":             "다음: %d단계 — %s",
	"work.bannerActive":          "📌 진행 중 업무: %s (%d/%d 완료) — /next 또는 alt+n으로 %d단계",
	"work.bannerFinishHint":      " · /works로 완료 처리",
	"work.listReadFail":          "⚠️ 업무 목록을 읽을 수 없습니다: %v",
	"work.noneActive":            "ℹ️ 진행 중인 업무가 없습니다",
	"work.pickerPlannedSep":      "── 기획만 된 업무 ──",
	"work.pickerInterruptedSep":  "── 중단된 업무 ──",
	"work.labelPlanned":          "%s (기획)",
	"work.pickerItemProgress":    "%s (%d/%d 완료)",
	"work.pickerItemInterrupted": "%s (중단됨)",
	"work.pickerTitle":           "📌 이어갈 업무 (↑/↓ 선택 · Enter 진행 · x 두 번 업무 종료 · d 두 번 완료 처리 · Esc 닫기)",
	"work.finishConfirm":         "⚠️ 업무 종료: %s — x를 한 번 더 누르면 종료합니다 (다른 키는 취소).",
	"work.markDoneConfirm":       "⚠️ 업무 완료 처리: %s — d를 한 번 더 누르면 남은 단계를 건너뛰고 완료 처리합니다 (다른 키는 취소).",
	"work.finishFail":            "⚠️ 업무 종료 실패: %v",
	"work.finishDone":            "🛑 업무 종료: %s",
	"work.markDoneFail":          "⚠️ 업무 완료 처리 실패: %v",
	"work.markDoneDone":          "✅ 업무 완료 처리: %s (건너뛴 단계 %d개)",

	// Stage 2: PLAN mode, attach picker and one-shot BUILD (mainmodel_plan.go).
	"plan.attachDetached":    "📎 첨부를 해제했습니다.",
	"plan.modeSaveFail":      "⚠️ 모드 저장 실패(이번 실행에만 적용): %v",
	"plan.modePlan":          "🔁 모드: PLAN (기획서만 작성)",
	"plan.modeBuild":         "🔁 모드: BUILD",
	"plan.saveCleanedFail":   "⚠️ 기획서 정리본 저장 실패(원본 유지): %v",
	"plan.title":             "📋 기획서: %s",
	"plan.readFailSkip":      "⚠️ 기획서를 읽을 수 없어 저장을 건너뜁니다: %v",
	"plan.saved":             "📝 기획서 저장: %s",
	"plan.notifySavedBody":   "기획서 저장: %s",
	"plan.done":              "🎉 PLAN 완료. 기획서: %s",
	"plan.attachLog":         "📎 첨부: %s",
	"plan.attachReadErr":     "기획서를 읽을 수 없습니다",
	"plan.attachOversizeErr": "첨부 크기 초과: %s %d바이트 (최대 %d바이트)",
	"plan.listReadFail":      "⚠️ 기획서 목록을 읽을 수 없습니다: %v",
	"plan.attachDetachItem":  "(첨부 해제)",
	"plan.attachNone":        "📂 첨부할 PLAN 기획서가 없습니다.",
	"plan.attachPickerTitle": "📎 첨부할 PLAN 기획서 (↑/↓ 선택 · Enter 첨부 · Esc 취소)",
	"plan.attachFail":        "⚠️ 첨부 실패: %s",
	"plan.oneShotBuild":      "🛠️ 이번 작업만 BUILD로 구현합니다. 추가 요구사항을 입력하거나 Enter로 바로 시작하세요 (Esc/alt+p 취소).",
	"plan.oneShotCancelled":  "↩️ 이어서 구현을 취소했습니다.",

	// Stage 2: knowledge retrieval and curator log messages (mainmodel_knowledge.go).
	"kb.storeWarn":               "⚠️ 지식 저장소: %s",
	"kb.attachQueryFail":         "⚠️ 첨부 기획서 지식 조회 실패 — 제외 없이 검색: %v",
	"kb.embedServerDown":         "⚠️ 임베딩 서버 응답 없음 — 이번 작업 동안 키워드 검색으로 대체",
	"kb.referenced":              "📚 과거 지식 %d건 참조 (프로젝트 %d, 공통 %d, %s)",
	"kb.searchFail":              "⚠️ 지식 검색 실패 — 이번 단계는 참조 없이 진행: %v",
	"kb.toggleOff":               "📚 이번 작업 지식 참조: 끔 (alt+k로 다시 켜기)",
	"kb.toggleOn":                "📚 이번 작업 지식 참조: 켬",
	"kb.saveFail":                "⚠️ 프로젝트 지식 저장 실패: %v",
	"kb.savedCount":              "📚 프로젝트 지식 저장 %d건",
	"kb.curatorRunning":          "📚 지식 후보 정리 중 (백그라운드)",
	"kb.curatorAdded":            "📚 지식 후보 %d건 추가 — dev-flow knowledge review 로 검토",
	"kb.curatorUsageLimitSuffix": " (사용량 한도)",
	"kb.curatorFail":             "⚠️ Curator 실패 — 후보 생략 (재추출: dev-flow knowledge extract %s)%s",

	// Stage 2: commit review UI log messages (mainmodel_commit.go).
	"commit.diffTitle":   "🔍 diff (alt+d/Esc 닫기)",
	"commit.noChanges":   "변경 없음",
	"commit.messageEdit": "✏️ 커밋 메시지:",

	// Stage 2: per-role CLI picker labels (mainmodel_agents.go).
	"agents.userConfig":      "%s (사용자 설정)",
	"agents.pickerTitle":     "🔧 역할별 CLI (↑/↓ 선택 · Enter 다음 · Esc 닫기)",
	"agents.currentSuffix":   " (현재)",
	"agents.keepCurrent":     "(현재 설정 유지)",
	"agents.rolePickerTitle": "🔧 %s CLI 선택 (Enter 저장 · Esc 뒤로)",
	"agents.saveFail":        "⚠️ CLI 설정 저장 실패: %v",
	"agents.saved":           "🔧 %s → %s (.dev-flow/config.json 저장, 다음 실행부터 적용)",

	// Stage 2: fallback agent switch notices (mainmodel_fallback.go).
	"fallback.rolePlanner":      "기획서 작성",
	"fallback.runFail":          "⚠️ 대체 에이전트 %s 실행 불가: %s",
	"fallback.allUnavailable":   "대체 에이전트를 모두 사용할 수 없음 — %s",
	"fallback.causeUsageLimit":  "사용량 한도 초과",
	"fallback.causeOverloaded":  "서버 혼잡",
	"fallback.causeUnavailable": "대체 에이전트 실행 불가",
	"fallback.notice":           "🔀 %s %s → %s로 전환 (%d/%d): %s",
	"takeover.hint":             "🔀 [%s로 이어서 진행]을 누르면 바뀐 파일은 그대로 두고 이 단계를 이어서 구현합니다(이번 작업에만 적용).",
	"takeover.notInstalled":     "⚠️ 기획에 쓰는 %s이(가) 설치되어 있지 않아 전환할 수 없습니다.",
	"takeover.notice":           "🔀 Builder를 %s에서 %s(으)로 바꿔 이어서 진행합니다(이번 작업에만 적용).",

	// Stage 2: execution status suffix (internal/model/progress.go).
	"progress.statusElapsed":    "경과 %s",
	"progress.statusNoOutput":   "%s · 출력 없음",
	"progress.statusLastOutput": "%s · 마지막 출력 %s 전",

	// Stage 2: next_stages parse warnings (internal/workflow/work.go).
	"work.parseWarnJsonFail": "기획서 JSON을 해석하지 못해 next_stages를 무시한다: %s",
	"work.parseWarnNoTitle":  "next_stages[%d]: 제목을 찾지 못해 건너뛴다",

	// Stage 2: HITL knowledge reference list (internal/knowledge/format.go).
	"kb.hitlHeader":     "📚 이번 작업에 참조할 과거 지식 (숫자·영문 키로 Builder/Verifier 전달 제외 토글):",
	"kb.kindPlan":       "프로젝트·기획",
	"kb.kindResult":     "프로젝트·결과",
	"kb.kindFailureFix": "프로젝트·수정이력",
	"kb.kindRule":       "공통·규칙",
	"kb.kindBuildFix":   "공통·빌드해결",

	// Stage 3: `dev-flow clean` subcommand (internal/cleancli/cli.go).
	"clean.usage": `사용법: dev-flow clean [옵션]

.dev-flow 런타임 산출물을 정리한다. 기본은 미리보기다 — 삭제하지 않는다.

옵션:
  --yes              미리보기에 나온 항목을 실제로 삭제한다
  --older-than Nd    이번 실행에 한해 기간 기준을 N일로 덮어쓴다 (실행 로그·임시 기획서)
  --all-logs         KeepRecent로 보호된 최근 실행 로그를 제외한 나머지 전체를 대상으로 삼는다
  --force            다른 dev-flow 실행이 살아 있어도 삭제를 진행한다

대상: 오래된 실행 로그(logs/executions), 고아 TEMP 기획서·raw 덤프(plans/),
에러 로그 회전(dev-flow-error.log). 보존 정책은 config의 retention 설정을
따른다(기본: 실행 로그 30일·200개·200MB·최근 20개 보존, TEMP 14일).
보호 규칙: git 추적 파일, 세션(state.json)이 참조하는 실행 로그·기획서,
knowledge.db·config.json·mode·state.json·sessions/는 지우지 않는다.
종료 코드: 0=성공 또는 정리할 것 없음, 1=삭제 실패·거부, 2=사용법 오류`,
	"clean.flagYes":            "미리보기 항목을 실제로 삭제한다",
	"clean.flagOlderThan":      "이번 실행에 한해 기간 기준을 N일로 덮어쓴다 (예: 7d)",
	"clean.flagAllLogs":        "KeepRecent 제외한 실행 로그 전체를 대상으로 삼는다",
	"clean.flagForce":          "다른 dev-flow 실행이 살아 있어도 진행한다",
	"clean.unknownArg":         "알 수 없는 인자: %s\n\n%s\n",
	"clean.olderThanInvalid":   "--older-than 형식이 잘못되었습니다: %q (예: 7d)\n\n%s\n",
	"clean.cwdFail":            "작업 디렉터리 조회 실패: %v\n",
	"clean.sessionReadFail":    "세션 상태 읽기 실패(보호 없이 계속): %v\n",
	"clean.planFail":           "정리 계획 수립 실패: %v\n",
	"clean.prevAlive":          "⚠️ 다른 dev-flow 실행이 아직 살아 있을 수 있습니다 (PID %d). 종료를 확인하거나 --force로 진행하세요.\n",
	"clean.applyFail":          "정리 실행 실패: %v\n",
	"clean.catExecutions":      "실행 로그",
	"clean.catCurator":         "큐레이터 로그",
	"clean.catTempPlan":        "임시 기획서(TEMP)",
	"clean.catRawDump":         "원문 덤프(raw)",
	"clean.reasonAge":          "기간 초과",
	"clean.reasonCount":        "개수 초과",
	"clean.reasonTotal":        "용량 초과",
	"clean.nothingToDo":        "정리할 항목이 없습니다.",
	"clean.previewTitle":       "🧹 .dev-flow 정리 미리보기 — 삭제하지 않습니다 (--yes로 실행)",
	"clean.previewCategory":    "\n%s: %d개 (%s)\n",
	"clean.previewDirSuffix":   "/ (폴더 전체)",
	"clean.previewItem":        "  %s (%s, %s)\n",
	"clean.previewRotate":      "\n에러 로그 회전: %s (%s) → .1 백업 1개\n",
	"clean.previewTotal":       "\n합계: %d개 (%s)\n",
	"clean.reportDone":         "🧹 정리 완료: %d개 (%s)",
	"clean.reportRotateSuffix": " · 에러 로그 회전",
	"clean.reportDeleteFail":   "⚠️ 삭제 실패: %s: %v\n",

	// Stage 3: `dev-flow version` / `dev-flow update` subcommands (internal/updatecli/cli.go).
	"update.versionUsage": `사용법: dev-flow version [--check]

버전 정보를 출력한다. --check면 캐시를 무시하고 원격 최신 버전을 즉시 확인한다
(종료 코드: 0=최신/알 수 없음, 10=업데이트 있음, 1=오류).`,
	"update.usage": `사용법: dev-flow update [옵션]

옵션:
  --check            확인만 하고 적용하지 않는다 (종료 코드 10=업데이트 있음)
  --yes              적용 전 y/N 확인을 건너뛴다
  --channel string   commit | release (기본: 설정값)

commit 채널은 소스 저장소를 fast-forward 병합한 뒤 install.sh로 다시 빌드한다.
release 채널은 GitHub Release 에셋을 내려받아 실행 파일을 교체한다.`,
	"update.unknownCommand":      "알 수 없는 명령: %s\n\n%s\n%s\n",
	"update.flagCheck":           "캐시를 무시하고 원격 최신 버전을 즉시 확인",
	"update.unknownArg":          "알 수 없는 인자: %s\n%s\n",
	"update.sourceLabel":         "  소스: %s\n",
	"update.repoLabel":           "  저장소: %s (branch %s, channel %s)\n",
	"update.lastChecked":         "  마지막 확인: %s — %s → %s (%s)\n",
	"update.checkFail":           "버전 확인 실패: %v\n",
	"update.statusLatest":        "최신 버전입니다 (%s, %s).\n",
	"update.statusBehind":        "업데이트가 있습니다: %s → %s\n",
	"update.statusBehindHint":    "'dev-flow update'로 업데이트하세요.\n",
	"update.statusDifferent":     "커밋이 다릅니다: %s ↔ %s — 앞서 있는지 확인할 수 없습니다.\n",
	"update.statusDifferentHint": "update.sourceDir에 소스 저장소 경로를 지정하면 정확히 비교합니다.\n",
	"update.statusUnknown":       "로컬 빌드 버전을 알 수 없어 비교하지 못했습니다(ldflags 미주입 빌드).",
	"update.statusUnknownLatest": "원격 최신: %s (%s)\n",
	"update.flagCheckOnly":       "확인만 하고 적용하지 않는다",
	"update.flagYes":             "적용 전 확인 프롬프트를 건너뛴다",
	"update.unknownChannel":      "알 수 없는 채널: %s (commit | release)\n%s\n",
	"update.noRelease":           "릴리스가 없습니다 — channel=commit을 사용하세요.",
	"update.applyFail":           "업데이트 실패: %v\n",

	// Stage 3: `dev-flow knowledge` subcommand (internal/knowledgecli/cli.go).
	"kbcli.usage": `사용법: dev-flow knowledge <명령> [옵션]

명령:
  list [--scope project|global|all] [--status pending|approved|rejected|deferred]
                          저장된 지식 목록 (기본: 전체 범위·전체 상태)
  add --kind rule|build_fix [--tags a,b] --title T --body B
                          공통 지식을 승인 상태로 추가
  remove <id>            ID(전체 또는 8자 이상 고유 접두)로 항목 삭제
  backfill               .dev-flow/plans 의 완료 기획서를 프로젝트 지식으로 적재
  reindex                임베딩이 없는 승인 항목을 임베딩
  extract <기획서 경로>  저장된 Curator 입력으로 지식 후보를 다시 추출
  review                 공통 지식 후보 검토 (TUI)
  help                   이 도움말
`,
	"kbcli.unknownCommand":       "알 수 없는 명령: %s\n\n%s",
	"kbcli.reviewLoadFail":       "검토 목록을 불러오지 못했습니다: %v\n",
	"kbcli.reviewTuiFail":        "검토 TUI 오류: %v\n",
	"kbcli.scopeInvalid":         "--scope 는 project, global, all 중 하나여야 합니다",
	"kbcli.statusInvalid":        "--status 는 pending, approved, rejected, deferred 중 하나여야 합니다",
	"kbcli.listFail":             "목록 조회 실패: %v\n",
	"kbcli.flagTags":             "쉼표로 구분한 태그",
	"kbcli.flagTitle":            "제목",
	"kbcli.flagBody":             "본문",
	"kbcli.kindInvalid":          "--kind 는 rule 또는 build_fix 여야 합니다",
	"kbcli.titleBodyRequired":    "--title 과 --body 는 필수입니다",
	"kbcli.addFail":              "추가 실패: %v\n",
	"kbcli.added":                "추가했습니다: %s\n",
	"kbcli.merged":               "기존 항목에 병합했습니다: %s\n",
	"kbcli.suppressed":           "이전에 거부된 항목이라 추가하지 않았습니다",
	"kbcli.embedFail":            "임베딩 실패(키워드 검색은 가능): %v\n",
	"kbcli.removeUsage":          "사용법: dev-flow knowledge remove <id>",
	"kbcli.idTooShort":           "ID는 %d자 이상이어야 합니다\n",
	"kbcli.lookupFail":           "조회 실패: %v\n",
	"kbcli.removeFail":           "삭제 실패: %v\n",
	"kbcli.removed":              "삭제했습니다: %s\n",
	"kbcli.backfillFail":         "백필 실패: %v\n",
	"kbcli.backfillDone":         "추가 %d건 · 건너뜀 %d건\n",
	"kbcli.reindexDisabled":      "임베딩이 꺼져 있습니다 (rag.embedding.enabled=false) — 재색인할 것이 없습니다",
	"kbcli.reindexListFail":      "재색인 대상 조회 실패: %v\n",
	"kbcli.reindexEmbedFail":     "임베딩 실패 %s: %v\n",
	"kbcli.reindexDone":          "재색인 완료: 성공 %d건 · 실패 %d건\n",
	"kbcli.extractUsage":         "사용법: dev-flow knowledge extract <기획서 경로>",
	"kbcli.curatorInputFail":     "Curator 입력을 읽을 수 없습니다 (%s): %v\n",
	"kbcli.curatorNotConfigured": "curator 에이전트가 설정되어 있지 않습니다 (agents.curator)",
	"kbcli.curatorFail":          "Curator 실패: %v\n",
	"kbcli.curatorRawLog":        "원문: %s\n",
	"kbcli.curatorExitCode":      "종료 코드 %d",
	"kbcli.extractDone":          "추가 %d건 · 병합 %d건 · 억제 %d건\n",
	"kbcli.idNotFound":           "ID를 찾을 수 없습니다: %s",
	"kbcli.idAmbiguous":          "ID 접두가 모호합니다(%d건 일치): %s — 더 길게 입력하세요",

	// Stage 3: knowledge review TUI (internal/knowledgecli/review.go).
	"review.noStore":          "공통 저장소가 없습니다",
	"review.titlePrompt":      "제목: ",
	"review.tagsPrompt":       "태그(쉼표): ",
	"review.saveFail":         "저장 실패: %v",
	"review.resetSuspectFail": "의심 횟수 초기화 실패: %v",
	"review.embedFail":        "임베딩 실패(승인은 유지, 키워드 검색은 가능): %v",
	"review.emptyTitleBody":   "제목과 본문은 비워둘 수 없습니다",
	"review.help":             "[a]승인 [e]수정 후 승인 [r]거절 [d]보류 [←/→]이동 [q]종료",
	"review.empty":            "검토할 후보가 없습니다\n\n",
	"review.quitHint":         "[q]종료",
	"review.doneAll":          "모든 후보를 검토했습니다 (%d건)\n\n%s\n",
	"review.prevQuitHint":     "[←]이전 [q]종료",
	"review.metaLine":         "종류 %s · 상태 %s · occ %d · suspect %d · 태그 %s",
	"review.usageLine":        "쓰인 작업 %d건 · 통과 %d건 (실패 없이 통과 %d건) · %s부터 집계",
	"review.usageNone":        "쓰인 기록 없음 (이전 버전에서 한 작업은 세지 않음)",
	"review.sourceLine":       "출처: 프로젝트 %s · 기획서 %s · 로그 %s",
	"review.editHelp":         "[Tab]필드 이동 [ctrl+s]저장·승인 [esc]취소",
	"review.tagsHelp":         "태그를 확인하세요 — [Enter]승인 [esc]취소",
}
