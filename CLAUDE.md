# Smart Campaign Composer

Take-home case for Insider One. A marketer writes a campaign brief; Claude
turns it into an audience rule and SMS/email copy; a human approves; messages
go through a queue to a mock provider; a dashboard shows live status.

The first vertical slice works end to end with the sample brief: brief,
audience, two texts, approval, sending, "done". What is left simple on purpose
is listed in the README under "Bilerek basit bırakılanlar". A command or a part
of the architecture is added to this file in the same commit that makes it real.

## Commands
- `docker compose up`: starts the five services; the page is on
  http://localhost:8080. `APP_PORT=8090 docker compose up` uses another port.
  No `.env` file is needed.
- `make test`: builds the image, starts the stack of `compose.yaml` in a
  separate Compose project on a free port, checks the ports and the user of
  every service, runs every test group (each prints its time) and removes
  what it started. Its first step downloads and builds the images and
  prints how long that took. It needs only make, Docker and the standard
  `sh`, `grep`, `cut`, `cksum` and `date`. When a step fails it prints each service's state
  and last log lines before removing them.
- `make race`: the backend tests once more, with the race detector on, in a
  Compose project of its own. `make test` runs them without it, so run this
  too after a change to code that runs concurrently (the worker, the
  preparation loop, the live view).
- `make screen`: the browser tests of `e2e/screen` (how a plan and a text
  come onto the screen, what the check does to a text, the approval, the
  unused words, the policy of the page), in a Compose project of its own.
  They watch the page at every change or send whole campaigns and are too
  slow for `make test`; run it after a change to `arrive.ts`, the audience,
  messages or approval step, `check.go`, `approve.go` or `guard.go`.
- `make test-load`: large campaigns through the real workers, in a Compose
  project of its own (`compose.load.yaml`), with the provider's own faults
  on: one worker, three workers, then a worker killed, a worker frozen, the
  database, the provider and the server restarted in the middle, and 30
  seconds without a provider. After each the database and the provider's
  ledger must agree, nothing is accepted twice, and no channel is above 100
  in any second. It takes minutes; run it after a change to
  `backend/internal/send`, with nothing else running in Docker.
- `make demo-ariza`: one campaign in the Compose project of the load test,
  its only worker killed in the middle and started again; it prints the
  numbers of the proof card from the provider's ledger at the end.
- `make eval-mock`: the 20 example briefs of `backend/internal/eval`
  through the real flow, against the mock. `make eval`: the same against
  real Claude with the key of `.env`; it costs money (about 1.4 dollars)
  and stops at `EVAL_BUDGET_USD`. Never run it without the owner's word.
  Results, with the model's raw answers, go to
  `backend/internal/eval/results`; `go test ./internal/eval` plays them
  again without a key and runs in `make race`, not in `make test`
  (`backend/check.sh` leaves the package out: the replay grows with what is
  recorded). A recorded failure needs its reason in `known.json`; never
  change `cases.json` to make a case pass.
- CI (`.github/workflows/ci.yml`) runs on every push to every branch, as
  five separate jobs on a clean machine: `make test`, `make race`,
  `make screen`, `make test-load`, and `docker compose up` with no `.env`. No secrets, a read-only token, no
  cache. `gh run list` shows the runs.
- There is no Go or Node on the host on purpose. Run them through Docker:
  `docker run --rm -v "$PWD/backend":/src -w /src golang:1.27.5 go mod tidy`
  `docker run --rm -v "$PWD/frontend":/src -w /src node:26.15.1-alpine npm install --package-lock-only`
- `.claude/skills/verify/SKILL.md`: how to start the app and try the whole
  flow by hand. Only commands that were really run are in it.

## Architecture
Five services in `compose.yaml`, one image for the four programs of `backend/cmd/`:
- `db`: PostgreSQL 18, no password, port not published.
- `server` (`cmd/server`): the only published port, on 127.0.0.1. Serves the
  API, the live view (SSE) and the built page; applies the migrations and the
  seed when it starts; prepares campaigns (asks the model for the plan and the
  two texts). It also starts the campaigns that
  were approved for a later hour when that hour comes (`ScheduleLoop`). Until the database is prepared `/readyz` and the API answer 503.
- `worker` (`cmd/worker`): takes queued messages, hands them to the provider,
  writes the result. Several may run (`--scale worker=3`). On SIGTERM it
  takes nothing more and finishes what is on its way.
