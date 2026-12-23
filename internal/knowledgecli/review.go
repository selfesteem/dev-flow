package knowledgecli

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/selfesteem/dev-flow/internal/i18n"
	"github.com/selfesteem/dev-flow/rag"
)

// SuspectReviewThreshold is the failure count from which an approved entry can
// return to review; the share of failed tasks is checked in rag.NeedsReview.
const SuspectReviewThreshold = rag.ReviewMinFailures

type reviewMode int

const (
	modeBrowse reviewMode = iota
	modeTags              // 승인 전 태그 확인
	modeEdit              // 제목·본문·태그 편집
)

const (
	fieldTitle = iota
	fieldBody
	fieldTags
	fieldCount
)

var (
	reviewTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("39"))
	reviewDimStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	reviewErrStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	reviewWarnStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
)

// ReviewModel은 공통 지식 후보 검토 TUI(tea.Model)다.
type ReviewModel struct {
	store      *rag.Store
	items      []rag.Entry
	idx        int
	mode       reviewMode
	title      textinput.Model
	tags       textinput.Model
	body       textarea.Model
	field      int
	notice     string // 경고 한 줄(임베딩 실패 등)
	err        string // 저장소 오류 한 줄
	embedder   rag.Embedder
	embedWait  time.Duration
	width      int
	quitting   bool
	suspectMin int
	stats      map[string]rag.VerificationStats // by entry id; no key = nothing recorded
}

// NewReviewModel은 pending·deferred 항목과 재검토 기준(rag.NeedsReview)에 걸린 approved 항목을
// 재검토 대상 → occurrences 내림차순 → 최신순으로 정렬해 불러온다.
func NewReviewModel(global *rag.Store, suspectThreshold int) (ReviewModel, error) {
	m := ReviewModel{store: global, suspectMin: suspectThreshold, embedWait: defaultEmbedWait}
	if global == nil {
		return m, errors.New(i18n.T("review.noStore"))
	}
	cand, err := global.List(rag.ListFilter{Statuses: []rag.Status{rag.StatusPending, rag.StatusDeferred}})
	if err != nil {
		return m, err
	}
	if suspectThreshold > 0 {
		sus, err := global.List(rag.ListFilter{Statuses: []rag.Status{rag.StatusApproved}, MinSuspect: suspectThreshold})
		if err != nil {
			return m, err
		}
		flagged, err := global.NeedsReview(suspectThreshold)
		if err != nil {
			return m, err
		}
		for _, e := range sus {
			if flagged[e.ID] {
				cand = append(cand, e)
			}
		}
	}
	isSus := func(e rag.Entry) bool { return e.Status == rag.StatusApproved }
	sort.SliceStable(cand, func(i, j int) bool {
		a, b := cand[i], cand[j]
		if isSus(a) != isSus(b) {
			return isSus(a)
		}
		if a.Occurrences != b.Occurrences {
			return a.Occurrences > b.Occurrences
		}
		return a.UpdatedAt.After(b.UpdatedAt)
	})
	m.items = cand
	if m.stats, err = global.VerificationStats(); err != nil {
		return m, err
	}
	m.title = textinput.New()
	m.title.Prompt = i18n.T("review.titlePrompt")
	m.tags = textinput.New()
	m.tags.Prompt = i18n.T("review.tagsPrompt")
	m.body = textarea.New()
	m.body.ShowLineNumbers = false
	m.body.SetHeight(8)
	m.body.SetWidth(76)
	return m, nil
}

// WithEmbedder는 승인·수정 후 승인 시 임베딩을 수행하도록 설정한다.
func (m ReviewModel) WithEmbedder(emb rag.Embedder, timeout time.Duration) ReviewModel {
	m.embedder = emb
	if timeout > 0 {
		m.embedWait = timeout
	}
	return m
}

// Items는 현재 검토 목록(테스트·표시용 복사본)을 돌려준다.
func (m ReviewModel) Items() []rag.Entry { return append([]rag.Entry(nil), m.items...) }

func (m ReviewModel) Init() tea.Cmd { return nil }

