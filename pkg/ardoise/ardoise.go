// Package ardoise embeds the shared Ardoise Dark (high-contrast slate + sage)
// design system, IoskeleyMono fonts, and IV3 monogram icons. Any Polaris app
// can mount Handler() at /ardoise/ to inherit the exact base styling.
package ardoise

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
)

//go:embed all:assets
var assetsFS embed.FS

// Version is a short content hash of ardoise.css for ?v= cache-busting.
var Version = func() string {
	b, err := fs.ReadFile(assetsFS, "assets/ardoise.css")
	if err != nil || len(b) == 0 {
		return "1"
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:6])
}()

// Handler serves ardoise.css, fonts/*, icon.svg, and icon.png.
// Mount with: mux.Handle("/ardoise/", http.StripPrefix("/ardoise/", ardoise.Handler()))
func Handler() http.Handler {
	sub, err := fs.Sub(assetsFS, "assets")
	if err != nil {
		panic(err)
	}
	fileSrv := http.FileServerFS(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		fileSrv.ServeHTTP(w, r)
	})
}
