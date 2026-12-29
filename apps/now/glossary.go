package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/thein3rovert/polaris/pkg/config"
	"github.com/thein3rovert/polaris/pkg/web"
)

type Glossary struct {
	Name    string         `json:"name"`
	Updated string         `json:"updated"`
	Terms   []GlossaryTerm `json:"terms"`
}

type GlossaryTerm struct {
	Title        string   `json:"title"`
	ShortMeaning string   `json:"short_meaning"`
	FullTitle    string   `json:"full_title"`
	Category     string   `json:"category"`
	Date         string   `json:"date"`
	Body         string   `json:"body"`
	Line         int      `json:"line"`
	Example      *Example `json:"example,omitempty"`
}

type Example struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// ParseGlossary parses a glossary Markdown document from an in-memory string.
// It mirrors the line-based Rust parser in glossary.md.
func ParseGlossary(text string) Glossary {
	g, _ := parseGlossaryWithMeta(text)
	return g
}

func parseGlossaryFile(path string) (Glossary, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Glossary{}, false, err
	}
	g, publish := parseGlossaryWithMeta(string(data))
	return g, publish, nil
}

func parseGlossaryWithMeta(text string) (Glossary, bool) {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	glossary := Glossary{
		Terms: []GlossaryTerm{},
	}

	startIdx, publish := parseGlossaryFrontmatter(lines, &glossary.Updated)

	currentCategory := ""
	var currentTerm *glossaryTermBuilder
	outerInFence := false

	flush := func() {
		if currentTerm != nil {
			glossary.Terms = append(glossary.Terms, currentTerm.finish())
			currentTerm = nil
		}
	}

	for idx := startIdx; idx < len(lines); idx++ {
		line := lines[idx]
		lineNo := idx + 1

		if currentTerm != nil {
			if currentTerm.inFence {
				currentTerm.pushLine(line)
				continue
			}
		} else {
			if strings.HasPrefix(strings.TrimLeft(line, " \t"), "```") {
				outerInFence = !outerInFence
				continue
			}
			if outerInFence {
				continue
			}
		}

		if strings.HasPrefix(line, "# ") {
			flush()
			if glossary.Name == "" {
				glossary.Name = strings.TrimSpace(line[2:])
			}
			continue
		}

		if strings.HasPrefix(line, "## ") {
			flush()
			currentCategory = strings.TrimSpace(line[3:])
			continue
		}

		if strings.TrimSpace(line) == "---" {
			flush()
			continue
		}

		if strings.HasPrefix(line, "- **") {
			if parsed, ok := parseGlossaryHeading(line); ok {
				flush()
				currentTerm = newGlossaryTermBuilder(parsed, currentCategory, lineNo)
			}
			continue
		}

		if currentTerm != nil {
			currentTerm.pushLine(line)
		}
	}

	flush()
	return glossary, publish
}

func parseGlossaryFrontmatter(lines []string, updated *string) (int, bool) {
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return 0, false
	}

	closeIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			closeIdx = i
			break
		}
	}
	if closeIdx == -1 {
		return 0, false
	}

	publish := false
	for _, raw := range lines[1:closeIdx] {
		trimmed := strings.TrimSpace(raw)
		if rest, ok := strings.CutPrefix(trimmed, "updated:"); ok {
			*updated = strings.TrimSpace(rest)
		} else if rest, ok := strings.CutPrefix(trimmed, "publish:"); ok {
			publish = strings.EqualFold(strings.TrimSpace(rest), "true")
		}
	}

	return closeIdx + 1, publish
}

type parsedGlossaryHeading struct {
	title        string
	shortMeaning string
	fullTitle    string
	date         string
	inlineBody   string
	hasInline    bool
}

