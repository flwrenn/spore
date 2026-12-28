# Review and merge a pull request

This folder is the same in [Rally](https://github.com/flwrenn/rally/tree/main/.github/review) and [Spore](https://github.com/flwrenn/spore/tree/main/.github/review). Change it in Rally first, then open the matching pull request in Spore on the same day. A new project copies it from Rally.

## Review routine

The owner's pull requests need a review by a panel of AI reviewers from several model providers, or CodeRabbit's approval. Everyone else's need an approval from CodeRabbit or the owner. CodeRabbit gives each person one review an hour in a repository, so the owner's never wait for it to have one available.

1. Keep drafts quiet. Run the project's checks, then mark the pull request ready.
2. Get the review.
   - **The owner's pull request.** The agent that marks it ready [runs the panel](#run-the-panel) and [requests CodeRabbit](#request-coderabbit) in the same session, even if it changes only text. If the owner marks it ready by hand, the agent that is asked to merge it does both first.
   - **Anyone else's.** [Request CodeRabbit](#request-coderabbit) when you want to merge.
3. Fix or answer each finding and resolve the conversations. Batch the fixes into one push, then get the new head reviewed: [check the fixes](#check-the-fixes) on the owner's pull request, or request CodeRabbit again on anyone else's.
4. [Check the answer](#check-the-answer) and follow it.

Merge a stack from the bottom. The script counts only a review for the current target, so get a layer's review, or [check the fixes](#check-the-fixes) again, after it targets `main`.

### Request CodeRabbit

Post a new comment with exactly this text from the author's or the owner's account. The script ignores an edited one. Use `@coderabbitai full review` instead after a rebase, another history rewrite or a change of target branch.

```text
@coderabbitai review

- Head: `FULL_HEAD_SHA`
```

Request it once for a head, not for each push. On the owner's pull request, once is enough for all heads. If it has no review available, go on without it. If its review has started, the script waits for it for up to 30 minutes. Handle what it finds like a finding of the panel, and link its review in the panel review. If it last rated the merge risk above low, the owner decides, even after its findings are fixed. The summary comment shows that rating as **Merge Risk**. It stands until CodeRabbit rates the pull request low or minimal, or approves the head.

### If you are not the owner

Your pull request into `main` needs an approval from CodeRabbit or the owner. When the script answers `NEEDS_PANEL`, ask the owner to run one. When it answers `OWNER_DECIDES`, ask the owner to approve or to explain what to change. The owner can also approve without a panel. You can run a panel for yourself, but it doesn't count.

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
| `PANEL_COUNTS` | This is the owner's pull request and the panel covers the head. Post the printed line as a comment, then [merge](#merge). |
| `NEEDS_PANEL` | No panel covers this head, and it needs one. [Run the panel](#run-the-panel), or [check the fixes](#check-the-fixes) if it covered an earlier head. Then check again. |
| `OWNER_DECIDES` | Stop. Post the printed line as a comment from the owner's account, show it to the owner and wait for a decision, which covers only this head. CodeRabbit deletes its reason at the next push. |
| `FINDINGS` | Do step 3. Without a push, check again. On the owner's pull request, first post the panel review again with a link to the CodeRabbit review that it answers. If nothing is open, wait a few minutes and check once more, because CodeRabbit can approve shortly after its check ends. Then stop and ask the owner. |
| `WAITING` | Check again in a few minutes. |
| `NOT_ASKED` | [Request CodeRabbit](#request-coderabbit). |
| `BLOCKED` | Fix what the message names and check again. |

On a contributor's pull request, CodeRabbit has three minutes to start a review after the request. All of 64 past reviews started within that time. If none has started, CodeRabbit counts as unavailable, whatever the reason. So does a review that still runs after 30 minutes. If CodeRabbit has already reviewed a contributor's head, it isn't unavailable, and only its approval or the owner's counts.

If the pull request gets another target branch after CodeRabbit started to review the head, or somebody force-pushes the target, push a new head before you request it again, for example by a rebase onto the target. The script can't tell which target an approval is for. Ordinary new commits on the target don't need a push.

The script can't notice a file that CodeRabbit missed without saying so, or a warning that CodeRabbit deleted or posts after the check.

## Merge

1. Merge only when the author asks for it. For the owner's own pull requests, the owner's standing instruction counts. The required `check` must pass and every conversation must be resolved. The pull request doesn't have to be up to date with `main`.
2. Pin the head that you checked. Pass it as `expectedHeadSha` in T3 or `--match-head-commit` in GitHub CLI. Keep auto-merge off. GitHub can't pin the target branch, so look at it again right before you merge. If the pull request has another target now, push a new head. After any new head, go back to step 3 of the [routine](#review-routine).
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

4. Name the reviewers. Give each proven finding its fix or answer. List a finding that no run proved as dropped. It doesn't weaken the review. Link each CodeRabbit review that the panel answers. The script looks for the link to every review of this head and to a request for changes on an older one.
5. The panel is done when no proven blocker is open. A blocker breaks the behavior, loses or exposes data, or makes a document mislead its reader. Fix smaller findings or list them as open. Scores inform the owner and block nothing.

### Check the fixes

A panel covers one head, so a push needs a new comment. It doesn't need a new panel.

1. Have a reviewer that wrote none of the change read what was pushed since the head that the panel covered, and try to break it. If the push goes beyond fixing findings, run the whole panel again.
2. A rebase that changed only the commit IDs needs no reviewer. To prove that, `git range-diff` must show `=` for every commit. It ignores what binary files contain, so this holds only when `git log --numstat TARGET..HEAD` shows no file with `-` for its line counts.
3. Post the panel review again for the new head. Name the earlier head, the reviewer and what it found, or paste the output that proves the rebase.
