"""Report CodeRabbit coverage of one PR. Never write to the forge."""

import argparse
import subprocess
import sys
import time
from dataclasses import replace
from enum import Enum
from functools import cache, partial
from itertools import chain

from archive import archived
from coverage_policy import coverage
from evidence import parse_fallback, parse_review
from github_data import REPO, GitHub, UnverifiableRange


def latest_run(api, sha, reset):
    runs = [r for r in api.runs(sha) if r["started_at"] and r["started_at"] > reset]
    return max(runs, key=lambda r: (r["started_at"], r["id"]), default=None)


def completed(run):
    return (run and run["status"] == "completed" and run["conclusion"] == "success"
            and run["output"]["title"] == "Finished"
            and (run["output"]["summary"] or "").startswith("Result: Success - Review completed\n"))


class Check(Enum):
    MISSING = ("No current CodeRabbit check for this PR head. Request `@coderabbitai review` if needed. "
               "If a request for this head went unanswered for 15 minutes, link it for a fallback review.")
    STALE = ("No requested review is visible for this head. If the latest rewrite or retarget still "
             "needs review, request `@coderabbitai full review`. For an ordinary follow-up after that "
             "review, request `@coderabbitai review`.")
    WAITING = ("CodeRabbit skipped automatic review. Request `@coderabbitai review` if needed. "
               "If you already asked, check the bot's reply and the 15-minute rule in the review guide.")
    PENDING = "CodeRabbit review in progress. Rerun verification when it finishes."
    UNAVAILABLE = ("CodeRabbit is rate limited. Quote its stated wait from the summary or "
                   "`@coderabbitai reviews remaining?` and follow the fallback review routine.")
    FAILED = "CodeRabbit review failed. Link the failed check and follow the fallback review routine."
    INCOMPLETE = "CodeRabbit reported incomplete coverage. Check its review for details before retrying."
    SKIPPED = ("CodeRabbit did not complete this review. Check for paused reviews, path filters "
               "or size limits before requesting a full review.")
    FINISHED = "Finished"


def check_state(run, reset):
    if not run:
        return Check.STALE if reset else Check.MISSING
    if run["status"] != "completed":
        return Check.PENDING
    if completed(run):
        return Check.FINISHED

    title = run["output"]["title"]
    summary = (run["output"]["summary"] or "").partition("\n")[0]
    if summary == "Result: Success - Review completed with incomplete coverage":
        return Check.INCOMPLETE
    skip = summary.removeprefix("Result: Skipped - ")
    if {"Review rate limited", "Review limit reached"} & {title, skip}:
        return Check.UNAVAILABLE
    if (run["conclusion"] in ("failure", "timed_out") or title == "Review failed"
            or summary.startswith("Result: Error - ")):
        return Check.FAILED
    automatic = {
        "Review skipped: automatic reviews are disabled",
        "Review skipped: manual review required for this OSS repository",
        "Review skipped",
        "Auto reviews disabled",
    }
    if run["conclusion"] == "skipped" and title in automatic and skip == title:
        return Check.STALE if reset else Check.WAITING
    return Check.SKIPPED


def assess(api, revision, run, reset, live_reports, *, live_only, archive_only):
    try:
        merge_base, commits = api.history(revision)
    except UnverifiableRange:
        return False, "The PR comparison may be incomplete. Split the changes into smaller pull requests."
    on_branch = set(commits)
    lookup_failed = False

    @cache
    def lookup(fetch, *args):
        nonlocal lookup_failed
        try:
            return fetch(*args)
        except UnverifiableRange:
            return None
        except (OSError, subprocess.SubprocessError):
            lookup_failed = True
            return None

    def verified_files(start, end):
        return lookup(api.files, start, end) or set()

    full_candidates, remaining = [], []
    for record in live_reports:
        review = parse_review(record)
        if review and review.end == revision.head and review.start not in on_branch:
            full_candidates.append(review)
        elif review:
            remaining.append(review)

    reviews = []
    records = () if live_only else archived(api, partial(lookup, api.get))
    for source in chain((full_candidates, remaining), ((record,) for record in records)):
        if not source:
            continue
        for review in source:
            if review.at <= reset or review.end not in on_branch:
                continue
            result = run if review.end == revision.head else lookup(latest_run, api, review.end, reset)
            if (not completed(result) or not result["completed_at"]
                    or not result["started_at"] <= review.at <= result["completed_at"]):
                continue
            if review.start != merge_base and review.start not in on_branch:
                if not lookup(api.is_target_range, review.start, review.end, revision.base, merge_base):
                    continue
                review = replace(review, start=merge_base)
            reviews.append(review)
        if coverage(merge_base, commits, reviews, verified_files):
            return True, "Confirmed CodeRabbit coverage through this commit."
    if lookup_failed:
        return False, "A GitHub lookup failed. Retry verification before requesting another review."
    if live_only:
        return False, "Live review evidence is incomplete. Run the trusted local verifier to check the archive."
    if archive_only:
        return False, ("Archived review evidence is incomplete. Before pushing, check that the archive job "
                       "succeeded and the selected files match the diff exactly.")
    if not reviews:
        return False, "No verified CodeRabbit report for this PR and commit."
    return False, "Review coverage is incomplete. Request a full CodeRabbit review on this revision."