func normalizeTags(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range strings.Split(s, ",") {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

func (m ReviewModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		if w := msg.Width - 4; w > 20 {
			m.body.SetWidth(w)
		}
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.quitting = true
			return m, tea.Quit
		}
		switch m.mode {
		case modeTags:
			return m.updateTags(msg)
		case modeEdit:
			return m.updateEdit(msg)
		}
		return m.updateBrowse(msg)
	}
	return m, nil
}

func (m ReviewModel) current() (rag.Entry, bool) {
	if m.idx < 0 || m.idx >= len(m.items) {
		return rag.Entry{}, false
	}
	return m.items[m.idx], true
}

func (m ReviewModel) updateBrowse(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	e, ok := m.current()
	switch msg.String() {
	case "q":
		m.quitting = true
		return m, tea.Quit
	case "left", "h":
		if m.idx > 0 {
			m.idx--
			m.clearMsgs()
		}
	case "right", "l":
		if m.idx < len(m.items)-1 {
			m.idx++
			m.clearMsgs()
		}
	case "a":
		if ok {
			m.clearMsgs()
			m.mode = modeTags
			m.tags.SetValue(strings.Join(e.Tags, ", "))
			m.tags.CursorEnd()
			return m, m.tags.Focus()
		}
	case "e":
		if ok {
			m.clearMsgs()
			m.mode = modeEdit
			m.field = fieldTitle
			m.title.SetValue(e.Title)
			m.body.SetValue(e.Body)
			m.tags.SetValue(strings.Join(e.Tags, ", "))
			m.title.CursorEnd()
			m.tags.CursorEnd()
			m.body.Blur()
			m.tags.Blur()
			return m, m.title.Focus()
		}
	case "r":
		if ok {
			m.clearMsgs()
			m.setStatus(rag.StatusRejected)
		}
	case "d":
		if ok {
			m.clearMsgs()
			m.setStatus(rag.StatusDeferred)
		}
	}
	return m, nil
}

func (m *ReviewModel) clearMsgs() { m.notice, m.err = "", "" }

// setStatus는 현재 항목의 상태만 바꾸고 다음 항목으로 이동한다.
func (m *ReviewModel) setStatus(st rag.Status) {
	e := m.items[m.idx]
	if err := m.store.SetStatus(e.ID, st); err != nil {
		m.err = i18n.T("review.saveFail", err)
		return
	}
	m.items[m.idx].Status = st
	m.advance()
}

func (m *ReviewModel) advance() {
	if m.idx < len(m.items) {
		m.idx++
	}
}

// approve는 제목·본문·태그를 저장하고 approved로 만든다. 임베딩 실패는 승인을 유지한다.
func (m *ReviewModel) approve(title, body string, tags []string) {
	e := m.items[m.idx]
	e.Title, e.Body, e.Tags, e.Status = title, body, tags, rag.StatusApproved
	if err := m.store.Update(e); err != nil {
		m.err = i18n.T("review.saveFail", err)
		return
	}
	// 명시적 (재)승인은 의심 신호를 지운다 — 재검토 대상에서 내려간다(R2).
	if e.SuspectCount > 0 {
		if err := m.store.ResetSuspect(e.ID); err != nil {
			m.err = i18n.T("review.resetSuspectFail", err)
		}
	}
	saved, found, err := m.store.Get(e.ID)
	if err != nil || !found {
		saved = e
	}
	m.items[m.idx] = saved
	if m.embedder != nil {
		ctx, cancel := context.WithTimeout(context.Background(), m.embedWait)
		defer cancel()
		if err := m.store.EmbedEntry(ctx, saved, m.embedder); err != nil {
			m.notice = i18n.T("review.embedFail", err)
		}
	}
	m.advance()
}

func (m ReviewModel) updateTags(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeBrowse
		m.tags.Blur()
		return m, nil
	case "enter":
		e := m.items[m.idx]
		tags := normalizeTags(m.tags.Value())
		m.mode = modeBrowse
		m.tags.Blur()
		m.approve(e.Title, e.Body, tags)
		return m, nil
	}
	var cmd tea.Cmd
	m.tags, cmd = m.tags.Update(msg)
	return m, cmd
}

func (m *ReviewModel) focusField(f int) tea.Cmd {
	m.field = f
	m.title.Blur()
	m.body.Blur()
	m.tags.Blur()
	switch f {
	case fieldTitle:
		return m.title.Focus()
	case fieldBody:
		return m.body.Focus()
	}
	return m.tags.Focus()
}

