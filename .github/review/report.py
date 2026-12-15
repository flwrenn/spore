"""Report CodeRabbit coverage of one PR. Never write to the forge."""

import argparse
import subprocess
import sys
import time
from dataclasses import replace
from functools import cache, partial
from itertools import chain

from archive import archived
from coverage_policy import EXCLUSIONS, coverage
from evidence import LockSkip, Review, parse_evidence
from github_data import GitHub, UnverifiableRange


def latest_run(api, sha, reset):
    runs = [r for r in api.runs(sha) if r["started_at"] and r["started_at"] > reset]
    return max(runs, key=lambda r: (r["started_at"], r["id"]), default=None)


def completed(run):
    return (run and run["status"] == "completed" and run["conclusion"] == "success"
            and run["output"]["title"] == "Finished"
            and (run["output"]["summary"] or "").startswith("Result: Success - Review completed\n"))


def path_skip(run):
    if not run or run["status"] != "completed" or run["conclusion"] != "skipped":
        return False
    title = run["output"]["title"]
    summary = run["output"]["summary"] or ""
    return (title == "Path filters excluded 1 file from this review"
            and summary.partition("\n")[0] == f"Result: Skipped - {title}")


def assess(api, revision, run, reset, *, live_only, archive_only):
    if not completed(run) and not path_skip(run):
        summary = (run["output"]["summary"] or "").partition("\n")[0]
        if summary == "Result: Success - Review completed with incomplete coverage":
            return False, "CodeRabbit reported incomplete coverage. Check its review for details before retrying."
        return False, "CodeRabbit skipped, failed or did not complete this review."

    merge_base, commits = api.history(revision)
    on_branch = set(commits)
    excluded = EXCLUSIONS[api.repo]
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
    live_reports = () if archive_only else api.reports()
    for record in live_reports:
        review = parse_evidence(record, api.repo)
        if isinstance(review, Review) and review.end == revision.head and review.start not in on_branch:
            full_candidates.append(review)
        elif review:
            remaining.append(review)

    reviews = []
    exclusions = set()
    records = () if live_only else archived(api, partial(lookup, api.get))
    for source in chain((full_candidates, remaining), ((record,) for record in records)):
        if not source:
            continue
        for review in source:
            if review.at <= reset or review.end not in on_branch:
                continue
            result = run if review.end == revision.head else lookup(latest_run, api, review.end, reset)
            if (not result or not result["completed_at"]
                    or not result["started_at"] <= review.at <= result["completed_at"]):
                continue
            if isinstance(review, LockSkip):
                if excluded and path_skip(result):
                    exclusions.add(review.end)
                continue
            if not completed(result):
                continue
            if review.start != merge_base and review.start not in on_branch:
                if not lookup(api.is_target_range, review.start, review.end, revision.base, merge_base):
                    continue
                review = replace(review, start=merge_base)
            reviews.append(review)
        verdict = coverage(merge_base, commits, reviews, verified_files, excluded, exclusions.__contains__)
        if verdict == "covered" and completed(run):
            return True, "Confirmed CodeRabbit coverage through this commit."
        if verdict == "excluded" and path_skip(run):
            return True, "Confirmed only the excluded root lockfile changed since the last review or PR base."
    if lookup_failed:
        return False, "A GitHub lookup failed. Retry verification before requesting another review."
    if live_only:
        return False, "Live review evidence is incomplete. Run the trusted local verifier to check the archive."
    if archive_only:
        return False, ("Archived review evidence is incomplete. Before pushing, check that the archive job "
                       "succeeded and the selected files match the diff exactly.")
    if not reviews and not path_skip(run):
        return False, "No verified CodeRabbit report for this PR and commit."
    return False, "Review coverage is incomplete. Request a full CodeRabbit review on this revision."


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
    while True:
        run = latest_run(api, revision.head, reset)
        if run and run["status"] == "completed":
            break
        remaining = deadline - time.monotonic()
        if remaining <= 0:
            return False, "Missing, stale or pending CodeRabbit review on this PR head."
        time.sleep(min(20, remaining))

    ok, reason = assess(api, revision, run, reset, live_only=live_only, archive_only=archive_only)
    if api.revision() != revision or api.reset_at() != reset:
        return False, "PR changed during verification. Check the latest revision."
    if ok:
        reason += f" Head {revision.head}, target commit {revision.base}."
    return ok, reason


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("repo", choices=EXCLUSIONS)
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
