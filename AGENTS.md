# Agent instructions

This file says how to work in Spore. Project facts live in the documents below.

## Orientation

Read the document that matches the moment. Do not guess from this file.

| When | Read |
|---|---|
| Taking an issue, adding a scenario, committing or opening a pull request | `CONTRIBUTING.md` |
| Choosing what to work on, or tempted by a later phase | `PLAN.md#delivery-order` and the [milestones](https://github.com/flwrenn/spore/milestones) |
| Asking why Spore works the way it does | `PLAN.md#design-choices` |
| Touching `internal/controller` or `internal/hosts` | `PLAN.md#restart-during-simulated-provisioning-and-cleanup` |
| Naming a thing in code, a doc or a commit | `docs/glossary.md` |
| Running the CLI, or changing a configuration field or the scenario format | `docs/spore.md` |
| Reviewing a pull request, answering CodeRabbit or merging | `.github/review/README.md` |
| Finding a vulnerability or an exposed credential | `SECURITY.md` |

## Layout

Imports point one way. `internal/scheduler`, `internal/config` and `internal/hosts` import no other Spore package. Keep them that way.

- `internal/scheduler` decides which waiting job starts next. Keep it deterministic: the same events give the same trace.
- `internal/config` loads and validates the capacity file and computes the slot limit.
- `internal/hosts` defines the `Host` interface and `hosts.Fake`. A real VM provider belongs here.
- `internal/scenario` applies simulation events to the scheduler and writes checkpoints.
- `internal/controller` saves reservations, provisions through a `hosts.Host` and reconciles after a restart. It is the only package that talks to a host.
- `cmd/spore` is the CLI. It uses `internal/config`, the scheduler and `internal/scenario`, not the controller.

## Judgment calls

- Keep each pull request within one milestone. File an issue for anything that belongs to a later one.
- In the controller, fail closed when ownership or inventory is uncertain. Hold the slot, block new starts and leave the resource alone. Release a slot only after fresh inventory shows that both the worker and its disk are gone. The CLI simulator is exempt: it treats a `cleanup … ok` event as that evidence.
- When a document that describes current behavior disagrees with the code, believe the code and fix the document in the same pull request. When code breaks a design choice or the fail-closed rule above, the code is the bug.
- A choice in `PLAN.md#design-choices` is settled. Reopen it only with new evidence, such as a fake-host test showing that the choice cannot hold, or a host API that behaves differently.

## Working together

- The project owner is `@flwrenn`. The person running an agent may be a contributor. Route owner decisions through the issue.
- Work within the assigned issue. Check open pull requests for overlapping work before you edit. Use a separate worktree for each concurrent writer.
- Keep decisions and handoffs in the issue or pull request. Report what you verified, what you could not run and what remains. Never claim a human review or approve on someone's behalf.

## Needs the project owner

- Adding a Go module dependency. Spore uses only the standard library, so say why first.
- Changing scheduling policy, a capacity rule or a design choice in `PLAN.md`. Describe the use case in the issue first.
- Changing anything the NAS operator does, such as updating the capacity budget, installing, pausing or recovering Spore. The operator also reviews that change.
- Changing branch rules, CI jobs, `.coderabbit.yaml` or the review check in `.github/review/`. The folder is the same in Rally, so change it there first.
- Rewriting history on a pull request under review, or retargeting it, unless a conflict or a rejected commit message requires it. Either change needs a new review.
- Approving a contributor's pull request that CodeRabbit didn't approve.

## Never

- Never point Spore's Go code or tests at a real NAS, VM provider or the GitHub API. Use `hosts.Fake` and synthetic data until the owner approves a live check. Only the read-only review check in `.github/review/` calls the GitHub API.
- Never commit credentials, host addresses, private repository names or raw build logs. Keep examples fictional.
- Never run a public pull request's jobs on a self-hosted runner. Use GitHub-hosted runners.
- Never let reconciliation delete a resource. Cleanup removes only the worker and disk recorded for that attempt.
- Never weaken a test to make it pass.

## Before pushing

Run `make verify` to match the Linux CI job with stable Go. If you changed `.github/review/`, also run `python3 -B -m unittest discover -s .github/review`. To check your commit messages, run `git fetch https://github.com/flwrenn/spore main`, then `scripts/commit-lint.sh FETCH_HEAD..HEAD`. After you push, read `check`. It passes only when every other CI job passed.

## Review and merge

Follow the [review routine](.github/review/README.md) for every pull request. Merge a pull request only when its author explicitly asks. For the owner's own pull requests, the owner's standing instruction counts. Before merging into `main`, [check the answer](.github/review/README.md#check-the-answer). The owner's merge skips the approval rule without a prompt, so GitHub won't stop you. Never submit an approving review, and never post `@coderabbitai approve` or `@coderabbitai resolve`. An approval comes from CodeRabbit or the owner. Merge by rebase, so `main` stays linear.

Authentication, access control and destructive cleanup need a fresh security review before use.
