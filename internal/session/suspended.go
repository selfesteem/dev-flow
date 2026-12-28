package session

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Suspended sessions. Stopping a task ([중단]) clears state.json so that a new
// task can start, but the stage it stopped at must survive: a copy of the
// session is kept per work folder until the work is continued or ended.

// SuspendedDir holds one session file per stopped work (never committed).
const SuspendedDir = ".dev-flow/sessions"

// NewSuspendedRepository is the store of the suspended session of the work
// folder workDir. An empty dir means the current directory.
func NewSuspendedRepository(dir, workDir string) Repository {
	r := NewJSONFileRepository(dir).(*fileRepo)
	r.file = filepath.Join(SuspendedDir, filepath.Base(workDir)+".json")
	return r
}

// ListSuspended returns every readable suspended session, newest first.
func ListSuspended(dir string) []Session {
	ents, err := os.ReadDir(filepath.Join(dir, SuspendedDir))
	if err != nil {
		return nil
	}
	var out []Session
	for _, e := range ents {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !e.Type().IsRegular() {
			continue
		}
		if s, found, err := NewSuspendedRepository(dir, name).Load(); err == nil && found && s.Work != nil {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt > out[j].UpdatedAt })
	return out
}
