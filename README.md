# Traefik Home

A standalone homepage for [Traefik v3](https://traefik.io/) that turns your active HTTP routers into a phone-style home screen. You get a lock screen, a paged icon grid, folders, a dock, search and a jiggle mode for arranging icons. People sign in with OpenID Connect (Pocket ID, Authentik, Keycloak, Authelia, …) or with a username and password, and each person keeps their own layout.

![Lock screen, password sign-in, home screen, an open folder and another theme](docs/screenshots.png)

- **Routes appear on their own.** Polls Traefik's `/api/http/routers` every 30 s across all non-internal providers (`@file`, `@plugin-traefik-provider`, `@docker`, …). Disabled routers, `@internal` routers, `HostRegexp`, wildcards and bare IPs are left out; duplicate HTTP/HTTPS routers for the same host are merged automatically.
- **Icons** come from [dashboard-icons](https://dashboard-icons.homarr.dev), looked up by the first label of the domain (`jellyfin.example.com` → `jellyfin`). When there's no match, the app gets a coloured initial tile. Admins can set another slug or an image URL.
- **Sign-in**:
  - **OpenID Connect**: use any provider. Groups come from the `groups` claim.
  - **Local accounts**: admins create accounts with a username, password and groups in Settings. You can use them with or without OIDC.
- **Access rules & groups** decide:
  - who may sign in at all (*allowed groups*);
  - who sees which app via **Access rules** (glob patterns on the domain like `*.mngt.example.com` or on Traefik's router name like `router:*-hidden*`) and per-app overrides;
  - who is an admin (*admin group*). Admins open **Settings** (`/settings/`) from the account sheet to manage sign-in, access rules, apps, accounts, themes and people.
- **Each person keeps their own layout**: icon order, dock, folders and theme, stored on the server.
- **Folders**: drop one app on another in jiggle mode to make one, and drag apps out to remove them. First-time users get starter folders from any `folder` set on matching access rules or app overrides (at least two apps per folder).
- **Themes** set the wallpaper (animated soft light, gradient, solid or image, with dimming), text appearance, font, accent colour, icon shape, icon tile style and labels. Eight themes are built in; admins can create custom themes with optional CSS.

## Run with Podman Quadlet

Copy [deploy/traefik-home.container](deploy/traefik-home.container) to `/etc/containers/systemd/traefik-home.container`, adjust the volume path, and start it:

```sh
mkdir -p /srv/traefik-home/data
systemctl daemon-reload
systemctl enable --now traefik-home
```

With `Network=host`, the container polls Traefik's API at `http://127.0.0.1:8080` and listens on `127.0.0.1:8099`. Add a Traefik router for `home.example.com` → `http://127.0.0.1:8099`.

## Configuration

| Flag | Environment variable | Default |
|---|---|---|
| `-data` | `DATA_DIR` | `./data` |
| `-listen` | `LISTEN_ADDR` | `127.0.0.1:8099` (or `listen_addr` in `config.json`) |
| `-traefik-api` | `TRAEFIK_API_URL` | `http://127.0.0.1:8080` |
| `-sync-interval` | `SYNC_INTERVAL` | `30s` |

On first run, empty OIDC fields in `data/config.json` can be seeded via `PUBLIC_URL`, `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, and `ADMIN_GROUP`. Existing `data/config.json`, `data/users.json`, and `data/accounts.json` files from `zoraxy-home` work directly.

## Development

| Path | What |
|---|---|
| `main.go` | CLI flags, env seeding, HTTP server lifecycle |
| `routes.go` | Polls Traefik `/api/http/routers` and parses `Host(...)` rules |
| `auth.go` | OIDC (PKCE + nonce), signed session cookies, RP-initiated logout |
| `accounts.go` | Local accounts, bcrypt, sign-in rate limiting |
| `server.go` | Homepage and `/settings/` HTTP handlers, access rules and app catalog |
| `themes.go` | Built-in themes and validation of custom ones |
| `config.go`, `users.go` | JSON persistence in `DATA_DIR` |
| `web/home` | Home screen (vanilla JS, no build step) |
| `web/admin` | Settings page |
| `Containerfile` | Static scratch image |
| `deploy/traefik-home.container` | Podman Quadlet unit |

```sh
make test       # gofmt + go vet + unit tests
make build      # ./traefik-home for this machine
make release    # dist/release/traefik-home_<os>_<arch> + SHA256SUMS
make container  # build local OCI image with podman
```

## License

[AGPL-3.0](LICENSE).
