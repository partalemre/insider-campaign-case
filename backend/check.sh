#!/bin/sh
# The backend checks of `make test`. Any one of them failing fails the run.
set -eu

# gofmt -l exits 0 even when it lists files, so judge it by its output.
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
	echo "gofmt: these files are not formatted:" >&2
	echo "$unformatted" >&2
	exit 1
fi

go vet ./...

# -count=1: always run the tests, never reuse a cached result.
# The race detector is not on here. Compiling with it takes several times
# longer than the tests themselves; `make race` runs the same tests with it,
# and CI runs both.
go test -count=1 ./...
