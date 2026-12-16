# Multi-stage build: compile a static binary, then copy it into a small runtime image.
FROM golang:1.27-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY internal internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /notesmd-api .

# Alpine's wget runs the Compose health check.
FROM alpine:3.24
COPY --from=build /notesmd-api /usr/local/bin/notesmd-api
USER nobody
EXPOSE 8080
ENTRYPOINT ["notesmd-api"]
