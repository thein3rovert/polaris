package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseGlossaryFixtures(t *testing.T) {
	t.Run("legacy panel with frontmatter", func(t *testing.T) {
		input := `---
updated: 2026-11-25
publish: true
---

# Network Glossary

## Networking basics

- **Access VLAN (assign a port to a VLAN, ` + "`switchport access vlan`" + `)** *(learnt 2026-11-25)*
  - **What it is:** an access port belongs to exactly one VLAN.
  - **Example:** legacy bullet stays in body.
`
		g, publish := parseGlossaryWithMeta(input)
		if !publish {
			t.Fatalf("expected publish=true")
		}
		if g.Name != "Network Glossary" {
			t.Fatalf("name=%q, want Network Glossary", g.Name)
		}
		if g.Updated != "2026-11-25" {
			t.Fatalf("updated=%q, want 2026-11-25", g.Updated)
		}
		if len(g.Terms) != 1 {
			t.Fatalf("len(terms)=%d, want 1", len(g.Terms))
		}
		term := g.Terms[0]
		if term.Title != "Access VLAN" {
			t.Fatalf("title=%q, want Access VLAN", term.Title)
		}
		if term.ShortMeaning != "" {
			t.Fatalf("short_meaning=%q, want empty", term.ShortMeaning)
		}
		if term.Category != "Networking basics" {
			t.Fatalf("category=%q, want Networking basics", term.Category)
		}
		if term.Date != "2026-11-25" {
			t.Fatalf("date=%q, want 2026-11-25", term.Date)
		}
		if !strings.Contains(term.Body, "**What it is:**") || !strings.Contains(term.Body, "**Example:**") {
			t.Fatalf("body missing expected bullets: %q", term.Body)
		}
		if term.Line != 10 {
			t.Fatalf("line=%d, want 10", term.Line)
		}
	})

	t.Run("canonical pipe one-liner with trailing learnt date", func(t *testing.T) {
		input := `# Network Glossary

## Networking basics

- **Enable a port (` + "`no shutdown`" + `) | turn a port on**: turning a switch port on so devices can connect. *(learnt 2026-11-10)*
`
		g := ParseGlossary(input)
		if len(g.Terms) != 1 {
			t.Fatalf("len(terms)=%d, want 1", len(g.Terms))
		}
		term := g.Terms[0]
		if term.Title != "Enable a port" {
			t.Fatalf("title=%q, want Enable a port", term.Title)
		}
		if term.ShortMeaning != "turn a port on" {
			t.Fatalf("short_meaning=%q, want turn a port on", term.ShortMeaning)
		}
		if term.Date != "2026-11-10" {
			t.Fatalf("date=%q, want 2026-11-10", term.Date)
		}
		if !strings.Contains(term.Body, "turning a switch port on") {
			t.Fatalf("body=%q missing definition", term.Body)
		}
		if strings.Contains(term.Body, "learnt") || strings.Contains(term.Body, "2026-11-10") {
			t.Fatalf("body=%q should not contain learnt date marker", term.Body)
		}
	})

	t.Run("collapsible example extracted and excluded from body", func(t *testing.T) {
		input := `# Network Glossary

## Networking basics

- **DHCP Member (Infoblox) | runs DHCP and hands out leases** *(learnt 2026-11-25)*
  - **What it is:** an Infoblox appliance serving DHCP leases.
  > [!example]- Example
  > lab example line
`
		g := ParseGlossary(input)
		if len(g.Terms) != 1 {
			t.Fatalf("len(terms)=%d, want 1", len(g.Terms))
		}
		term := g.Terms[0]
		if term.Example == nil {
			t.Fatalf("expected non-nil Example")
		}
		if term.Example.Title != "Example" {
			t.Fatalf("example title=%q, want Example", term.Example.Title)
		}
		if !strings.Contains(term.Example.Body, "lab example line") {
			t.Fatalf("example body=%q missing lab example line", term.Example.Body)
		}
		if strings.Contains(term.Body, "lab example line") || strings.Contains(term.Body, "[!example]") {
			t.Fatalf("term body=%q must not contain example content", term.Body)
		}
	})

	t.Run("fenced code block creates no phantom terms", func(t *testing.T) {
		input := "# Network Glossary\n\n## Infoblox\n\n" +
			"- **Network | IP subnet scope** *(learnt 2026-11-21)*\n" +
			"  - **How it's laid out:**\n" +
			"    ```text\n" +
			"    Network 10.82.4.0/25\n" +
			"- **NotATerm**: fake\n" +
			"## Fake\n" +
			"    ```\n" +
			"- **Range | DHCP address range** *(learnt 2026-11-22)*\n" +
			"  - **What it is:** dynamic range.\n"

		g := ParseGlossary(input)
		if len(g.Terms) != 2 {
			t.Fatalf("len(terms)=%d, want 2", len(g.Terms))
		}
		if g.Terms[0].Title != "Network" {
			t.Fatalf("terms[0].Title=%q, want Network", g.Terms[0].Title)
		}
		if !strings.Contains(g.Terms[0].Body, "NotATerm") || !strings.Contains(g.Terms[0].Body, "## Fake") {
			t.Fatalf("terms[0].Body missing verbatim fenced lines: %q", g.Terms[0].Body)
		}
		if g.Terms[1].Title != "Range" || g.Terms[1].Category != "Infoblox" {
			t.Fatalf("terms[1]=%+v, want Range in Infoblox", g.Terms[1])
		}
	})

	t.Run("stub glossary parses to zero terms", func(t *testing.T) {
		g := ParseGlossary("# Nix Glossary\n\n- direnv reload\n- direnv allow\n")
		if len(g.Terms) != 0 {
			t.Fatalf("len(terms)=%d, want 0", len(g.Terms))
		}
	})
}

