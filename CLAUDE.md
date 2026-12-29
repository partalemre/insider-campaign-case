# Smart Campaign Composer

Take-home case for Insider One. A marketer writes a campaign brief; Claude
turns it into an audience rule and SMS/email copy; a human approves; messages
go through a queue to a mock provider; a dashboard shows live status.

No application code exists yet. Commands and architecture are added to this
file in the same commit that makes them real.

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
- Ask the user before pushing, deleting files, calling a paid API, or adding
  a dependency.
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
