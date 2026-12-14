# CodeRabbit coverage pilot

Keep drafts quiet. Once a PR is ready, [CodeRabbit](../../.coderabbit.yaml) reviews it against its target branch, including a parent PR in a stack. Batch small fixes into one push. Reviews continue after five pushes.

## Before merging

Check **CodeRabbit coverage (pilot)** for the current PR head and target. During the pilot this job reports its verdict without changing branch protection. Authors and agents apply the same rule to every layer. A green checks summary alone can include a [skipped review](https://docs.coderabbit.ai/pr-reviews/status-check).

- **PASS** means the bot completed a review covering the changes, possibly over several pushes. A verified report with no findings counts. Address or answer findings and resolve the conversations separately.
- **BLOCKED** means evidence is missing, stale or incomplete. Check the job output. If CodeRabbit is still working, wait for it. If rate-limited, wait for capacity. A size limit needs a smaller PR.
- When coverage is uncertain, request `@coderabbitai full review` on its own line. Re-run the coverage job after the review completes. A rewritten history or changed target needs fresh evidence.

Only Rally's root `pnpm-lock.yaml` is excluded. Both the check and bot comment must confirm a path-filter skip on the same PR and commit. The comment must name the root lockfile. Only that file may have changed since the last confirmed review, or across the whole PR if there was no review. Spore has no exclusions.

## Verify locally

From the repository root, use Python 3.11 or newer and GitHub CLI signed in to GitHub.com. The command only reads GitHub data. Substitute the current repository and PR number.

```sh
python3 -B -m unittest discover -s .github/review
python3 -B .github/review/report.py flwrenn/spore 25
```

The check matches the CodeRabbit app's completed run with its review or walkthrough for this PR. It compares each selected file list against GitHub's diff for that exact commit range, starting at the merge base. A range that lists skipped files cannot establish coverage. A missing earlier report, an unfamiliar bot format or a comparison at GitHub's file limit leaves coverage unconfirmed. The job allows eight minutes for CodeRabbit to finish. A later review needs a rerun.

The pilot runs on the PR workflow with read-only permissions. Existing branches may lack it until they incorporate the setup commit. Use the local command from a trusted checkout in the meantime. Before requiring the check on `main`, verify the workflow and policy cannot be weakened by the PR being checked.
