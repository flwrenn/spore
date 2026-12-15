# CodeRabbit coverage pilot

Keep drafts quiet. Once a PR is ready, [CodeRabbit](../../.coderabbit.yaml) reviews it against its target branch, including a parent PR in a stack. Batch small fixes into one push. Reviews continue after five pushes.

## Before merging

Authors and agents must [verify coverage locally](#verify-locally) for the current head and target of every layer. **CodeRabbit coverage (pilot)** is advisory because a PR can change the workflow itself. It checks live reports only. If a walkthrough was overwritten, the trusted local verifier can also check archived reports. A green checks summary can include a [skipped review](https://docs.coderabbit.ai/pr-reviews/status-check).

- **PASS** means the bot completed a review covering the changes, possibly over several pushes. A verified report with no findings counts. Address or answer findings and resolve the conversations separately.
- **BLOCKED** means evidence is missing, stale or incomplete. Check the job output. If a GitHub lookup failed, retry verification before requesting another review. If CodeRabbit is still working, wait for it. If rate-limited, wait for capacity. A size limit needs a smaller PR.
- If the advisory job reports incomplete live evidence, run the trusted local verifier first. If it confirms coverage from archived reports, record that result. If coverage is still incomplete, request `@coderabbitai full review` on its own line. Re-run verification after the review completes. A rewritten history or changed target needs fresh evidence.

Rally allows a skip only when the root `pnpm-lock.yaml` is the sole change since the last confirmed review, or across the whole PR if there was no review. Both the check and bot comment must confirm a path-filter skip on the same PR and commit. The comment must name the root lockfile. A mixed review must cover every changed file, including the lockfile. If the bot omits it, keep the lockfile update in a separate push after the code review completes. Spore has no exclusions.

Spore includes `go.sum` so dependency checksums can be reviewed. If CodeRabbit omits a required file, check its [default filters](https://docs.coderabbit.ai/pr-reviews/which-files#review-files-that-are-skipped-by-default). Override the exact pattern and request a full review. Coverage stays blocked until the file is reviewed.

## Verify locally

Use a separate, clean checkout of trusted `main`. Until the verifier lands on `main`, use an independently reviewed copy pinned to the exact commit you inspected. Never run untrusted PR code with your GitHub credentials.

From that trusted checkout, use Python 3.11 or newer and GitHub CLI signed in to GitHub.com. Substitute the PR number, full head SHA, target branch and its current full SHA. Read the target tip from the [branch reference](https://docs.github.com/en/rest/git/refs#get-a-reference). The PR's recorded base can lag behind it. The verifier only reads GitHub data.

```sh
python3 -B -m unittest discover -s .github/review
python3 -B .github/review/report.py flwrenn/spore 26 \
  --head FULL_HEAD_SHA --target=main --target-sha FULL_TARGET_SHA
```

## Direct merges only

Proceed only if the target permits an immediate merge and the PR has no pending merge. Stop if either condition is uncertain. When a branch requires a queue, [GitHub CLI](https://cli.github.com/manual/gh_pr_merge) can enqueue the PR or enable auto-merge even without `--auto`. A later **BLOCKED** result cannot cancel either action.

GitHub's [merge API](https://docs.github.com/en/rest/pulls/pulls#merge-a-pull-request) can pin only the PR head. Retargeting the PR or rewriting its history invalidates the review even if someone restores the original branch and commit.

1. Before final verification, coordinate with everyone who can push to either branch or retarget the PR, including automation. Pause all updates to the PR head and the target branch, including force pushes, and keep the target fixed until GitHub confirms the merge result. Stop if you cannot maintain that pause.
2. Require a fresh local **PASS** for the intended target branch and both SHAs. Recheck the target name and both branch tips immediately before submitting. If either branch changed or the PR was retargeted, stop and verify again, even if the current values match.
3. For an authorized direct merge, pin the verified head with `expectedHeadSha` in T3 or `--match-head-commit` in GitHub CLI. Keep auto-merge off. If the result is uncertain, check the PR's state before releasing the pause or retrying.

## How the pilot checks coverage

The [coverage job](../workflows/review-coverage.yml) runs with `--live-only` and requests no Actions access. It runs the verifier from `main`. The setup PR uses a reviewed commit pinned in the workflow until the verifier reaches `main`. PR tests run separately with only repository contents read access. Review changes to the workflow, checkout ref and permissions before relying on its result.

The check matches the CodeRabbit app's completed run with its review or walkthrough for this PR. It compares each selected file list against GitHub's diff for that exact commit range, starting at the merge base. The verifier ignores reports it cannot parse, ranges with skipped files and ranges whose file lists may be incomplete. A full review can still cover the PR when an older range is unusable. If the PR diff itself reaches GitHub's file limit, verification stops. Checking whether an older commit belongs to the target branch only requires the merge base.

CodeRabbit can replace a clean review when it edits its walkthrough. The [evidence workflow](../workflows/review-evidence.yml) runs from `main` and never runs code from the PR. It saves the commit range, review time and a SHA-256 digest of the sorted file names in one GitHub Actions notice. The digest fits even when the file list would exceed the [runner's message limit](https://github.com/actions/runner/blob/v2.337.0/src/Runner.Worker/ExecutionContext.cs#L132).

If a live report disappears, the trusted local verifier checks each saved report against the same PR and CodeRabbit run. It stops reading the archive as soon as coverage is complete. An unavailable job or annotation contributes no evidence. The saved file set must match the changed files exactly. Rewriting history or changing targets still invalidates old evidence.

Collection starts after this workflow reaches [the default branch](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#issue_comment). It cannot recover reports already overwritten. The verifier looks for up to 25 matching runs in the latest 1,000 successful comment workflows on `main`. If evidence is missing or expired, request a full review and rerun the check. For a paused review, use `@coderabbitai resume` first.

To confirm collection after rollout, use a ready PR that gets a clean review. Wait for the archive job to finish before pushing the next change. Once the walkthrough shows only the new change, verify locally that both changes are covered. If the archive job is still running when coverage fails, retry local verification after the job finishes.

The read-only job waits up to 30 minutes. If a review finishes later, rerun the job. Before requiring the check on `main`, ensure that a PR cannot weaken the workflow or policy that checks it.
