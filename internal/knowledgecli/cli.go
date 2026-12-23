// Package knowledgecli implements the `dev-flow knowledge` management
// subcommands (no TUI).
package knowledgecli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/selfesteem/dev-flow/internal/agent"
	"github.com/selfesteem/dev-flow/internal/config"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/internal/knowledge"
	"github.com/selfesteem/dev-flow/rag"
)

const (
	idLen            = 8
	curatorTimeout   = 5 * time.Minute
	defaultEmbedWait = 3 * time.Second
)

// runReview는 review 서브커맨드 진입점이다(공통 저장소 후보 검토 TUI).
var runReview = func(args []string, stdin io.Reader, stdout, stderr io.Writer, cfg config.Config) int {
	s, ok := open(stderr, cfg, false, true)
	if !ok {
		return 1
	}
	defer s.Close()
	m, err := NewReviewModel(s.Global, SuspectReviewThreshold)
	if err != nil {
		fmt.Fprint(stderr, i18n.T("kbcli.reviewLoadFail", err))
		return 1
	}
	if s.Embedder != nil {
		m = m.WithEmbedder(s.Embedder, embedTimeout(cfg))
	}
	if _, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithInput(stdin), tea.WithOutput(stdout)).Run(); err != nil {
		fmt.Fprint(stderr, i18n.T("kbcli.reviewTuiFail", err))
		return 1
	}
	return 0
}

// Run은 knowledge 서브커맨드를 실행하고 종료 코드를 돌려준다.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer, cfg config.Config) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, i18n.T("kbcli.usage"))
		return 2
	}
	rest := args[1:]
	switch args[0] {
	case "list":
		return runList(rest, stdout, stderr, cfg)
	case "add":
		return runAdd(rest, stdout, stderr, cfg)
	case "remove":
		return runRemove(rest, stdout, stderr, cfg)
	case "backfill":
		return runBackfill(stdout, stderr, cfg)
	case "reindex":
		return runReindex(stdout, stderr, cfg)
	case "extract":
		return runExtract(rest, stdout, stderr, cfg)
	case "review":
		return runReview(rest, stdin, stdout, stderr, cfg)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, i18n.T("kbcli.usage"))
		return 0
	default:
		fmt.Fprint(stderr, i18n.T("kbcli.unknownCommand", args[0], i18n.T("kbcli.usage")))
		return 2
	}
}

