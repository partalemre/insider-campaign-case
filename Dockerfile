# One file builds every image: the app that `docker compose up` runs (the
# last stage) and the images the test groups run in.

# Debian-based on purpose: the race detector needs a C compiler, which the
# Alpine Go image does not have.
FROM golang:1.27.5 AS backend
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./

FROM backend AS backend-test
CMD ["sh", "check.sh"]

FROM backend AS backend-build
RUN CGO_ENABLED=0 go build -o /server ./cmd/server

# The app.
FROM alpine:3.25.1
RUN adduser -D -H -u 10001 app
COPY --from=backend-build /server /server
USER app
EXPOSE 8080
HEALTHCHECK --interval=3s --timeout=3s --retries=20 \
	CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["/server"]
