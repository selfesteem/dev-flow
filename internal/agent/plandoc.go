package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
)

// PLAN-mode plan (Markdown) file names: PLAN_{YYYYMMDD}_{hash7}_TEMP.md →
// on finalization PLAN_{YYYYMMDD}_{suffix}.md

const planPreviewLines = 5

var slugCommentRe = regexp.MustCompile(`<!--\s*slug:\s*(.*?)\s*-->`)

// GeneratePlanDocFilename creates the TEMP Markdown plan path keyed by the
// requirement hash.
func GeneratePlanDocFilename(requirement string) string {
	hash := sha256.Sum256([]byte(requirement))
	shortHash := hex.EncodeToString(hash[:])[:7]
	return fmt.Sprintf("%s/PLAN_%s_%s_TEMP.md", config.PlansDir, time.Now().Format("20060102"), shortHash)
}

// NormalizePlanDoc converts CRLF to LF and strips outer whitespace and a
// code fence wrapping the whole body.
func NormalizePlanDoc(content string) string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	return stripMarkdownCodeBlock(strings.TrimSpace(content))
}

func planDocTitle(lines []string) (int, string) {
	for i, line := range lines {
		if strings.HasPrefix(line, "# ") {
			return i, strings.TrimSpace(line[2:])
		}
	}
	return -1, ""
}

// ValidatePlanDoc checks the minimal format of a Markdown plan
// (non-empty, a `# ` title line present).
func ValidatePlanDoc(content string) error {
	doc := NormalizePlanDoc(content)
	if doc == "" {
		return errors.New("기획서가 비어 있습니다")
	}
	if i, _ := planDocTitle(strings.Split(doc, "\n")); i < 0 {
		return errors.New("기획서에 '# 제목' 형식의 제목 줄이 없습니다")
	}
	return nil
}

// PlanDocPreview returns the title and up to 5 non-empty lines after it
// (excluding the slug comment).
func PlanDocPreview(content string) (title string, head []string) {
	lines := strings.Split(NormalizePlanDoc(content), "\n")
	i, title := planDocTitle(lines)
	if i < 0 {
		return "", nil
	}
	for _, line := range lines[i+1:] {
		if len(head) >= planPreviewLines {
			break
		}
		if strings.TrimSpace(line) == "" || slugCommentRe.MatchString(line) {
			continue
		}
		head = append(head, line)
	}
	return title, head
}

// SummarizePlanDocFilename computes the Markdown plan's final path after
// verification passes (pure function). suffix: slug comment → ASCII title
// → TEMP hash → "plan".
func SummarizePlanDocFilename(originalPath, content string) string {
	hash := ""
	if m := tempDocHashRe.FindStringSubmatch(filepath.Base(originalPath)); m != nil {
		hash = m[1]
	}
	date := time.Now().Format("20060102")
	return filepath.Join(filepath.Dir(originalPath), fmt.Sprintf("PLAN_%s_%s.md", date, planDocSuffix(content, hash)))
}

// planDocSuffix is the suffix rule for Markdown plans (slug comment →
// ASCII title → hash → "plan").
func planDocSuffix(content, hash string) string {
	doc := NormalizePlanDoc(content)
	_, title := planDocTitle(strings.Split(doc, "\n"))
	suffix := ""
	if m := slugCommentRe.FindStringSubmatch(doc); m != nil {
		suffix = normalizeSlug(m[1])
	}
	if suffix == "" && isASCII(title) {
		suffix = normalizeSlug(title)
	}
	if suffix == "" {
		suffix = hash
	}
	if suffix == "" {
		suffix = "plan"
	}
	return suffix
}

// ListPlanDocs returns the finalized flat PLAN_*.md files of dir and the
// */PLAN.md files of work folders, newest by modification time. TEMP plans
// and TEMP work folders are excluded.
func ListPlanDocs(dir string) ([]string, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "PLAN_*.md"))
	if err != nil {
		return nil, err
	}
	works, err := filepath.Glob(filepath.Join(dir, "*", WorkPlanDocName))
	if err != nil {
		return nil, err
	}
	for _, p := range works {
		if !IsTempWorkDir(filepath.Dir(p)) {
			matches = append(matches, p)
		}
	}
	type item struct {
		path string
		mod  time.Time
	}
	var items []item
	for _, p := range matches {
		if IsTempPlanFile(p) {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			continue
		}
		items = append(items, item{p, info.ModTime()})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].mod.After(items[j].mod) })
	paths := make([]string, len(items))
	for i, it := range items {
		paths[i] = it.path
	}
	return paths, nil
}
