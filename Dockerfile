# One file builds every image: the app that `docker compose up` runs (the
# last stage) and the images the test groups run in.

# Debian-based on purpose: the race detector of `make race` needs a C
# compiler, which the Alpine Go image does not have.
FROM golang:1.27.5 AS backend
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
# The one example of the API that the Go and the TypeScript tests both read.
COPY contract/ /contract/

# The four programs: server, worker, provider and llm. Without cgo, so that
# they run on Alpine.
FROM backend AS backend-build
ENV CGO_ENABLED=0
RUN go build -o /out/ ./cmd/...

# The backend group of `make test`. It starts from the stage above and keeps
# its setting, so `go vet` and the tests reuse what was compiled for the
# programs: the large SDK is compiled once, not once more for every check.
FROM backend-build AS backend-test
CMD ["sh", "check.sh"]

# `make race`: the same tests with the race detector on. Only that command
# builds this stage: its service has a profile, so `make test` leaves it out.
# Compiling with the detector happens when the command runs.
FROM backend AS backend-race
CMD ["go", "test", "-race", "-count=1", "./..."]

FROM node:26.15.1-alpine AS frontend
WORKDIR /src
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
COPY contract/ /contract/

FROM frontend AS frontend-test
CMD ["npm", "test"]

FROM frontend AS frontend-build
RUN npm run build

# Browser tests. This image tag and @playwright/test in e2e/package.json must
# be the same version, or Playwright does not find its browsers.
FROM mcr.microsoft.com/playwright:v1.66.1-noble AS e2e
WORKDIR /e2e
COPY e2e/package.json e2e/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY e2e/ ./
CMD ["npm", "test"]

# One image for every service of the app: the four programs and the built
# page. A service picks its program with `entrypoint`; the default is the server.
FROM alpine:3.25.1
# /data is where the provider keeps its ledger. A new volume mounted there
# takes over this folder's owner, so the non-root user can write to it.
RUN adduser -D -H -u 10001 app && mkdir /data && chown app /data
COPY --from=backend-build /out/ /
COPY --from=frontend-build /src/dist /page
ENV PAGE_DIR=/page
USER app
EXPOSE 8080
# Every program listens on 8080 and answers /readyz with 200 only when it can
# do its work, so `docker compose up --wait` waits for all of them.
HEALTHCHECK --interval=2s --timeout=3s --retries=30 \
	CMD wget -q -O /dev/null http://127.0.0.1:8080/readyz || exit 1
ENTRYPOINT ["/server"]