- `provider` (`cmd/provider`): the mock SMS/e-mail provider. Its ledger is a
  file on its own volume, never the app's database. `server` shows its pages
  at `/ledger`, and passes on the form of the fault panel on that page
  (`POST /ledger/faults`); only `/ledger` may send a form (`guard.go`). Its
  faults of its own accord are on in `compose.yaml` (`PROVIDER_FAULTS`); the
  `Makefile` turns them off (`CALM`) for `make test`, `make race` and
  `make screen`, whose tests count requests, and `make test-load` runs with
  them on.
- `llm` (`cmd/llm`): the mock LLM. It speaks the Messages API, and the app
  reaches it through the official SDK. Who writes is decided in one place,
  `cmd/server/main.go`: Claude when `ANTHROPIC_API_KEY` is set, the mock when
  it is empty or `LLM_MOCK` is set. Nothing else in the app knows the
  difference: there is no "if mock" anywhere else; do not add one. Only
  `server` is given the key (and the `eval` service of `compose.test.yaml`,
  which only `make eval` starts).

Packages under `backend/internal/`:
- `db`: numbered migrations (`migrations/NNNN_*.sql`, applied in order at
  start), the seed, and `dbtest`, which gives every test its own database.
  A schema change is a new numbered file; never edit an applied one. The
  test databases are copies of a template named after the latest number
  only (`dbtest`), so a migration that changes before it is committed
  leaves a stale template in the volume of the local test stack. The
  files are numbered with no gap (`migrations` in `db.go` refuses a gap at
  start), so a number cannot be set aside for a branch: a migration takes
  the next free number when its branch is merged. The
  seed has a version (`SeedVersion`, stored in `installation`): a change to
  it is a new version that an older installation is brought up to at start,
  with new field numbers, so that nobody who was there changes. The first
  fingerprint in `seed_test.go` proves that; do not replace it.
- `llm`: the three calls to the model. Each is given the brief and what the
  marketer answered since (`Asked`); the plan call also gets today's date
  and the names of the cities, and nothing else about the customers. The
  plan comes through the API's JSON schema, one object per kind of rule; the
  SMS and the e-mail are JSON asked for in the instruction, so they stream,
  and are checked strictly when complete.
- `campaign`: the plan (`Build` checks the model's answer against the brief
  and the answers), the audience query, `PrepareLoop`, `Say` (an answer, a
  choice or an acceptance of the marketer), `StartWriting`, `Approve` and
  `ChangeBrief`, `Load`, which
  builds the view the screen gets, and `ListPeople`, `Verdicts` and
  `TextsFor`, the people behind the dots. `api.go` holds the API types.
- `web`: the routes, and `guard.go` in front of all of them: the names the
  app answers to, the origin of a changing request, the security headers and
  the build of the page. A new name goes into `ALLOWED_HOSTS`, which only
  the test setup sets. Something new the page loads needs the policy there.
  `/metrics` (`metrics.go`) is the sending in numbers, counted in the
  database when asked, with labels from closed lists only, so nothing of a
  person can get into it.
  `send`: the worker. `provider`, `mockllm`: the two mocks.

Rules of this code:
- Who may be messaged is decided in one place, `from` in
  `campaign/audience.go`, for every channel: a consent, an address, no
  refusal by anybody else at that address, one message to an address, and
  only the channel the plan sends on. The model never decides it. The count,
  the people behind the dots, the texts of one person and the queue read
  its columns (`fits`, `why_sms`, `why_email`); do not ask it a second way.
- A text is checked by one function, `campaign.Check` (`check.go`): after the
  model wrote it, in `Load`, in `Approve` and in the worker before each
  message. A new rule for texts goes there, with a row in `check_test.go`;
  keep the rules few and plain, and list what they miss in the README.
- The way out of the list (`Footer`) is added by code to the final message
  and is never part of a stored text. A name gets into a body by `Fit` only,
  which keeps the message within the limit.
- Nothing dated after today counts: `events` in `conditions` bounds every
  period.
- No text of the model becomes SQL: rules are a closed list of kinds, values
  travel as parameters.
- Everything the screen shows is read from the database by `campaign.Load`;
  each SSE event is the whole view. Do not add state that lives only in memory.
  The one exception to "the whole view" is the people behind the dots: a row
  per customer does not belong in something sent at every change, so they
  come from `ListPeople`, `Verdicts` and `TextsFor`, which also read only
  the database.
- Who matches, how many are left after each rule and which rules a person
  does not fit are all asked with the same conditions (`conditions` in
  `campaign/audience.go`). Do not write a second query for one of them.
