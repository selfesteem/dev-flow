package rag

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Query is the search condition. Empty Kinds/Statuses skip those filters,
// and Limit<=0 returns every match.
type Query struct {
	Text       string
	Kinds      []Kind
	Statuses   []Status
	Limit      int
	ExcludeIDs []string
}

// Result is a single search hit. Score is in [0,1).
type Result struct {
	Entry Entry
	Score float64
}

// maxQueryTokens caps the distinct tokens used from a query (after stopword
// removal, in order of appearance). Even a full Verifier dump fed in as the
// query stays under the SQL expression depth limit (1000), and the score
// does not inflate just from token count.
const maxQueryTokens = 32

// stopwords are common two-syllable Korean words dropped from queries. They
// appear in nearly every requirement/feedback and overlap the labels of
// stored bodies ("결과:", "요약:" and the like), pulling in unrelated items,
// so they are not used as a meaning signal. Keep the list small.
var stopwords = map[string]bool{
	"수정": true, "추가": true, "개선": true, "검증": true, "결과": true, "기능": true,
	"버그": true, "구현": true, "작업": true, "처리": true, "변경": true, "적용": true,
	"확인": true, "테스트": true, "문제": true, "오류": true, "해결": true, "요청": true,
	"이슈": true, "근거": true, "요약": true, "시도": true, "통과": true, "실패": true,
	"재시도": true,
}

// tokenize splits a query into per-character/digit tokens. One-rune tokens
// and stopwords are dropped, duplicates removed, and at most maxQueryTokens
// are kept in order of appearance.
// long is 3+ runes (FTS trigram); short is 2 runes (LIKE assist matching).
func tokenize(text string) (long, short []string) {
	seen := map[string]bool{}
	n := 0
	for _, tok := range strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if n >= maxQueryTokens {
			break
		}
		if seen[tok] || stopwords[tok] {
			continue
		}
		seen[tok] = true
		switch rc := utf8.RuneCountInString(tok); {
		case rc >= 3:
			long = append(long, tok)
			n++
		case rc == 2:
			short = append(short, tok)
			n++
		}
	}
	return long, short
}

func (q Query) filter(alias string) (string, []any) {
	var conds []string
	var args []any
	if len(q.Kinds) > 0 {
		conds = append(conds, alias+".kind IN ("+placeholders(len(q.Kinds))+")")
		for _, k := range q.Kinds {
			args = append(args, string(k))
		}
	}
	if len(q.Statuses) > 0 {
		conds = append(conds, alias+".status IN ("+placeholders(len(q.Statuses))+")")
		for _, st := range q.Statuses {
			args = append(args, string(st))
		}
	}
	if len(q.ExcludeIDs) > 0 {
		conds = append(conds, alias+".id NOT IN ("+placeholders(len(q.ExcludeIDs))+")")
		for _, id := range q.ExcludeIDs {
			args = append(args, id)
		}
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " AND " + strings.Join(conds, " AND "), args
}

// SearchKeyword keyword-searches search_text with FTS5 (trigram) plus LIKE
// assist matching for short tokens. Entries hit only by short (2-rune)
// tokens score only when two or more distinct short tokens match (keeps a
// single shared word from pulling in unrelated items). Entries with score 0
// are not returned. Filters are applied in SQL, results are sorted by Score
// descending, then Limit is applied.
func (s *Store) SearchKeyword(q Query) ([]Result, error) {
	long, short := tokenize(q.Text)
	if len(long) == 0 && len(short) == 0 {
		return nil, nil
	}
	filt, fargs := q.filter("e")
	longScore := map[string]float64{}
	shortHits := map[string]float64{}
	byID := map[string]Entry{}

	collect := func(query string, args []any, into map[string]float64) error {
		rows, err := s.db.Query(query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			e, r, err := scanEntryScore(rows)
			if err != nil {
				return err
			}
			byID[e.ID] = e
			into[e.ID] += r
		}
		return rows.Err()
	}

	if len(long) > 0 {
		quoted := make([]string, len(long))
		for i, t := range long {
			quoted[i] = `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
		}
		args := append([]any{strings.Join(quoted, " OR ")}, fargs...)
		err := collect(`SELECT `+prefixed("e", entryCols)+`, -bm25(entries_fts) FROM entries_fts
			JOIN entries e ON e.rowid = entries_fts.rowid
			WHERE entries_fts MATCH ?`+filt, args, longScore)
		if err != nil {
			return nil, err
		}
	}

	if len(short) > 0 {
		var parts []string
		var args []any
		for _, t := range short {
			parts = append(parts, `(e.search_text LIKE ?)`)
			args = append(args, "%"+t+"%")
		}
		// Count the distinct short tokens that matched.
		expr := strings.Join(parts, " + ")
		args = append(args, args...)
		args = append(args, fargs...)
		err := collect(`SELECT `+prefixed("e", entryCols)+`, (`+expr+`) FROM entries e
			WHERE (`+strings.Join(parts, " OR ")+`)`+filt, args, shortHits)
		if err != nil {
			return nil, err
		}
	}

	out := make([]Result, 0, len(byID))
	for id, e := range byID {
		r, longHit := longScore[id]
		if r < 0 {
			r = 0
		}
		// Short-token assist score: 0.5 per token. When only short tokens
		// matched, count it only at 2+.
		if hits := shortHits[id]; hits > 0 && (longHit || hits >= 2) {
			r += 0.5 * hits
		}
		if r <= 0 {
			continue
		}
		out = append(out, Result{Entry: e, Score: r / (r + 1)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Entry.ID < out[j].Entry.ID
	})
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

type scoreScanner struct {
	r     scanner
	score *float64
}

func (w scoreScanner) Scan(dest ...any) error { return w.r.Scan(append(dest, w.score)...) }

func scanEntryScore(r scanner) (Entry, float64, error) {
	var score float64
	e, err := scanEntry(scoreScanner{r, &score})
	return e, score, err
}

// prefixed prefixes a comma-separated column list with a table alias.
func prefixed(alias, cols string) string {
	parts := strings.Split(cols, ",")
	for i, c := range parts {
		parts[i] = alias + "." + strings.TrimSpace(c)
	}
	return strings.Join(parts, ", ")
}
