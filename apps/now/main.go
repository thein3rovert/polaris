package main

import (
	"log"
	"net/http"
	"time"

	"github.com/thein3rovert/polaris/pkg/auth"
	"github.com/thein3rovert/polaris/pkg/config"
	"github.com/thein3rovert/polaris/pkg/sqlite"
)

func main() {
	config.LoadDotEnv(".env")
	config.LoadDotEnv("apps/now/.env")

	addr := config.Env("NOW_ADDR", ":3535")
	dbPath := config.Env("NOW_DB_PATH", "./data/now.db")
	uploadsDir := config.Env("NOW_UPLOADS_DIR", "./data/uploads")
	adminPass := config.Env("ADMIN_PASSWORD", "")
	apiKey := config.Env("NOW_API_KEY", "")
	siteURL := config.Env("NOW_SITE_URL", "http://localhost:3535")
	glossaryDir := config.Env("GLOSSARY_DIR", "/data/glossary")

	db, err := sqlite.Open(dbPath, migrations)
	if err != nil {
		log.Fatalf("sqlite open: %v", err)
	}
	defer db.Close()

	seedIfEmpty(db)

	storage, err := NewLocalStorage(uploadsDir)
	if err != nil {
		log.Fatalf("storage init: %v", err)
	}

	app := &App{
		DB:            db,
		Storage:       storage,
		Sessions:      auth.NewSessionStore("polaris_now_session", 30*24*time.Hour),
		AdminPassword: adminPass,
		APIKey:        apiKey,
		SiteURL:       siteURL,
		GlossaryDir:   glossaryDir,
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           app.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Println(listenBanner(addr))
	if adminPass == "" {
		log.Println("warning: ADMIN_PASSWORD not set; /admin login disabled")
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
