package main

import (
	"database/sql"
	"encoding/xml"
	"fmt"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/thein3rovert/polaris/pkg/ardoise"
	"github.com/thein3rovert/polaris/pkg/auth"
	"github.com/thein3rovert/polaris/pkg/web"
)

const maxUploadBytes int64 = 25 * 1024 * 1024 // 25 MB (plenty for images, SVGs, and audio clips)

type App struct {
	DB            *sql.DB
	Storage       Storage
	Sessions      *auth.SessionStore
	AdminPassword string
	APIKey        string
	SiteURL       string
	GlossaryDir   string
}

func (a *App) Routes() http.Handler {
	mux := http.NewServeMux()

	// Shared Polaris Ardoise design system
	mux.Handle("/ardoise/", http.StripPrefix("/ardoise/", ardoise.Handler()))

	// Health & public views
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /{$}", a.handlePublicHome)
	mux.HandleFunc("GET /p/{slug}", a.handlePublicPost)
	mux.HandleFunc("GET /feed.xml", a.handleRSS)
	mux.HandleFunc("GET /files/{filename}", a.handleServeFile)

	// Public JSON API (consumed by blog.thein3rovert.dev/now)
	mux.HandleFunc("GET /api/now", a.withCORS(a.handleAPINow))
	mux.HandleFunc("GET /api/glossary", a.withCORS(a.handleAPIGlossary))
	mux.HandleFunc("GET /api/posts", a.withCORS(a.handleAPIListPosts))
	mux.HandleFunc("GET /api/posts/{slug}", a.withCORS(a.handleAPIGetPost))

	// Authenticated JSON API (X-API-Key — for CLI, Obsidian, shortcuts)
	mux.HandleFunc("POST /api/posts", auth.RequireAPIKey(a.APIKey, a.handleAPICreatePost))
	mux.HandleFunc("PUT /api/status", auth.RequireAPIKey(a.APIKey, a.handleAPIUpdateStatus))
	mux.HandleFunc("POST /api/files", auth.RequireAPIKey(a.APIKey, a.handleAPIUploadFile))

	// Admin UI (session cookie auth)
	mux.HandleFunc("GET /admin/login", a.handleLoginForm)
	mux.HandleFunc("POST /admin/login", a.handleLoginSubmit)
	mux.HandleFunc("POST /admin/logout", a.handleLogout)
	mux.HandleFunc("GET /admin", a.requireAdmin(a.handleAdminDashboard))
	mux.HandleFunc("POST /admin/status", a.requireAdmin(a.handleAdminStatus))
	mux.HandleFunc("POST /admin/posts", a.requireAdmin(a.handleAdminCreatePost))
	mux.HandleFunc("GET /admin/posts/{id}/edit", a.requireAdmin(a.handleAdminEditForm))
	mux.HandleFunc("POST /admin/posts/{id}/edit", a.requireAdmin(a.handleAdminEditSubmit))
	mux.HandleFunc("POST /admin/posts/{id}/delete", a.requireAdmin(a.handleAdminDeletePost))
	mux.HandleFunc("POST /admin/upload", a.requireAdmin(a.handleAPIUploadFile))
	mux.HandleFunc("POST /admin/files/{filename}/delete", a.requireAdmin(a.handleAdminDeleteFile))
	mux.HandleFunc("POST /admin/preview", a.requireAdmin(a.handleAdminPreview))

	return mux
}

func (a *App) withCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		next(w, r)
	}
}