func parseGlossaryHeading(line string) (parsedGlossaryHeading, bool) {
	rest, ok := strings.CutPrefix(line, "- **")
	if !ok {
		return parsedGlossaryHeading{}, false
	}
	closeIdx := strings.Index(rest, "**")
	if closeIdx == -1 {
		return parsedGlossaryHeading{}, false
	}

	fullTitle := strings.TrimSpace(rest[:closeIdx])
	afterBold := rest[closeIdx+2:]

	left, shortMeaning := splitGlossaryPipe(fullTitle)
	title := deriveGlossaryTitle(left)

	afterTrimmed := strings.TrimLeft(afterBold, " \t")
	if afterColon, ok := strings.CutPrefix(afterTrimmed, ":"); ok {
		date, cleaned := extractLearntDate(afterColon)
		return parsedGlossaryHeading{
			title:        title,
			shortMeaning: shortMeaning,
			fullTitle:    fullTitle,
			date:         date,
			inlineBody:   strings.TrimSpace(cleaned),
			hasInline:    true,
		}, true
	}

	date, _ := extractLearntDate(afterBold)
	return parsedGlossaryHeading{
		title:        title,
		shortMeaning: shortMeaning,
		fullTitle:    fullTitle,
		date:         date,
	}, true
}

func splitGlossaryPipe(fullTitle string) (string, string) {
	inBackticks := false
	parenDepth := 0

	for idx, ch := range fullTitle {
		switch ch {
		case '`':
			inBackticks = !inBackticks
		case '(':
			if !inBackticks {
				parenDepth++
			}
		case ')':
			if !inBackticks && parenDepth > 0 {
				parenDepth--
			}
		case '|':
			if !inBackticks && parenDepth == 0 {
				return strings.TrimSpace(fullTitle[:idx]), strings.TrimSpace(fullTitle[idx+1:])
			}
		}
	}

	return strings.TrimSpace(fullTitle), ""
}

func deriveGlossaryTitle(left string) string {
	if idx := strings.IndexByte(left, '('); idx != -1 {
		return strings.TrimSpace(left[:idx])
	}
	return strings.TrimSpace(left)
}

func extractLearntDate(text string) (string, string) {
	const prefix = "(learnt "
	searchFrom := 0

	for searchFrom < len(text) {
		rel := strings.Index(text[searchFrom:], prefix)
		if rel == -1 {
			break
		}
		start := searchFrom + rel
		dateStart := start + len(prefix)
		dateEnd := dateStart + 10
		suffixEnd := dateEnd + 2

		if suffixEnd <= len(text) && isISODateShape(text[dateStart:dateEnd]) && text[dateEnd:suffixEnd] == ")*" {
			markerStart := start
			if start > 0 && text[start-1] == '*' {
				markerStart = start - 1
			}
			date := text[dateStart:dateEnd]
			before := strings.TrimRight(text[:markerStart], " \t")
			after := strings.TrimLeft(text[suffixEnd:], " \t")
			var cleaned string
			switch {
			case before == "" && after == "":
				cleaned = ""
			case after == "":
				cleaned = before
			case before == "":
				cleaned = after
			default:
				cleaned = before + " " + after
			}
			return date, cleaned
		}

		searchFrom = dateStart
	}

	return "", text
}

func isISODateShape(s string) bool {
	if len(s) != 10 {
		return false
	}
	for i, idx := range []int{0, 1, 2, 3, 5, 6, 8, 9} {
		_ = i
		if s[idx] < '0' || s[idx] > '9' {
			return false
		}
	}
	return s[4] == '-' && s[7] == '-'
}

type glossaryExampleBuilder struct {
	title string
	lines []string
}

func (b *glossaryExampleBuilder) finish() *Example {
	trimmed := trimBlankEdges(b.lines)
	return &Example{
		Title: b.title,
		Body:  strings.Join(trimmed, "\n"),
	}
}

func parseExampleHeader(line string) (string, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	rest, ok := strings.CutPrefix(trimmed, "> [!example]-")
	if !ok {
		return "", false
	}
	title := strings.TrimSpace(rest)
	if title == "" {
		title = "Example"
	}
	return title, true
}

func parseExampleLine(line string) (string, bool) {
	trimmed := strings.TrimLeft(line, " \t")
	rest, ok := strings.CutPrefix(trimmed, ">")
	if !ok {
		return "", false
	}
	afterGt := strings.TrimPrefix(rest, " ")
	dedented := strings.TrimPrefix(afterGt, "  ")
	return strings.TrimRight(dedented, " \t"), true
}

type glossaryTermBuilder struct {
	title        string
	shortMeaning string
	fullTitle    string
	category     string
	date         string
	line         int
	bodyLines    []string
	example      *glossaryExampleBuilder
	inExample    bool
	inFence      bool
}

