# One file builds every image: the app that `docker compose up` runs (the
# last stage) and the images the test groups run in.

# Debian-based on purpose: the race detector needs a C compiler, which the
# Alpine Go image does not have.
FROM golang:1.27.5 AS backend
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
# The one example of the API that the Go and the TypeScript tests both read.
COPY contract/ /contract/

FROM backend AS backend-test
CMD ["sh", "check.sh"]

FROM backend AS backend-build
RUN CGO_ENABLED=0 go build -o /server ./cmd/server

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

# The app: the server program and the built page it serves.
FROM alpine:3.25.1
RUN adduser -D -H -u 10001 app
COPY --from=backend-build /server /server
COPY --from=frontend-build /src/dist /page
ENV PAGE_DIR=/page
USER app
EXPOSE 8080
HEALTHCHECK --interval=3s --timeout=3s --retries=20 \
	CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/server"]
