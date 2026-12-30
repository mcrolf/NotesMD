#!/usr/bin/env bash
# Runs the Go checks and tests against a throwaway PostgreSQL. Your own database is not touched.
# Extra arguments go to `go test`. Set TEST_DATABASE_URL to use a PostgreSQL that is already running.
set -euo pipefail
cd "$(dirname "$0")"

if [ -z "${TEST_DATABASE_URL:-}" ]; then
  password=$(openssl rand -hex 16)
  container=$(docker run -d --rm -p 127.0.0.1::5432 -e POSTGRES_PASSWORD="$password" postgres:16-alpine)
  trap 'docker stop "$container" >/dev/null' EXIT
  # The image restarts PostgreSQL once during setup, and only the final one listens on TCP.
  for _ in $(seq 60); do
    docker exec "$container" pg_isready -q -h 127.0.0.1 -U postgres && break
    sleep 0.5
  done
  address=$(docker port "$container" 5432/tcp | head -n 1)
  export TEST_DATABASE_URL="postgresql://postgres:$password@$address/postgres"
fi

go vet ./...
go test "$@" ./...
