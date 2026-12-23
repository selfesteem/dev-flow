package rag

import (
	"fmt"
	"time"
)

// VerificationStats summarizes how the tasks an entry was used in fared in
// verification. Every task counts once, however many retries it took.
type VerificationStats struct {
	// Used is the number of tasks that used the entry and got a
	// verification result.
	Used int
	// Passed is how many of them passed in the end, retries included.
	Passed int
	// Clean is how many of the passed ones had no recorded failure while
	// the entry was in use.
	Clean int
	// Since is when the first of these tasks was recorded. Tasks from
	// before outcomes were stored are not part of the counts.
	Since time.Time
}

// RecordOutcome stores the verification result of one task (workID) for the
// entries it used. Calling it again for the same task updates the stored
// result instead of counting the task twice: a failure is remembered, and
// passed always follows the latest result. The latest result also applies to
// entries recorded earlier for the task but no longer listed in ids.
func (s *Store) RecordOutcome(workID string, ids []string, passed bool) error {
	if workID == "" {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	for _, id := range ids {
		if _, err := tx.Exec(`INSERT INTO verification_outcomes(work_id, entry_id, failed, passed, at) VALUES (?,?,?,?,?)
			ON CONFLICT(work_id, entry_id) DO UPDATE SET failed = max(failed, excluded.failed)`,
			workID, id, !passed, passed, now); err != nil {
			return fmt.Errorf("record outcome: %w", err)
		}
	}
	if _, err := tx.Exec(`UPDATE verification_outcomes SET passed=? WHERE work_id=?`, passed, workID); err != nil {
		return fmt.Errorf("record outcome: %w", err)
	}
	return tx.Commit()
}

// VerificationStats returns the stats of every entry that has at least one
// recorded task, keyed by entry id. A missing key means "nothing recorded",
// which is not the same as a zero pass rate.
func (s *Store) VerificationStats() (map[string]VerificationStats, error) {
	rows, err := s.db.Query(`SELECT entry_id, count(*), sum(passed), sum(passed AND NOT failed), min(at)
		FROM verification_outcomes GROUP BY entry_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]VerificationStats{}
	for rows.Next() {
		var id string
		var st VerificationStats
		var since int64
		if err := rows.Scan(&id, &st.Used, &st.Passed, &st.Clean, &since); err != nil {
			return nil, err
		}
		st.Since = time.UnixMilli(since)
		out[id] = st
	}
	return out, rows.Err()
}

// The re-review trigger: an approved entry goes back to review when tasks
// using it failed at least ReviewMinFailures times since its last approval and
// those failures make up at least 1/reviewShareDivisor of the tasks.
const (
	ReviewMinFailures  = 3
	reviewShareDivisor = 3
)

// NeedsReview returns the ids of approved entries that meet the re-review
// trigger with minFailures. It is evaluated on current data, so an entry whose
// later tasks bring the share down stops matching without a review.
//
// suspect_count can hold failures that have no outcome row, because outcomes
// were not stored yet at the time. Each of those counts as one failed task:
// how many tasks passed back then is unknown, so such an entry keeps matching
// on failures alone until enough recorded tasks outweigh them.
func (s *Store) NeedsReview(minFailures int) (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT e.id FROM entries e
		LEFT JOIN verification_outcomes o ON o.entry_id = e.id AND o.at > coalesce(e.approved_at, 0)
		WHERE e.status = 'approved' AND e.suspect_count >= ?
		GROUP BY e.id
		HAVING e.suspect_count * ? >= count(o.work_id) + max(0, e.suspect_count - coalesce(sum(o.failed), 0))`,
		minFailures, reviewShareDivisor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
