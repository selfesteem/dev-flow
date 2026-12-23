package knowledge

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/workflow"
	"github.com/selfesteem/dev-flow/rag"
)

const (
	scopeProject = "project"
	scopeGlobal  = "global"

	maxProjectInitial = 3
	maxGlobalInitial  = 5
	maxVerifier       = 5
	maxRetryProject   = 3
	maxRetryGlobal    = 3

	// defaultEmbedTimeout은 설정 timeoutMs<=0 일 때 쓰는 임베딩 호출 제한이다.
	defaultEmbedTimeout = 3 * time.Second
)

// Stores는 프로젝트·공통 지식 저장소와 임베더, 설정을 묶는다. 저장소는 nil일 수 있다.
//
// 임베딩 차단기: 임베딩 호출이 한 번 실패하면 ResetEmbedding 전까지(작업 단위) 임베더를
// 쓰지 않고 키워드 검색만 한다(스펙 §6 "해당 작업 동안 키워드 검색으로 대체").
// 서버가 죽었을 때 매 검색·적재마다 timeout 만큼 TUI 가 멈추는 것을 막는다.
type Stores struct {
	Project, Global *rag.Store
	Embedder        rag.Embedder
	Cfg             config.RAGConfig

	embedDown bool
}

// EmbeddingDown은 이번 작업에서 임베딩 차단기가 열렸는지 돌려준다.
func (s *Stores) EmbeddingDown() bool { return s != nil && s.embedDown }

// ResetEmbedding은 차단기를 닫는다(새 작업 시작 시).
func (s *Stores) ResetEmbedding() {
	if s != nil {
		s.embedDown = false
	}
}

// activeEmbedder는 차단기가 닫혀 있을 때만 임베더를 돌려준다.
func (s *Stores) activeEmbedder() rag.Embedder {
	if s == nil || s.embedDown {
		return nil
	}
	return s.Embedder
}

func (s *Stores) embedTimeout() time.Duration {
	if ms := s.Cfg.Embedding.TimeoutMs; ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	return defaultEmbedTimeout
}

// tripEmbedding은 임베딩 실패를 기록한다. 이번 호출로 처음 열렸으면 true.
func (s *Stores) tripEmbedding() bool {
	if s.embedDown {
		return false
	}
	s.embedDown = true
	return true
}

// queryVector는 질의를 한 번만 임베딩한다(Retrieve* 호출 안의 모든 검색이 공유).
// 임베더가 없거나 차단기가 열려 있으면 nil. 실패하면 차단기를 연다.
func (s *Stores) queryVector(text string) (vec []float32, tripped bool, err error) {
	emb := s.activeEmbedder()
	if emb == nil || strings.TrimSpace(text) == "" {
		return nil, false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.embedTimeout())
	defer cancel()
	vec, err = rag.EmbedQuery(ctx, text, emb)
	if err != nil {
		return nil, s.tripEmbedding(), err
	}
	return vec, false, nil
}

// EmbedEntries는 차단기를 존중해 항목을 임베딩한다. 차단기가 열려 있으면 건너뛰고(nil),
// 실패하면 차단기를 열고 남은 항목은 건너뛴다. tripped 는 이번 호출로 처음 열렸는지다.
func (s *Stores) EmbedEntries(store *rag.Store, entries []rag.Entry) (tripped bool, err error) {
	emb := s.activeEmbedder()
	if store == nil || emb == nil || len(entries) == 0 {
		return false, nil
	}
	for _, e := range entries {
		if err := EmbedEntries(store, []rag.Entry{e}, emb, s.embedTimeout()); err != nil {
			return s.tripEmbedding(), err
		}
	}
	return false, nil
}

// Item은 주입 후보 한 건(참조 + 본문)이다.
type Item struct {
	Ref  workflow.KnowledgeRef
	Body string
}

// Retrieval은 검색 결과와 실제 사용된 검색 모드다. EmbedFallback 은 이번 검색에서 임베딩이
// 처음 실패해 차단기가 열렸음을 뜻한다(호출부가 작업당 한 번 경고·이벤트를 남긴다).
type Retrieval struct {
	Items         []Item
	Mode          rag.SearchMode
	EmbedFallback bool
	EmbedErr      error
}

