# NotesMD API in Go

This is a test version of the NotesMD API, written in Go with Fiber (a Go web framework).
It is here so we can compare it with the Spring Boot API in `../backend`.
Both use the same database, the same `notes-app/.env` file, and the same sign-in tokens.

## Run it

Follow [Run the server with the Go API](../../docs/how-to-run-the-go-api.md).
In short: run `make up-go`.

## Test it

- `make test-go` runs the Go tests. It needs the Go tools and Docker. It starts its own empty PostgreSQL and removes it at the end, so your notes are safe.
- `make compare` compares the two running APIs. It asks for your NotesMD username and password.

`make compare` needs the Go tools, Python 3, and a Docker with at least 4 CPUs. It does this:

1. It sends the same requests to both APIs and lists every answer that differs.
2. It starts a fresh copy of each API, one after the other, on the same 2 CPUs.
3. It sends each copy as many requests as it can take, and writes the results to `bench/results/`.

It only reads from your account. It makes new accounts named `bench-throwaway-...` for writing, and deletes them at the end.
If it is stopped by force, one of those accounts may be left behind.

Settings you can put in front of the command:

| Setting | What it does |
|---------|--------------|
| `PARITY_ONLY=1` | Only compare the answers. Skip the load test. |
| `ROUNDS=3` | Run the load test 3 times. The default is 2. Each round takes about 8 minutes. |
| `JAVA_TOOL_OPTIONS="-Xmx256m"` | Give the Spring Boot copy extra Java options. |

## Change the database tables

The files in `internal/migrations/sql` make the tables. A migration is one of these files. The API runs the new ones when it starts.

1. Add a file with the next number, such as `V7__what_it_does.sql`.
2. Add the same file to `../backend/src/main/resources/db/migration`. A test fails if the two folders differ.
3. Run `make test-go`.

Never change a file that has been released. Databases that already ran it would refuse to start.

Both APIs write down what they ran in the same table, `flyway_schema_history`. This is why either one can start first.

## Results from 16 December 2026

These are the middle values of 3 rounds. Each API had 2 CPUs of a 4 CPU Docker Desktop on an Apple silicon Mac. No request failed.

| | Spring Boot | Go |
|---|---|---|
| Image size | 567 MB | 31 MB |
| Time to start | 2.9 s | 0.06 s |
| Memory, just started | 408 MB | 6 MB |
| Memory, after the load test | 1,052 MB | 29 MB |

Requests per second with 32 connections, and how long a request takes when nothing else is running:

| Request | Spring Boot | Go | Spring Boot, one request | Go, one request |
|---|---|---|---|---|
| List notes (a small account) | 14,012 | 38,410 | 0.36 ms | 0.16 ms |
| Get one 4 KB note | 12,469 | 29,335 | 0.36 ms | 0.17 ms |
| Create, edit, archive, delete | 8,614 | 17,535 | 0.45 ms | 0.29 ms |
| List 200 notes of 4 KB | 1,367 | 1,469 | 2.1 ms | 1.4 ms |
| Sign in | 36 | 43 | 55 ms | 44 ms |

How to read this:

- The big gains are memory, start time, and image size.
- The Go API was not using all of its CPU in most tests with 32 connections. The database and the load test shared the other CPUs, so the Go numbers could be higher on a bigger machine.
- Sign-in is slow on purpose. Password checks take most of that time in both APIs.
- For a long list, most of the time goes into sending the notes. The language makes little difference.
- The Spring Boot API had no memory limit. With `-Xmx256m -XX:+UseSerialGC` it used 554 MB after the load test and was 5 to 18% slower with 32 connections, except for sign-in. That was one shorter round.
- The Go API also makes fewer trips to the database for a read, because it does not open a transaction. So not all of the gain comes from the language.

## What is different

- When the server breaks, the Go API answers 500. The Spring Boot API answers 401, which signs the app out.
- After an edit, the Go API answers with the new `updatedAt`. The Spring Boot API answers with the old one.
- The Go API answers 503 when a request takes more than 10 seconds.
- Behind a reverse proxy, the Go API only believes the addresses in `SERVER_TRUSTED_PROXIES`. The Spring Boot API believes everyone.
- The Go API does not serve `/v3/api-docs`.
- The Go API refuses a number where text is expected. The Spring Boot API turns it into text.
- The Go API refuses request bodies over 8 MB.