- No phone number or e-mail address goes to the browser through the API:
  `ListPeople` names its columns one by one. (`/ledger` is the provider's own
  page and shows where each message went, on purpose.)
- A name is put into a text by `campaign.Render` only (through `Fit` for a
  body). The worker sends with it and the view shows with it; the screen
  never fills in a name itself.
- A text or a plan of the model that code refuses goes back to it with the
  reason, at most `Attempts` times in all (`Mismatch`, `forModel`). A text
  goes back as the model's own answer, so that it changes only what is
  wrong; the correction is not streamed. The first text stays stored and
  marked (`texts.checking`), and what was corrected stays with the final one
  (`texts.corrected`). The screen never types a text again from its start.
  What `Build` asks of a plan about the
  brief itself (the city, "did not buy", the cart) is in `plan.go`.
- A message is in exactly one of eight states (the seventh, `purchased`, is
  "bought between the approval and the sending, not sent"; the eighth,
  `stopped`, is "the marketer stopped the sending before it went"); counts are
  grouped rows, never stored counters. "Being sent" is the lease columns,
  not a state. Every result carries a reason word (`messages.reason`) from
  the closed list beside `Reason` in `campaign/api.go`; the screen has a
  sentence for each, so a new word is added there and on the screen together.
- An approval that would write no message is refused (`ErrNobody`): a
  campaign never becomes "done" with nothing sent.
- A sending is stopped by `campaign.Stop` (`campaign/stop.go`), in one
  statement: the campaign is marked (`stopped_at`), every message no request
  was ever made for is `stopped` at once, and the rest is left to the
  worker, which asks the provider to cancel the key before it calls the
  message anything. This is the one place besides the worker that writes a
  message's state. The gate reads the mark in the statement that lets a
  request leave. A stopped campaign stays `sending` until its last message
  is settled and then is `done`; nothing clears `stopped_at`, and the
  database refuses it (migration 0017).
- The proof card is counted from the provider's own ledger
  (`campaign.ProofOf`, asked through `GET /api/campaigns/{id}/proof` at the
  moment of the question), never from the app's tables alone, and an answer
  that does not come is said, not replaced by the app's own count.
- No text is written before the marketer has seen the audience and gone on:
  a campaign waits as `chosen` until `StartWriting`, which starts the texts
  once however often it is asked.
- Two phrases of a plan may share words. `Build` cuts the brief at every
  phrase boundary and refuses only a phrase that is neither in the brief
  nor in an answer.
- The model proposes; code decides what passes (decision 32). What the
  instruction asks of the model and a wrong answer could break is enforced
  in `Build`, not only asked for: no assumption on topic or tone, at most
  three alternatives and two questions, no question that was answered, and
  "everyone" or a promise only when the marketer's own words say it.
  Otherwise the rule is `Unconfirmed` and `StartWriting` refuses. Do not
  move one of these checks into the prompt or into the screen.
- Words of the brief that nothing in the plan accounts for are found by
  code (`leftover` in `campaign/leftover.go`, decision 44) and wait for the
  marketer (`Unused.Unconfirmed`); `StartWriting` refuses until then. Its
  lists name what may be passed over, never what must be caught. A word
  goes onto a list with a row in `leftover_test.go`.
- A rule says what the words it cites say: its direction (did / did not,
  "hariç") and its numbers (age, times, amount, first N, per cent, days)
  are compared with them in `Build`, and a plan that disagrees goes back to
  the model (decision 53). A note of the model about unused words waits
  like one that code found when its words may change the audience, the
  channel or the promise (`mayMatter`). A new check of this kind gets a row
  in `plan_review_test.go` that passed `Build` before it.
- A rule says no more than its words either (decision 57, `saysMore` and
  `groupIn` in `plan.go`): a city, a category, a price type or a number of
  times needs words or an answer that name it, a rule with no period of its
  own takes the brief's, and "everyone" is not a group. What the model
  calls its assumption passes and is shown. `hostile_test.go` drives a fake
  model to the rows of `messages` and works out who may get one from its
  own list, never from `from`: a new way a plan could be wrong gets a row
  there.
- What stands in a customer's name field is looked at where it gets into a
  text (`isName` in `Render`): what is no name is left out.
- In a text a number is the marketer's only with its unit, and a free thing
  only with what is free (`figures`, `freeThings` in `check.go`); the tests
  of the limits write 160, 80 and 18 themselves.
