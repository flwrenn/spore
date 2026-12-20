# How review verification works

Use the [review routine](README.md#review-routine) to request a review or [recover missing coverage](operations.md#recover-missing-coverage) if verification fails.

## What counts as coverage

A green checks summary can include a [skipped review](https://docs.coderabbit.ai/pr-reviews/status-check). The [verifier](report.py) matches the CodeRabbit app's completed run to a review or walkthrough for this PR. A verified report with no findings counts. Check the review conversations separately to see whether anyone resolved the findings.

The verifier compares each selected file list against GitHub's diff for that exact commit range, starting at the merge base. The verifier ignores reports it cannot parse, ranges with skipped files and ranges whose file lists may be incomplete. A full review can still cover the PR when an older range is unusable. If the PR diff itself reaches GitHub's file limit, verification stops. The verifier can accept a range starting on the target branch when the comparison reaches the same merge base.

[Coverage](coverage_policy.py) requires a chain of verified ranges from the merge base to the head. Every changed file must appear in its range, including both paths of a rename. A live review can list extra files. A force push or retarget invalidates earlier evidence, even if the commits or target later return to their original values.

## Archived evidence

CodeRabbit can replace a clean review when it edits its walkthrough. The [evidence workflow](../workflows/review-evidence.yml) runs from `main` and never runs code from the PR. It saves the commit range, review time and a SHA-256 digest of the sorted file names in one GitHub Actions notice. The digest fits even when the file list would exceed the [runner's message limit](https://github.com/actions/runner/blob/v2.337.0/src/Runner.Worker/ExecutionContext.cs#L146).

The verifier matches each saved report to the same PR and CodeRabbit run. It stops reading the archive as soon as coverage is complete. An unavailable job or annotation contributes no evidence. The saved file set must match the changed files exactly. Rewriting history or changing targets still invalidates old evidence.

Collection began when this workflow reached [the default branch](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#issue_comment) in [#26](https://github.com/flwrenn/spore/pull/26). It cannot recover reports overwritten before then. The verifier looks for up to 25 matching runs in the latest 1,000 successful comment workflows on `main`.

## Fallback notices

The verifier can show a [fallback comment](operations.md#document-a-fallback) separately from its CodeRabbit verdict. It checks the comment's creation time against the last retarget or force push and matches the full head, target branch and merge base. For a writer other than the repository owner, it checks [repository permissions](https://docs.github.com/en/rest/collaborators/collaborators#get-repository-permissions-for-a-user).

The comment supplies no CodeRabbit evidence. The verifier cannot judge the reason for the fallback or the work the reviewers did. [Check both before merging](README.md#before-merging).

## Workflow permissions

The [coverage job](../workflows/review-coverage.yml) reads repository contents, [pull requests](https://docs.github.com/en/rest/pulls/reviews#list-reviews-for-a-pull-request) and [checks](https://docs.github.com/en/rest/checks/runs#list-check-runs-for-a-git-reference). It uses `actions: read` to find [archive runs](https://docs.github.com/en/rest/actions/workflow-runs#list-workflow-runs-for-a-repository) and their [jobs](https://docs.github.com/en/rest/actions/workflow-jobs#list-jobs-for-a-workflow-run). These permissions apply across the repository. Pull request access also permits reading [comments](https://docs.github.com/en/rest/issues/comments#list-issue-comments) and [timeline events](https://docs.github.com/en/rest/issues/timeline#list-timeline-events-for-an-issue).

The verifier runs from `main`. The PR can still change the workflow and use its read permissions. Review the workflow, checkout ref and permissions before relying on its result. PR tests run separately with only repository contents read access. Before requiring the check on `main`, ensure that a PR cannot weaken the workflow or policy that checks it.
