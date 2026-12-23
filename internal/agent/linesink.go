package agent

// LineSink is the receiver contract for an agent's output-line stream
// (Stage4 execution log). Raw is the unprocessed original line and Display
// is the cleaned line for on-screen display — brief 3.10 "separate raw
// output from the cleaned output for display". The events package
// provides the implementation (avoids an agent→events dependency —
// Pre-flight Ruling 1).
type LineSink interface {
	RawLine(line string)
	DisplayLine(line string)
}

// emitLine forwards the raw and cleaned lines to the sinks. Sink failures
// never affect the agent execution or the UI (logging is best-effort).
func emitLine(sinks []LineSink, raw string, display string) {
	for _, s := range sinks {
		if s == nil {
			continue
		}
		s.RawLine(raw)
		if display != "" {
			s.DisplayLine(display)
		}
	}
}