func (a *App) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.AdminPassword == "" {
			http.Error(w, "ADMIN_PASSWORD is not configured", http.StatusServiceUnavailable)
			return
		}
		if !a.Sessions.Valid(r) {
			if strings.HasPrefix(r.URL.Path, "/admin/upload") || strings.HasPrefix(r.URL.Path, "/admin/preview") {
				web.WriteError(w, http.StatusUnauthorized, "login required")
				return
			}
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

// ---- Public HTML & Files ----

func (a *App) handlePublicHome(w http.ResponseWriter, r *http.Request) {
	st, err := getStatus(a.DB)
	if err != nil {
		http.Error(w, "failed to load status", http.StatusInternalServerError)
		return
	}
	posts, err := listPosts(a.DB, true, 30)
	if err != nil {
		http.Error(w, "failed to load posts", http.StatusInternalServerError)
		return
	}
	statusRes := RenderMarkdown(st.Content)
	hasMermaid := statusRes.HasMermaid
	rendered := make([]RenderedPost, 0, len(posts))
	for _, p := range posts {
		res := RenderMarkdown(p.Content)
		if res.HasMermaid {
			hasMermaid = true
		}
		rendered = append(rendered, RenderedPost{Post: p, HTML: res.HTML, HasMermaid: res.HasMermaid})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = PublicHome(st, statusRes.HTML, rendered, hasMermaid, a.Sessions.Valid(r)).Render(r.Context(), w)
}

func (a *App) handlePublicPost(w http.ResponseWriter, r *http.Request) {
	p, err := getPostBySlug(a.DB, r.PathValue("slug"))
	if err != nil {
		http.Error(w, "failed to load post", http.StatusInternalServerError)
		return
	}
	if p == nil || (p.Status != "published" && !a.Sessions.Valid(r)) {
		http.NotFound(w, r)
		return
	}
	res := RenderMarkdown(p.Content)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = PublicPost(RenderedPost{Post: *p, HTML: res.HTML, HasMermaid: res.HasMermaid}, a.Sessions.Valid(r)).Render(r.Context(), w)
}

func (a *App) handleServeFile(w http.ResponseWriter, r *http.Request) {
	filename := r.PathValue("filename")
	rec, err := getFileByName(a.DB, filename)
	if err != nil {
		http.Error(w, "failed to look up file", http.StatusInternalServerError)
		return
	}
	if rec == nil {
		http.NotFound(w, r)
		return
	}
	if err := a.Storage.Serve(w, r, rec.Filename, rec.ContentType); err != nil {
		http.NotFound(w, r)
	}
}

type rssDoc struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Items       []rssItem `xml:"item"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
}

func (a *App) handleRSS(w http.ResponseWriter, r *http.Request) {
	posts, err := listPosts(a.DB, true, 30)
	if err != nil {
		http.Error(w, "failed to load feed", http.StatusInternalServerError)
		return
	}
	items := make([]rssItem, 0, len(posts))
	for _, p := range posts {
		pub := p.PublishedAt
		if t, err := time.Parse(time.RFC3339, p.PublishedAt); err == nil {
			pub = t.UTC().Format(time.RFC1123Z)
		}
		link := strings.TrimRight(a.SiteURL, "/") + "/p/" + p.Slug
		title := p.Title
		if title == "" {
			title = p.DisplayDate()
		}
		items = append(items, rssItem{
			Title:       title,
			Link:        link,
			GUID:        link,
			PubDate:     pub,
			Description: RenderMarkdown(p.Content).HTML,
		})
	}
	doc := rssDoc{
		Version: "2.0",
		Channel: rssChannel{
			Title:       "Polaris /now",
			Link:        a.SiteURL,
			Description: "Short updates, photos, audio notes, and diagrams",
			Items:       items,
		},
	}
	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		http.Error(w, "marshal rss", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	_, _ = w.Write(out)
}

// ---- JSON API ----

func (a *App) handleAPINow(w http.ResponseWriter, r *http.Request) {
	limit := parseLimit(r, 20)
	st, err := getStatus(a.DB)
	if err != nil {
		web.WriteError(w, http.StatusInternalServerError, "failed to load status")
		return
	}
	posts, err := listPosts(a.DB, true, limit)
	if err != nil {
		web.WriteError(w, http.StatusInternalServerError, "failed to load posts")
		return
	}
	if posts == nil {
		posts = []Post{}
	}
	web.WriteJSON(w, http.StatusOK, map[string]any{
		"status": st,
		"posts":  posts,
	})
}

func (a *App) handleAPIListPosts(w http.ResponseWriter, r *http.Request) {
	posts, err := listPosts(a.DB, true, parseLimit(r, 20))
	if err != nil {
		web.WriteError(w, http.StatusInternalServerError, "failed to load posts")
		return
	}
	if posts == nil {
		posts = []Post{}
	}
	web.WriteJSON(w, http.StatusOK, map[string]any{"posts": posts})
}

func (a *App) handleAPIGetPost(w http.ResponseWriter, r *http.Request) {
	p, err := getPostBySlug(a.DB, r.PathValue("slug"))
	if err != nil {
		web.WriteError(w, http.StatusInternalServerError, "failed to load post")
		return
	}
	if p == nil || p.Status != "published" {
		web.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	web.WriteJSON(w, http.StatusOK, p)
}

func (a *App) handleAPICreatePost(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title   string `json:"title"`
		Slug    string `json:"slug"`
		Content string `json:"content"`
		Tags    string `json:"tags"`
		Status  string `json:"status"`
	}
	if !web.DecodeJSON(w, r, &req, 1<<20) {
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		web.WriteError(w, http.StatusBadRequest, "content is required")
		return
	}
	p, err := createPost(a.DB, req.Title, req.Slug, req.Content, req.Tags, req.Status)
	if err != nil {
		web.WriteError(w, http.StatusInternalServerError, "failed to create post")
		return
	}
	web.WriteJSON(w, http.StatusCreated, p)
}

func (a *App) handleAPIUpdateStatus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content string `json:"content"`
	}
	if !web.DecodeJSON(w, r, &req, 1<<20) {
		return
	}
	st, err := upsertStatus(a.DB, req.Content)
	if err != nil {
		web.WriteError(w, http.StatusInternalServerError, "failed to update status")
		return
	}
	web.WriteJSON(w, http.StatusOK, st)
}

func (a *App) handleAPIUploadFile(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+1024*1024)
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		web.WriteError(w, http.StatusBadRequest, "failed to parse upload")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		web.WriteError(w, http.StatusBadRequest, "file field is required")
		return
	}
	defer file.Close()

	data, err := readBounded(file, maxUploadBytes)
	if err != nil {
		web.WriteError(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	}

	origName := "upload"
	if header != nil && header.Filename != "" {
		origName = filepath.Base(header.Filename)
	}
	ext := strings.ToLower(filepath.Ext(origName))
	ct := ""
	if header != nil {
		ct = header.Header.Get("Content-Type")
	}
	if ct == "" || ct == "application/octet-stream" {
		if ext == ".svg" {
			ct = "image/svg+xml"
		} else if guessed := mime.TypeByExtension(ext); guessed != "" {
			ct = guessed
		} else {
			ct = http.DetectContentType(data)
		}
	}

	id, err := auth.ShortID(10)
	if err != nil {
		web.WriteError(w, http.StatusInternalServerError, "id generation failed")
		return
	}
	stored := strings.ToLower(id) + ext
	if err := a.Storage.Put(stored, data); err != nil {
		web.WriteError(w, http.StatusInternalServerError, "failed to write file")
		return
	}
	rec, err := createFile(a.DB, stored, origName, ct, int64(len(data)), a.Storage.Name())
	if err != nil {
		_ = a.Storage.Delete(stored)
		web.WriteError(w, http.StatusInternalServerError, "failed to record file")
		return
	}
	relURL := "/files/" + rec.Filename
	web.WriteJSON(w, http.StatusCreated, map[string]any{
		"url":           relURL,
		"filename":      rec.Filename,
		"original_name": rec.OriginalName,
		"content_type":  rec.ContentType,
		"size":          rec.Size,
		"markdown":      markdownSnippetForFile(relURL, rec.OriginalName, rec.ContentType),
	})
}

// ---- Admin HTML ----

func (a *App) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	if a.Sessions.Valid(r) {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = LoginPage("").Render(r.Context(), w)
}

func (a *App) handleLoginSubmit(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	if !auth.VerifyPassword(a.AdminPassword, r.FormValue("password")) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_ = LoginPage("Invalid password").Render(r.Context(), w)
		return
	}
	if err := a.Sessions.Create(w, r); err != nil {
		http.Error(w, "session error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	a.Sessions.Clear(w, r)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *App) handleAdminDashboard(w http.ResponseWriter, r *http.Request) {
	st, err := getStatus(a.DB)
	if err != nil {
		http.Error(w, "load status", http.StatusInternalServerError)
		return
	}
	posts, err := listPosts(a.DB, false, 100)
	if err != nil {
		http.Error(w, "load posts", http.StatusInternalServerError)
		return
	}
	files, err := listFiles(a.DB, 40)
	if err != nil {
		http.Error(w, "load files", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = AdminDashboard(st, posts, files, r.URL.Query().Get("ok")).Render(r.Context(), w)
}

func (a *App) handleAdminStatus(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	if _, err := upsertStatus(a.DB, r.FormValue("content")); err != nil {
		http.Error(w, "save status", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin?ok=Summary+updated", http.StatusSeeOther)
}

func (a *App) handleAdminCreatePost(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	content := strings.TrimSpace(r.FormValue("content"))
	if content == "" {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}
	if _, err := createPost(a.DB, r.FormValue("title"), "", content, r.FormValue("tags"), r.FormValue("status")); err != nil {
		http.Error(w, "create post", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin?ok=Update+published", http.StatusSeeOther)
}

func (a *App) handleAdminEditForm(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	p, err := getPostByID(a.DB, id)
	if err != nil || p == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = AdminEditPost(*p).Render(r.Context(), w)
}

func (a *App) handleAdminEditSubmit(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	if _, err := updatePost(a.DB, id, r.FormValue("title"), r.FormValue("slug"), r.FormValue("content"), r.FormValue("tags"), r.FormValue("status")); err != nil {
		http.Error(w, "update post", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/admin?ok=Update+saved", http.StatusSeeOther)
}

func (a *App) handleAdminDeletePost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	_ = deletePost(a.DB, id)
	http.Redirect(w, r, "/admin?ok=Update+deleted", http.StatusSeeOther)
}

func (a *App) handleAdminDeleteFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("filename")
	_ = a.Storage.Delete(name)
	_ = deleteFileRecord(a.DB, name)
	http.Redirect(w, r, "/admin?ok=File+deleted", http.StatusSeeOther)
}

func (a *App) handleAdminPreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content string `json:"content"`
	}
	if !web.DecodeJSON(w, r, &req, 1<<20) {
		return
	}
	res := RenderMarkdown(req.Content)
	web.WriteJSON(w, http.StatusOK, map[string]any{
		"html":        res.HTML,
		"has_mermaid": res.HasMermaid,
	})
}

func parseLimit(r *http.Request, fallback int) int {
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 200 {
			return n
		}
	}
	return fallback
}

func seedIfEmpty(db *sql.DB) {
	st, err := getStatus(db)
	if err != nil || st.UpdatedAt != "" {
		return
	}
	if posts, err := listPosts(db, false, 1); err != nil || len(posts) > 0 {
		return
	}
	_, _ = upsertStatus(db, strings.Join([]string{
		"- Building **Polaris**, a small suite of self-hosted Go personal apps with Ardoise Dark",
		"- Running my blog on a single self-contained Go binary on `bellamy`",
		"- Cycling & tinkering with NixOS and homelab automation",
	}, "\n"))
}

func listenBanner(addr string) string {
	return fmt.Sprintf("polaris/now listening on %s", addr)
}
