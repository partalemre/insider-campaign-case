#!/bin/sh
# Backend checks. Any one of them failing fails the run.
set -eu

# gofmt -l exits 0 even when it lists files, so judge it by its output.
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
	echo "gofmt: these files are not formatted:" >&2
	echo "$unformatted" >&2
	exit 1
fi

go vet ./...

# -race: several workers will run at the same time, data races must show up.
# -count=1: always run the tests, never reuse a cached result.
go test -race -count=1 ./...
