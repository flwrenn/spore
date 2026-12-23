# Review and merge a pull request

This folder is the same in [Rally](https://github.com/flwrenn/rally/tree/main/.github/review) and [Spore](https://github.com/flwrenn/spore/tree/main/.github/review). Change it in Rally first, then open the matching pull request in Spore on the same day. A new project copies it from Rally.

## Review routine

Two reviews look at each of the owner's pull requests. A panel of AI reviewers from several model providers reads it early. CodeRabbit reads the version you want to merge, because it gives each person one review an hour in a repository.

1. Keep drafts quiet. Run the project's checks, then mark the pull request ready.
2. Each of the owner's pull requests gets [a panel](#run-the-panel) once, when it is ready, even if it changes only text. The agent that marks it ready runs the panel in the same session. If the owner marks it ready by hand, the agent that is asked to merge it runs the panel first.
3. Fix or answer each finding and resolve the conversations. Don't request a review for each push.
4. When you want to merge, request CodeRabbit once for the current head. Post a new comment with exactly this text from the author's or the owner's account. The script ignores an edited one. Use `@coderabbitai full review` instead after a rebase, another history rewrite or a change of target branch.

   ```text
   @coderabbitai review

   - Head: `FULL_HEAD_SHA`
   ```

5. [Check the answer](#check-the-answer) and follow it.

Merge a stack from the bottom. Request CodeRabbit for a layer only after it targets `main`.

### If you are not the owner

Your pull request into `main` needs an approval from CodeRabbit or the owner. Follow steps 1 and 3 to 5. When the script answers `NEEDS_PANEL`, ask the owner to run one. When it answers `OWNER_DECIDES`, ask the owner to approve or to explain what to change. The owner can also approve without a panel. You can run a panel for yourself, but it doesn't count.

The hourly limit is counted for the person who opened the pull request, so you don't share the owner's. If CodeRabbit has no review available, you can also wait and request it again.

## Check the answer

Run the script from the project's `main` on GitHub, so that neither a pull request nor your clone can change the script that checks it. It only reads GitHub data. It needs Python 3.11 or newer and a signed-in GitHub CLI.

```sh
(set -o pipefail; gh api -H 'Accept: application/vnd.github.raw' 'repos/OWNER/REPO/contents/.github/review/approval.py?ref=refs/heads/main' | python3 -I -B - OWNER/REPO PR_NUMBER --head FULL_HEAD_SHA)
```

The script exits 0 only when the head has the review it needs. If it prints no answer, don't merge.

| Answer | Next step |
|---|---|
| `APPROVED` | CodeRabbit approved this head, or the owner approved a contributor's. [Merge](#merge). |
| `PANEL_COUNTS` | CodeRabbit couldn't review this head, or it left files out of a commit in this pull request, and the panel covers the head. Post the printed line as a comment, then [merge](#merge) without another question. |
| `NEEDS_PANEL` | The same, but no panel covers this head. [Run the panel](#run-the-panel) on it and check again. |
| `OWNER_DECIDES` | Stop. Post the printed line as a comment from the owner's account, show it to the owner and wait for a decision, which covers only this head. CodeRabbit deletes its reason at the next push, so the script reads your comment. It asks the owner again for a new head that CodeRabbit can't review. |
| `FINDINGS` | Fix or answer each finding, resolve the conversations and batch the fixes into one push. Then repeat step 4. Without a push, check again. If nothing is open, wait a few minutes and check once more, because CodeRabbit can approve shortly after its check ends. Then stop and ask the owner. |
| `WAITING` | Check again in a few minutes. |
| `NOT_ASKED` | Do step 4. |
| `BLOCKED` | Fix what the message names and check again. |

CodeRabbit has three minutes to start a review after the request. All of 64 past reviews started within that time. If none has started, CodeRabbit counts as unavailable, whatever the reason. So does a review that still runs after 30 minutes. If CodeRabbit has already reviewed the head, it isn't unavailable, and a panel can't replace its approval.

If the pull request gets another target branch after CodeRabbit started to review the head, or somebody force-pushes the target, push a new head before you request it again, for example by a rebase onto the target. The script can't tell which target an approval is for. Ordinary new commits on the target don't need a push.

The script can't notice a file that CodeRabbit missed without saying so, or a warning that CodeRabbit deleted or posts after the check.

## Merge

1. Merge only when the author asks for it. The required `check` must pass and every conversation must be resolved. The pull request doesn't have to be up to date with `main`.
2. Pin the head that you checked. Pass it as `expectedHeadSha` in T3 or `--match-head-commit` in GitHub CLI. Keep auto-merge off. GitHub can't pin the target branch, so look at it again right before you merge. If the pull request has another target now, push a new head. After any new head, go back to step 4 of the [routine](#review-routine).
3. Merge by rebase. Each commit lands on `main` as it is, so each one needs a message in the project's format.
4. `check` runs again on `main`. Before the next merge, look at every run there since the last one that passed. If one failed, fix or revert first. A run that hasn't finished doesn't hold up the next merge. The commit check accepts Git's own title for a revert.

> [!WARNING]
> The owner's merge skips the approval rule without a prompt, even when CodeRabbit objected. GitHub shows both cases as a missing approval. Always check the answer first.

The owner can say "merge without review" for their own pull request. The required tests must still pass. Comment `Merged without review at the owner's request.` on the pull request, then merge.

## Run the panel

1. Have reviewers from at least two model providers try to break the whole diff, from the merge base to the head. Count only findings that a run proves. The owner's agents use the `interrogate` skill and ask each reviewer for a score out of 10.
2. If a provider is unavailable, continue with the others and name the missing one. With fewer than two providers left, don't post a panel review. Ask the owner.
3. Post the result as a new comment from the owner's account. Start the comment with these lines, then leave a blank line.

   ```text
   Panel review

   - Head: `FULL_HEAD_SHA`
   - Target: `TARGET_BRANCH`
   ```

   The script reads the first line and the two fields exactly as written. Put a note about the agent below them.

4. Name the reviewers. Give each proven finding its fix or answer. List a finding that no run proved as dropped. It doesn't weaken the review.

A panel covers one head. After a push, run another only when the script answers `NEEDS_PANEL`.
