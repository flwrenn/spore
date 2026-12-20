# Resolve review problems

Start with the [review routine](README.md#review-routine). For the evidence rules, see [how verification works](verification.md).

## Recover missing coverage

Read the job log while the check is running. The advisory job waits up to 30 minutes for the requested review. An automatic skip can arrive before that review starts. It does not end the wait. A review in progress uses the same deadline. Local verification returns immediately.

If the job reaches its deadline, check the PR before requesting another review. The 15-minute fallback period starts at the unanswered request for this head. A running review has already answered that request. Rerun the advisory job if the review finishes after the deadline.

A failed check that does not identify this PR cannot end the wait. The job can run for the full 30 minutes. If CodeRabbit confirms a refusal on the PR, [document the fallback](#document-a-fallback) immediately.

If a GitHub lookup failed, retry [local verification](README.md#verify-locally) before requesting another review.

| What you see | Next step |
| --- | --- |
| No request for this head | Use the [command for this change](README.md#review-routine). |
| Review in progress | Wait for the result. If the advisory job has already ended, rerun it after the review finishes. |
| Review paused | Comment `@coderabbitai resume` first. |
| Missing, stale or incomplete evidence | Check the archive as described below. |
| Review or comparison size limit | Split the PR into smaller changes. |

CodeRabbit skips `*.sum` files by default. [`.coderabbit.yaml`](../../.coderabbit.yaml) includes them so a future `go.sum` gets reviewed. If CodeRabbit omits any other changed file, check its [default filters](https://docs.coderabbit.ai/pr-reviews/which-files#review-files-that-are-skipped-by-default). Get the owner's approval to override the exact pattern and request a full review. Coverage stays blocked until the file is reviewed.

CodeRabbit can replace a walkthrough when it reviews another commit. If **Archive CodeRabbit evidence** is running, wait for it to finish. Rerun the advisory job and the [trusted local verifier](README.md#verify-locally). Older workflow runs check only live reports.

If the verifier confirms coverage from archived reports, record the result. If evidence is still incomplete or expired and no fallback covers this head, comment `@coderabbitai full review` on its own line. Verify again after the review finishes.

## Document a fallback

CodeRabbit's open-source plan allows one review per rolling hour in each repository for pull requests opened by the same account. Agents open pull requests as the owner, so they share that hour. CodeRabbit does not queue a refused request. It edits its summary comment on the PR to say when the next review frees up, and `@coderabbitai reviews remaining?` answers with the same wait.

Post one of the following on the PR before starting the [fallback review](README.md#when-coderabbit-cannot-keep-up).

- If no review is available, quote the wait from CodeRabbit's summary or its reply to `@coderabbitai reviews remaining?`.
- If the review failed, link the failed review check.
- If the request for this head got no response within 15 minutes, link that request.

A skipped automatic review alone does not establish a fallback reason. Each request supports only one fallback.

After the review, start the result comment with these fields. Replace the placeholders and keep the three fields together. Leave a blank line before describing the findings and their resolution.

```text
Fallback review

- Head: `FULL_HEAD_SHA`
- Target: `TARGET_BRANCH`
- Merge base: `FULL_MERGE_BASE_SHA`
```

The advisory notice helps you locate a matching comment. [Confirm the fallback](README.md#before-merging) yourself, including the reason and the review result. A fallback never produces a CodeRabbit **PASS**.

## Confirm archive recovery after rollout

Use `--archive-only` to ignore live reviews and walkthroughs. A live review can include extra files, but the archived file set must match the diff exactly. A live **PASS** can therefore fail this test.

1. Use a ready PR whose first clean review appears only in the walkthrough. Wait for **Archive CodeRabbit evidence** to finish, then require a local `--archive-only` **PASS** for that PR and revision before pushing a second change.
2. Push a second change, comment `@coderabbitai review` and wait for that review to replace the first report in the walkthrough. Keep the PR, head SHA, target branch, target SHA and trusted checkout fixed for the following checks.
3. Add `--live-only` to the [local `report.py` command](README.md#verify-locally). Continue only if it returns **BLOCKED** with `Live review evidence is incomplete`. A live **PASS** means the archive was unnecessary.
4. Repeat without `--live-only` and require **PASS**. Repeat with `--live-only` to confirm the same incomplete result. If the reports or either branch changed during the test, start over.
5. Rerun **CodeRabbit coverage (pilot)** on that revision. Require **PASS** in the job summary with the same head and target SHAs as the local verifier.
