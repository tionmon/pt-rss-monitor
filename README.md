# PT RSS Monitor

A lightweight PT RSS monitoring and auto-download system built with Go.

It provides a web UI for managing RSS sources, automatic matching rules, media subscriptions, qBittorrent integration, TMDB identification, Telegram notifications, and optional WebDAV backup.

## Highlights

- Go backend with lower runtime overhead than the previous Python version
- SQLite storage with zero external database dependency
- Existing static web UI included in the repo
- RSS polling with per-source refresh intervals
- TMDB-based title identification for movies and TV series
- Rule-based automatic downloads
- Subscription-based automatic matching and downloading
- qBittorrent Web API integration
- Telegram bot notifications and simple command support
- Optional Emby dedup and WebDAV config backup

## Project Structure

```text
cmd/server/              Go entrypoint
internal/app/            HTTP server and API handlers
internal/config/         Environment and path config
internal/service/        RSS, TMDB, qB, Telegram, scheduler, backup logic
internal/store/          SQLite schema and data access helpers
static/                  Frontend assets
data/                    Runtime data directory
```

## Requirements

- Go 1.25+
- qBittorrent with Web UI enabled if you want download automation
- TMDB API key if you want title identification and TMDB search

## Quick Start

```bash
go mod tidy
go run ./cmd/server
```

Then open:

```text
http://127.0.0.1:5000
```

Default login:

```text
username: admin
password: admin
```

You should change the credentials after the first login.

## Docker

```bash
docker compose up -d --build
```

## Environment Variables

Main runtime variables:

- `FLASK_PORT`
- `RSS_REFRESH_INTERVAL`
- `SESSION_SECRET`
- `TMDB_API_KEY`
- `QB_URL`
- `QB_USERNAME`
- `QB_PASSWORD`

See `.env.example` for a minimal example.

## Data and Persistence

- Runtime database path: `data/pt_rss_monitor.db`
- The repository only keeps `data/.gitkeep`
- Real database files are ignored and should not be committed

## Features

### RSS Sources

- Add, edit, delete, enable, and manually refresh RSS sources
- Support both global refresh interval and per-source interval

### Torrent Processing

- Parse titles for media name, year, season, and episode
- Store and browse fetched torrent items in the web UI
- Manual identify and manual download actions

### TMDB Integration

- Search TMDB from the UI
- Identify movies and series automatically after RSS refresh
- Store poster, backdrop, rating, overview, and original title

### Rules and Subscriptions

- Auto-download by keyword, rating, site, type, resolution, and size
- Subscribe to specific movie or TV entries
- Optional per-subscription filters and qB save path/category

### Integrations

- qBittorrent Web API
- Telegram notifications and basic commands
- WebDAV config export/import and backup
- Emby-based duplicate checks

## Notes for Publishing

- This repository is now fully centered on the Go implementation.
- Previous Python runtime files and local deployment data have been removed from the publish path.
- If you run the project locally, `go mod tidy` will generate `go.sum`.

## License

Add a license file if you plan to publish this repository publicly.
