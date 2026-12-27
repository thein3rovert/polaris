package main

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/thein3rovert/polaris/pkg/auth"
)

var migrations = []string{
	`CREATE TABLE IF NOT EXISTS status (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		content TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);`,
	`CREATE TABLE IF NOT EXISTS posts (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		short_id TEXT NOT NULL UNIQUE,
		title TEXT NOT NULL DEFAULT '',
		slug TEXT NOT NULL UNIQUE,
		content TEXT NOT NULL,
		tags TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'published' CHECK (status IN ('draft', 'published')),
		published_at TEXT NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);`,
	`CREATE INDEX IF NOT EXISTS idx_posts_status_pub ON posts(status, published_at DESC);`,
	`CREATE TABLE IF NOT EXISTS files (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		short_id TEXT NOT NULL UNIQUE,
		filename TEXT NOT NULL UNIQUE,
		original_name TEXT NOT NULL,
		content_type TEXT NOT NULL,
		size INTEGER NOT NULL,
		storage TEXT NOT NULL DEFAULT 'local',
		created_at TEXT NOT NULL
	);`,
}

type Status struct {
	Content   string `json:"content"`
	UpdatedAt string `json:"updated_at"`
}

type Post struct {
	ID          int64  `json:"id,omitempty"`
	ShortID     string `json:"short_id"`
	Title       string `json:"title"`
	Slug        string `json:"slug"`
	Content     string `json:"content"`
	Tags        string `json:"tags"`
	Status      string `json:"status"`
	PublishedAt string `json:"published_at"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

type FileRecord struct {
	ID           int64  `json:"id,omitempty"`
	ShortID      string `json:"short_id"`
	Filename     string `json:"filename"`
	OriginalName string `json:"original_name"`
	ContentType  string `json:"content_type"`
	Size         int64  `json:"size"`
	Storage      string `json:"storage"`
	CreatedAt    string `json:"created_at"`
}

func (p Post) TagList() []string {
	if strings.TrimSpace(p.Tags) == "" {
		return nil
	}
	parts := strings.Split(p.Tags, ",")
	out := make([]string, 0, len(parts))
	for _, s := range parts {
		if t := strings.TrimSpace(strings.TrimPrefix(s, "#")); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func (p Post) DisplayDate() string {
	if t, err := time.Parse(time.RFC3339, p.PublishedAt); err == nil {
		return t.UTC().Format("Jan 2, 2006")
	}
	return p.PublishedAt
}

func (s Status) DisplayDate() string {
	if t, err := time.Parse(time.RFC3339, s.UpdatedAt); err == nil {
		return t.UTC().Format("Jan 2, 2006")
	}
	return s.UpdatedAt
}

func nowISO() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func getStatus(db *sql.DB) (Status, error) {
	var st Status
	err := db.QueryRow(`SELECT content, updated_at FROM status WHERE id = 1`).Scan(&st.Content, &st.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Status{}, nil
	}
	return st, err
}

func upsertStatus(db *sql.DB, content string) (Status, error) {
	ts := nowISO()
	_, err := db.Exec(`
		INSERT INTO status (id, content, updated_at) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET content = excluded.content, updated_at = excluded.updated_at
	`, content, ts)
	if err != nil {
		return Status{}, err
	}
	return Status{Content: content, UpdatedAt: ts}, nil
}

func listPosts(db *sql.DB, onlyPublished bool, limit int) ([]Post, error) {
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	q := `SELECT id, short_id, title, slug, content, tags, status, published_at, created_at, updated_at FROM posts`
	if onlyPublished {
		q += ` WHERE status = 'published'`
	}
	q += ` ORDER BY published_at DESC, id DESC LIMIT ?`

	rows, err := db.Query(q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Post
	for rows.Next() {
		var p Post
		if err := rows.Scan(&p.ID, &p.ShortID, &p.Title, &p.Slug, &p.Content, &p.Tags, &p.Status, &p.PublishedAt, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func getPostBySlug(db *sql.DB, slug string) (*Post, error) {
	var p Post
	err := db.QueryRow(`
		SELECT id, short_id, title, slug, content, tags, status, published_at, created_at, updated_at
		FROM posts WHERE slug = ?
	`, slug).Scan(&p.ID, &p.ShortID, &p.Title, &p.Slug, &p.Content, &p.Tags, &p.Status, &p.PublishedAt, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func getPostByID(db *sql.DB, id int64) (*Post, error) {
	var p Post
	err := db.QueryRow(`
		SELECT id, short_id, title, slug, content, tags, status, published_at, created_at, updated_at
		FROM posts WHERE id = ?
	`, id).Scan(&p.ID, &p.ShortID, &p.Title, &p.Slug, &p.Content, &p.Tags, &p.Status, &p.PublishedAt, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

var slugNonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugNonAlnum.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 64 {
		s = strings.TrimRight(s[:64], "-")
	}
	return s
}

func uniqueSlug(db *sql.DB, title, requested string) (string, error) {
	base := slugify(requested)
	if base == "" {
		base = slugify(title)
	}
	if base == "" {
		id, err := auth.ShortID(8)
		if err != nil {
			return "", err
		}
		base = strings.ToLower(id)
	}
	candidate := base
	for i := 2; i < 100; i++ {
		existing, err := getPostBySlug(db, candidate)
		if err != nil {
			return "", err
		}
		if existing == nil {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	id, err := auth.ShortID(6)
	if err != nil {
		return "", err
	}
	return base + "-" + strings.ToLower(id), nil
}

func createPost(db *sql.DB, title, slug, content, tags, status string) (*Post, error) {
	if status != "draft" && status != "published" {
		status = "published"
	}
	shortID, err := auth.ShortID(10)
	if err != nil {
		return nil, err
	}
	finalSlug, err := uniqueSlug(db, title, slug)
	if err != nil {
		return nil, err
	}
	ts := nowISO()
	res, err := db.Exec(`
		INSERT INTO posts (short_id, title, slug, content, tags, status, published_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, shortID, strings.TrimSpace(title), finalSlug, content, strings.TrimSpace(tags), status, ts, ts, ts)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return getPostByID(db, id)
}

