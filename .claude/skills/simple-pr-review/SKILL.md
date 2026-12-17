---
name: simple-pr-review
description: Short code review of a pull request. Finds real bugs, missing tests and out-of-scope changes. Use when asked to review a PR.
---

# Simple PR review

Review only what the pull request changes. Read the surrounding code when you need it to understand a change. Do not edit code, commit or post comments.

## Steps

1. Read the PR's title and description, and work out what it is meant to do.
2. Read the full diff, from the base branch to the head commit.
3. Go through the checklist below.
4. Before you report a problem, open the code and confirm it is real. Drop it if you can't say what input or state makes it fail.

## Checklist

- **Correctness:** wrong logic, unhandled empty or missing values, wrong status codes, broken callers.
- **Security:** missing authentication or permission checks, unvalidated input, injection, secrets in code or logs.
- **Data:** lost or partial writes, missing transactions, queries inside a loop.
- **Errors:** failures that are swallowed or hidden from the caller.
- **Tests:** new or changed behavior with no test that would fail if it broke.
- **Project rules:** a rule in the repo's `CLAUDE.md` or `AGENTS.md` files that the change breaks.
- **Scope:** changes that have nothing to do with the PR's purpose.

Skip style, formatting, naming taste and problems the PR did not introduce.

## Findings

Report at most 10, the most serious first. Each one has:

- **Title:** one line that says what is wrong.
- **Severity:** `critical` (security hole, data loss, crash on a main path), `major` (wrong behavior a user would hit), `minor` (edge case or missing test), `low` (small cleanup worth doing).
- **Place:** file and line.
- **Why:** what goes wrong, and when.
- **Fix:** one sentence.

If nothing is wrong, report no findings. Never invent one to fill the list.
