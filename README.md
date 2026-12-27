# Polaris

> Inspired by [Steve Simkins](https://stevedylan.dev) and [Andromeda](https://andromeda.build)

Minimal, self-hosted personal Go web apps. Each app compiles to a single zero-CGO Go binary with embedded assets and SQLite storage.

## Why I'm building this

I got inspired by one of my favorite bloggers, [Steve Simkins](https://stevedylan.dev), and his idea of building small, focused personal apps instead of stuffing everything into one big site.

I started with `apps/now` because I wanted a faster, cleaner way to update the `/now` page on my blog without editing a markdown file and redeploying every time. Running it as a small standalone Go service lets me post updates, photos, audio notes, and diagrams directly while my blog fetches them live.

## Shared packages (`pkg/`)

| Package       | Purpose                                                                                                |
| ------------- | ------------------------------------------------------------------------------------------------------ |
| `pkg/ardoise` | Embedded Ardoise Dark + Sage CSS, `IoskeleyMono` fonts, and `IV3` icons — mountable on any HTTP router |
| `pkg/auth`    | Password/bcrypt session cookies for `/admin` + `X-API-Key` header auth + short IDs                     |
| `pkg/sqlite`  | Pure-Go SQLite (`modernc.org/sqlite`, WAL mode, foreign keys, migrations)                              |
| `pkg/web`     | JSON/error/render HTTP helpers                                                                         |
| `pkg/config`  | `.env` + environment variable helpers                                                                  |

## Apps (`apps/`)

| App                    | Description                                                                                                                      | Default port |
| ---------------------- | -------------------------------------------------------------------------------------------------------------------------------- | ------------ |
| [`apps/now`](apps/now) | Dynamic `/now` micro-blog CMS with Markdown, images, audio player + voice notes, SVG/Mermaid diagrams, `/admin` UI, and JSON API | `3535`       |

## Development

```bash
nix develop
make test
make run-now
```