func (m ReviewModel) updateEdit(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeBrowse
		m.title.Blur()
		m.body.Blur()
		m.tags.Blur()
		return m, nil
	case "tab":
		return m, m.focusField((m.field + 1) % fieldCount)
	case "shift+tab":
		return m, m.focusField((m.field + fieldCount - 1) % fieldCount)
	case "ctrl+s":
		title, body := strings.TrimSpace(m.title.Value()), strings.TrimSpace(m.body.Value())
		if title == "" || body == "" {
			m.err = i18n.T("review.emptyTitleBody")
			return m, nil
		}
		m.err = ""
		m.mode = modeBrowse
		m.title.Blur()
		m.body.Blur()
		m.tags.Blur()
		m.approve(title, body, normalizeTags(m.tags.Value()))
		return m, nil
	}
	var cmd tea.Cmd
	switch m.field {
	case fieldTitle:
		m.title, cmd = m.title.Update(msg)
	case fieldBody:
		m.body, cmd = m.body.Update(msg)
	default:
		m.tags, cmd = m.tags.Update(msg)
	}
	return m, cmd
}

func (m ReviewModel) View() string {
	if len(m.items) == 0 {
		return i18n.T("review.empty") + reviewDimStyle.Render(i18n.T("review.quitHint")) + "\n"
	}
	var b strings.Builder
	if m.idx >= len(m.items) {
		b.WriteString(i18n.T("review.doneAll", len(m.items), reviewDimStyle.Render(i18n.T("review.prevQuitHint"))))
		b.WriteString(m.footer())
		return b.String()
	}
	e := m.items[m.idx]
	b.WriteString(reviewTitleStyle.Render(fmt.Sprintf("%d/%d", m.idx+1, len(m.items))) + "\n")
	b.WriteString(reviewDimStyle.Render(i18n.T("review.metaLine",
		e.Kind, e.Status, e.Occurrences, e.SuspectCount, tagText(e.Tags))) + "\n")
	if line := m.usageLine(e); line != "" {
		b.WriteString(reviewDimStyle.Render(line) + "\n")
	}
	for _, s := range e.Sources {
		b.WriteString(reviewDimStyle.Render(i18n.T("review.sourceLine", s.Project, s.Plan, s.ExecLog)) + "\n")
	}
	b.WriteString("\n")
	switch m.mode {
	case modeEdit:
		b.WriteString(m.title.View() + "\n" + m.body.View() + "\n" + m.tags.View() + "\n")
		b.WriteString(reviewDimStyle.Render(i18n.T("review.editHelp")) + "\n")
	case modeTags:
		b.WriteString(e.Title + "\n" + e.Body + "\n\n")
		b.WriteString(m.tags.View() + "\n")
		b.WriteString(reviewDimStyle.Render(i18n.T("review.tagsHelp")) + "\n")
	default:
		b.WriteString(reviewTitleStyle.Render(e.Title) + "\n" + e.Body + "\n\n")
		b.WriteString(reviewDimStyle.Render(i18n.T("review.help")) + "\n")
	}
	b.WriteString(m.footer())
	return b.String()
}

// usageLine shows how often the entry was used and how often the task passed.
// An approved entry without records says so instead of showing zeros; a
// candidate that was never approved cannot have been used, so it has no line.
func (m ReviewModel) usageLine(e rag.Entry) string {
	st, ok := m.stats[e.ID]
	switch {
	case ok:
		return i18n.T("review.usageLine", st.Used, st.Passed, st.Clean, st.Since.Format("2006-01-02"))
	case e.Status == rag.StatusApproved:
		return i18n.T("review.usageNone")
	}
	return ""
}

func (m ReviewModel) footer() string {
	var b strings.Builder
	if m.notice != "" {
		b.WriteString(reviewWarnStyle.Render("⚠️ "+m.notice) + "\n")
	}
	if m.err != "" {
		b.WriteString(reviewErrStyle.Render("❌ "+m.err) + "\n")
	}
	return b.String()
}

func tagText(tags []string) string {
	if len(tags) == 0 {
		return "-"
	}
	return strings.Join(tags, ",")
}
