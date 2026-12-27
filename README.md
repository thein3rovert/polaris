# Polaris

Minimal, self-hosted personal Go web apps built on a shared **Ardoise Dark + Sage + IoskeleyMono** design system (`pkg/ardoise`). Each app compiles to a single zero-CGO Go binary with embedded assets and SQLite storage.

## Shared Packages (`pkg/`)

| Package | Purpose |
|---|---|
| `pkg/ardoise` | Embedded Ardoise Dark + Sage CSS, `IoskeleyMono` fonts, and `IV3` icons — mountable on any HTTP router |
| `pkg/auth` | Password/bcrypt session cookies for `/admin` + `X-API-Key` header auth + short IDs |
| `pkg/sqlite` | Pure-Go SQLite (`modernc.org/sqlite`, WAL mode, foreign keys, migrations) |
| `pkg/web` | JSON/error/render HTTP helpers |
| `pkg/config` | `.env` + environment variable helpers |

## Apps (`apps/`)

| App | Description | Default Port |
|---|---|---|
| [`apps/now`](apps/now) | Dynamic `/now` micro-blog CMS with Markdown, images, audio player + voice notes, SVG/Mermaid diagrams, `/admin` UI, and JSON API | `3535` |

## Development

```bash
nix develop
make test
make run-now
```
