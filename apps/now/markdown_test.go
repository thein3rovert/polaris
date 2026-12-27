package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/thein3rovert/polaris/pkg/sqlite"
)

func TestRenderMarkdownMediaAndMermaid(t *testing.T) {
	src := strings.Join([]string{
		"Checking out a diagram:",
		"",
		"```mermaid",
		"graph LR",
		"  A[Polaris] --> B[Blog]",
		"```",
		"",
		"[Morning walk voice note](/files/walk.m4a)",
		"",
		"![Homelab rack](/files/rack.png)",
	}, "\n")

	res := RenderMarkdown(src)
	if !res.HasMermaid {
		t.Fatalf("expected HasMermaid=true")
	}
	for _, want := range []string{
		`<div class="diagram-box"><div class="mermaid">`,
		`<div class="audio-card"><div class="audio-caption">Morning walk voice note</div><audio controls preload="metadata" src="/files/walk.m4a"></audio></div>`,
		`<img src="/files/rack.png" alt="Homelab rack"`,
	} {
		if !strings.Contains(res.HTML, want) {
			t.Errorf("rendered HTML missing %q\ngot:\n%s", want, res.HTML)
		}
	}
}

func TestSQLitePostsStatusAndFiles(t *testing.T) {
	db, err := sqlite.Open(":memory:", migrations)
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	defer db.Close()

	st, err := upsertStatus(db, "- Building Polaris\n- Cycling")
	if err != nil {
		t.Fatalf("upsertStatus: %v", err)
	}
	gotSt, err := getStatus(db)
	if err != nil || gotSt.Content != st.Content {
		t.Fatalf("getStatus mismatch: %+v vs %+v (err=%v)", gotSt, st, err)
	}

	p1, err := createPost(db, "Hello Polaris", "", "First **update**", "nixos, homelab", "published")
	if err != nil {
		t.Fatalf("createPost: %v", err)
	}
	if p1.Slug != "hello-polaris" {
		t.Errorf("slug = %q, want hello-polaris", p1.Slug)
	}
	p2, err := createPost(db, "Hello Polaris", "", "Second draft", "", "draft")
	if err != nil {
		t.Fatalf("createPost duplicate slug: %v", err)
	}
	if p2.Slug != "hello-polaris-2" {
		t.Errorf("duplicate slug = %q, want hello-polaris-2", p2.Slug)
	}

	pub, err := listPosts(db, true, 10)
	if err != nil || len(pub) != 1 {
		t.Fatalf("expected 1 published post, got %d (err=%v)", len(pub), err)
	}
	all, err := listPosts(db, false, 10)
	if err != nil || len(all) != 2 {
		t.Fatalf("expected 2 total posts, got %d (err=%v)", len(all), err)
	}

	store, err := NewLocalStorage(filepath.Join(t.TempDir(), "uploads"))
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}
	if err := store.Put("clip.mp3", []byte("fake-mp3")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	rec, err := createFile(db, "clip.mp3", "clip.mp3", "audio/mpeg", 8, store.Name())
	if err != nil || rec.Filename != "clip.mp3" {
		t.Fatalf("createFile: %+v (err=%v)", rec, err)
	}
}
