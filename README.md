# Watch Party

Watch movies from your own server with friends, in sync, with text chat and
video/voice calls. One room, one host, invite links for guests.

- **Direct play first.** The server sends the original `.mkv`/`.mp4` file
  whenever the viewer's browser can play it, so most movies need no
  processing at all. Only viewers who need it get a fallback, prepared once
  and cached:
  - **Remux** (seconds): same streams repackaged as HLS, e.g. MKV on Safari,
    a second audio track, or a file with no seek index.
  - **Audio fix** (about a minute): video copied, AC3/DTS/TrueHD audio converted to AAC.
  - **Transcode**: full re-encode to H.264, only for codecs a browser can't
    decode (e.g. HEVC on Firefox) or files over your bitrate limit.
- **Server-authoritative sync.** Play, pause and seek go through the server;
  each browser estimates its clock offset and corrects drift by nudging its
  playback speed (±5%) or seeking when more than 2 s off. Viewers on
  different delivery levels stay within a few tens of milliseconds.
- **Wait for everyone.** If someone is buffering, or their copy is still
  being prepared, the room pauses until they catch up (or not: it's a setting).
- **Chat** with `@1:10:12` timestamps that become "jump to" buttons and markers on the timeline.
- **Video and voice** through LiveKit (Cloud's free plan, or self-hosted),
  with the movie getting quieter while people talk.
- **TMDB metadata** (optional): posters, backdrops, overviews, genres and
  ratings are matched from filenames and fetched in the background.

## Quick start (local)

Needs Go 1.23+, Node 20+ and FFmpeg with libx264.

```bash
cp .env.example dev.env      # set WP_ADMIN_PASSWORD and WP_MOVIES_DIR
make run                     # builds web + Go, serves http://localhost:8080
```

Sign in at `/login`, open **Share links**, create a link and send it to a
friend. Pick a movie in **Library** and press **Play in room**.

For development with hot reload: `make dev` (Vite on :5173, Go on :8080,
open :8080).

## Deploy with Docker

Images are published to `ghcr.io/radiohertz/wp` for linux/amd64 (x86). For an
ARM server, build it yourself with `docker build .` or add `linux/arm64` to
`platforms` in `.github/workflows/docker.yml`. Just the server:

```bash
docker run -d --name watchparty -p 8080:8080 \
  -v /path/to/movies:/movies:ro -v watchparty-data:/data \
  -e WP_ADMIN_PASSWORD=change-me-please -e WP_PUBLIC_URL=https://movies.example.com \
  ghcr.io/radiohertz/wp:latest
```

With HTTPS (needed for cameras) via Caddy:

```bash
cp .env.example .env         # fill in password, domain, MOVIES_DIR, LiveKit
docker compose up -d
```

### Releasing a new image

Push a version tag; GitHub Actions runs the tests, then builds and pushes
`ghcr.io/radiohertz/wp:<version>`, `:<major>.<minor>` and `:latest`:

```bash
git tag v1.0.0 && git push origin v1.0.0
```

The first time, make the package public (or `docker login ghcr.io` on your
server) under the repository's **Packages** settings on GitHub.

Caddy gets HTTPS certificates automatically for `WP_DOMAIN` (point its DNS
at your machine and open ports 80/443). HTTPS is required: browsers only
allow camera and microphone on secure pages. If you'd rather not open ports,
run it on a [Tailscale](https://tailscale.com) network and use the machine's
Tailscale HTTPS name.

### Video calls

Leave `LIVEKIT_*` empty to run without calls. For a few friends, LiveKit
Cloud's free plan is plenty (each person in a call uses one participant
minute per minute). Create a project, then set `LIVEKIT_URL`,
`LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET`. To self-host instead, edit
`deploy/livekit.yaml` and run `docker compose --profile livekit up -d`. The app
code is the same either way.

### Bandwidth

Direct play streams the original file, so each viewer uses its full bitrate
(a 1080p Blu-ray rip is 15–40 Mbps). If your upload is limited, set
**Settings → Maximum bitrate per viewer**; files above it are transcoded.

## Configuration

| Variable | Default | |
|---|---|---|
| `WP_ADMIN_PASSWORD` | – | Host password; required on first run |
| `WP_MOVIES_DIR` | `./movies` | Movie folder (read-only; never written to) |
| `WP_DATA_DIR` | `./data` | SQLite database, HLS cache, extracted subtitles |
| `WP_PUBLIC_URL` | `http://localhost:8080` | Base for share links |
| `WP_ADDR` | `:8080` | Listen address |
| `WP_HWACCEL` | `none` | `nvenc`, `vaapi` or `videotoolbox` for transcodes |
| `WP_SECURE_COOKIES` | on for https URLs | |
| `LIVEKIT_URL` / `_API_KEY` / `_API_SECRET` | – | Enables calls |
| `WP_TMDB_API_KEY` | – | TMDB v3 API key for metadata and artwork |
| `WP_TMDB_READ_TOKEN` | – | TMDB v4 read token (alternative to the API key) |
| `WP_TMDB_LANGUAGE` | `en-US` | Language for TMDB titles and overviews |

Movie files: `.mkv .mp4 .m4v .webm .mov .avi`. Subtitles inside MKVs (text
formats) and sidecar files like `Movie (2020).en.srt` are shown;
image-based subtitles (PGS/VobSub) are listed but not shown.

## Layout

```
cmd/watchparty        entry point
internal/config       env configuration
internal/store        SQLite schema and queries
internal/auth         admin password, share links, session cookies
internal/library      folder scanner, ffprobe analysis, MKV seek-index check, TMDB enrichment
internal/tmdb         TMDB API client (matching and images)
internal/delivery     picks direct play / remux / audio fix / transcode per browser
internal/transcode    HLS fallback jobs, cache eviction, subtitles → WebVTT
internal/room         the room: playback state, sync, chat, presence (WebSocket)
internal/rtc          LiveKit tokens and removing kicked people from calls
internal/api          HTTP routes, media/HLS serving, embedded frontend
web/                  Svelte 5 + TypeScript frontend (built into the binary)
```

## Tests

```bash
make test
```

Go: delivery decisions for each codec/browser combination, the playback
clock, title parsing, share links and sessions, and WebSocket integration
tests for sync, buffering holds, permissions, chat limits and kicking.
Web: the sync engine (clock offset, drift correction, convergence).

To try the fallback path in a browser that could play files directly, run
`localStorage.wp_force = 'hls'` in its console and reload.
