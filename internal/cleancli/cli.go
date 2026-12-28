// Package cleancli implements the `dev-flow clean` subcommand (no TUI, the
// same style as knowledge and updatecli). The default action is a preview;
// files are deleted only with --yes. Exit codes: 0 = success or nothing to
// clean, 1 = deletion failed or refused, 2 = usage error.
package cleancli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/events"
	"github.com/selfesteem/dev-flow/internal/housekeeping"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/session"
)

// Run은 clean 서브커맨드를 실행하고 종료 코드를 돌려준다.
func Run(args []string, stdout, stderr io.Writer, cfg config.Config) int {
	fs := flag.NewFlagSet("dev-flow clean", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprintln(stderr, i18n.T("clean.usage")) }
	yes := fs.Bool("yes", false, i18n.T("clean.flagYes"))
	olderThan := fs.String("older-than", "", i18n.T("clean.flagOlderThan"))
	allLogs := fs.Bool("all-logs", false, i18n.T("clean.flagAllLogs"))
	force := fs.Bool("force", false, i18n.T("clean.flagForce"))
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprint(stderr, i18n.T("clean.unknownArg", strings.Join(fs.Args(), " "), i18n.T("clean.usage")))
		return 2
	}
	days, ok := parseOlderThan(*olderThan)
	if !ok {
		fmt.Fprint(stderr, i18n.T("clean.olderThanInvalid", *olderThan, i18n.T("clean.usage")))
		return 2
	}

	// 병합·정규화가 끝난 retention을 쓴다(테스트·직접 호출 대비 재정규화).
	ret, _ := config.NormalizeRetention(cfg.Retention)
	if days > 0 {
		// 이번 실행에 한한 기간 기준 덮어쓰기 — 설정에는 저장하지 않는다.
		ret.Executions.MaxAgeDays = days
		ret.TempPlans.MaxAgeDays = days
	}
	if *allLogs {
		// KeepRecent 보호 외에는 기간·개수·용량 기준을 적용하지 않는다.
		keep := ret.Executions.KeepRecent
		if keep < 1 {
			keep = 1
		}
		ret.Executions.MaxAgeDays = 0
		ret.Executions.MaxTotalMB = 0
		ret.Executions.MaxCount = keep
	}

	root, err := os.Getwd()
	if err != nil {
		fmt.Fprint(stderr, i18n.T("clean.cwdFail", err))
		return 1
	}

	// 세션(state.json)이 참조하는 파일은 보호한다(진행 중·복구 대기 세션).
	s, found, err := session.NewJSONFileRepository("").Load()
	if err != nil {
		fmt.Fprint(stderr, i18n.T("clean.sessionReadFail", err))
	}
	protect := housekeeping.NewProtectSet(root, append(housekeeping.ProtectPathsFromSession(s), housekeeping.ProtectPathsFromSuspended(root)...)...)

	plan, err := housekeeping.Plan(root, ret, time.Now(), protect)
	if err != nil {
		fmt.Fprint(stderr, i18n.T("clean.planFail", err))
		return 1
	}

	if !*yes {
		printPreview(stdout, plan)
		return 0
	}

	// 살아 있는 이전 실행이 있으면 삭제를 거부한다(Linux /proc 판정).
	if !*force && found && session.PreviousAlive(s) {
		fmt.Fprint(stderr, i18n.T("clean.prevAlive", s.LastPid))
		return 1
	}

	rep, err := housekeeping.Apply(plan)
	if err != nil {
		fmt.Fprint(stderr, i18n.T("clean.applyFail", err))
		return 1
	}
	printReport(stdout, rep)
	emitCleanupEvent(root, rep, "manual")
	if len(rep.Errors) > 0 {
		return 1
	}
	return 0
}

// parseOlderThan은 "Nd" 형식(N>=1)을 파싱한다.
func parseOlderThan(v string) (int, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, true // 미지정 — 기본 설정 그대로
	}
	if !strings.HasSuffix(v, "d") {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSuffix(v, "d"))
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

// categoryLabel은 미리보기·보고의 분류 표시 이름이다.
func categoryLabel(cat string) string {
	switch cat {
	case housekeeping.CategoryExecutions:
		return i18n.T("clean.catExecutions")
	case housekeeping.CategoryCurator:
		return i18n.T("clean.catCurator")
	case housekeeping.CategoryTempPlan:
		return i18n.T("clean.catTempPlan")
	case housekeeping.CategoryRawDump:
		return i18n.T("clean.catRawDump")
	}
	return cat
}

