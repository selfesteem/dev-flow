package i18n

// messagesEn is the English message catalog. It must contain every key in
// messagesKo with the same format verbs in the same order (enforced by
// TestCatalogParity).
var messagesEn = map[string]string{
	// Input panel (internal/layout/inputpanel.go).
	"input.placeholder": "Enter your requirement...",
	"input.label":       "💬 System Control Center",
	"input.hint":        "  Tab=Move  Enter=Select  Mouse click supported",
	"input.newline":     "New line",

	// Buttons.
	"button.approveRun":   "Run/Approve",
	"button.approve":      "Approve",
	"button.modify":       "Edit Plan",
	"button.abort":        "Abort Work",
	"button.push":         "Push to remote",
	"button.skip":         "Skip",
	"button.commit":       "Commit",
	"button.commitEdit":   "Edit Message",
	"button.commitSkip":   "Skip Commit",
	"button.resume":       "Resume",
	"button.discard":      "Discard and Restart",
	"button.retry":        "Retry",
	"button.stop":         "Abort",
	"button.takeover":     "Continue with %s",
	"button.planFinish":   "Done",
	"button.planBuild":    "Continue to Build (BUILD)",
	"button.workNext":     "Next step (%d/%d)",
	"button.workFinish":   "Later",
	"button.workComplete": "Mark Work Complete",
	"button.rollback":     "Rollback Work",
	"button.keepChanges":  "Keep Changes",
	"button.stallWait":    "Keep Waiting",
	"button.stallKill":    "Force Kill & Retry",

	// Idle title and mode badges (internal/layout/layout.go, mainmodel_knowledge.go).
	"idle.title":              "💬 Waiting...",
	"idle.reviewCount":        "%s · 📚 %d to review",
	"idle.updateSuffix":       " · ⬆ update available",
	"idle.badgePlan":          "[PLAN] ",
	"idle.badgeBuild":         "[BUILD] ",
	"idle.badgeOneShotAttach": "[BUILD · this task only] 📎 attach: ",
	"idle.badgeAttach":        "📎 attach: ",
	"log.hintShortcuts":       "alt+h shortcuts",
	"layout.initializing":     "Initializing...",

	// Shortcut help panel.
	"help.panelTitle":        "⌨️ Shortcuts (alt+h to close)",
	"help.submitAnswer":      "Submit answer",
	"help.quit":              "Quit",
	"help.moveSelection":     "Move selection",
	"help.nextStep":          "Go to next step",
	"help.workPickerEnter":   "Open selected work (resumes interrupted)",
	"help.finishWork":        "Finish work (press twice)",
	"help.completeWork":      "Mark work complete (press twice)",
	"help.close":             "Close",
	"help.attach":            "Attach",
	"help.save":              "Save",
	"help.back":              "Back",
	"help.next":              "Next",
	"help.submitRequirement": "Submit requirement",
	"help.toggleKnowledge":   "Toggle knowledge",
	"help.cancelOneShot":     "Cancel this BUILD",
	"help.toggleMode":        "Switch BUILD/PLAN",
	"help.attachPlan":        "Attach plan",
	"help.chooseAgents":      "Choose CLI per role",
	"help.saveMessage":       "Save message",
	"help.newline":           "New line",
	"help.cancelEdit":        "Cancel edit",
	"help.moveButtons":       "Move between buttons",
	"help.selectButton":      "Select button",
	"help.keyClick":          "Click",
	"help.toggleDiff":        "Toggle diff",
	"help.editCommitMessage": "Edit commit message",
	"help.rollback":          "Restore work to start point",
	"help.keepChanges":       "Abort and keep Builder changes",
	"help.workLater":         "Return to idle with work left open",
	"help.workComplete":      "Skip remaining steps and complete work",
	"help.stallWait":         "Keep process running, reset stall timer",
	"help.stallKill":         "Kill process and retry the same step",
	"help.takeover":          "Finish this task's build with this agent",
	"help.knowledgeExclude":  "Exclude/restore knowledge",
	"help.mouseSelect":       "Mouse selection mode",
	"help.closePanel":        "Close help",

	// Phase 2 Builder stage titles and labels (mainmodel.go).
	"builder.title":         "🛠️ Phase 2: Builder (%s)",
	"builder.startLog":      "🛠️ Phase 2: Starting implementation...",
	"builder.progressLabel": "%s Phase 2: Implementing...%s",
	"builder.stopLabel":     "🛠️ Phase 2: Implementation",

	// Re-entry after a failure sent the pipeline back to Builder.
	"builder.retryTitle":          "🔁 Phase 2: Builder retry %d/%d — %s (%s)",
	"builder.retryTitleExtra":     "🔁 Phase 2: Builder extra retry %d — %s (%s)",
	"builder.retryStartLog":       "🔁 Phase 2: %s rebuild started (retry %d/%d)...",
	"builder.retryStartLogExtra":  "🔁 Phase 2: %s rebuild started (extra retry %d)...",
	"builder.retryProgressLabel":  "%s Phase 2: %s (retry %d/%d)...%s",
	"builder.retryProgressExtra":  "%s Phase 2: %s (extra retry %d)...%s",
	"builder.retryStopLabel":      "🔁 Phase 2: %s (retry %d/%d)",
	"builder.retryStopLabelExtra": "🔁 Phase 2: %s (extra retry %d)",

	// Retry reason labels — Kind of the last AttemptHistory entry (unknown → generic).
	"builder.reasonVerify":    "Fixing verification failure",
	"builder.reasonPreVerify": "Fixing local pre-verification failure",
	"builder.reasonCrash":     "Retrying after run error",
	"builder.reasonTimeout":   "Retrying after timeout",
	"builder.reasonUnknown":   "Retrying",

	// Slash commands (mainmodel_command.go).
	"cmd.exitDesc":    "Exit (/quit)",
	"cmd.planDesc":    "Switch to PLAN mode",
	"cmd.buildDesc":   "Switch to BUILD mode",
	"cmd.attachDesc":  "Attach plan (BUILD)",
	"cmd.nextDesc":    "Advance work to next step",
	"cmd.worksDesc":   "Open work list (mark complete)",
	"cmd.kbDesc":      "Toggle knowledge",
	"cmd.versionDesc": "Version & update info",
	"cmd.updateDesc":  "Update guide",
	"cmd.agentsDesc":  "Choose CLI per role",
	"cmd.helpDesc":    "Shortcut help",

	"cmd.alreadyPlan":         "ℹ️ Already in PLAN mode.",
	"cmd.alreadyOneShotBuild": "ℹ️ Already waiting for BUILD (this task only).",
	"cmd.alreadyBuild":        "ℹ️ Already in BUILD mode.",
	"cmd.attachBuildOnly":     "ℹ️ Plan attach is available only in BUILD mode (/build).",
	"cmd.versionSource":       "   Source: %s",
	"cmd.versionLastCheck":    "   Last check: %s — %s → %s (%s)",
	"cmd.versionNoCheck":      "   No check result yet — run 'dev-flow version --check' after quitting.",
	"cmd.updateAvailable":     "⬆️ New version: %s → %s (%s ago)",
	"cmd.updateNone":          "ℹ️ No update found — run 'dev-flow version --check' after quitting to check again.",
	"cmd.updateNoDirect":      "   Updates are not applied inside the TUI (to avoid replacing the running binary or colliding sessions).",
	"cmd.updateRunCLI":        "   Run 'dev-flow update' after quitting.",

	// Durations used by the /version and /update responses.
	"duration.hours":   "%.0fh",
	"duration.minutes": "%.0fm",
	"duration.justNow": "just now",

	// Continuing a stopped task at its stage (mainmodel_resume.go).
	"resume.stageApproval":   "approval",
	"resume.stagePreVerify":  "local pre-check",
	"resume.stageCommit":     "commit review",
	"resume.preservedAt":     "📌 Approved plan preserved — restart dev-flow or pick it in /works to continue at the %s stage",
	"resume.banner":          "📌 Interrupted work: %s (stopped at the %s stage) — resume it from /works",
	"resume.offer":           "⏸ There is a stopped task: %s — [Resume] starts it at the %s stage without planning again.",
	"resume.offerLater":      "💬 Enter your next requirement. The stopped task can be resumed from /works.",
	"resume.continueAt":      "🔁 Resuming interrupted work — at the %s stage",
	"resume.rollbackHint":    "   [Resume] keeps the changed files and starts at the %s stage.",
	"resume.quitHint":        "   [Keep Changes] quits; the next start can continue at the %s stage.",
	"resume.planMissing":     "⚠️ Cannot continue: the approved plan file (%s) is missing. Restore it and choose again, or discard the session and start over.",
	"resume.alreadyVerified": "✅ This task already passed verification — continuing with the commit review.",
	"resume.saveFail":        "⚠️ Could not save the stopped stage: %v",

	// Interrupted TEMP work resume guidance (mainmodel.go abort paths).
	"work.resumablePreserved": "📌 Approved plan preserved — resume it from /works",

	// Interrupted TEMP work resume UX (mainmodel_work.go — banner, picker, HITL re-entry).
	"work.bannerInterrupted":     "📌 Interrupted work: %s (stage 1 approved) — resume it from /works",
	"work.bannerInterruptedMore": " (+%d more)",
	"work.resumeLog":             "🔁 Resuming interrupted work — approval step with the preserved plan",
	"work.completeNotStages":     "ℹ️ An interrupted work has no stages to mark complete",

	// Commit review skip when there is nothing to commit (mainmodel.go).
	"opencodeWatch.detected": "⚠️ opencode session failure detected (%s): %s — stopping the process",
	"commit.nothingToCommit": "ℹ️ Nothing to commit — skipping the commit review (already committed, or only runtime artifacts/sensitive files changed)",
	"commit.pushWaiting":     "📤 %d commit(s) waiting to push",

	// Stage 2: session recovery preview and resume lines (mainmodel.go).
	"log.sessionPrevFound":        "📂 [Previous session found]",
	"log.sessionPrevRequirement":  "   Requirement: %s",
	"log.sessionPrevStage":        "   Stage: %s / retries: %d",
	"log.sessionPrevAlive":        "⚠️ The previous run may still be alive (PID %d). Verify it has exited before resuming.",
	"log.sessionPrevUsageLimit":   "⏸ The previous run stopped at a usage limit (stage %s). [Retry] continues from that stage.",
	"log.sessionPrevCrashed":      "⏸ The previous run stopped after a crash (stage %s). [Retry] continues from that stage.",
	"log.sessionPrevRollbackWait": "⏸ Previous work is interrupted and waiting for a rollback choice. [Rollback Work] restores the start point.",
	"log.sessionPrevNoCheckpoint": "⚠️ No checkpoint recorded — rollback is unavailable, continue with [Keep Changes].",
	"log.sessionPrevRetryWait":    "⏸ The previous run is waiting for a retry choice.",
	"log.sessionResuming":         "▶️ Resuming the previous session (as a fresh run).",
	"log.sessionUnknownStage":     "⚠️ Recorded stage (%s) is unknown — returning to Idle.",
	"log.sessionDiscarded":        "🧹 Previous session discarded. Enter a new requirement.",
	"log.resumeUsageLimit":        "🔁 Re-running stage %s that stopped at a usage limit.",
	"log.resumeCrashed":           "🔁 Re-running stage %s that stopped after a crash.",
	"log.resumeRetryExtended":     "🔁 Retry chosen (attempt budget → %d). Re-running stage %s.",
	"log.resumeUnknownPending":    "⚠️ Pending stage (%s) is unknown — clearing the choice.",

	// Stage 2: config wizard prompts and config save results (mainmodel.go).
	"log.wizardQMaxRetries":        "⚙️ [Wizard 1/4] Enter the maximum retry count after verification failure.\nDefault: 3 (empty input = use default)",
	"log.wizardQGitAutoCommit":     "⚙️ [Wizard 2/4] Run git commit automatically when finished?\n(y=yes / n=no / default: y)",
	"log.wizardQGitAutoPush":       "⚙️ [Wizard 3/4] Run git push automatically when finished?\n(y=yes / n=no / default: n)",
	"log.wizardQIncludeGitContext": "⚙️ [Wizard 4/4] Include git context in the planning prompt?\n(y=yes / n=no / default: n)",
	"log.wizardSummary":            "✅ Settings summary:\n  maxRetries: %s\n  gitAutoCommit: %s\n  gitAutoPush: %s\n  includeGitContext: %s\n\nEnter to save, Ctrl+C to cancel",
	"input.wizardConfirmHint":      "Enter=Confirm",
	"input.wizardSaveHint":         "Enter=Save / Ctrl+C=Cancel",
	"log.configCastFail":           "❌ Failed to cast Config type",
	"log.configSaveFail":           "❌ Failed to save Config: %v",
	"log.configSaved":              "✅ Config saved!",
	"log.configSetupDone":          "🎉 dev-flow is configured. Enter a requirement.",

	// Stage 2: phase start/done log lines (mainmodel.go).
	"log.architectStart":        "🧠 Phase 1: planning started...",
	"log.verifierStart":         "🔍 Phase 3: verification started...",
	"log.verifierRetryBugfix":   "⚠️ Verification failed! Bugfix loop engaged [%d/%d]",
	"log.verifierRetryFeedback": "⚠️ Verification failed! Feedback loop engaged [%d/%d]",
	"log.verifierRetryFix":      "⚠️ Verification failed! Fix loop engaged [%d/%d]",
	"log.verifierDone":          "✅ Phase 3 verification complete!",
	"log.pipelineDoneNoGit":     "🎉 Pipeline complete (gitAutoCommit=false — git work skipped). Plan: %s",
	"log.identicalFailures":     "🔁 The same failure repeated %d times — consider stopping early.",

	// Stage 2: plan HITL preview and PLAN-mode titles (mainmodel.go).
	"plan.logTitlePlanner":  "📝 PLAN: plan writing (%s)",
	"plan.startLogPlanner":  "📝 PLAN: plan writing started...",
	"plan.schemaFailedHITL": "⚠️ The plan failed schema validation. Re-plan with [Edit Plan]. (Tab can force-run via [%s])",
	"plan.createdDone":      "✅ Plan created. Review it and choose a button.",
	"plan.previewTitle":     "📋 Plan: %s",
	"plan.previewSummary":   "   Summary: %s",

	// Stage 2: plan schema failure and regeneration loop (mainmodel.go).
	"log.prevPlanCleanupFail": "⚠️ Failed to clean up the previous plan: %v",
	"log.planEditCleanup":     "🧹 Edit Plan — previous plan cleanup: %s",
	"log.rawSaveFail":         "🚨 Failed to preserve the raw output: %v — the original may be lost; check the file.",
	"log.rawSaveSkip":         "⚠️ Cannot read the plan file; skipping raw preservation.",
	"log.planSchemaFail":      "❌ Plan schema validation failed: %v",
	"log.planRegenLoop":       "⚠️ Plan regeneration loop engaged [%d/%d]",
	"log.planInvalidRepeated": "🔁 The plan is repeatedly invalid. Re-submit the requirement via [Edit Plan] to re-plan.",

	// Stage 2: finalize — rename, work dir confirmation, result saving (mainmodel.go).
	"log.finalizeReadFail":  "⚠️ Cannot read the plan; skipping rename and result saving: %v",
	"log.workDirRenameFail": "⚠️ Work directory rename failed (keeping the current name): %v",
	"log.workDirFinalized":  "🚚 Work directory finalized: %s",
	"log.planRenameFail":    "⚠️ Plan rename failed (keeping the current name): %v",
	"log.planRenamed":       "🚚 Rename complete: %s",
	"log.tokenUsage":        "📊 Token usage: %s",
	"log.resultSaveFail":    "⚠️ Failed to save the verification result: %v (raw: %s)",
	"log.resultSaved":       "📝 Verification result saved: %s",

	// Stage 2: fatal abort and pending-decision reasons (mainmodel.go). Display-only.
	"log.fatalVerifierConfig":     "Unrecoverable verifier run error (agent configuration problem).",
	"log.fatalBuilderConfig":      "Unrecoverable builder run error (agent configuration problem).",
	"log.fatalPreVerify":          "Unrecoverable local pre-verification error.",
	"log.fatalTimeout":            "Unrecoverable run timeout error.",
	"log.fatalSpawnFail":          "Cannot run the %s agent (check command installation and configuration).",
	"log.pendingVerifierRepeated": "Verification failed repeatedly.",
	"log.pendingBuilderRepeated":  "Builder runs failed repeatedly.",
	"log.pendingVerifierRun":      "Verifier runs failed repeatedly.",
	"log.pendingPreVerify":        "Local pre-verification failed repeatedly.",
	"log.pendingTimeoutBudget":    "Retry budget exhausted by run timeouts.",

	// Stage 2: retry budget exhausted pause (mainmodel.go).
	"log.maxRetriesExceeded": "❌ Maximum retries exceeded — %s",
	"log.retryChoicePrompt":  "⏸ Choose [Retry] or [Abort].",
	"log.plannerStageLabel":  "plan writing",

	// Stage 2: usage-limit pause (mainmodel.go).
	"log.usageLimitPaused":       "🚫 Stage %s stopped at a usage limit: %s",
	"log.usageLimitLogKept":      "📝 Execution log preserved: %s",
	"log.usageLimitSessionSaved": "💾 Session saved. Press [Retry] once the limit resets, or quit and run again to continue from this stage.",
	"log.usageLimitTitle":        "⏸ Usage limit exceeded — paused",

	// Stage 2: crash pause (mainmodel.go).
	"log.crashedExit":         "❌ Stage %s crashed (exit %d).",
	"log.crashedChoicePrompt": "⏸ Check the cause, then choose [Retry] or [Abort].",
	"log.crashedTitle":        "⏸ Crashed — paused",

	// Stage 2: local pre-verification (P2-1) display lines (mainmodel.go).
	"log.preverifyItemTimeout": "   %s timed out %s · %s",
	"log.preverifyPassed":      "✅ Local pre-verification passed — proceeding to Phase 3 verification.",
	"log.preverifyFailed":      "❌ Local pre-verification failed: %s",
	"log.preverifyRetry":       "⚠️ Local pre-verification failed! Builder retry [%d/%d]",
	"log.preverifyTitle":       "🔎 Local pre-verification",
	"log.preverifyCommand":     "🔎 Local pre-verification (%d/%d): %s",
	"log.preverifyTimeoutNote": "(timed out)",

	// Stage 2: stall detection and stage timeout (P2-2, mainmodel.go).
	"log.stallDetected":     "⚠️ No output for %ds — choose [Keep Waiting] / [Force Kill & Retry]. The process is still running.",
	"log.stallTitle":        "⏸ Stall detected — waiting for a choice",
	"log.stallWaitChosen":   "▶️ Keep waiting — the stall baseline restarts now.",
	"log.stallForceKilled":  "🛑 You chose to force-kill (stage %s) — retrying the same stage.",
	"log.stageTimeout":      "⏰ [Stage timed out — %s %ds]",
	"log.stageTimeoutKill":  "⏰ Stage %s exceeded its time limit (%ds) — killing the process.",
	"log.stageTimeoutRetry": "⚠️ Run timeout! Re-running stage %s [%d/%d]",

	// Stage 2: commit review and git results (mainmodel.go).
	"commit.pushChoice":         "📤 Choose whether to push to the remote repository.",
	"commit.reviewHeader":       "📋 Changed files to review before commit:",
	"commit.sensitiveDetected":  "⚠️ Sensitive files detected — excluded from the commit: %s",
	"commit.excludedFromCommit": "⏭️ Not included in the commit: %s",
	"commit.statErr":            "⚠️ Failed to compute the change summary: %s",
	"commit.reviewTitle":        "📋 Commit review",
	"commit.diffErr":            "⚠️ Failed to compute the diff: %s",
	"commit.skipped":            "⏭️ Commit skipped.",
	"commit.pushSkipErr":        "⚠️ Failed to check commits waiting to push — skipping push: %s",
	"commit.gitCommitDone":      "✅ Git commit complete!",
	"commit.gitCommitFail":      "❌ Git commit failed: %s",
	"commit.gitPushDone":        "🚀 Git push complete!",
	"commit.gitPushFail":        "❌ Git push failed: %s",
	"commit.gitPushSkipped":     "⏭️ Git push skipped (commit only)",

	// Stage 2: work checkpoint and rollback (P1-2, mainmodel.go).
	"log.checkpointFail":          "⚠️ Failed to create the work checkpoint (continuing without rollback): %v",
	"log.checkpointCreated":       "🔒 Work checkpoint created — if interrupted, [Rollback Work] restores the start point.",
	"log.rollbackPrompt":          "⚠️ Work interrupted — choose whether to revert the changes the Builder left.",
	"log.rollbackStat":            "Change summary (git diff --stat):\n%s",
	"log.rollbackTitle":           "↩️ Choose work rollback",
	"log.checkpointRefDeleteFail": "⚠️ Failed to delete the checkpoint ref: %v",
	"log.rollbackKeepChanges":     "↩️ Keeping the changes and aborting the work.",
	"log.rollbackError":           "⚠️ Error during rollback (restore may be partial): %v",
	"log.rollbackDeletedFile":     "   deleted: %s",
	"log.rollbackDone":            "↩️ Work restored to the start point.",

	// Stage 2: idle re-entry prompts and abort (mainmodel.go).
	"log.newRequirementPrompt":  "💬 Enter a new requirement.",
	"log.nextRequirementPrompt": "💬 Enter the next requirement.",
	"log.workAborted":           "⚠️ Work aborted. Enter a new requirement.",
	"log.abortedWorkRecordFail": "⚠️ Failed to record the interrupted work: %v",
	"log.abortPipeline":         "❌ Aborting the %s pipeline.",

	// Stage 2: desktop notifications (beeep, mainmodel.go).
	"log.notifyDoneTitle":         "dev-flow complete",
	"log.notifyDoneBody":          "Success! File preserved: %s",
	"log.notifyFailTitle":         "dev-flow failed",
	"log.notifyGitCommitFailBody": "Git commit failed.",
	"log.notifyPauseTitle":        "dev-flow paused",
	"log.notifyMaxRetriesBody":    "Maximum retries exceeded. Choose how to continue.",
	"log.notifyUsageLimitBody":    "Agent usage limit exceeded. The session has been saved.",
	"log.notifyCrashedBody":       "Stage %s crashed.",
	"log.notifyRollbackTitle":     "dev-flow rollback",
	"log.notifyRollbackBody":      "Work changes restored to the start point.",
	"log.notifyAbortedTitle":      "dev-flow aborted",

	// Stage 2: TEMP work discard reasons — display-only arguments (mainmodel.go).
	"work.discardReasonPlanEdit":    "plan edit",
	"work.discardReasonSessionInit": "session reset",

	// Stage 2: startup housekeeping summary and update banner (mainmodel.go).
	"log.updateBanner":     "⬆️ New version available: %s → %s — update with 'dev-flow update'",
	"log.cleanupExecLogs":  "%d execution logs",
	"log.cleanupTempPlans": "%d temp plans",
	"log.cleanupLine":      "🧹 Cleanup: %s (%s)",
	"log.cleanupRotated":   " · error log rotated",

	// Stage 2: status bar labels per stage (mainmodel.go View).
	"log.labelConfigWizard":     "⚙️ Configuring... [%d/%d]",
	"log.labelIdle":             "💬 System Control Center - enter a requirement (Enter=Submit)",
	"log.labelArchitectRunning": "%s Phase 1: Planning...%s",
	"log.labelArchitectStop":    "🧠 Phase 1: Planning",
	"log.labelHITL":             "✅ Planning complete - choose a button (Tab=Move / Enter=Select / mouse click)",
	"log.labelVerifierRunning":  "%s Phase 3: Verifying...%s",
	"log.labelVerifierStop":     "🔍 Phase 3: Verification",
	"log.labelCommitEdit":       "✏️ Editing commit message (Enter=Save / alt+enter=New line / Esc=Cancel)",
	"log.labelCommitReview":     "📋 Commit review - review the changed files and choose (Tab=Move / Enter=Select / alt+d=diff / mouse click)",
	"log.labelConfirmPush":      "📤 Git commit complete - choose whether to push (Tab=Move / Enter=Select / mouse click)",
	"log.labelMouseSelect":      "📋 [Text selection mode] Ctrl+\\ to return to scroll mode  |  %s",
	"log.labelPreverifyRunning": "%s 🔎 Local pre-verification...%s",

	// Stage 2: runtime artifacts excluded from the commit (mainmodel.go).
	"log.runtimeFilesSummary": "⏭️ %d dev-flow runtime files — auto-excluded from the commit: %s",
	"log.runtimeFilesMore":    " (+%d more)",

	// Live progress of Claude Code runs (internal/agent/claudestream.go).
	"live.read":        "📖 Read %s",
	"live.edit":        "📝 Edit %s",
	"live.write":       "🆕 Write %s",
	"live.run":         "💻 Run %s",
	"live.search":      "🔍 Search %s",
	"live.web":         "🌐 Web %s",
	"live.agent":       "🤖 Subtask %s",
	"live.tool":        "🔧 %s %s",
	"live.retry":       "  ⏳ API retry %d/%d (%s)",
	"live.unreadable":  "  Unreadable output: %s",
	"live.unsupported": "ℹ️ This claude does not support live output; running again the previous way (it may stay silent until it finishes)",

	// Stage 2: progress suffix and heartbeat lines (mainmodel.go progressSuffix/heartbeatLine).
	"progress.pidExitedAwait":       " · PID %d exited (awaiting result)",
	"progress.heartbeatRunning":     "⏳ In progress — %s",
	"progress.heartbeatRunningPid":  "⏳ In progress — %s · PID %d running",
	"progress.heartbeatExitedAwait": "⚠️ Agent process (PID %d) has exited but its result is still pending — %s",

	// Stage 2: work folder lifecycle and resume log messages (mainmodel_work.go).
	"work.attachCopyFail":        "⚠️ Could not copy the attached plan into the work folder: %v",
	"work.dirCreateFail":         "⚠️ Work folder creation failed — continuing with the original plan path: %v",
	"work.cleanupFail":           "⚠️ Work folder cleanup failed: %v",
	"work.cleanupDone":           "🧹 %s — work folder cleanup: %s",
	"work.cleanupKeepFinal":      "⚠️ TEMP work folder with final files is kept (only temp files cleaned): %s",
	"work.stateReadFail":         "⚠️ Cannot read work.json — skipping the step completion record: %v",
	"work.nextStagesIgnored":     "ℹ️ next_stages of this step's plan is not reflected in the work stage list",
	"work.stateSaveFail":         "⚠️ work.json save failed: %v",
	"work.finalizeFail":          "⚠️ Work folder finalization failed (TEMP name kept): %v",
	"work.renameFail":            "⚠️ Plan rename failed (original name kept): %v",
	"work.stateUpdateFail":       "⚠️ work.json update failed: %v",
	"work.resumeLink":            "🔗 Resuming work: %s — your input is appended as [extra instructions].",
	"work.resumeFail":            "⚠️ Cannot resume the work: %v",
	"work.alreadyDone":           "⚠️ Already finished work: %s",
	"work.noRemainingStages":     "⚠️ Work with no remaining stages: %s",
	"work.resumeStartK":          "▶️ Resuming work: %s — stage %d/%d",
	"work.resumeStart1":          "▶️ Resuming work: %s — stage 1",
	"work.stageDone":             "✅ Stage %d/%d done: %s",
	"work.nextStage":             "Next: stage %d — %s",
	"work.bannerActive":          "📌 Active work: %s (%d/%d done) — stage %d via /next or alt+n",
	"work.bannerFinishHint":      " · finish with /works",
	"work.listReadFail":          "⚠️ Cannot read the work list: %v",
	"work.noneActive":            "ℹ️ No active work",
	"work.pickerPlannedSep":      "── Plan-only work ──",
	"work.pickerInterruptedSep":  "── Interrupted work ──",
	"work.labelPlanned":          "%s (plan only)",
	"work.pickerItemProgress":    "%s (%d/%d done)",
	"work.pickerItemInterrupted": "%s (interrupted)",
	"work.pickerTitle":           "📌 Resume work (↑/↓ select · Enter resume · x twice to finish · d twice to complete · Esc close)",
	"work.finishConfirm":         "⚠️ Finish work: %s — press x once more to finish (any other key cancels).",
	"work.markDoneConfirm":       "⚠️ Complete work: %s — press d once more to skip the remaining stages and mark complete (any other key cancels).",
	"work.finishFail":            "⚠️ Work finish failed: %v",
	"work.finishDone":            "🛑 Work finished: %s",
	"work.markDoneFail":          "⚠️ Work completion failed: %v",
	"work.markDoneDone":          "✅ Work marked complete: %s (%d stages skipped)",

	// Stage 2: PLAN mode, attach picker and one-shot BUILD (mainmodel_plan.go).
	"plan.attachDetached":    "📎 Attachment detached.",
	"plan.modeSaveFail":      "⚠️ Mode save failed (applies to this run only): %v",
	"plan.modePlan":          "🔁 Mode: PLAN (plan writing only)",
	"plan.modeBuild":         "🔁 Mode: BUILD",
	"plan.saveCleanedFail":   "⚠️ Cleaned plan save failed (original kept): %v",
	"plan.title":             "📋 Plan: %s",
	"plan.readFailSkip":      "⚠️ Cannot read the plan — skipping the save: %v",
	"plan.saved":             "📝 Plan saved: %s",
	"plan.notifySavedBody":   "Plan saved: %s",
	"plan.done":              "🎉 PLAN complete. Plan: %s",
	"plan.attachLog":         "📎 Attached: %s",
	"plan.attachReadErr":     "cannot read the plan",
	"plan.attachOversizeErr": "attachment too large: %s %d bytes (max %d bytes)",
	"plan.listReadFail":      "⚠️ Cannot read the plan list: %v",
	"plan.attachDetachItem":  "(detach attachment)",
	"plan.attachNone":        "📂 No PLAN documents to attach.",
	"plan.attachPickerTitle": "📎 PLAN document to attach (↑/↓ select · Enter attach · Esc cancel)",
	"plan.attachFail":        "⚠️ Attach failed: %s",
	"plan.oneShotBuild":      "🛠️ Implementing this task only as BUILD. Enter an additional requirement or press Enter to start now (Esc/alt+p cancels).",
	"plan.oneShotCancelled":  "↩️ Continue-with-BUILD cancelled.",

	// Stage 2: knowledge retrieval and curator log messages (mainmodel_knowledge.go).
	"kb.storeWarn":               "⚠️ Knowledge store: %s",
	"kb.attachQueryFail":         "⚠️ Attached-plan knowledge lookup failed — searching without exclusions: %v",
	"kb.embedServerDown":         "⚠️ Embedding server unresponsive — keyword search is used for the rest of this task",
	"kb.referenced":              "📚 Referencing %d past knowledge items (project %d, common %d, %s)",
	"kb.searchFail":              "⚠️ Knowledge search failed — proceeding without references this step: %v",
	"kb.toggleOff":               "📚 Knowledge references for this task: off (alt+k to turn on)",
	"kb.toggleOn":                "📚 Knowledge references for this task: on",
	"kb.saveFail":                "⚠️ Project knowledge save failed: %v",
	"kb.savedCount":              "📚 %d project knowledge items saved",
	"kb.curatorRunning":          "📚 Curating knowledge candidates (background)",
	"kb.curatorAdded":            "📚 %d knowledge candidates added — review with dev-flow knowledge review",
	"kb.curatorUsageLimitSuffix": " (usage limit)",
	"kb.curatorFail":             "⚠️ Curator failed — candidates skipped (re-extract: dev-flow knowledge extract %s)%s",

	// Stage 2: commit review UI log messages (mainmodel_commit.go).
	"commit.diffTitle":   "🔍 diff (alt+d/Esc close)",
	"commit.noChanges":   "no changes",
	"commit.messageEdit": "✏️ Commit message:",

	// Stage 2: per-role CLI picker labels (mainmodel_agents.go).
	"agents.userConfig":      "%s (user config)",
	"agents.pickerTitle":     "🔧 Per-role CLI (↑/↓ select · Enter next · Esc close)",
	"agents.currentSuffix":   " (current)",
	"agents.keepCurrent":     "(keep current setting)",
	"agents.rolePickerTitle": "🔧 %s CLI selection (Enter save · Esc back)",
	"agents.saveFail":        "⚠️ CLI setting save failed: %v",
	"agents.saved":           "🔧 %s → %s (saved to .dev-flow/config.json, applied from the next run)",

	// Stage 2: fallback agent switch notices (mainmodel_fallback.go).
	"fallback.rolePlanner":      "plan writing",
	"fallback.runFail":          "⚠️ Cannot run the fallback agent %s: %s",
	"fallback.allUnavailable":   "no fallback agents available — %s",
	"fallback.causeUsageLimit":  "usage limit exceeded",
	"fallback.causeOverloaded":  "server overload",
	"fallback.causeUnavailable": "fallback agent unavailable",
	"fallback.notice":           "🔀 %s: %s — switching to %s (%d/%d): %s",
	"takeover.hint":             "🔀 [Continue with %s] keeps the changed files and carries on this step (this task only).",
	"takeover.notInstalled":     "⚠️ Cannot switch: %s, used for planning, is not installed.",
	"takeover.notice":           "🔀 Builder: switching from %s to %s and carrying on (this task only).",

	// Stage 2: execution status suffix (internal/model/progress.go).
	"progress.statusElapsed":    "elapsed %s",
	"progress.statusNoOutput":   "%s · no output",
	"progress.statusLastOutput": "%s · last output %s ago",

	// Stage 2: next_stages parse warnings (internal/workflow/work.go).
	"work.parseWarnJsonFail": "cannot parse the plan JSON — ignoring next_stages: %s",
	"work.parseWarnNoTitle":  "next_stages[%d]: title not found — skipped",

	// Stage 2: HITL knowledge reference list (internal/knowledge/format.go).
	"kb.hitlHeader":     "📚 Past knowledge to reference for this task (numeric/letter keys toggle exclusion before passing to Builder/Verifier):",
	"kb.kindPlan":       "project·plan",
	"kb.kindResult":     "project·result",
	"kb.kindFailureFix": "project·fix history",
	"kb.kindRule":       "common·rule",
	"kb.kindBuildFix":   "common·build fix",

	// Stage 3: `dev-flow clean` subcommand (internal/cleancli/cli.go).
	"clean.usage": `Usage: dev-flow clean [options]

Cleans up .dev-flow runtime artifacts. The default is a preview — nothing is deleted.

Options:
  --yes              Actually deletes the items shown in the preview
  --older-than Nd    Overrides the age threshold to N days for this run only (execution logs · temp plans)
  --all-logs         Targets every execution log except the recent ones protected by KeepRecent
  --force            Proceeds with deletion even if another dev-flow run is alive

Targets: old execution logs (logs/executions), orphaned TEMP plans and raw dumps
(plans/), error log rotation (dev-flow-error.log). Retention follows the config
retention settings (defaults: execution logs 30 days · 200 files · 200MB · keep
recent 20, TEMP 14 days).
Protected: git-tracked files, execution logs and plans referenced by the session
(state.json), knowledge.db · config.json · mode · state.json · sessions/ are never
deleted.
Exit codes: 0=success or nothing to clean, 1=delete failed or refused, 2=usage error`,
	"clean.flagYes":            "Actually deletes the items shown in the preview",
	"clean.flagOlderThan":      "Overrides the age threshold to N days for this run only (e.g. 7d)",
	"clean.flagAllLogs":        "Targets every execution log except the recent ones protected by KeepRecent",
	"clean.flagForce":          "Proceeds even if another dev-flow run is alive",
	"clean.unknownArg":         "Unknown argument: %s\n\n%s\n",
	"clean.olderThanInvalid":   "Invalid --older-than format: %q (e.g. 7d)\n\n%s\n",
	"clean.cwdFail":            "Failed to get the working directory: %v\n",
	"clean.sessionReadFail":    "Failed to read session state (continuing without protection): %v\n",
	"clean.planFail":           "Failed to plan the cleanup: %v\n",
	"clean.prevAlive":          "⚠️ Another dev-flow run may still be alive (PID %d). Make sure it has exited or use --force.\n",
	"clean.applyFail":          "Failed to apply the cleanup: %v\n",
	"clean.catExecutions":      "execution logs",
	"clean.catCurator":         "curator logs",
	"clean.catTempPlan":        "temp plans (TEMP)",
	"clean.catRawDump":         "raw dumps",
	"clean.reasonAge":          "age exceeded",
	"clean.reasonCount":        "count exceeded",
	"clean.reasonTotal":        "size exceeded",
	"clean.nothingToDo":        "Nothing to clean.",
	"clean.previewTitle":       "🧹 .dev-flow cleanup preview — nothing is deleted (run with --yes)",
	"clean.previewCategory":    "\n%s: %d items (%s)\n",
	"clean.previewDirSuffix":   "/ (entire folder)",
	"clean.previewItem":        "  %s (%s, %s)\n",
	"clean.previewRotate":      "\nError log rotation: %s (%s) → one .1 backup\n",
	"clean.previewTotal":       "\nTotal: %d items (%s)\n",
	"clean.reportDone":         "🧹 Cleanup complete: %d items (%s)",
	"clean.reportRotateSuffix": " · error log rotation",
	"clean.reportDeleteFail":   "⚠️ Delete failed: %s: %v\n",

	// Stage 3: `dev-flow version` / `dev-flow update` subcommands (internal/updatecli/cli.go).
	"update.versionUsage": `Usage: dev-flow version [--check]

Prints version information. With --check it ignores the cache and checks the
remote latest version immediately (exit codes: 0=latest/unknown, 10=update
available, 1=error).`,
	"update.usage": `Usage: dev-flow update [options]

Options:
  --check            Check only, do not apply (exit code 10=update available)
  --yes              Skips the y/N confirmation before applying
  --channel string   commit | release (default: config value)

The commit channel fast-forward merges the source repository and rebuilds via
install.sh. The release channel downloads a GitHub Release asset and replaces
the executable.`,
	"update.unknownCommand":      "Unknown command: %s\n\n%s\n%s\n",
	"update.flagCheck":           "Ignore the cache and check the remote latest version immediately",
	"update.unknownArg":          "Unknown argument: %s\n%s\n",
	"update.sourceLabel":         "  source: %s\n",
	"update.repoLabel":           "  repo: %s (branch %s, channel %s)\n",
	"update.lastChecked":         "  last checked: %s — %s → %s (%s)\n",
	"update.checkFail":           "Version check failed: %v\n",
	"update.statusLatest":        "You are on the latest version (%s, %s).\n",
	"update.statusBehind":        "Update available: %s → %s\n",
	"update.statusBehindHint":    "Run 'dev-flow update' to update.\n",
	"update.statusDifferent":     "Commits diverge: %s ↔ %s — cannot tell which one is ahead.\n",
	"update.statusDifferentHint": "Set update.sourceDir to the source repository path for an exact comparison.\n",
	"update.statusUnknown":       "Could not compare: the local build version is unknown (built without ldflags).",
	"update.statusUnknownLatest": "Remote latest: %s (%s)\n",
	"update.flagCheckOnly":       "Check only, do not apply",
	"update.flagYes":             "Skips the confirmation prompt before applying",
	"update.unknownChannel":      "Unknown channel: %s (commit | release)\n%s\n",
	"update.noRelease":           "No release is available — use channel=commit.",
	"update.applyFail":           "Update failed: %v\n",

	// Stage 3: `dev-flow knowledge` subcommand (internal/knowledgecli/cli.go).
	"kbcli.usage": `Usage: dev-flow knowledge <command> [options]

Commands:
  list [--scope project|global|all] [--status pending|approved|rejected|deferred]
                          List stored knowledge (default: all scopes · all statuses)
  add --kind rule|build_fix [--tags a,b] --title T --body B
                          Add shared knowledge in approved status
  remove <id>            Remove an entry by ID (full ID or unique prefix of 8+ chars)
  backfill               Load completed plans under .dev-flow/plans as project knowledge
  reindex                Embed approved entries that lack embeddings
  extract <plan path>    Re-extract knowledge candidates from a stored Curator input
  review                 Review shared knowledge candidates (TUI)
  help                   Show this help
`,
	"kbcli.unknownCommand":       "Unknown command: %s\n\n%s",
	"kbcli.reviewLoadFail":       "Failed to load the review candidates: %v\n",
	"kbcli.reviewTuiFail":        "Review TUI error: %v\n",
	"kbcli.scopeInvalid":         "--scope must be one of project, global, all",
	"kbcli.statusInvalid":        "--status must be one of pending, approved, rejected, deferred",
	"kbcli.listFail":             "Failed to list entries: %v\n",
	"kbcli.flagTags":             "Comma-separated tags",
	"kbcli.flagTitle":            "Title",
	"kbcli.flagBody":             "Body",
	"kbcli.kindInvalid":          "--kind must be rule or build_fix",
	"kbcli.titleBodyRequired":    "--title and --body are required",
	"kbcli.addFail":              "Failed to add: %v\n",
	"kbcli.added":                "Added: %s\n",
	"kbcli.merged":               "Merged into an existing entry: %s\n",
	"kbcli.suppressed":           "Not added: this entry was rejected before",
	"kbcli.embedFail":            "Embedding failed (keyword search still works): %v\n",
	"kbcli.removeUsage":          "Usage: dev-flow knowledge remove <id>",
	"kbcli.idTooShort":           "ID must be at least %d characters\n",
	"kbcli.lookupFail":           "Failed to look up: %v\n",
	"kbcli.removeFail":           "Failed to remove: %v\n",
	"kbcli.removed":              "Removed: %s\n",
	"kbcli.backfillFail":         "Backfill failed: %v\n",
	"kbcli.backfillDone":         "Added %d · skipped %d\n",
	"kbcli.reindexDisabled":      "Embedding is disabled (rag.embedding.enabled=false) — nothing to reindex",
	"kbcli.reindexListFail":      "Failed to list reindex targets: %v\n",
	"kbcli.reindexEmbedFail":     "Embedding failed for %s: %v\n",
	"kbcli.reindexDone":          "Reindex complete: %d succeeded · %d failed\n",
	"kbcli.extractUsage":         "Usage: dev-flow knowledge extract <plan path>",
	"kbcli.curatorInputFail":     "Cannot read the Curator input (%s): %v\n",
	"kbcli.curatorNotConfigured": "The curator agent is not configured (agents.curator)",
	"kbcli.curatorFail":          "Curator failed: %v\n",
	"kbcli.curatorRawLog":        "Raw output: %s\n",
	"kbcli.curatorExitCode":      "exit code %d",
	"kbcli.extractDone":          "Added %d · merged %d · suppressed %d\n",
	"kbcli.idNotFound":           "ID not found: %s",
	"kbcli.idAmbiguous":          "ID prefix is ambiguous (%d matches): %s — type more characters",

	// Stage 3: knowledge review TUI (internal/knowledgecli/review.go).
	"review.noStore":          "no global store",
	"review.titlePrompt":      "Title: ",
	"review.tagsPrompt":       "Tags (comma): ",
	"review.saveFail":         "Save failed: %v",
	"review.resetSuspectFail": "Failed to reset the suspect count: %v",
	"review.embedFail":        "Embedding failed (approval kept, keyword search still works): %v",
	"review.emptyTitleBody":   "Title and body cannot be empty",
	"review.help":             "[a]approve [e]edit then approve [r]reject [d]defer [←/→]move [q]quit",
	"review.empty":            "No candidates to review\n\n",
	"review.quitHint":         "[q]quit",
	"review.doneAll":          "Reviewed all candidates (%d)\n\n%s\n",
	"review.prevQuitHint":     "[←]prev [q]quit",
	"review.metaLine":         "kind %s · status %s · occ %d · suspect %d · tags %s",
	"review.usageLine":        "used by tasks: %d · passed: %d (without a failure: %d) · counted since %s",
	"review.usageNone":        "no use recorded (tasks from earlier versions are not counted)",
	"review.sourceLine":       "source: project %s · plan %s · log %s",
	"review.editHelp":         "[Tab]next field [ctrl+s]save·approve [esc]cancel",
	"review.tagsHelp":         "Check the tags — [Enter]approve [esc]cancel",
}
