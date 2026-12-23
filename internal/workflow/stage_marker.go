package workflow

import (
	"regexp"
	"strconv"
)

// Stage marker parser — the Architect prompt instructs the summary of a
// multi-stage plan to end with a stage marker (ko '전체 N단계 중 K단계',
// en 'Stage K of N'). The two language prompts use different notations, so
// the parser recognizes both. There is no caller reading this marker yet —
// this is a helper for reading stage-progress info from a summary (plan and
// knowledge-ingest integration comes later).

// stageMarkerRe finds both stage-marker formats. Capture groups: 1,2 =
// K,N of 'Stage K of N' / 3,4 = N,K of '전체 N단계 중 K단계'. The English
// form is matched case-insensitively.
var stageMarkerRe = regexp.MustCompile(`(?i)(?:stage\s+(\d+)\s+of\s+(\d+))|(?:전체\s*(\d+)\s*단계\s*중\s*(\d+)\s*단계)`)

// ParseStageMarker interprets the stage marker in a plan summary and
// returns (k, n, ok). It recognizes both '전체 N단계 중 K단계' and
// 'Stage K of N' (case-insensitive). No marker yields ok=false. When
// several markers appear the first wins, and only ASCII digits are allowed
// (the parser does not validate — whether k>n is up to the caller).
func ParseStageMarker(summary string) (k, n int, ok bool) {
	m := stageMarkerRe.FindStringSubmatch(summary)
	if m == nil {
		return 0, 0, false
	}
	ks, ns := m[1], m[2]
	if ks == "" { // '전체 N단계 중 K단계' — N comes first
		ns, ks = m[3], m[4]
	}
	k, _ = strconv.Atoi(ks)
	n, _ = strconv.Atoi(ns)
	return k, n, true
}
