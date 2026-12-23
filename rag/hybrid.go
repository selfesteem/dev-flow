package rag

import (
	"context"
	"errors"
	"sort"
)

// SearchMode is the search method actually used.
type SearchMode string

const (
	ModeKeyword SearchMode = "keyword"
	ModeHybrid  SearchMode = "hybrid"
)

// EmbedEntry embeds an entry's search text (SearchText, or title+"\n"+body
// when empty) and stores it.
func (s *Store) EmbedEntry(ctx context.Context, e Entry, emb Embedder) error {
	vecs, err := emb.Embed(ctx, []string{searchTextOf(e)})
	if err != nil {
		return err
	}
	if len(vecs) != 1 || len(vecs[0]) == 0 {
		return errors.New("embed entry: empty vector")
	}
	return s.PutEmbedding(e.ID, emb.Model(), vecs[0])
}

// EmbedQuery embeds a query text once. Callers use it to precompute a
// vector that several searches then share.
func EmbedQuery(ctx context.Context, text string, emb Embedder) ([]float32, error) {
	qv, err := emb.Embed(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	if len(qv) != 1 || len(qv[0]) == 0 {
		return nil, errors.New("embed query: empty vector")
	}
	return qv[0], nil
}

// Search is the keyword + embedding hybrid search. When emb is nil or the
// query embedding fails it falls back to keyword results with a nil error
// (only DB errors are errors).
// Entries with a vector score 0.5*keyword + 0.5*max(cos,0); entries without
// one keep their keyword score.
func (s *Store) Search(ctx context.Context, q Query, emb Embedder) ([]Result, SearchMode, error) {
	if emb == nil || q.Text == "" {
		return s.SearchWithVector(q, "", nil)
	}
	qvec, err := EmbedQuery(ctx, q.Text, emb)
	if err != nil {
		return s.SearchWithVector(q, "", nil)
	}
	return s.SearchWithVector(q, emb.Model(), qvec)
}

// SearchWithVector runs the hybrid search with a precomputed query vector
// (qvec, model). When qvec is empty it does a keyword-only search
// (ModeKeyword). Entries scoring 0 or below are dropped.
func (s *Store) SearchWithVector(q Query, model string, qvec []float32) ([]Result, SearchMode, error) {
	kwQ := q
	kwQ.Limit = 0
	kw, err := s.SearchKeyword(kwQ)
	if err != nil {
		return nil, ModeKeyword, err
	}
	limit := func(r []Result) []Result {
		if q.Limit > 0 && len(r) > q.Limit {
			return r[:q.Limit]
		}
		return r
	}
	if len(qvec) == 0 || q.Text == "" {
		return limit(kw), ModeKeyword, nil
	}

	vecs, err := s.Embeddings(model)
	if err != nil {
		return nil, ModeKeyword, err
	}
	filt, fargs := q.filter("e")
	args := append([]any{model}, fargs...)
	cands, err := s.queryEntries(`SELECT `+prefixed("e", entryCols)+` FROM entries e
		JOIN embeddings m ON m.entry_id = e.id WHERE m.model = ?`+filt, args...)
	if err != nil {
		return nil, ModeKeyword, err
	}

	kwScore := map[string]float64{}
	byID := map[string]Entry{}
	for _, r := range kw {
		kwScore[r.Entry.ID] = r.Score
		byID[r.Entry.ID] = r.Entry
	}
	for _, e := range cands {
		if _, ok := byID[e.ID]; !ok {
			byID[e.ID] = e
		}
	}

	out := make([]Result, 0, len(byID))
	for id, e := range byID {
		score := kwScore[id]
		if v, ok := vecs[id]; ok && len(v) == len(qvec) {
			cos := float64(CosineSimilarity(qvec, v))
			if cos < 0 {
				cos = 0
			}
			score = 0.5*score + 0.5*cos
		}
		if score <= 0 {
			continue
		}
		out = append(out, Result{Entry: e, Score: score})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Entry.ID < out[j].Entry.ID
	})
	return limit(out), ModeHybrid, nil
}
