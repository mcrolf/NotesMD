# How-to: Run the server with the Go API

The NotesMD server comes with two versions of its API. The API is the part the app talks to.

| | Spring Boot API | Go API |
|---|---|---|
| Status | The default | A test version |
| Started by | `make up` | `make up-go` |
| Address | `http://localhost:8080` | `http://localhost:8082` |
| Container | `notes-app-api` | `notes-app-api-go` |
| Memory, just started | about 400 MB | about 6 MB |
| Creates and updates the database tables | Yes | No |

Both use the same database, accounts, and `notes-app/.env` file. You can run one of them, or both at once.

If you are not sure which one to use, use the Spring Boot API. Follow the [first-run tutorial](tutorial-first-run.md) instead of this page.

**The Go API cannot create the database tables.** The Spring Boot API must run once on a new server, and once after each upgrade. The steps below include this.

---

## Set up a new server

You need Docker with Compose, and a copy of this repository. You do not need to install Go or Java.

Run the `make` commands from the main folder of the repository. If you do not have `make`, see [Without make](#without-make).

1. Create your settings file, with a new database password and signing key:

   ```bash
   make env
   ```

   You should see `Created notes-app/.env`.

2. Start the database and the Spring Boot API. This creates the tables. The first time takes a few minutes.

   ```bash
   make up
   ```

   You should see `"status":"UP"`.

3. Start the Go API:

   ```bash
   make up-go
   ```

   You should see `Go API: http://localhost:8082`.

4. Stop the Spring Boot API if you only want the Go API:

   ```bash
   docker stop notes-app-api
   ```

5. Open the NotesMD app and go to **Register**. In **Your NotesMD server**, enter `http://localhost:8082`. Then create your account.

---

## Switch a server you already have

Your notes and accounts stay where they are.

1. Make a backup: `make backup`. You should see `Wrote backups/notesmd-...sql`.
2. Get the new files: `git pull`.
3. Run `make up`, so the tables are up to date.
4. Run `make up-go`.
5. In the app, go to **Settings**, then **Server URL**. Enter `http://localhost:8082`, save, and sign in again.
6. Stop the Spring Boot API if you no longer want it: `docker stop notes-app-api`.

To switch back, run `make up` and set the server URL to `http://localhost:8080`.

---

## Everyday commands

| To do this | Run this |
|------------|----------|
| Start the database and the Go API | `make up-go` |
| Stop everything (your notes are kept) | `make down` |
| Use new settings after you change `.env` | `make up-go` |
| Check that the Go API works | `curl -s http://localhost:8082/actuator/health` |
| Read its log | `docker logs notes-app-api-go` |

`make up` starts the Spring Boot API again, even if you stopped it. `make restart`, `make logs`, and `make health` are only for the Spring Boot API.

---

## Upgrade

New versions can change the database tables, so start the Spring Boot API first:

```bash
git pull
make up
make up-go
docker stop notes-app-api
```

Leave out the last line if you want to keep both running.

---

## Change the port

1. Set `GO_SERVER_PORT` in `notes-app/.env`, for example `GO_SERVER_PORT=9090`.
2. Run `make up-go`.
3. Change the server URL in the app to match.

The two APIs cannot use the same port at the same time.

---

## Without make

Run these from the `notes-app` folder. To create `.env` by hand, follow [step 2 of the tutorial](tutorial-first-run.md#step-2-configure-secrets).

| Instead of | Run this |
|------------|----------|
| `make up` | `docker compose up -d --build --wait` |
| `make up-go` | `docker compose up -d --build --wait api-go` |
| `make down` | `docker compose --profile go down` |

Keep `--profile go` in the last command. Without it, the Go API keeps running.

Never add `-v` to a `down` command. It deletes all notes and accounts.

---

## If something goes wrong

| What you see | What to do |
|--------------|------------|
| `container notes-app-api-go is unhealthy` | Read the reason with `docker logs notes-app-api-go`, then look for it below. |
| `check database schema (start the Spring Boot API once to create it)` | The tables are missing or old. Run `make up`. The Go API then starts by itself within a minute. |
| `JWT_SECRET is a published example value` | Put your own key in `notes-app/.env`. Make one with `openssl rand -base64 48`. Then run `make up-go`. |
| `port is already allocated` | Another program uses the port. [Change the port](#change-the-port). |
| The app cannot connect | Check that the server URL ends in `:8082`, not `:8080`. |

For anything else, see [Configuration and troubleshooting](how-to-configuration-and-troubleshooting.md).

---

## What is different in the Go API

The app works the same with both. These differences matter if you write your own program that uses the API:

- It does not serve `/v3/api-docs`. Use [`openapi.json`](openapi.json) instead.
- It answers `500` when the server breaks. The Spring Boot API answers `401`.
- It refuses request bodies over 8 MB.

Speed and memory test results are in the [Go API README](../notes-app/backend-go/README.md#results-from-16-december-2026).