- What the marketer says after the brief is a list of answers on the
  campaign. `Say` changes the list for the version they saw, and the plan is
  made again from the brief and the list. Never patch a stored plan.
- A rule's reading, and the number beside a person, are written by code
  from the rule (`Rule.Reading`, `conditions`), never taken from the model.
- A rule that ranks people ("the first 100") is asked last, among those who
  fit every other rule, and it too comes out of `conditions` and `from`.
  Every new kind of rule gets a row in
  `TestEveryKindOfRuleChoosesWhomAPlainLookChooses`.
- Approval and enqueue are one transaction; only the worker that holds a
  message writes its result.
- The way of a message is in the head of `send/send.go`: take, last look,
  gate, request, result. A try is counted only at the gate (`gate` in
  `send/channel.go`), one statement in the database right before the
  request: the channel is open, it has a moment and a place for this
  request, the message is still this worker's. Do not send from anywhere
  else, and do not count or limit anything in a worker's memory: the rate,
  the pauses and the requests on their way (`flying`, at most
  `most_flying`) of a channel are its row in `channels`, shared by every
  worker. The row's own check keeps pace + 5 + 2 × `most_flying` at 100 or
  less, so the limit holds with any number of workers.
- A retry carries the same idempotency key, and Go's client must not repeat
  a request by itself (`GetBody = nil` in `send/request.go`). A message that
  may have reached the provider (`doubt`) is never called "failed" on the
  app's own word: the provider is asked (`ask`), and with no answer by the
  end of its day it becomes `unknown`, which is final.
- A try that never left (no connection), a 429, a 503 with Retry-After, a
  401 or 403, and a try of a closed channel do not cost a message one of
  its tries: the provider is what failed.
- Right before sending the worker looks at each person once more
  (`lastLook` in `send/send.go`, which asks `campaign.LastLook`, once for a
  batch): consent and address as `from` reads them, and only the rules that
  say "did not buy". It holds people back and adds nobody; a new last check
  goes there and nowhere else. `campaign.Withdraw` (and
  `POST /api/people/{person}/consents/{channel}/withdraw`) writes a refusal.
- After the approval the database refuses any change to the texts, the list
  and the campaign's own words (migration 0010). The worker writes only
  `messages`, `channels` and `workers`; a test that needs another text after
  the approval writes its queue by hand, it does not switch the guard off.
- What the sending step shows comes from `flowOf` and `progressOf` in
  `campaign/store.go`, read in the view's snapshot: the pace and the pauses
  of a channel, the last 30 seconds, the reasons, the worker's newest sign
  of life (`workers`, written every 2 seconds). Moments are the database's;
  the screen compares them with `flow.at`, never with its own clock.
- What is approved is a frozen list (`recipients`, `campaign/approve.go`,
  decision 41): written when the texts are ready, for that version. An
  approval sends to the people of the list who may still be sent a message
  (asked of `from` again) and marks the others with the reason; nobody is
  added. A list older than `ListAge`, or of another version, is not
  approved and is made anew (`Refresh`). Do not count recipients for an
  approval any other way.
- An approval may be for a later hour on Istanbul's clock (decision 60,
  `campaign/schedule.go`). It writes no message: the campaign waits as
  `scheduled`, and `StartDue` writes the messages at the hour with the
  function the approval uses (`fire`, which calls `enqueue`), once, however
  many programs call it. A new way to start a sending goes through `fire`;
  do not write messages anywhere else. While a campaign waits nothing
  about it changes (`ErrWaits`, and the guards of the migration `…_scheduled.sql`); the
  hour, "now" and "late" are passed in, so no test waits for a clock.
- Whether the approval asks "when?" before anything goes is decided in
  `load` (`Suggested`): the brief names a moment for its sending
  (`suggest`), or words the plan did not use are only a day or an hour
  (`momentIn`, whatever the verb beside them). This may add the question
  and never takes a wait away: whether words wait on the audience step
  stays with `mayMatter` and `leftover`. No reason of the model about the
  time of a sending is shown (`aboutWhen` in `Build`): its instruction
  does not know that one can be chosen, and is not changed (the
  measurement was made with it).
- "The same message" across campaigns is said in one place, `earlier` in
  `approve.go` (decision 40). The marketer chooses what happens to people
  who had it (`Approval.Repeat`); the server refuses an approval that does
  not choose.