func newGlossaryTermBuilder(h parsedGlossaryHeading, category string, line int) *glossaryTermBuilder {
	var bodyLines []string
	if h.hasInline && h.inlineBody != "" {
		bodyLines = append(bodyLines, h.inlineBody)
	}
	return &glossaryTermBuilder{
		title:        h.title,
		shortMeaning: h.shortMeaning,
		fullTitle:    h.fullTitle,
		category:     category,
		date:         h.date,
		line:         line,
		bodyLines:    bodyLines,
	}
}

func (b *glossaryTermBuilder) pushLine(rawLine string) {
	if b.inExample {
		if content, ok := parseExampleLine(rawLine); ok {
			if strings.HasPrefix(strings.TrimLeft(content, " \t"), "```") {
				b.inFence = !b.inFence
			}
			if b.example != nil {
				b.example.lines = append(b.example.lines, content)
			}
			return
		}

		if b.inFence {
			if strings.HasPrefix(strings.TrimLeft(rawLine, " \t"), "```") {
				b.inFence = false
			}
			if b.example != nil {
				b.example.lines = append(b.example.lines, strings.TrimRight(rawLine, " \t"))
			}
			return
		}

		if strings.TrimSpace(rawLine) == "" {
			b.inExample = false
			return
		}

		b.inExample = false
	}

	trimmed := strings.TrimLeft(rawLine, " \t")
	if strings.HasPrefix(trimmed, "```") {
		b.inFence = !b.inFence
		b.bodyLines = append(b.bodyLines, strings.TrimRight(rawLine, " \t"))
		return
	}

	if b.inFence {
		b.bodyLines = append(b.bodyLines, strings.TrimRight(rawLine, " \t"))
		return
	}

	if title, ok := parseExampleHeader(rawLine); ok {
		b.example = &glossaryExampleBuilder{title: title}
		b.inExample = true
		return
	}

	b.bodyLines = append(b.bodyLines, strings.TrimRight(rawLine, " \t"))
}

func (b *glossaryTermBuilder) finish() GlossaryTerm {
	trimmed := trimBlankEdges(b.bodyLines)
	var ex *Example
	if b.example != nil {
		ex = b.example.finish()
	}
	return GlossaryTerm{
		Title:        b.title,
		ShortMeaning: b.shortMeaning,
		FullTitle:    b.fullTitle,
		Category:     b.category,
		Date:         b.date,
		Body:         strings.Join(trimmed, "\n"),
		Line:         b.line,
		Example:      ex,
	}
}

func trimBlankEdges(lines []string) []string {
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	end := len(lines)
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return lines[start:end]
}

// handleAPIGlossary serves published glossaries as JSON.
// Reads the folder fresh on every request: the glossary folder is small and
// fresh reads ensure vault edits appear immediately without cache staleness.
func (a *App) handleAPIGlossary(w http.ResponseWriter, r *http.Request) {
	dir := strings.TrimSpace(a.GlossaryDir)
	if dir == "" {
		dir = config.Env("GLOSSARY_DIR", "/data/glossary")
	}

	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		web.WriteJSON(w, http.StatusBadGateway, map[string]string{
			"error":  "glossary folder unavailable",
			"detail": fmt.Sprintf("glossary directory %q is missing or not a directory", dir),
		})
		return
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		web.WriteJSON(w, http.StatusBadGateway, map[string]string{
			"error":  "glossary folder unavailable",
			"detail": fmt.Sprintf("failed to read glossary directory %q: %v", dir, err),
		})
		return
	}

	var mdNames []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Ext(entry.Name()), ".md") {
			mdNames = append(mdNames, entry.Name())
		}
	}
	sort.Strings(mdNames)

	glossaries := make([]Glossary, 0, len(mdNames))
	for _, name := range mdNames {
		fullPath := filepath.Join(dir, name)
		g, publish, err := parseGlossaryFile(fullPath)
		if err != nil {
			web.WriteJSON(w, http.StatusBadGateway, map[string]string{
				"error":  "glossary folder unavailable",
				"detail": fmt.Sprintf("failed to read %q: %v", fullPath, err),
			})
			return
		}
		if publish {
			glossaries = append(glossaries, g)
		}
	}

	web.WriteJSON(w, http.StatusOK, map[string]any{
		"glossaries": glossaries,
	})
}