// OpenStores는 두 저장소를 연다. 열기에 실패한 쪽은 nil이고 경고 문구를 돌려준다.
func OpenStores(cfg config.RAGConfig, projectPath, globalPath string) (*Stores, []string) {
	s := &Stores{Cfg: cfg}
	var warns []string
	if p, err := rag.Open(projectPath); err != nil {
		warns = append(warns, fmt.Sprintf("프로젝트 지식 저장소를 열 수 없습니다: %v", err))
	} else {
		s.Project = p
	}
	if g, err := rag.Open(globalPath); err != nil {
		warns = append(warns, fmt.Sprintf("공통 지식 저장소를 열 수 없습니다: %v", err))
	} else {
		s.Global = g
	}
	if cfg.Embedding.Enabled {
		s.Embedder = &rag.OpenAIEmbedder{
			BaseURL:   cfg.Embedding.BaseURL,
			ModelName: cfg.Embedding.Model,
			APIKey:    os.Getenv(cfg.Embedding.APIKeyEnv),
			Timeout:   time.Duration(cfg.Embedding.TimeoutMs) * time.Millisecond,
		}
	}
	return s, warns
}

// Close는 열린 저장소를 닫는다.
func (s *Stores) Close() {
	if s == nil {
		return
	}
	if s.Project != nil {
		s.Project.Close()
	}
	if s.Global != nil {
		s.Global.Close()
	}
}

type candidate struct {
	item    Item
	suspect bool
}