- A view carries `rev`, which the database raises with every change of the
  campaign's row; whoever changes a text of a campaign that is being
  written raises it in the same transaction, campaign row first (`store` in
  `prepare.go`). The screen takes every view through `take` in
  `Composer.vue` and drops an older one (`fresh.ts`, decision 42). `Load`
  reads in one snapshot.
- A request that did what it was asked answers with the view, or 204 when
  only reading the view failed (`done` in `web.go`): never an error.
- `contract/api.json` is one example of every API payload. The Go test
  (`campaign/contract_test.go`) and the TypeScript test (`frontend/src/api.test.ts`)
  both compare their hand-written types with it. Change the three together.
- Every call between services has a timeout.
- No test spends money: the `Makefile` empties the key and sets `LLM_MOCK=1`
  in every Compose command. Start a copy of your own the same way
  (`ANTHROPIC_API_KEY= LLM_MOCK=1 docker compose -p … up`) unless real
  Claude is what you want to try; `.env` may hold a key. Never print the
  key: no `docker compose config`, no `docker inspect`, no `env`.
- A preparation job writes only through `job.change` (`prepare.go`), which
  finds the campaign by the token of its take (`locked_by`), its version
  and its state; a job that lost the campaign writes nothing, not even its
  failure. Do not write from a job any other way.
- A failed request to the model has a kind (`llm.Failure`) and a sentence
  (`whyNot` in `prepare.go`), and never leaves a campaign "writing": the
  texts' failure takes it back to `chosen`, a failure after a tap takes the
  last answer back (`answers_before`). The marketer's words go to the model
  between tags that end in a code made for each request (`message` in
  `llm.go`); the mock reads the same. The plan's schema keeps the order of
  its fields (`object` in `llm.go`): words, kind, values, assumption.
- What a request cost is logged and added to `spend` by day; `Spend.Before`
  stops requests at the day's limit.

Frontend and tests:
- `frontend/`: the page, Vue and TypeScript, built with Vite. UI text is
  Turkish. The screen is five steps, one at a time with one main button
  (`src/steps/`), beside the customers as dots (`Crowd.vue`); `Composer.vue`
  holds them together. The dots have a second view, a map of the provinces
  (`map.ts`, `map-border.ts`, drawn by `Crowd.vue`): the same people, the
  same paint, the same chosen person. It follows decisions 13 to 17, 30 and 32 in
  `DECISIONS.md`. Which step opens, its heading, which dots are drawn and
  the sentences that depend on the campaign are plain functions (`steps.ts`,
  `crowd.ts`, `campaign.ts`, `schedule.ts` for a sending at a later hour,
  `live.ts` for the sending step, `proof.ts` for
  the proof card and `trial.ts` for the two trials with a chosen person)
  with their tests beside them. Put new logic
  there, not in a component.
- Whether a person fits a rule, and why a channel is closed to them, is
  said by the server. The screen only puts their record into a sentence.
- A colour means one thing everywhere: yellow is SMS, blue is e-mail, mint is
  a customer. Nothing is said by colour alone: it is also written.
- The step is in the address (`#/kampanya/12/kitle`), never in the database.
- A text the marketer is changing is a draft of the tab (`drafts.ts`, kept
  in session storage), stored for the version its text was read in. With a
  draft that is not stored the campaign does not go on to the approval.
- Do not add a control that has nothing behind it.
- A tab older than the server's page reloads itself (`version.ts`), but not
  while a text field is in use or has text in it.
- Nothing moves unless something changed, and nothing at all for a person who
  asked for less motion (`motion.ts`, and the media rule in `style.css`).
- When the next row of a plan or the next letter of a text is due is decided
  in `arrive.ts`; the components only keep the clock. `e2e/screen/arrival.spec.ts`
  measures the order in the page at every change, not afterwards.
- The approved drawings are `mockups/c-adim-adim.html` (the five steps),
  `mockups/d-nokta-bilgisi.html` (the lens and the strip) and
  `mockups/e-oneri.html` (assumptions, ready answers, the lit phrase) on the
  owner's machine; `mockups/` is not committed.
- Versions in `package.json` are exact and `typescript` stays on 6.0: the
  official Vue template pins it and `vue-tsc` is not known to work with 7.
- `e2e/`: browser tests (Playwright, Chromium) against the running stack and
  against `server-db-down`, the same image with a database address where
  nothing listens, and `server-updated`, which restarts with another build of
  the page when a test asks. Do not fake a server answer in a browser test; delaying or
  aborting a real request is fine.
- The Playwright image tag in `Dockerfile` and `@playwright/test` in
  `e2e/package.json` must be the same version.