func reasonText(reason string) string {
	switch reason {
	case "age":
		return i18n.T("clean.reasonAge")
	case "count":
		return i18n.T("clean.reasonCount")
	case "total":
		return i18n.T("clean.reasonTotal")
	}
	return reason
}

// formatBytes는 사람이 읽는 크기 표기다(housekeeping.FormatBytes 위임).
func formatBytes(n int64) string {
	return housekeeping.FormatBytes(n)
}

func itemsByCategory(items []housekeeping.CleanupItem, cat string) []housekeeping.CleanupItem {
	var out []housekeeping.CleanupItem
	for _, it := range items {
		if it.Category == cat {
			out = append(out, it)
		}
	}
	return out
}

func sumSize(items []housekeeping.CleanupItem) int64 {
	var n int64
	for _, it := range items {
		n += it.Size
	}
	return n
}

// printPreview는 계획을 범주별 개수·용량·파일 목록으로 출력한다(삭제 없음).
func printPreview(w io.Writer, plan housekeeping.CleanupPlan) {
	if len(plan.Items) == 0 && !plan.RotateErrorLog {
		fmt.Fprintln(w, i18n.T("clean.nothingToDo"))
		return
	}
	fmt.Fprintln(w, i18n.T("clean.previewTitle"))
	for _, cat := range []string{
		housekeeping.CategoryExecutions,
		housekeeping.CategoryCurator,
		housekeeping.CategoryTempPlan,
		housekeeping.CategoryRawDump,
	} {
		items := itemsByCategory(plan.Items, cat)
		if len(items) == 0 {
			continue
		}
		fmt.Fprint(w, i18n.T("clean.previewCategory", categoryLabel(cat), len(items), formatBytes(sumSize(items))))
		for _, it := range items {
			path := it.Path
			if it.Dir {
				path += i18n.T("clean.previewDirSuffix")
			}
			fmt.Fprint(w, i18n.T("clean.previewItem", path, formatBytes(it.Size), reasonText(it.Reason)))
		}
	}
	if plan.RotateErrorLog {
		fmt.Fprint(w, i18n.T("clean.previewRotate",
			filepath.ToSlash(filepath.Join(config.DataDir, "logs", "dev-flow-error.log")),
			formatBytes(plan.ErrorLogSize)))
	}
	fmt.Fprint(w, i18n.T("clean.previewTotal", len(plan.Items), formatBytes(sumSize(plan.Items))))
}

// printReport는 적용 결과를 출력한다.
func printReport(w io.Writer, rep housekeeping.Report) {
	if len(rep.Deleted) == 0 && !rep.RotatedErrorLog && len(rep.Errors) == 0 {
		fmt.Fprintln(w, i18n.T("clean.nothingToDo"))
		return
	}
	fmt.Fprint(w, i18n.T("clean.reportDone", len(rep.Deleted), formatBytes(rep.Bytes)))
	if rep.RotatedErrorLog {
		fmt.Fprint(w, i18n.T("clean.reportRotateSuffix"))
	}
	fmt.Fprintln(w)
	for _, e := range rep.Errors {
		fmt.Fprint(w, i18n.T("clean.reportDeleteFail", e.Path, e.Err))
	}
}

// emitCleanupEvent는 삭제 결과를 구조화 이벤트로 남긴다(개수·바이트·트리거).
// 기록은 best-effort다 — 실패해도 정리 결과에 영향을 주지 않는다.
func emitCleanupEvent(root string, rep housekeeping.Report, trigger string) {
	if len(rep.Deleted) == 0 && !rep.RotatedErrorLog {
		return
	}
	sink := events.NewJSONLFileSink(filepath.Join(root, config.LogsDir, "events.jsonl"), 10<<20)
	_ = sink.Emit(events.Event{
		Ts:   time.Now(),
		Type: events.EventCleanupApplied,
		Payload: map[string]string{
			"files":   strconv.Itoa(len(rep.Deleted)),
			"bytes":   strconv.FormatInt(rep.Bytes, 10),
			"trigger": trigger,
			"rotated": strconv.FormatBool(rep.RotatedErrorLog),
		},
	})
}
