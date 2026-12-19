# CodeRabbit coverage pilot

Keep drafts quiet. Agents iterate on a draft and run the repository's checks before marking it ready.

## Review routine

[CodeRabbit](../../.coderabbit.yaml) reviews a pull request against its target branch, including a parent PR in a stack, only when asked. Every head needs one independent review before merging: CodeRabbit's, or a fallback review when CodeRabbit can't review it.

1. Mark the PR ready and comment `@coderabbitai review` on its own line.
2. If CodeRabbit reviews it, fix or answer each finding, batching fixes into one push. Then request a review of the new changes the same way. CodeRabbit reviews from the last commit it reviewed itself, so its review also covers changes that a fallback review covered.
3. If CodeRabbit can't review it, because it has no review available, its review fails, or a review request for that head gets no response within 15 minutes, use a [fallback review](#when-coderabbit-cannot-keep-up) instead of waiting.
4. Before merging, [verify coverage locally](#verify-locally) for the current head and target, or confirm that a fallback review covers that head.

CodeRabbit's open-source plan allows one review per rolling hour in each repository for pull requests opened by the same account. Agents open pull requests as the owner, so they share that hour. CodeRabbit does not queue a refused request. It edits its summary comment on the PR to say when the next review frees up, and `@coderabbitai reviews remaining?` answers with the same wait.

## When CodeRabbit cannot keep up

A fallback review stands in for CodeRabbit on the current head when CodeRabbit has no review available, when its review fails, or when a review request for that head gets no response within 15 minutes.

1. On the PR, post CodeRabbit's stated wait, quoted from its summary comment or its answer to `@coderabbitai reviews remaining?`. Or link the failed check, or link this head's review request that got no response within 15 minutes. Each request supports one fallback only.
2. Run the fallback review on the whole PR diff, from the merge base to the head. Reviewers from several model providers try to break the change, and only findings proven by a run count. The owner's agents use the `interrogate` skill for this. A contributor without write access comments `/fallback-review` on its own line, and the owner starts one.
3. Post the result on the PR in a comment that starts with `Fallback review` and names the reviewed head SHA, the target branch and the merge base SHA. It counts only when the repository owner or an account with write access posts it. Give each verified finding its fix or answer, and resolve the conversations.
4. A later push needs a new review: `@coderabbitai review` if CodeRabbit can review it, otherwise another fallback review of the whole PR diff.

For that head, the posted fallback review stands in for a coverage **PASS**. The coverage check reports **BLOCKED** unless a CodeRabbit review later covers the head. It stays valid while the PR's head, target branch and merge base match the ones it names, and the PR's timeline shows no retarget or force push after the comment. In [Before merging](#before-merging), a fallback review counts wherever a coverage **PASS** is asked for, unless a step says otherwise.

## Before merging

Authors and agents must [verify coverage locally](#verify-locally) for the current head and target of every layer, unless a [fallback review](#when-coderabbit-cannot-keep-up) covers that head. **CodeRabbit coverage (pilot)** is advisory because a PR can change the workflow itself. Both checks use live reports first and consult the archive if coverage is incomplete. Older workflow runs still check live reports only. A green checks summary can include a [skipped review](https://docs.coderabbit.ai/pr-reviews/status-check).

- **PASS** means the bot completed a review covering the changes, possibly over several pushes. A verified report with no findings counts. Address or answer findings and resolve the conversations separately.
- **BLOCKED** means evidence is missing, stale or incomplete. Check the job output. If a GitHub lookup failed, retry verification before requesting another review. If the head has no review, comment `@coderabbitai review`. If CodeRabbit is still working, wait for it. If CodeRabbit has no review available, its review failed, or a review request for that head got no response within 15 minutes, follow [When CodeRabbit cannot keep up](#when-coderabbit-cannot-keep-up). A size limit needs a smaller PR.
- If the advisory job reports incomplete live evidence, run the trusted local verifier first. If it confirms coverage from archived reports, record that result. If coverage is still incomplete and no fallback review covers the head, request `@coderabbitai full review` on its own line. Re-run verification after the review completes. A rewritten history or changed target needs fresh evidence.

Spore excludes no files from review, so CodeRabbit or a fallback review must cover every changed file.

CodeRabbit skips `*.sum` files by default. [`.coderabbit.yaml`](../../.coderabbit.yaml) includes them so a future `go.sum` gets reviewed. If CodeRabbit omits any other changed file, check its [default filters](https://docs.coderabbit.ai/pr-reviews/which-files#review-files-that-are-skipped-by-default). Override the exact pattern and request a full review. Coverage stays blocked until the file is reviewed.

## Verify locally

Use a separate, clean checkout of trusted `main`. Never run untrusted PR code with your GitHub credentials.

From that trusted checkout, use Python 3.11 or newer and GitHub CLI signed in to GitHub.com. Substitute the PR number, full head SHA, target branch and its current full SHA. Read the target tip from the [branch reference](https://docs.github.com/en/rest/git/refs#get-a-reference). The PR's recorded base can lag behind it. The verifier only reads GitHub data.

```sh
python3 -B -m unittest discover -s .github/review
python3 -B .github/review/report.py flwrenn/spore PR_NUMBER \
  --head FULL_HEAD_SHA --target=TARGET_BRANCH --target-sha FULL_TARGET_SHA
```

Use the command as shown for merge decisions on a head that no fallback review covers. For a recovery test, add `--archive-only` to ignore live reviews and walkthroughs. A live review can list extra files. The archive stores a digest that must match the changed paths exactly, so the same review can pass live and fail this test.

## Direct merges only

Proceed only if the target permits an immediate merge and the PR has no pending merge. Stop if either condition is uncertain. When a branch requires a queue, [GitHub CLI](https://cli.github.com/manual/gh_pr_merge) can enqueue the PR or enable auto-merge even without `--auto`. A later **BLOCKED** result cannot cancel either action.

GitHub's [merge API](https://docs.github.com/en/rest/pulls/pulls#merge-a-pull-request) can pin only the PR head. Retargeting the PR or rewriting its history invalidates the review even if someone restores the original branch and commit.

1. Before final verification, coordinate with everyone who can push to either branch or retarget the PR, including automation. Pause all updates to the PR head and the target branch, including force pushes, and keep the target fixed until GitHub confirms the merge result. Stop if you cannot maintain that pause.
2. Require a fresh local **PASS** for the intended target branch and both SHAs. For a head covered by a [fallback review](#when-coderabbit-cannot-keep-up), confirm instead that the PR's head, target branch and merge base still match the ones the `Fallback review` comment names, that the owner or an account with write access posted it, and that the PR's timeline shows no retarget or force push after that comment. Recheck the target name and both branch tips immediately before submitting. If either branch changed or the PR was retargeted, stop and verify again, even if the current values match.
3. For an authorized direct merge, pin the verified head with `expectedHeadSha` in T3 or `--match-head-commit` in GitHub CLI. Keep auto-merge off. If the result is uncertain, check the PR's state before releasing the pause or retrying.

## How the pilot checks coverage

The [coverage job](../workflows/review-coverage.yml) reads repository contents, [pull requests](https://docs.github.com/en/rest/pulls/reviews#list-reviews-for-a-pull-request) and [checks](https://docs.github.com/en/rest/checks/runs#list-check-runs-for-a-git-reference). It uses `actions: read` to find [archive runs](https://docs.github.com/en/rest/actions/workflow-runs#list-workflow-runs-for-a-repository) and their [jobs](https://docs.github.com/en/rest/actions/workflow-jobs#list-jobs-for-a-workflow-run). These permissions apply across the repository. Pull request access also permits reading [comments](https://docs.github.com/en/rest/issues/comments#list-issue-comments) and [timeline events](https://docs.github.com/en/rest/issues/timeline#list-timeline-events-for-an-issue).

The verifier runs from `main`. The PR can still change the workflow and use its read permissions. Review the workflow, checkout ref and permissions before relying on its result. PR tests run separately with only repository contents read access.

The check matches the CodeRabbit app's completed run with its review or walkthrough for this PR. It compares each selected file list against GitHub's diff for that exact commit range, starting at the merge base. The verifier ignores reports it cannot parse, ranges with skipped files and ranges whose file lists may be incomplete. A full review can still cover the PR when an older range is unusable. If the PR diff itself reaches GitHub's file limit, verification stops. Checking whether an older commit belongs to the target branch only requires the merge base.

CodeRabbit can replace a clean review when it edits its walkthrough. The [evidence workflow](../workflows/review-evidence.yml) runs from `main` and never runs code from the PR. It saves the commit range, review time and a SHA-256 digest of the sorted file names in one GitHub Actions notice. The digest fits even when the file list would exceed the [runner's message limit](https://github.com/actions/runner/blob/v2.337.0/src/Runner.Worker/ExecutionContext.cs#L146).

If CodeRabbit edits a walkthrough after its check ends, the verifier can use the notice for the original report. If **Archive CodeRabbit evidence** is still running, wait for it to finish and rerun the advisory job.

The verifier matches each saved report to the same PR and CodeRabbit run. It stops reading the archive as soon as coverage is complete. An unavailable job or annotation contributes no evidence. The saved file set must match the changed files exactly. Rewriting history or changing targets still invalidates old evidence.

Collection began when this workflow reached [the default branch](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#issue_comment) in [#26](https://github.com/flwrenn/spore/pull/26). It cannot recover reports overwritten before then. The verifier looks for up to 25 matching runs in the latest 1,000 successful comment workflows on `main`. If evidence is missing or expired, request a full review and rerun the check. For a paused review, use `@coderabbitai resume` first.

The read-only job ends **BLOCKED** within a minute once CodeRabbit's check for the head completes, whether skipped or failed. When a failed check does not link to the PR, or CodeRabbit posts no check, the job waits its full 30 minutes and reports "Missing, stale or pending". Rerun the job after the requested review finishes. Before requiring the check on `main`, ensure that a PR cannot weaken the workflow or policy that checks it.

## Confirm archive recovery after rollout

1. Use a ready PR whose first clean review appears only in the walkthrough. Wait for **Archive CodeRabbit evidence** to finish, then require a local `--archive-only` **PASS** for that PR and revision before pushing a second change.
2. Push a second change, comment `@coderabbitai review` and wait for that review to replace the first report in the walkthrough. Keep the PR, head SHA, target branch, target SHA and trusted checkout fixed for the following checks.
3. Add `--live-only` to the [local `report.py` command](#verify-locally). Continue only if it returns **BLOCKED** with `Live review evidence is incomplete`. A live **PASS** means the archive was unnecessary.
4. Repeat without `--live-only` and require **PASS**. Repeat with `--live-only` to confirm the same incomplete result. If the reports or either branch changed during the test, start over.
5. Rerun **CodeRabbit coverage (pilot)** on that revision. Require **PASS** in the job summary with the same head and target SHAs as the local verifier.