func TestGlossaryPublishFilter(t *testing.T) {
	dir := t.TempDir()

	pub := `---
updated: 2026-12-01
publish: true
---

# Public Glossary

## Basics

- **Public Term | visible everywhere** *(learnt 2026-12-01)*
  - **What it is:** a public term.
`
	priv := `---
updated: 2026-12-01
---

# Private Glossary

## Basics

- **Secret Term | internal only** *(learnt 2026-12-01)*
  - **What it is:** should not be published.
`
	falseDoc := `---
updated: 2026-12-01
publish: false
---

# Hidden Glossary

## Basics

- **Hidden Term | explicitly off** *(learnt 2026-12-01)*
  - **What it is:** should not be published.
`

	if err := os.WriteFile(filepath.Join(dir, "pub.md"), []byte(pub), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "priv.md"), []byte(priv), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "false.md"), []byte(falseDoc), 0o600); err != nil {
		t.Fatal(err)
	}

	app := &App{GlossaryDir: dir}
	req := httptest.NewRequest(http.MethodGet, "/api/glossary", nil)
	rec := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("content-type=%q, want application/json", ct)
	}

	body := rec.Body.String()
	if !strings.Contains(body, "Public Term") || !strings.Contains(body, "Public Glossary") {
		t.Fatalf("response missing published glossary/term: %s", body)
	}
	for _, forbidden := range []string{"Secret Term", "Private Glossary", "Hidden Term", "Hidden Glossary"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("response leaked unpublished content %q: %s", forbidden, body)
		}
	}
}

func TestGlossaryMissingDirIsJSONError(t *testing.T) {
	app := &App{GlossaryDir: "/nonexistent-glossary-dir-xyz-99999"}
	req := httptest.NewRequest(http.MethodGet, "/api/glossary", nil)
	rec := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status=%d, want 502; body=%s", rec.Code, rec.Body.String())
	}

	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("expected valid JSON error body, got %q: %v", rec.Body.String(), err)
	}
	if _, ok := payload["error"]; !ok {
		t.Fatalf("JSON error body missing 'error' key: %v", payload)
	}
}