// run은 한 저장소·종류 집합에 대한 검색 + 사후 필터(태그·하한선·정렬·상한)를 수행한다.
// qvec 은 Retrieve* 가 한 번 계산한 질의 벡터(없으면 키워드 검색)다.
func (s *Stores) run(store *rag.Store, scope, text string, qvec []float32, kinds []rag.Kind, limit int, stack, exclude []string, stages []string, allHybrid *bool, ran *bool) ([]candidate, error) {
	if store == nil || strings.TrimSpace(text) == "" {
		return nil, nil
	}
	model := ""
	if len(qvec) > 0 && s.Embedder != nil {
		model = s.Embedder.Model()
	}
	// 사후 필터가 결과를 굶기지 않도록 Limit 없이 전부 받는다.
	res, mode, err := store.SearchWithVector(rag.Query{
		Text:       text,
		Kinds:      kinds,
		Statuses:   []rag.Status{rag.StatusApproved},
		ExcludeIDs: exclude,
	}, model, qvec)
	if err != nil {
		return nil, err
	}
	*ran = true
	if mode != rag.ModeHybrid {
		*allHybrid = false
	}
	// Entries waiting for re-review rank behind the other matches.
	var flagged map[string]bool
	if scope == scopeGlobal {
		if flagged, err = store.NeedsReview(rag.ReviewMinFailures); err != nil {
			return nil, err
		}
	}
	var out []candidate
	for _, r := range res {
		if r.Score <= 0 || r.Score < s.Cfg.MinScore {
			continue
		}
		if scope == scopeGlobal && !tagsMatch(r.Entry.Tags, stack) {
			continue
		}
		out = append(out, candidate{
			item: Item{
				Ref: workflow.KnowledgeRef{
					ID: r.Entry.ID, Scope: scope, Kind: string(r.Entry.Kind), Title: r.Entry.Title,
					Score: r.Score, Stages: append([]string(nil), stages...),
				},
				Body: r.Entry.Body,
			},
			suspect: flagged[r.Entry.ID],
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].suspect != out[j].suspect {
			return !out[i].suspect
		}
		return out[i].item.Ref.Score > out[j].item.Ref.Score
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func tagsMatch(tags, stack []string) bool {
	if len(tags) == 0 {
		return true
	}
	for _, t := range tags {
		for _, st := range stack {
			if strings.EqualFold(t, st) {
				return true
			}
		}
	}
	return false
}

// collector는 ID 기준으로 병합(Stages 합집합)하며 등장 순서를 유지한다.
type collector struct {
	items []Item
	index map[string]int
}

func (c *collector) add(cands []candidate) {
	if c.index == nil {
		c.index = map[string]int{}
	}
	for _, cd := range cands {
		if i, ok := c.index[cd.item.Ref.ID]; ok {
			for _, st := range cd.item.Ref.Stages {
				if !hasString(c.items[i].Ref.Stages, st) {
					c.items[i].Ref.Stages = append(c.items[i].Ref.Stages, st)
				}
			}
			continue
		}
		c.index[cd.item.Ref.ID] = len(c.items)
		c.items = append(c.items, cd.item)
	}
}

func hasString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (s *Stores) result(c collector, allHybrid, ran, tripped bool, embErr error) Retrieval {
	mode := rag.ModeKeyword
	if ran && allHybrid {
		mode = rag.ModeHybrid
	}
	return Retrieval{Items: c.items, Mode: mode, EmbedFallback: tripped, EmbedErr: embErr}
}

// RetryFeedback은 재시도 검색용 피드백 텍스트다: Verdict 의 이슈·수정 요청 내용만(라벨·근거·
// Verifier 원문 제외). 문자열 폴백 판정처럼 이슈가 없으면 ""(요구사항만으로 검색).
func RetryFeedback(v agent.Verdict) string {
	return joinText(append(append([]string(nil), v.Issues...), v.FixRequests...)...)
}

// RetrieveInitial은 Architect/Builder 집합과 Verifier 집합을 검색한다(Stages로 구분).
func (s *Stores) RetrieveInitial(requirement string, stack []string) (Retrieval, error) {
	return s.RetrieveInitialExcluding(requirement, stack, nil)
}

// RetrieveInitialExcluding은 RetrieveInitial 이되 excludeIDs 항목을 모든 검색에서 뺀다
// (첨부한 기획서와 그 결과가 중복 주입되지 않게).
func (s *Stores) RetrieveInitialExcluding(requirement string, stack, excludeIDs []string) (Retrieval, error) {
	var c collector
	allHybrid, ran := true, false
	ab := []string{"architect", "builder"}
	qvec, tripped, embErr := s.queryVector(requirement)

	p, err := s.run(s.Project, scopeProject, requirement, qvec, []rag.Kind{rag.KindPlan, rag.KindResult}, maxProjectInitial, stack, excludeIDs, ab, &allHybrid, &ran)
	if err != nil {
		return Retrieval{}, err
	}
	c.add(p)
	g, err := s.run(s.Global, scopeGlobal, requirement, qvec, []rag.Kind{rag.KindRule, rag.KindBuildFix}, maxGlobalInitial, stack, excludeIDs, ab, &allHybrid, &ran)
	if err != nil {
		return Retrieval{}, err
	}
	c.add(g)
	v, err := s.run(s.Global, scopeGlobal, requirement, qvec, []rag.Kind{rag.KindRule}, maxVerifier, stack, excludeIDs, []string{"verifier"}, &allHybrid, &ran)
	if err != nil {
		return Retrieval{}, err
	}
	c.add(v)
	return s.result(c, allHybrid, ran, tripped, embErr), nil
}

// RetrieveRetry는 Builder 재시도용 추가 지식(프로젝트 failure_fix, 공통 build_fix)을 검색한다.
// feedback 은 RetryFeedback 결과(이슈·수정 요청 내용)다. have에 있는 ID는 제외한다.
func (s *Stores) RetrieveRetry(requirement, feedback string, stack []string, have []string) (Retrieval, error) {
	var c collector
	allHybrid, ran := true, false
	text := joinText(requirement, feedback)
	bd := []string{"builder"}
	qvec, tripped, embErr := s.queryVector(text)

	p, err := s.run(s.Project, scopeProject, text, qvec, []rag.Kind{rag.KindFailureFix}, maxRetryProject, stack, have, bd, &allHybrid, &ran)
	if err != nil {
		return Retrieval{}, err
	}
	c.add(p)
	g, err := s.run(s.Global, scopeGlobal, text, qvec, []rag.Kind{rag.KindBuildFix}, maxRetryGlobal, stack, have, bd, &allHybrid, &ran)
	if err != nil {
		return Retrieval{}, err
	}
	c.add(g)
	return s.result(c, allHybrid, ran, tripped, embErr), nil
}

// Resolve는 참조를 현재 저장소의 본문으로 해석한다. 삭제됐거나(공통은) 승인 상태가
// 아니게 된 항목은 건너뛴다.
func (s *Stores) Resolve(refs []workflow.KnowledgeRef) []Item {
	var out []Item
	for _, r := range refs {
		store := s.Project
		if r.Scope == scopeGlobal {
			store = s.Global
		}
		if store == nil {
			continue
		}
		e, ok, err := store.Get(r.ID)
		if err != nil || !ok {
			continue
		}
		if r.Scope == scopeGlobal && e.Status != rag.StatusApproved {
			continue
		}
		ref := r
		ref.Title = e.Title
		out = append(out, Item{Ref: ref, Body: e.Body})
	}
	return out
}
