package main

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thein3rovert/polaris/pkg/auth"
	"github.com/thein3rovert/polaris/pkg/sqlite"
)

func newTestApp(t *testing.T) (*App, http.Handler) {
	t.Helper()
	db, err := sqlite.Open(":memory:", migrations)
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	seedIfEmpty(db)

	store, err := NewLocalStorage(filepath.Join(t.TempDir(), "uploads"))
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}

	app := &App{
		DB:            db,
		Storage:       store,
		Sessions:      auth.NewSessionStore("test_session", time.Hour),
		AdminPassword: "secret-password",
		APIKey:        "test-api-key",
		SiteURL:       "http://localhost:3535",
	}
	return app, app.Routes()
}

func TestPublicAndAPIFlow(t *testing.T) {
	_, h := newTestApp(t)

	// 1. Health & Ardoise assets
	for _, p := range []string{"/healthz", "/ardoise/ardoise.css", "/ardoise/icon.svg", "/", "/feed.xml"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status %d, want 200", p, rec.Code)
		}
	}

	// 2. Unauthorized API post rejected
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/posts", strings.NewReader(`{"content":"hi"}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST /api/posts without key: status %d, want 401", rec.Code)
	}

	// 3. Upload audio file via X-API-Key
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "demo-voice.mp3")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = fw.Write([]byte("ID3-fake-audio-payload"))
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/files", &body)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upReq.Header.Set("X-API-Key", "test-api-key")
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/files: status %d body=%s", upRec.Code, upRec.Body.String())
	}
	var upResp struct {
		URL      string `json:"url"`
		Markdown string `json:"markdown"`
	}
	if err := json.Unmarshal(upRec.Body.Bytes(), &upResp); err != nil {
		t.Fatalf("unmarshal upload resp: %v", err)
	}
	if !strings.HasPrefix(upResp.URL, "/files/") {
		t.Fatalf("unexpected upload url: %q", upResp.URL)
	}

	// Verify file serves with HTTP Range support
	fileReq := httptest.NewRequest(http.MethodGet, upResp.URL, nil)
	fileReq.Header.Set("Range", "bytes=0-3")
	fileRec := httptest.NewRecorder()
	h.ServeHTTP(fileRec, fileReq)
	if fileRec.Code != http.StatusPartialContent || fileRec.Body.String() != "ID3-" {
		t.Fatalf("Range GET %s: status=%d body=%q", upResp.URL, fileRec.Code, fileRec.Body.String())
	}

	// 4. Create post via X-API-Key referencing uploaded audio + mermaid
	postJSON := `{"title":"First Audio Note","content":"Check out this note:\n\n` + upResp.Markdown + `\n\n` + "```mermaid\\ngraph LR\\n  A-->B\\n```" + `","tags":"audio,homelab","status":"published"}`
	postReq := httptest.NewRequest(http.MethodPost, "/api/posts", strings.NewReader(postJSON))
	postReq.Header.Set("X-API-Key", "test-api-key")
	postRec := httptest.NewRecorder()
	h.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/posts: status %d body=%s", postRec.Code, postRec.Body.String())
	}

	// 5. Verify GET /api/now returns status + newly published post
	nowRec := httptest.NewRecorder()
	h.ServeHTTP(nowRec, httptest.NewRequest(http.MethodGet, "/api/now", nil))
	if nowRec.Code != http.StatusOK {
		t.Fatalf("GET /api/now: status %d", nowRec.Code)
	}
	if !strings.Contains(nowRec.Body.String(), "first-audio-note") {
		t.Fatalf("GET /api/now missing created post: %s", nowRec.Body.String())
	}

	// 6. Verify rendered HTML on /p/first-audio-note has audio card + mermaid
	pRec := httptest.NewRecorder()
	h.ServeHTTP(pRec, httptest.NewRequest(http.MethodGet, "/p/first-audio-note", nil))
	if pRec.Code != http.StatusOK {
		t.Fatalf("GET /p/first-audio-note: status %d", pRec.Code)
	}
	html := pRec.Body.String()
	for _, want := range []string{"<audio controls", `class="mermaid"`, "First Audio Note"} {
		if !strings.Contains(html, want) {
			t.Errorf("GET /p/first-audio-note missing %q", want)
		}
	}
}

func TestAdminSessionLogin(t *testing.T) {
	_, h := newTestApp(t)

	// Unauthenticated /admin redirects to /admin/login
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login" {
		t.Fatalf("GET /admin unauth: status=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	// Login with valid password sets session cookie
	form := url.Values{"password": {"secret-password"}}
	loginReq := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(form.Encode()))
	loginReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginRec := httptest.NewRecorder()
	h.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusSeeOther || loginRec.Header().Get("Location") != "/admin" {
		t.Fatalf("POST /admin/login: status=%d loc=%q", loginRec.Code, loginRec.Header().Get("Location"))
	}
	cookies := loginRec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected session cookie")
	}

	// Authenticated /admin renders dashboard
	dashReq := httptest.NewRequest(http.MethodGet, "/admin", nil)
	dashReq.AddCookie(cookies[0])
	dashRec := httptest.NewRecorder()
	h.ServeHTTP(dashRec, dashReq)
	if dashRec.Code != http.StatusOK || !strings.Contains(dashRec.Body.String(), "Pinned /now Summary") {
		t.Fatalf("GET /admin authed: status=%d", dashRec.Code)
	}
}
