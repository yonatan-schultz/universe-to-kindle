# universe-to-kindle

Watches for upcoming book releases, scrapes them when they drop, converts to Kindle format, and delivers them directly to your device via Gmail.

## How it works

1. Search for upcoming releases by title, author, or series
2. Add books to your watch list
3. The watcher polls every 2 hours; when a book's release date arrives it tries Archive.org, Z-Library, and Mobilism
4. The downloaded file is converted to MOBI via Calibre and emailed to your Kindle address using your Gmail account

---

## Running locally

### Prerequisites

- Go 1.23+
- [Calibre](https://calibre-ebook.com/download) (`ebook-convert` must be in `PATH`)

### Steps

```bash
git clone <repo>
cd universe-to-kindle

# Copy and edit the config
cp config.yaml config.local.yaml
$EDITOR config.local.yaml

# Run
go run ./cmd/main.go config.local.yaml
```

Open `http://localhost:8080` in your browser.

The SQLite database, encryption key, and OAuth token are written to the same directory you run from unless you change `db_path` in the config.

---

## Configuration

`config.yaml` is a bootstrap file read once at startup. Its values are seeded into the database on first run and can then be edited live through the **Settings** page in the UI. You only need to edit the YAML to change the two infrastructure settings (`db_path`, `server.port`) that the app cannot change itself.

```yaml
kindle_email: "yourname@kindle.com"   # Kindle delivery address
from_email:   "yourname@gmail.com"    # Gmail account used to send

google_oauth:
  client_id:     ""                               # From Google Cloud Console
  client_secret: ""                               # Stored encrypted in DB
  token_file:    "/data/token.json"               # Where the OAuth token is saved
  redirect_uri:  "http://localhost:8080/oauth/callback"

google_books_api_key: ""   # Optional — improves search results
hardcover_api_key:    ""   # Optional — best source for series/upcoming dates
                           # Free key at https://hardcover.app/account/api

db_path:      "/data/universe-to-kindle.db"   # SQLite database location
download_dir: "/data/downloads"               # Temp dir for downloads

scrapers:
  zlibrary:
    base_url: "https://z-library.sk"
    email:    ""
    password: ""   # Stored encrypted in DB
  mobilism:
    username: ""
    password: ""   # Stored encrypted in DB

server:
  port: 8080
```

### Setting up Gmail OAuth

1. Go to [Google Cloud Console](https://console.cloud.google.com/) → APIs & Services → Credentials
2. Create an OAuth 2.0 Client ID (application type: **Web application**)
3. Add your redirect URI (e.g. `http://localhost:8080/oauth/callback`) to the allowed list
4. Copy the Client ID and Client Secret into Settings (or `config.yaml` for the initial seed)
5. In the Settings page click **Authorize Gmail** — complete the OAuth flow in your browser
6. Use **Send test email** to verify delivery works

### Secrets at rest

The following values are encrypted with AES-256-GCM before being written to the database:

- Google OAuth client secret
- Hardcover API key
- Z-Library password
- Mobilism password

The encryption key is auto-generated on first run and stored at `/data/.key` (permissions `0600`). You can supply your own key by setting the `ENCRYPTION_KEY` environment variable to a 64-character hex string (32 bytes).

---

## Docker

### Quick start with Docker Compose

```bash
# Create the data directory
mkdir -p data

# Copy and edit the config
cp config.yaml data-config.yaml
$EDITOR data-config.yaml

# Start
docker compose up -d
```

Open `http://localhost:8080`.

### Persistent storage

All state lives in the `/data` volume:

| Path | Contents |
|---|---|
| `/data/universe-to-kindle.db` | SQLite database (watch list + settings) |
| `/data/.key` | AES-256 encryption key |
| `/data/token.json` | Gmail OAuth token |
| `/data/downloads/` | Temporary download directory |

The compose file mounts your local `./data` directory:

```yaml
volumes:
  - ./data:/data
  - ./config.yaml:/app/config.yaml:ro
```

The config is mounted read-only because the app never writes back to it — all runtime changes go through the database.

To use a named Docker volume instead of a bind mount (better for remote servers):

```yaml
volumes:
  data:

services:
  app:
    volumes:
      - data:/data
      - ./config.yaml:/app/config.yaml:ro
```

### Environment variables

| Variable | Description |
|---|---|
| `ENCRYPTION_KEY` | 64-char hex key (32 bytes) for encrypting secrets. Auto-generated if not set. |
| `TZ` | Timezone for logs (e.g. `Europe/London`). Defaults to `UTC`. |

### Building the image manually

```bash
docker build -t universe-to-kindle .
docker run -p 8080:8080 \
  -v "$(pwd)/data:/data" \
  -v "$(pwd)/config.yaml:/app/config.yaml:ro" \
  universe-to-kindle
```

---

## Publishing (GitHub Actions)

The included workflow at `.github/workflows/publish.yml` builds and pushes a multi-platform image (`linux/amd64` + `linux/arm64`) to GitHub Container Registry on every version tag.

### Setup

1. Push your code to a GitHub repository
2. In repository **Settings → Actions → General**, ensure "Read and write permissions" is enabled for `GITHUB_TOKEN` (or the workflow's explicit `packages: write` permission handles it)

### Releasing

```bash
git tag v1.0.0
git push origin v1.0.0
```

The workflow produces these tags on `ghcr.io/<owner>/<repo>`:

| Tag | Example |
|---|---|
| Full version | `v1.0.0` |
| Minor version | `v1.0` |
| Major version | `v1` |
| Commit SHA | `sha-abc1234` |

### Pulling a published image

```bash
# In docker-compose.yml, replace `build: .` with:
image: ghcr.io/<your-github-username>/<repo-name>:latest
```

Then on any machine:

```bash
docker compose pull
docker compose up -d
```

---

## Known limitations

**Scraper reliability**
Archive.org is the most reliable source because it requires no login. Z-Library and Mobilism require accounts and are more likely to break if those sites change their HTML or authentication flows. Mobilism in particular frequently links out to third-party file hosts (Google Drive, MediaFire, Rapidgator) that may require additional sign-in or route through captcha pages — expect Mobilism downloads to fail silently more often than the other two.

**Books without a release date**
If you add a book that has no known release date, the watcher treats it as already released and starts trying to fetch it immediately. It will retry up to 48 times (once every ~2 hours) before marking the book as failed. If the book is genuinely not out yet, remove it from the watch list and re-add it once a release date is available.

**Concurrent pipeline runs**
When multiple books release at the same time, the watcher starts one pipeline goroutine per book simultaneously with no concurrency cap. Each pipeline can hold open network connections and a Calibre subprocess. For typical personal use (a handful of books) this is fine; if you somehow have dozens of books releasing on the same day it could be resource-intensive.

**Single OAuth flow at a time**
Only one Gmail OAuth authorization flow can be in progress at a time. If you start the OAuth flow, restart the server, and then try to complete the flow in the browser, the callback will be rejected. Just start a fresh OAuth flow after any restart.

---

## Development

```bash
# Run tests
go test ./...

# Run tests with coverage
go test ./... -cover
```

The app requires no CGO — the SQLite driver (`modernc.org/sqlite`) is pure Go, so cross-compilation works without any native toolchain.
