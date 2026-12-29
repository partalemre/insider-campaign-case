# Smart Campaign Composer

Take-home case for Insider One. A marketer writes a campaign brief; Claude
turns it into an audience rule and SMS/email copy; a human approves; messages
go through a queue to a mock provider; a dashboard shows live status.

Only the skeleton exists so far: the database, the server, two health
checks and one page that shows the server's state. A command or a part of the architecture is added to this file in the
same commit that makes it real.

## Commands
- `docker compose up`: starts the database and the server; the page is on
  http://localhost:8080. `APP_PORT=8090 docker compose up` uses another port.
  No `.env` file is needed.
- `make test`: builds the images, starts the stack of `compose.yaml` in a
  separate Compose project on a free port, runs every test group and removes
  what it started. It needs only make, Docker and the standard `sh`, `grep`,
  `cut` and `cksum`. When a step fails it prints each service's state and
  last log lines before removing them.
- CI (`.github/workflows/ci.yml`) runs on every push to every branch, as two
  separate jobs on a clean machine: `make test`, and `docker compose up` with
  no `.env`. No secrets, a read-only token, no cache. `gh run list` shows the runs.
- There is no Go or Node on the host on purpose. Run them through Docker:
  `docker run --rm -v "$PWD/backend":/src -w /src golang:1.27.5 go mod tidy`
  `docker run --rm -v "$PWD/frontend":/src -w /src node:26.15.1-alpine npm install --package-lock-only`

## Architecture
- `backend/`: the Go server. `cmd/server` starts the program, `internal/web`
  holds the HTTP routes (`/healthz`, `/readyz`) and their tests. The same
  program serves the built page from `PAGE_DIR`.
- `frontend/`: the page, Vue and TypeScript, built with Vite.
  `src/readiness.ts` turns the answer of `/readyz` into the state the page
  shows; `src/App.vue` keeps asking and shows it. UI text is Turkish.
- `e2e/`: browser tests (Playwright, Chromium). They run against the `server`
  of `compose.yaml` and against `server-db-down`, the same image with a
  database address where nothing listens. Do not fake a server answer in a
  browser test; delaying or aborting a real request is fine.
- The Playwright image tag in `Dockerfile` and `@playwright/test` in
  `e2e/package.json` must be the same version.
- Screens follow decisions 13 to 17 in `DECISIONS.md`: the layout, the visible
  bond between a phrase of the brief and its rule, colours, typefaces and the
  screen rules. The accent colour is used for that bond and nothing else.
  Only the readiness page exists so far; those decisions are not built yet.
- Versions in `package.json` are exact and `typescript` stays on 6.0: the
  official Vue template pins it and `vue-tsc` is not known to work with 7.
- `compose.yaml`: `db` (PostgreSQL 18, no password, port not published) and
  `server` (published on 127.0.0.1 only).
- `compose.test.yaml`: used only by `make test`. It adds test services on top
  of `compose.yaml` and changes nothing in it.
- `Dockerfile`: one file with a stage per image; the last stage is the app.
- `.github/workflows/ci.yml`: the two CI jobs. Actions are pinned to a commit.
- `.gitattributes`: text files are checked out with LF on every machine.
  Nothing under `ai-sessions/` is converted.
- `Makefile`: `make test`. To add a test group, add its service to
  `compose.test.yaml` and its name to `GROUPS`.

## Sources of truth
- `case/CASE.md` and `case/MAIL.md` are the original brief. Never edit them;
  other files cite them by line number.
- `docs/requirements.md` lists every requirement with its source line. Where
  the two sources differ, the stricter one applies.
- Before building something, find its row. No row means out of scope: ask.
- `DECISIONS.md` (in Turkish) opens with the three principles that settle a
  conflict between decisions. Every decision there names what was chosen,
  what was rejected, its cost and what would change it.

## Rules
- History is part of the delivery. No amend, rebase, squash, reset to an older
  commit, or force push. Fix mistakes with a new commit.
  `.claude/hooks/keep-history.sh` enforces this. If it stops a command, show
  the user; do not work around it.
- Small commits, one purpose each. Code, comments and commit messages in English.
- Ask the user before deleting files, calling a paid API, or adding a
  dependency.
- `main` may be pushed to `origin` without asking, after each finished step.
  Push only the branch you name (`git push origin main`), never `--all` or
  `--mirror`: this folder holds local checkpoint refs that must stay here.
  Any other branch is pushed only when the user asks for it.
- `make test` takes at most 5 minutes on its first run on a clean machine.
  The `make test` step of CI is that run: it prints its time and fails above
  300 seconds. Heavy load
  tests, if they come, go to a separate command that CI also runs.
- Never read or commit `.env`. No keys, passwords or personal data in any
  file: history cannot be cleaned later.
- Check versions and library APIs in current official docs, not from memory.
- Nothing is done until it has been run and the output shown. What was not
  run is reported as "not tested". UI changes are checked in a real browser.
- When a test covers a requirement, fill its "Verified by" cell in the same commit.
- If a change makes a line in this file, the README or DECISIONS.md wrong,
  fix that line in the same commit.
- Prefer less code. Of two ways that do the same job, take the simpler.
- A rule that a type or a test can enforce is enforced there, not only
  written in a document.