func newFlags(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("knowledge "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

// open은 저장소를 열고, 필요한 저장소가 없으면 경고를 stderr에 출력한다(ok=false).
func open(stderr io.Writer, cfg config.Config, needProject, needGlobal bool) (*knowledge.Stores, bool) {
	s, warns := knowledge.OpenStores(cfg.RAG, knowledge.ProjectDBPath(), knowledge.GlobalDBPath())
	if (needProject && s.Project == nil) || (needGlobal && s.Global == nil) {
		for _, w := range warns {
			fmt.Fprintln(stderr, w)
		}
		s.Close()
		return nil, false
	}
	return s, true
}

func embedTimeout(cfg config.Config) time.Duration {
	if ms := cfg.RAG.Embedding.TimeoutMs; ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	return defaultEmbedWait
}

type scoped struct {
	scope string
	rag.Entry
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func runList(args []string, stdout, stderr io.Writer, cfg config.Config) int {
	fs := newFlags("list", stderr)
	scope := fs.String("scope", "all", "project|global|all")
	status := fs.String("status", "", "pending|approved|rejected|deferred")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *scope != "all" && *scope != "project" && *scope != "global" {
		fmt.Fprintln(stderr, i18n.T("kbcli.scopeInvalid"))
		return 2
	}
	var filter rag.ListFilter
	if *status != "" {
		switch st := rag.Status(*status); st {
		case rag.StatusPending, rag.StatusApproved, rag.StatusRejected, rag.StatusDeferred:
			filter.Statuses = []rag.Status{st}
		default:
			fmt.Fprintln(stderr, i18n.T("kbcli.statusInvalid"))
			return 2
		}
	}
	s, ok := open(stderr, cfg, *scope != "global", *scope != "project")
	if !ok {
		return 1
	}
	defer s.Close()
	var rows []scoped
	collect := func(name string, st *rag.Store) error {
		es, err := st.List(filter)
		for _, e := range es {
			rows = append(rows, scoped{name, e})
		}
		return err
	}
	if *scope != "global" {
		if err := collect("project", s.Project); err != nil {
			fmt.Fprint(stderr, i18n.T("kbcli.listFail", err))
			return 1
		}
	}
	if *scope != "project" {
		if err := collect("global", s.Global); err != nil {
			fmt.Fprint(stderr, i18n.T("kbcli.listFail", err))
			return 1
		}
	}
	stats := map[string]rag.VerificationStats{} // only shared entries are tracked
	if s.Global != nil {
		var err error
		if stats, err = s.Global.VerificationStats(); err != nil {
			fmt.Fprint(stderr, i18n.T("kbcli.listFail", err))
			return 1
		}
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tSCOPE\tKIND\tSTATUS\tOCC\tSUS\tUSED\tPASS\tTITLE")
	for _, r := range rows {
		id := r.ID
		if len(id) > idLen {
			id = id[:idLen]
		}
		used, pass := "-", "-" // nothing recorded, not zero
		if st, ok := stats[r.ID]; ok {
			used, pass = strconv.Itoa(st.Used), strconv.Itoa(st.Passed)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%d\t%s\t%s\t%s\n", id, r.scope, r.Kind, r.Status, r.Occurrences, r.SuspectCount, used, pass, oneLine(r.Title))
	}
	tw.Flush()
	return 0
}

func runAdd(args []string, stdout, stderr io.Writer, cfg config.Config) int {
	fs := newFlags("add", stderr)
	kind := fs.String("kind", "", "rule|build_fix")
	tags := fs.String("tags", "", i18n.T("kbcli.flagTags"))
	title := fs.String("title", "", i18n.T("kbcli.flagTitle"))
	body := fs.String("body", "", i18n.T("kbcli.flagBody"))
	if err := fs.Parse(args); err != nil {
		return 2
	}
	k := rag.Kind(*kind)
	if k != rag.KindRule && k != rag.KindBuildFix {
		fmt.Fprintln(stderr, i18n.T("kbcli.kindInvalid"))
		return 1
	}
	if strings.TrimSpace(*title) == "" || strings.TrimSpace(*body) == "" {
		fmt.Fprintln(stderr, i18n.T("kbcli.titleBodyRequired"))
		return 1
	}
	var tagList []string
	for _, t := range strings.Split(*tags, ",") {
		if t = strings.TrimSpace(t); t != "" {
			tagList = append(tagList, t)
		}
	}
	s, ok := open(stderr, cfg, false, true)
	if !ok {
		return 1
	}
	defer s.Close()
	e, outcome, err := s.Global.Add(rag.Entry{Kind: k, Status: rag.StatusApproved, Title: strings.TrimSpace(*title), Body: strings.TrimSpace(*body),
		SearchText: strings.TrimSpace(*title) + "\n" + strings.TrimSpace(*body), Tags: tagList})
	if err != nil {
		fmt.Fprint(stderr, i18n.T("kbcli.addFail", err))
		return 1
	}
	switch outcome {
	case rag.AddCreated:
		fmt.Fprint(stdout, i18n.T("kbcli.added", e.ID[:idLen]))
	case rag.AddMerged:
		fmt.Fprint(stdout, i18n.T("kbcli.merged", e.ID[:idLen]))
	case rag.AddSuppressed:
		fmt.Fprintln(stdout, i18n.T("kbcli.suppressed"))
		return 0
	}
	if s.Embedder != nil {
		ctx, cancel := context.WithTimeout(context.Background(), embedTimeout(cfg))
		defer cancel()
		if err := s.Global.EmbedEntry(ctx, e, s.Embedder); err != nil {
			fmt.Fprint(stderr, i18n.T("kbcli.embedFail", err))
		}
	}
	return 0
}

func runRemove(args []string, stdout, stderr io.Writer, cfg config.Config) int {
	fs := newFlags("remove", stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, i18n.T("kbcli.removeUsage"))
		return 2
	}
	id := fs.Arg(0)
	if len(id) < idLen {
		fmt.Fprint(stderr, i18n.T("kbcli.idTooShort", idLen))
		return 1
	}
	s, ok := open(stderr, cfg, true, true)
	if !ok {
		return 1
	}
	defer s.Close()
	var stores []*rag.Store
	var ids []string
	for _, st := range []*rag.Store{s.Project, s.Global} {
		es, err := st.List(rag.ListFilter{})
		if err != nil {
			fmt.Fprint(stderr, i18n.T("kbcli.lookupFail", err))
			return 1
		}
		for _, e := range es {
			stores = append(stores, st)
			ids = append(ids, e.ID)
		}
	}
	idx, err := pickID(ids, id)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	hits := []struct {
		store *rag.Store
		id    string
	}{{stores[idx], ids[idx]}}
	if err := hits[0].store.Remove(hits[0].id); err != nil {
		fmt.Fprint(stderr, i18n.T("kbcli.removeFail", err))
		return 1
	}
	fmt.Fprint(stdout, i18n.T("kbcli.removed", hits[0].id[:idLen]))
	return 0
}

func runBackfill(stdout, stderr io.Writer, cfg config.Config) int {
	s, ok := open(stderr, cfg, true, false)
	if !ok {
		return 1
	}
	defer s.Close()
	added, skipped, err := knowledge.Backfill(s.Project, config.PlansDir)
	if err != nil {
		fmt.Fprint(stderr, i18n.T("kbcli.backfillFail", err))
		return 1
	}
	fmt.Fprint(stdout, i18n.T("kbcli.backfillDone", added, skipped))
	return 0
}

func runReindex(stdout, stderr io.Writer, cfg config.Config) int {
	s, ok := open(stderr, cfg, true, true)
	if !ok {
		return 1
	}
	defer s.Close()
	if s.Embedder == nil {
		fmt.Fprintln(stdout, i18n.T("kbcli.reindexDisabled"))
		return 0
	}
	type job struct {
		store *rag.Store
		e     rag.Entry
	}
	var jobs []job
	for _, st := range []*rag.Store{s.Project, s.Global} {
		es, err := st.MissingEmbeddings(s.Embedder.Model())
		if err != nil {
			fmt.Fprint(stderr, i18n.T("kbcli.reindexListFail", err))
			return 1
		}
		for _, e := range es {
			jobs = append(jobs, job{st, e})
		}
	}
	failed := 0
	for i, j := range jobs {
		ctx, cancel := context.WithTimeout(context.Background(), embedTimeout(cfg))
		err := j.store.EmbedEntry(ctx, j.e, s.Embedder)
		cancel()
		if err != nil {
			failed++
			fmt.Fprint(stderr, i18n.T("kbcli.reindexEmbedFail", j.e.ID[:idLen], err))
		}
		fmt.Fprintf(stdout, "%d/%d\n", i+1, len(jobs))
	}
	fmt.Fprint(stdout, i18n.T("kbcli.reindexDone", len(jobs)-failed, failed))
	return 0
}

func runExtract(args []string, stdout, stderr io.Writer, cfg config.Config) int {
	fs := newFlags("extract", stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, i18n.T("kbcli.extractUsage"))
		return 2
	}
	inPath := filepath.Join(config.LogsDir, "curator", knowledge.CuratorInputName(fs.Arg(0)))
	in, err := knowledge.LoadCuratorInput(inPath)
	if err != nil {
		fmt.Fprint(stderr, i18n.T("kbcli.curatorInputFail", inPath, err))
		return 1
	}
	ac := cfg.Agents["curator"]
	if ac.Cmd == "" {
		fmt.Fprintln(stderr, i18n.T("kbcli.curatorNotConfigured"))
		return 1
	}
	s, ok := open(stderr, cfg, true, true)
	if !ok {
		return 1
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), curatorTimeout)
	defer cancel()
	res, runErr := agent.RunCapture(ctx, ac, knowledge.CuratorPrompt(in))
	logPath := knowledge.SaveCuratorLog(filepath.Join(config.LogsDir, "executions"), res, runErr)
	fail := func(cause error) int {
		fmt.Fprint(stderr, i18n.T("kbcli.curatorFail", cause))
		if logPath != "" {
			fmt.Fprint(stderr, i18n.T("kbcli.curatorRawLog", logPath))
		}
		return 1
	}
	if runErr != nil {
		return fail(runErr)
	}
	if res.ExitCode != 0 {
		return fail(errors.New(i18n.T("kbcli.curatorExitCode", res.ExitCode)))
	}
	out, err := knowledge.ParseCuratorOutput(res.Stdout)
	if err != nil {
		return fail(err)
	}
	src := rag.Source{Project: in.Project, Plan: knowledge.PlanKey(config.PlansDir, in.PlanPath), ExecLog: logPath, At: time.Now()}
	added, merged, suppressed, pf, err := knowledge.ApplyCuratorOutput(s.Global, s.Project, out, src)
	if err != nil {
		return fail(err)
	}
	if pf != nil && s.Embedder != nil {
		if err := knowledge.EmbedEntries(s.Project, []rag.Entry{*pf}, s.Embedder, embedTimeout(cfg)); err != nil {
			fmt.Fprint(stderr, i18n.T("kbcli.embedFail", err))
		}
	}
	fmt.Fprint(stdout, i18n.T("kbcli.extractDone", added, merged, suppressed))
	return 0
}

// pickID는 전체 ID 또는 고유 접두에 해당하는 ids 의 인덱스를 돌려준다.
func pickID(ids []string, id string) (int, error) {
	match, n := -1, 0
	for i, c := range ids {
		if c == id {
			return i, nil
		}
		if strings.HasPrefix(c, id) {
			match, n = i, n+1
		}
	}
	switch n {
	case 0:
		return -1, errors.New(i18n.T("kbcli.idNotFound", id))
	case 1:
		return match, nil
	}
	return -1, errors.New(i18n.T("kbcli.idAmbiguous", n, id))
}