func updatePost(db *sql.DB, id int64, title, slug, content, tags, status string) (*Post, error) {
	if status != "draft" && status != "published" {
		status = "published"
	}
	cur, err := getPostByID(db, id)
	if err != nil || cur == nil {
		return cur, err
	}
	finalSlug := cur.Slug
	if s := slugify(slug); s != "" && s != cur.Slug {
		existing, err := getPostBySlug(db, s)
		if err != nil {
			return nil, err
		}
		if existing == nil || existing.ID == id {
			finalSlug = s
		}
	}
	ts := nowISO()
	_, err = db.Exec(`
		UPDATE posts SET title = ?, slug = ?, content = ?, tags = ?, status = ?, updated_at = ?
		WHERE id = ?
	`, strings.TrimSpace(title), finalSlug, content, strings.TrimSpace(tags), status, ts, id)
	if err != nil {
		return nil, err
	}
	return getPostByID(db, id)
}

func deletePost(db *sql.DB, id int64) error {
	_, err := db.Exec(`DELETE FROM posts WHERE id = ?`, id)
	return err
}

func createFile(db *sql.DB, filename, originalName, contentType string, size int64, storage string) (*FileRecord, error) {
	shortID, err := auth.ShortID(10)
	if err != nil {
		return nil, err
	}
	ts := nowISO()
	res, err := db.Exec(`
		INSERT INTO files (short_id, filename, original_name, content_type, size, storage, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, shortID, filename, originalName, contentType, size, storage, ts)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &FileRecord{
		ID: id, ShortID: shortID, Filename: filename, OriginalName: originalName,
		ContentType: contentType, Size: size, Storage: storage, CreatedAt: ts,
	}, nil
}

func getFileByName(db *sql.DB, filename string) (*FileRecord, error) {
	var f FileRecord
	err := db.QueryRow(`
		SELECT id, short_id, filename, original_name, content_type, size, storage, created_at
		FROM files WHERE filename = ?
	`, filename).Scan(&f.ID, &f.ShortID, &f.Filename, &f.OriginalName, &f.ContentType, &f.Size, &f.Storage, &f.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func listFiles(db *sql.DB, limit int) ([]FileRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 40
	}
	rows, err := db.Query(`
		SELECT id, short_id, filename, original_name, content_type, size, storage, created_at
		FROM files ORDER BY id DESC LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []FileRecord
	for rows.Next() {
		var f FileRecord
		if err := rows.Scan(&f.ID, &f.ShortID, &f.Filename, &f.OriginalName, &f.ContentType, &f.Size, &f.Storage, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func deleteFileRecord(db *sql.DB, filename string) error {
	_, err := db.Exec(`DELETE FROM files WHERE filename = ?`, filename)
	return err
}