def fallback_notice(api, revision, reset, records):
    merge_base = None
    can_write = cache(api.can_write)
    for comment in records:
        claim = parse_fallback(comment, reset)
        if not claim or claim.head != revision.head or claim.target != revision.target:
            continue
        if merge_base is None:
            merge_base = api.compare(revision.base, revision.head)["merge_base_commit"]["sha"]
        if claim.merge_base == merge_base and can_write(claim.login, claim.user_id):
            link = f"https://github.com/{REPO}/pull/{api.number}#issuecomment-{claim.comment_id}"
            return (f"\n\nAdvisory only. The [Fallback review]({link}) matches this head, target and merge base. "
                    "Verify the review manually. This notice does not authorize a merge.")
    return ""


def report(api, expected_head=None, expected_target=None, wait=0, *,
           expected_target_sha=None, live_only=False, archive_only=False):
    revision = api.revision()
    if revision.draft:
        return False, "Draft PR. Check again when ready."
    if ((expected_head is not None and revision.head != expected_head)
            or (expected_target is not None and revision.target != expected_target)
            or (expected_target_sha is not None and revision.base != expected_target_sha)):
        return False, "Revision mismatch. Check the current PR head and target."
    reset = api.reset_at()
    deadline = time.monotonic() + wait
    previous = None
    while True:
        run = latest_run(api, revision.head, reset)
        state = check_state(run, reset)
        remaining = deadline - time.monotonic()
        if state not in (Check.MISSING, Check.STALE, Check.WAITING, Check.PENDING) or remaining <= 0:
            break
        if state != previous:
            print("WAITING for CodeRabbit to finish the review." if state is Check.PENDING
                  else "WAITING for a requested CodeRabbit review to start.")
            previous = state
        time.sleep(min(20, remaining))

    if state is Check.FINISHED:
        records = () if archive_only else list(api.reports())
        ok, reason = assess(api, revision, run, reset, records, live_only=live_only, archive_only=archive_only)
    else:
        records = () if archive_only else api.comments()
        ok, reason = False, state.value
    try:
        notice = "" if ok else fallback_notice(api, revision, reset, records)
    except (OSError, subprocess.SubprocessError, KeyError, ValueError):
        notice = ""
    if api.revision() != revision or api.reset_at() != reset:
        return False, "PR changed during verification. Check the latest revision."
    if ok:
        reason += f" Head {revision.head}, target commit {revision.base}."
    return ok, reason + notice


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("repo", choices=[REPO])
    parser.add_argument("number", type=int)
    parser.add_argument("--head")
    parser.add_argument("--target")
    parser.add_argument("--target-sha", help="expected full commit ID of the target branch")
    sources = parser.add_mutually_exclusive_group()
    sources.add_argument("--live-only", action="store_true", help="verify without reading the Actions archive")
    sources.add_argument("--archive-only", action="store_true", help="verify without reading live reports")
    parser.add_argument("--wait", type=int, default=0, help="seconds to allow for a review in CI")
    args = parser.parse_args()
    api = GitHub(args.repo, args.number)
    try:
        ok, reason = report(api, args.head, args.target, args.wait,
                            expected_target_sha=args.target_sha,
                            live_only=args.live_only, archive_only=args.archive_only)
    except (OSError, subprocess.SubprocessError, KeyError, ValueError):
        ok, reason = False, "Could not verify complete GitHub evidence. Check API access and comparison limits."
    print(f"{args.repo}#{args.number} {'PASS' if ok else 'BLOCKED'}: {reason}")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
