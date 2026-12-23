package session_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/selfesteem/dev-flow/internal/session"
	"github.com/selfesteem/dev-flow/internal/workflow"
)

func TestSessionKnowledgeRoundTrip(t *testing.T) {
	dir := t.TempDir()
	repo := session.NewJSONFileRepository(dir)
	k := &workflow.KnowledgeState{
		Refs:          []workflow.KnowledgeRef{{ID: "a", Scope: "global", Kind: "rule", Title: "t", Score: 0.5, Stages: []string{"builder"}}},
		Excluded:      []string{"a"},
		SuspectMarked: []string{"b"},
		Failures:      []string{"f"},
		Disabled:      true,
	}
	if err := repo.Save(session.Session{Stage: "builder", Knowledge: k}); err != nil {
		t.Fatal(err)
	}
	got, ok, err := repo.Load()
	if err != nil || !ok {
		t.Fatal(err, ok)
	}
	if !reflect.DeepEqual(got.Knowledge, k) {
		t.Fatalf("%+v", got.Knowledge)
	}

	old := filepath.Join(t.TempDir(), "old")
	if err := os.MkdirAll(filepath.Join(old, ".dev-flow"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, session.StateFileName), []byte(`{"stage":"builder","requirement":"r"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s, ok, err := session.NewJSONFileRepository(old).Load()
	if err != nil || !ok || s.Knowledge != nil {
		t.Fatal(err, ok, s.Knowledge)
	}
}
