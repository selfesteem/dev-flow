package rag

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

// Kind is the kind of a knowledge entry.
type Kind string

const (
	KindPlan       Kind = "plan"
	KindResult     Kind = "result"
	KindFailureFix Kind = "failure_fix"
	KindRule       Kind = "rule"
	KindBuildFix   Kind = "build_fix"
)

// Status is the approval status of an entry.
type Status string

const (
	StatusPending  Status = "pending"
	StatusApproved Status = "approved"
	StatusRejected Status = "rejected"
	StatusDeferred Status = "deferred"
)

// Source is where an entry was observed.
type Source struct {
	Project string    `json:"project"`
	Plan    string    `json:"plan"`
	ExecLog string    `json:"exec_log"`
	At      time.Time `json:"at"`
}

// Entry is a single item in the knowledge store.
type Entry struct {
	ID          string
	Kind        Kind
	Status      Status
	Title, Body string
	// SearchText is the text used for keyword (FTS·LIKE) indexing and
	// embedding. It carries only the meaningful content so that labels and
	// boilerplate in the injected body (Body) do not surface in searches.
	// When empty, Title+"\n"+Body is used.
	SearchText   string
	Tags         []string
	Sources      []Source
	Occurrences  int
	SuspectCount int
	Fingerprint  string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	ApprovedAt   *time.Time
}

// AddOutcome is the outcome type of Store.Add.
type AddOutcome int

const (
	// AddCreated: a new entry was created.
	AddCreated AddOutcome = iota
	// AddMerged: merged into an entry with the same fingerprint
	// (occurrences++, source appended).
	AddMerged
	// AddSuppressed: not stored because a rejected entry with the same
	// fingerprint exists.
	AddSuppressed
)

// Fingerprint builds a deduplication hash (16 hex chars) from kind and the
// normalized title.
func Fingerprint(kind Kind, title string) string {
	norm := strings.Join(strings.Fields(strings.ToLower(title)), " ")
	sum := sha256.Sum256([]byte(string(kind) + "\x00" + norm))
	return hex.EncodeToString(sum[:])[:16]
}

// newEntryID generates a 16-byte hex ID from crypto/rand.
func newEntryID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		sum := sha256.Sum256([]byte(time.Now().String()))
		return hex.EncodeToString(sum[:16])
	}
	return hex.EncodeToString(b)
}
