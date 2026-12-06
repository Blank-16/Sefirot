# Deployment and Development Guide

SEFIROT keeps `frontend/` (Next.js App Router, TypeScript, shadcn/ui, Three.js) and `backend/` (Go modular monolith, SQLite WAL + FTS5) cleanly separated while shipping as a single runtime for end users.

## 1. Local Development (Hot Reload)

Run both servers together:

```sh
make dev
```

Or run them separately in two terminals:

```sh
# Terminal 1: Go API server
cd backend
go run . --dev-cors --bind 127.0.0.1 --port 8080

# Terminal 2: Next.js dev server (proxies /api/* and /vault-assets/* to :8080)
cd frontend
npm install
npm run dev
```

Open `http://127.0.0.1:3000`. Set `SEFIROT_DEV_BACKEND` if your Go backend runs on another port.

## 2. Docker

1. Export or put a random token in `.env`:

```sh
export SEFIROT_TOKEN="$(openssl rand -hex 32)"
```

2. Build and start:

```sh
docker compose up --build -d
```

- Host port binds to `127.0.0.1:8080` by default.
- Data persists in the `sefirot-data` volume at `/data` (`vault/`, `index.db`, `settings.json`, `obsidian-sync.json`).
- Binding non-loopback (`SEFIROT_BIND=0.0.0.0`) refuses to start unless `SEFIROT_TOKEN` is set.
- `GET /api/health` remains public for container healthchecks.
- To connect to Ollama running on the Docker host, set `SEFIROT_ALLOW_OLLAMA_HOST=1` and `SEFIROT_OLLAMA_URL=http://host.docker.internal:11434`.

## 3. Linux, macOS, and WSL CLI Binary

```sh
make build
./sefirot
```

Cross-compile static `CGO_ENABLED=0` binaries for all targets (builds `frontend/` static export into `backend/web/` first):

```sh
make build-all
```

Default data directories:
- Linux / WSL: `$XDG_DATA_HOME/sefirot` or `~/.local/share/sefirot`
- macOS: `~/Library/Application Support/SEFIROT`
- Windows: `%LOCALAPPDATA%\SEFIROT`

If launched from a directory with a populated `./vault` or `./index.db` and no explicit path flags, SEFIROT preserves that legacy layout. On WSL, keep the active vault on the Linux filesystem rather than `/mnt/c` for reliable SQLite WAL behavior.

## 4. Windows `.exe` and Tauri Desktop

Standalone `.exe`:

```sh
make build-all
# output: dist/sefirot-windows-amd64.exe, dist/sefirot-windows-arm64.exe
```

Tauri desktop shell:

```sh
npm run frontend:build
./scripts/build-desktop.sh   # or scripts/build-desktop.ps1 on Windows
```

Tauri loads `backend/web/boot.html` (sourced from `frontend/public/boot.html`) and starts the platform sidecar binary (`desktop/src-tauri/binaries/sefirot-server-*`).

## 5. CLI Flags and Environment Variables

| Flag | Env var | Default | Purpose |
|---|---|---|---|
| `--data-dir` | `SEFIROT_DATA_DIR` | OS data dir | Root directory for `vault/` and `index.db` |
| `--vault-dir` | `SEFIROT_VAULT_DIR` | `<data-dir>/vault` | Override vault directory |
| `--db-path` | `SEFIROT_DB_PATH` | `<data-dir>/index.db` | Override SQLite database path |
| `--bind` | `SEFIROT_BIND` | `127.0.0.1` | Listen IP (non-loopback requires `--token` / `SEFIROT_TOKEN`) |
| `--port` | `SEFIROT_PORT` | `8080` | Listen port (`0` selects an ephemeral port) |
| `--token` | `SEFIROT_TOKEN` | random per launch | Auth token for mutating/sensitive APIs and terminal |
| `--allow-host` | `SEFIROT_ALLOWED_HOSTS` | `127.0.0.1,localhost` | Comma-separated allowed `Host` header names |
| `--dev-cors` | `SEFIROT_DEV_CORS` | `false` | Allow loopback `:3000` dev origin |
| `--ready-file` | - | empty | Write URL and token for desktop wrapper |

## 6. External CLI Agents and Scripts

Mutating and sensitive routes require `X-Vault-Token: <token>`. Pass `--token "$SEFIROT_TOKEN"` (or set `SEFIROT_TOKEN` in the environment) when launching SEFIROT so scripts and CLI agents can authenticate predictably. Keep tokens out of vault notes and git commits.
