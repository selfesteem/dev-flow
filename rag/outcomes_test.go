package rag

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func statsOf(t *testing.T, s *Store, id string) (VerificationStats, bool) {
	t.Helper()
	all, err := s.VerificationStats()
	if err != nil {
		t.Fatal(err)
	}
	st, ok := all[id]
	return st, ok
}

func wantStats(t *testing.T, s *Store, id string, used, passed, clean int) {
	t.Helper()
	st, ok := statsOf(t, s, id)
	if !ok || st.Used != used || st.Passed != passed || st.Clean != clean {
		t.Fatalf("stats = %+v (recorded=%v), want used %d passed %d clean %d", st, ok, used, passed, clean)
	}
	if st.Since.IsZero() {
		t.Error("Since is zero")
	}
}

func record(t *testing.T, s *Store, work string, passed bool, ids ...string) {
	t.Helper()
	if err := s.RecordOutcome(work, ids, passed); err != nil {
		t.Fatal(err)
	}
}

func TestRecordOutcomeCountsEachTaskOnce(t *testing.T) {
	s := openTemp(t)
	record(t, s, "clean", true, "r")
	wantStats(t, s, "r", 1, 1, 1)

	record(t, s, "retried", false, "r")
	record(t, s, "retried", false, "r")
	wantStats(t, s, "r", 2, 1, 1)
	record(t, s, "retried", true, "r")
	wantStats(t, s, "r", 2, 2, 1)

	record(t, s, "abandoned", false, "r")
	wantStats(t, s, "r", 3, 2, 1)

	// A resumed session may verify a passed task again.
	record(t, s, "clean", true, "r")
	wantStats(t, s, "r", 3, 2, 1)
	record(t, s, "clean", false, "r")
	wantStats(t, s, "r", 3, 1, 0)
}

func TestRecordOutcomeAppliesResultToWholeTask(t *testing.T) {
	s := openTemp(t)
	record(t, s, "w", false, "old")
	record(t, s, "other", false, "old")
	record(t, s, "w", true, "added") // "old" no longer fits the prompt, "added" joined on the retry
	wantStats(t, s, "old", 2, 1, 0)
	wantStats(t, s, "added", 1, 1, 1)
}

func TestRecordOutcomeWithoutTaskID(t *testing.T) {
	s := openTemp(t)
	record(t, s, "", true, "r")
	if _, ok := statsOf(t, s, "r"); ok {
		t.Error("recorded without a task id")
	}
}

func TestRemoveDeletesOutcomes(t *testing.T) {
	s := openTemp(t)
	e, _, err := s.Add(newEntry(KindRule, "gone"))
	if err != nil {
		t.Fatal(err)
	}
	record(t, s, "w", true, e.ID, "kept")
	if err := s.Remove(e.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := statsOf(t, s, e.ID); ok {
		t.Error("outcomes of a removed entry remain")
	}
	wantStats(t, s, "kept", 1, 1, 1)
}

// A DB written before outcomes existed keeps its entries and suspect counts,
// and its past tasks are reported as unrecorded rather than as not passed.
func TestOpenDBWithoutOutcomes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	e, _, err := s.Add(newEntry(KindRule, "old rule"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.IncrementSuspect([]string{e.ID}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordInjection("sess_1", "builder", []string{e.ID}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE verification_outcomes`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	for i := 0; i < 2; i++ {
		s, err = Open(path)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		if g, ok, err := s.Get(e.ID); err != nil || !ok || g.SuspectCount != 1 {
			t.Fatalf("entry after upgrade: %+v ok=%v err=%v", g, ok, err)
		}
		if i == 0 {
			if st, ok := statsOf(t, s, e.ID); ok {
				t.Fatalf("past tasks reported as recorded: %+v", st)
			}
			record(t, s, "w", true, e.ID)
		}
		wantStats(t, s, e.ID, 1, 1, 1)
		s.Close()
	}
}

func TestNeedsReview(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		legacy, failed, unfailed int
		want                     bool
	}{
		{"3 of 5 failed", 0, 3, 2, true},
		{"3 of 12 failed", 0, 3, 9, false},
		{"exactly a third", 0, 3, 6, true},
		{"just under a third", 0, 3, 7, false},
		{"all failed but only 2", 0, 2, 0, false},
		{"old failures without records", 3, 0, 0, true},
		{"old failures at a third", 3, 0, 6, true},
		{"old failures outweighed by passes", 3, 0, 7, false},
		{"old and new failures add up", 2, 1, 0, true},
		{"old and new failures outweighed", 2, 1, 7, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := openTemp(t)
			e := newEntry(KindRule, "r")
			e.Status = StatusApproved
			e, _, err := s.Add(e)
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(3 * time.Millisecond)
			suspect := func() {
				if err := s.IncrementSuspect([]string{e.ID}); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < tc.legacy; i++ {
				suspect()
			}
			for i := 0; i < tc.failed; i++ {
				record(t, s, fmt.Sprintf("f%d", i), false, e.ID)
				record(t, s, fmt.Sprintf("f%d", i), true, e.ID) // passing after a retry is still a failure here
				suspect()
			}
			for i := 0; i < tc.unfailed; i++ {
				record(t, s, fmt.Sprintf("p%d", i), true, e.ID)
			}
			got, err := s.NeedsReview(ReviewMinFailures)
			if err != nil {
				t.Fatal(err)
			}
			if got[e.ID] != tc.want {
				t.Errorf("NeedsReview = %v, want %v", got[e.ID], tc.want)
			}
		})
	}
}

// Re-approval starts a new window: earlier tasks count neither for nor
// against the entry.
func TestNeedsReviewAfterReapproval(t *testing.T) {
	s := openTemp(t)
	e := newEntry(KindRule, "r")
	e.Status = StatusApproved
	e, _, err := s.Add(e)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	for i := 0; i < 20; i++ {
		record(t, s, fmt.Sprintf("old%d", i), true, e.ID)
	}
	time.Sleep(3 * time.Millisecond)
	if err := s.ResetSuspect(e.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	for i := 0; i < 3; i++ {
		got, err := s.NeedsReview(ReviewMinFailures)
		if err != nil || got[e.ID] {
			t.Fatalf("flagged after %d failures (err %v)", i, err)
		}
		record(t, s, fmt.Sprintf("new%d", i), false, e.ID)
		if err := s.IncrementSuspect([]string{e.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.NeedsReview(ReviewMinFailures); err != nil || !got[e.ID] {
		t.Fatalf("not flagged after 3 of 3 failures (err %v)", err)
	}
	wantStats(t, s, e.ID, 23, 20, 20)
	if err := s.SetStatus(e.ID, StatusRejected); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.NeedsReview(ReviewMinFailures); got[e.ID] {
		t.Error("rejected entry flagged")
	}
}
