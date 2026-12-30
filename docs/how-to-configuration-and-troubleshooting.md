# How-to: Configuration and troubleshooting

Problem-oriented guides for **self-hosting the NotesMD server** and using the **NotesMD app** from [notesmd.micnapoli.com](https://notesmd.micnapoli.com).

---

## Environment variables

Configuration lives in **`notes-app/.env`** (copy from `.env.example`). Docker Compose reads this file when you run `docker compose` from `notes-app/`.

| Variable | Purpose |
|----------|---------|
| `POSTGRES_PASSWORD` | Database password for the Postgres container |
| `SPRING_DATASOURCE_PASSWORD` | Must match `POSTGRES_PASSWORD` — the API uses this to connect |
| `JWT_SECRET` | Signs login tokens. **Required.** Generate with `openssl rand -base64 48`; the server will not start with the `.env.example` placeholder |
| `REGISTRATION_ENABLED` | Set `false` after creating your accounts so nobody else can register on your server |
| `CORS_ALLOWED_ORIGINS` | Origins allowed to call your API from a browser or the desktop app (see [CORS](#fix-connection-and-cors-errors)) |
| `SERVER_PORT` | Host port for the API (default `8080`) |
| `GO_SERVER_PORT` | Host port for the [Go API](how-to-run-the-go-api.md), if you run it (default `8082`) |
| `POSTGRES_PORT` | Port for database tools on the server itself (default `5432`). See [Use a database tool from another computer](#use-a-database-tool-from-another-computer) |

**Important:** Changing **`JWT_SECRET`** does not delete your notes, but everyone must **sign in again** in the app to get new tokens.

Never put database passwords or `JWT_SECRET` in the NotesMD app or any client-side file. The app only needs your **server URL**.

---

## Self-host the API and connect the NotesMD app

Each app install talks to **one** NotesMD server. You configure **one field in the app: your server URL** (the API origin, with no `/api` suffix).

### Checklist

1. **Run the server** from `notes-app/`:

   ```bash
   docker compose up -d
   ```

2. **Set secrets** in `.env`: strong `POSTGRES_PASSWORD`, matching `SPRING_DATASOURCE_PASSWORD`, and `JWT_SECRET`.

3. **Set `CORS_ALLOWED_ORIGINS`** so the app can call your API:
   - **Desktop app:** include `app://notesmd` (the default in `.env.example` already does this). Keep `null` only for desktop builds up to 1.0.3.
   - **Additional origins:** add comma-separated entries if you also use a web UI on another hostname (for example `https://notes.yourdomain.com`).

4. **Open the NotesMD app** → **Register** → enter your server URL:
   - Same machine: `http://localhost:8080`
   - LAN: `http://hostname-or-ip:8080`
   - Public HTTPS: `https://notes.yourdomain.com`

5. **Register or sign in.** Accounts are created **on your server**; the app stores the server URL and session locally.

Before login, the app may call **`GET {your-server}/actuator/health`**. Failure usually means the URL is wrong, the server is stopped, or CORS is blocking the request.

### Change server URL in the app

- **Signed out:** edit the URL on **Register**, or on **Sign in** choose **Use a different server**.
- **Signed in:** **Settings → Server URL**, save, then sign in again on the new server.

Changing servers clears your local session because tokens from one server are not valid on another.

---

## Fix connection and CORS errors

The server only accepts browser and app requests from origins listed in **`CORS_ALLOWED_ORIGINS`**.

**Rule:** list the origin of the **client** (the app or web page), not the API URL.

| Scenario | Typical `CORS_ALLOWED_ORIGINS` value |
|----------|-------------------------------------|
| Desktop app only | `app://notesmd` (included in the default) |
| Desktop app 1.0.3 or older | add `null` (deprecated) |
| Mobile app (Capacitor) | `capacitor://localhost,http://localhost` |
| Desktop + local testing on another port | `app://notesmd,http://localhost:5173` |
| Desktop + deployed web UI | `app://notesmd,https://notes.yourdomain.com` |

Example for desktop, mobile, and local browser development in `.env`:

```bash
CORS_ALLOWED_ORIGINS=app://notesmd,capacitor://localhost,http://localhost,http://localhost:5173,http://127.0.0.1:5173
```

`capacitor://localhost` is the usual iOS app origin, while `http://localhost` is the usual Android app origin. These are client origins, not the API address, so do not add `http://localhost:8080` unless a browser UI is actually served from that origin.

After changing `.env`, recreate the API container so Docker reloads the environment:

```bash
docker compose up -d --force-recreate api
```

`docker restart notes-app-api` only restarts the existing container and does not reload `.env`.

If you run the [Go API](how-to-run-the-go-api.md), reload it with `docker compose up -d api-go`.

If the app shows *Server blocked this app. Add this app's origin to CORS_ALLOWED_ORIGINS on your server*, add the suggested origin and restart.

The desktop app sends **`Origin: app://notesmd`**. Desktop builds up to 1.0.3 sent **`Origin: null`** instead; add `null` only if you still use one of those builds, and remove it after upgrading.

---

## Change the API port

Set **`SERVER_PORT`** in `notes-app/.env` (default `8080`), then:

```bash
docker compose up -d
```

Update the server URL in the app to match (for example `http://localhost:9090`).

The Go API has its own setting, **`GO_SERVER_PORT`**. See [Run the server with the Go API](how-to-run-the-go-api.md#change-the-port).

---

## Upgrade an existing deployment

Pull updates and rebuild without deleting Postgres data:

```bash
git pull
docker compose up -d --build
```

Do **not** run `docker compose down -v` unless you intend to wipe all notes and accounts. Full steps: [Upgrade an existing deployment](how-to-upgrade-existing-deployment.md).

---

## Database connection refused

- Ensure Postgres is running: `docker compose ps` in `notes-app/`.
- Confirm `SPRING_DATASOURCE_PASSWORD` in `.env` matches `POSTGRES_PASSWORD`.
- If you changed passwords after the first install, you may need to align `.env` with the existing volume or start fresh (which loses data).

---

## Use a database tool from another computer

The database only accepts connections from the server it runs on. This keeps the rest of your network out.

To use a tool on another computer, open an SSH tunnel. SSH is a safe way to connect to a server.

1. On the other computer, run this with your own user name and server address:

   ```bash
   ssh -N -L 5433:127.0.0.1:5432 you@your-server
   ```

   It shows nothing while it works. Leave it open.

2. Connect your tool to `localhost`, port `5433`.
3. Press `Ctrl+C` in the first window when you are done.

---

## Validation errors from the server

Note titles are limited to **500** characters; Markdown body to **1,000,000** characters. The app surfaces these as validation errors. Details: [Server configuration and API — Error responses](reference-rest-api-and-configuration.md#error-responses).

---

## App shows an empty list but the server works

Common causes:

- **Wrong server URL** in Register, Sign in, or Settings — not the URL you tested with `curl`
- **CORS** — see [Fix connection and CORS errors](#fix-connection-and-cors-errors)
- **Mixed content** — an HTTPS page or proxy calling an HTTP API blocked by the client
- **Expired session** — sign in again, especially after changing `JWT_SECRET`

---

## Note requests return 401 Unauthorized

Protected routes require a valid login from **your** server.

- Confirm you completed **Register** or **Sign in** in the app.
- If you **changed `JWT_SECRET`** or wiped the database volume, sign in again.
- Each server has its own accounts — registering on `localhost` does not create a user on a remote server.

---

## Expose your server on the internet (overview)

For use outside your LAN:

1. Run the stack on a host with a public IP or reverse proxy.
2. Terminate **HTTPS** at your proxy (nginx, Caddy, Traefik, cloud load balancer).
3. Set **`CORS_ALLOWED_ORIGINS`** to include `app://notesmd` (desktop app) and any web origins you use.
4. After creating your accounts, set **`REGISTRATION_ENABLED=false`**. Behind a reverse proxy, set **`SERVER_FORWARD_HEADERS_STRATEGY=framework`** so failed-login lockouts apply per real client.
5. Use a strong **`JWT_SECRET`** and database password.
6. Point the app at your public URL, for example `https://notes.yourdomain.com`.

If you run the **Go API**, it must also know which address your proxy connects from:

- If the proxy runs on the same machine or in Docker, you do not have to do anything.
- If the proxy has a public address, set **`SERVER_TRUSTED_PROXIES`** to that address in `notes-app/.env`. You can list more than one, with commas in between.
- If people on your home or office network also use the proxy, set `SERVER_TRUSTED_PROXIES` to the exact address of the proxy. Otherwise they can fake their address and get around the sign-in lockout.

Firewall and TLS setup depend on your provider; the NotesMD server itself listens on the port configured in `SERVER_PORT` (default 8080).