- `compose.test.yaml`: used only by `make test`, `make race` and
  `make screen`. It adds test services on top of `compose.yaml` and changes
  nothing in it. `backend-race` is in the profile `race` and `e2e-screen` in
  the profile `screen`, so only their own command builds and removes them.
- `e2e/alone` is run by `make screen` after `e2e/screen`, with nothing
  beside it and one file at a time (`playwright.config.ts`): its tests
  switch a fault of the provider on (the panel, through
  `POST /ledger/faults`), and a fault closes a channel for every campaign.
- `e2e/tests` is what `make test` runs; `e2e/screen` is what `make screen`
  runs (`E2E_DIR`). A browser test that measures how something arrives, or
  that needs many seconds, goes to `e2e/screen`. Do not assert how many
  letters or rows one frame brings: that depends on the machine.
- `Dockerfile`: one file with a stage per image; the last stage is the app.
  The test image starts from the stage that builds the programs, so the SDK
  is compiled once. Keep it so: compiling it again is what made CI slow.
- `.github/workflows/ci.yml`: the five CI jobs. Actions are pinned to a commit.
- `.gitattributes`: text files are checked out with LF on every machine.
  Nothing under `ai-sessions/` is converted.
- `Makefile`: `make test`, `make race`, `make screen` and `make test-load`
  (its scenarios are `backend/cmd/load/test-load.sh`, its checks
  `backend/cmd/load/main.go`). To add a test group, add its service to
  `compose.test.yaml` and its name to `GROUPS`; a new service of the app goes
  into `SERVICES`.

## Working order
How the owner's messages are worked through (in force for every message):
- Write each message of the owner word for word to `mockups/mesaj-N.md`
  first (not committed). After the conversation was summarized, read it
  before anything else.
- Independent pieces go to Opus 5.6 subagents, at the same time, each in its
  own worktree. Who has which files is written down before they start; no
  two touch the same file. Each piece opens its own test file.
- `api.go`, `contract/api.json`, `api.ts`, `style.css`, README,
  `DECISIONS.md` and `docs/requirements.md` are changed only by the main
  session, which also hands out migration and decision numbers. An agent
  that needs a change there asks for it.
- No agent's work is taken without reading its diff. Merge without changing
  history. Tests that use Docker never run twice at once on one machine
  (`mockups/dlock.sh` in front of the command).
- On this machine run only the test of what you changed, never the whole of
  `make test`, `make race`, `make screen` or `make test-load`: GitHub runs
  them. Commit the work to its own branch and push that branch (allowed
  since 31 December); CI runs on every branch. Only a branch whose CI is
  green goes into `main`. Do not wait for CI or for a test in the
  background, and do not poll or `sleep`: go on with the next piece, look
  when the result comes, and fix a red one first. Never make a check
  weaker to get there. With nothing left to do, report and stop.
- Effort follows weight. What could message the wrong person or the same
  person twice, what corrupts data and what the Case asks for is done to the
  end. A detail of looks: fix once, try once, go on. After a small fix run
  only its test; all tests run on GitHub when the branch is pushed.
- Every new request is a row in `docs/requirements.md` first. Nothing half
  done goes into `main`.
- Where it is not clear, take the safer way and write why in
  `DECISIONS.md`; do not ask with a question card. Never delete a file:
  tell the owner.
- Never open `.env`. Real Claude may be asked for up to 5 dollars per
  message of the owner. The axe package may be added.
- When an agent waits for the owner's permission (a guard refused it
  something), write that to the owner at once, in a message of its own,
  with the exact command and what it removes. Never run it for the agent.
- Touch no container, network or volume of another project on this
  machine, also when Docker has no network left: wait, or tell the owner.
- Screenshots are saved to `mockups/` and never opened into the conversation.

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
- `main` may be pushed to `origin` without asking, after each finished step
  whose branch was green on CI.
  Push only the branch you name (`git push origin main`), never `--all` or
  `--mirror`: this folder holds local checkpoint refs that must stay here.
  A branch of your own work is pushed so that CI runs on it; any other
  branch only when the user asks for it.
- After its images are built and downloaded, `make test` takes at most 5
  minutes on its first run on a clean machine (3 until 31 December: the
  machines of CI differ, and it was red twice with every test passing). The `make test` step of CI is
  that run: it prints the whole time, the time of the build and the download,
  and fails when the rest is above 300 seconds. What is too slow for it goes
  to a separate command that CI also runs, as the race detector did
  (`make race`).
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
