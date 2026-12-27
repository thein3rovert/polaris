package main

import (
	"bytes"
	"html"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	gmhtml "github.com/yuin/goldmark/renderer/html"
)

var mdRenderer = goldmark.New(
	goldmark.WithExtensions(
		extension.GFM,
		extension.Footnote,
		extension.Typographer,
	),
	goldmark.WithRendererOptions(
		gmhtml.WithUnsafe(),
	),
)

var (
	mermaidPreRe = regexp.MustCompile(`(?s)<pre><code class="language-mermaid">(.*?)</code></pre>`)
	audioLinkRe  = regexp.MustCompile(`<p><a href="([^"]+\.(?:mp3|m4a|ogg|oga|wav|webm|flac)(?:\?[^"]*)?)">([^<]*)</a></p>`)
)

// RenderResult holds rendered HTML plus feature flags (e.g. whether to load Mermaid).
type RenderResult struct {
	HTML       string
	HasMermaid bool
}

// RenderMarkdown converts Markdown to HTML with first-class support for:
//   - Images & SVG diagrams
//   - Mermaid fenced blocks (```mermaid ... ```)
//   - Standalone audio links automatically rendered as styled Ardoise <audio> cards
func RenderMarkdown(src string) RenderResult {
	if strings.TrimSpace(src) == "" {
		return RenderResult{}
	}
	var buf bytes.Buffer
	if err := mdRenderer.Convert([]byte(src), &buf); err != nil {
		return RenderResult{HTML: "<p>" + html.EscapeString(src) + "</p>"}
	}
	out := buf.String()

	hasMermaid := false
	out = mermaidPreRe.ReplaceAllStringFunc(out, func(match string) string {
		hasMermaid = true
		sub := mermaidPreRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		return `<div class="diagram-box"><div class="mermaid">` + sub[1] + `</div></div>`
	})

	out = audioLinkRe.ReplaceAllStringFunc(out, func(match string) string {
		sub := audioLinkRe.FindStringSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		href := sub[1]
		label := strings.TrimSpace(sub[2])
		caption := ""
		if label != "" && label != href {
			caption = `<div class="audio-caption">` + label + `</div>`
		}
		return `<div class="audio-card">` + caption + `<audio controls preload="metadata" src="` + href + `"></audio></div>`
	})

	return RenderResult{HTML: out, HasMermaid: hasMermaid}
}

func markdownSnippetForFile(url, originalName, contentType string) string {
	ct := strings.ToLower(contentType)
	lower := strings.ToLower(originalName)
	label := strings.TrimSuffix(originalName, filepathExt(originalName))
	if label == "" {
		label = "attachment"
	}
	switch {
	case strings.HasPrefix(ct, "image/"):
		return "![" + label + "](" + url + ")"
	case strings.HasPrefix(ct, "audio/") || isAudioExt(lower):
		return "[" + label + "](" + url + ")"
	default:
		return "[" + originalName + "](" + url + ")"
	}
}

func filepathExt(name string) string {
	if i := strings.LastIndex(name, "."); i > 0 {
		return name[i:]
	}
	return ""
}

func isAudioExt(name string) bool {
	for _, ext := range []string{".mp3", ".m4a", ".ogg", ".oga", ".wav", ".webm", ".flac"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}