func TestParseGlossaryV2(t *testing.T) {
	t.Run("v2 canonical term with frontmatter, also, learnt, and related", func(t *testing.T) {
		input := `---
title: Network Glossary
description: Plain-English notes
  on networking.
date: 2026-10-05
updated: 2026-12-30
tags:
  - glossary
status: active
publish: true
---
# Network Glossary

## Switching and VLANs

### Access VLAN
*Also: ` + "`switchport access vlan`" + `, access port · Learnt: 2026-11-25*

- **What it is:** The single VLAN assigned to a switch access port.
- **Example:** ` + "`VLAN 20`" + ` for user desks.
- **Related concepts:** [Access Point](#access-point), [Port](#port)
`
		g, publish := parseGlossaryWithMeta(input)
		if !publish {
			t.Fatalf("expected publish=true")
		}
		if g.Title != "Network Glossary" || g.Description != "Plain-English notes on networking." || g.Date != "2026-10-05" || g.Updated != "2026-12-30" || g.Status != "active" {
			t.Fatalf("unexpected frontmatter fields: %+v", g)
		}
		if len(g.Terms) != 1 {
			t.Fatalf("len(terms)=%d, want 1", len(g.Terms))
		}
		term := g.Terms[0]
		if term.Title != "Access VLAN" || term.FullTitle != "Access VLAN" || term.ShortMeaning != "" {
			t.Fatalf("unexpected heading fields: %+v", term)
		}
		if len(term.Also) != 2 || term.Also[0] != "switchport access vlan" || term.Also[1] != "access port" {
			t.Fatalf("also=%v, want [switchport access vlan, access port]", term.Also)
		}
		if term.Date != "2026-11-25" {
			t.Fatalf("date=%q, want 2026-11-25", term.Date)
		}
		if strings.Contains(term.Body, "*Also:") || strings.Contains(term.Body, "### Access VLAN") {
			t.Fatalf("body should exclude heading and Also line: %q", term.Body)
		}
		if len(term.Related) != 2 || term.Related[0] != (RelatedLink{Label: "Access Point", Anchor: "access-point"}) || term.Related[1] != (RelatedLink{Label: "Port", Anchor: "port"}) {
			t.Fatalf("related=%+v", term.Related)
		}
	})

	t.Run("v2 term without Also line", func(t *testing.T) {
		input := `# ServiceNow Glossary

## Platform basics

### Record Producer

- **What it is:** A catalog item that creates a task record.
- **Related concepts:** [Catalog Item](#catalog-item)
`
		g := ParseGlossary(input)
		if len(g.Terms) != 1 {
			t.Fatalf("len(terms)=%d, want 1", len(g.Terms))
		}
		term := g.Terms[0]
		if len(term.Also) != 0 || term.Date != "" {
			t.Fatalf("expected empty also/date, got also=%v date=%q", term.Also, term.Date)
		}
		if len(term.Related) != 1 || term.Related[0].Anchor != "catalog-item" {
			t.Fatalf("unexpected related: %+v", term.Related)
		}
	})

	t.Run("v2 fence with fake heading and related after fence", func(t *testing.T) {
		input := "# Network Glossary\n\n## Infoblox\n\n" +
			"### Network\n" +
			"*Also: `scope` · Learnt: 2026-11-21*\n\n" +
			"- **What it is:** A subnet container.\n" +
			"```text\n" +
			"### Fake Heading\n" +
			"- **Related concepts:** [Ignored](#ignored)\n" +
			"```\n" +
			"- **Related concepts:** [DHCP Range](#dhcp-range)\n"

		g := ParseGlossary(input)
		if len(g.Terms) != 1 {
			t.Fatalf("len(terms)=%d, want 1", len(g.Terms))
		}
		term := g.Terms[0]
		if !strings.Contains(term.Body, "### Fake Heading") {
			t.Fatalf("body missing verbatim fenced heading: %q", term.Body)
		}
		if len(term.Related) != 1 || term.Related[0].Anchor != "dhcp-range" {
			t.Fatalf("expected only dhcp-range related link, got %+v", term.Related)
		}
	})

	t.Run("mixed v1 and v2 in one file both parse", func(t *testing.T) {
		input := `# Network Glossary

## Mixed

- **Trunk port** *(learnt 2026-11-20)*
  - **What it is:** A switch port carrying tagged traffic.

### Modern Term
*Also: ` + "`modern`" + ` · Learnt: 2026-12-30*

- **What it is:** A v2 heading term.
`
		g := ParseGlossary(input)
		if len(g.Terms) != 2 {
			t.Fatalf("len(terms)=%d, want 2", len(g.Terms))
		}
		if g.Terms[0].Title != "Trunk port" || g.Terms[0].Date != "2026-11-20" {
			t.Fatalf("unexpected v1 term: %+v", g.Terms[0])
		}
		if g.Terms[1].Title != "Modern Term" || len(g.Terms[1].Also) != 1 || g.Terms[1].Also[0] != "modern" {
			t.Fatalf("unexpected v2 term: %+v", g.Terms[1])
		}
	})
}

func TestGlossaryDraftAndInboxExcludedEvenWhenPublished(t *testing.T) {
	dir := t.TempDir()

	active := `---
title: Public Glossary
status: active
publish: true
---
# Public Glossary

## Basics

### Active Term
- **What it is:** Visible.
`
	draft := `---
title: Draft Glossary
status: draft
publish: true
---
# Draft Glossary

## Basics

### Draft Term
- **What it is:** Must be excluded despite publish: true.
`
	inbox := `---
title: Glossary Inbox
status: active
publish: true
---
# Glossary Inbox

## To define

### Inbox Term
- **What it is:** Must be excluded by underscore filename.
`

	for name, content := range map[string]string{
		"active.md": active,
		"draft.md":  draft,
		"_inbox.md": inbox,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	app := &App{GlossaryDir: dir}
	rec := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/glossary", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Active Term") {
		t.Fatalf("expected Active Term in response: %s", body)
	}
	for _, forbidden := range []string{"Draft Term", "Draft Glossary", "Inbox Term", "Glossary Inbox"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("response leaked excluded content %q: %s", forbidden, body)
		}
	}
}
