# Review a pull request

Keep drafts quiet. Run the [project checks](../../CONTRIBUTING.md#submit-a-pull-request) and batch fixes before marking a PR ready. Every head needs independent review of every changed file, including each layer of a stack.

## Review routine

[CodeRabbit](../../.coderabbit.yaml) reviews against the target branch on request. For a stacked PR, the target can be its parent branch.

1. Mark the PR ready. Post the appropriate command on its own line.

   | What happened | Command |
   | --- | --- |
   | First review or ordinary follow-up push | `@coderabbitai review` |
   | Rebase, other history rewrite, or change of target | `@coderabbitai full review` |

2. Fix or answer each finding. Resolve the conversations, batch fixes into one push and request another review. CodeRabbit starts at the last commit it reviewed itself, even after a fallback.
3. If CodeRabbit has no review available, its review fails, or a request for this head gets no response within 15 minutes, use a [fallback review](#when-coderabbit-cannot-keep-up).
4. [Check the final revision](#before-merging) before merging.

## When CodeRabbit cannot keep up

If you lack write access, comment `/fallback-review` on its own line. The owner starts the review.

1. [Document the reason](operations.md#document-a-fallback) on the PR. Each request supports only one fallback.
2. Have reviewers from several model providers try to break the whole diff between the merge base and the head. Count only findings they reproduce by running a check. The owner's agents use the `interrogate` skill.
3. The owner or a writer posts the result in a comment starting with `Fallback review`. Use the [example fields](operations.md#document-a-fallback) for the full head SHA, target branch and full merge base SHA. Give each verified finding its fix or answer and resolve the conversations.
4. After a push, request [another review](#review-routine). If CodeRabbit still cannot review it, repeat the fallback on the whole diff with fresh evidence.

## Before merging

Check CI and resolve all review conversations. **CodeRabbit coverage (pilot)** is advisory. A PR can change its own workflow. [How verification works](verification.md) explains what the check proves.

For each layer, require one of these two forms of evidence while [updates are paused](#direct-merges-only).

- A fresh local **PASS** for the current head and target. A verified review with no findings counts. For **BLOCKED**, [check the reason](operations.md#recover-missing-coverage).
- A [fallback review](#when-coderabbit-cannot-keep-up) for this head. Confirm who posted it, their write access, the reason and the result. Match the head, target branch and merge base. Check the timeline for any retarget or force push since the comment. Either invalidates the review even if someone restored the original values. A valid fallback can still leave the CodeRabbit check **BLOCKED**.

## Verify locally

Use a separate, clean checkout of trusted `main`, Python 3.11 or newer and GitHub CLI signed in to GitHub.com. Never run untrusted PR code with your GitHub credentials.

Read the target tip from the [branch reference](https://docs.github.com/en/rest/git/refs#get-a-reference). The PR's recorded base can lag behind it. Supply the PR number, target branch and both full commit SHAs.

```sh
python3 -B -m unittest discover -s .github/review
python3 -B .github/review/report.py flwrenn/spore PR_NUMBER \
  --head FULL_HEAD_SHA --target=TARGET_BRANCH --target-sha FULL_TARGET_SHA
```

Use the command as shown for merge decisions. Reserve `--live-only` and `--archive-only` for [recovery tests](operations.md#confirm-archive-recovery-after-rollout).

## Direct merges only

1. Confirm the owner authorized the merge, the target allows immediate merges and the PR has no pending merge. Stop if uncertain. On a branch with a queue, [GitHub CLI](https://cli.github.com/manual/gh_pr_merge) can enqueue a PR or enable auto-merge even without `--auto`.
2. Coordinate with everyone who can update either branch or retarget the PR, including automation. Pause all updates, including force pushes, until GitHub confirms the result. Stop if you cannot maintain the pause.
3. [Verify the review](#before-merging) during the pause. Recheck the target name and both tips immediately before merging. If either tip changed or the PR was retargeted, stop and verify again, even if the values match again.
4. Use a merge commit and keep auto-merge off. The [merge API](https://docs.github.com/en/rest/pulls/pulls#merge-a-pull-request) pins only the head. Supply the verified head as `expectedHeadSha` in T3 or `--match-head-commit` in GitHub CLI. If the result is uncertain, check the PR state before releasing the pause or retrying.
