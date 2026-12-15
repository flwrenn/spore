"""Only verified, contiguous review ranges can connect the PR base to its head."""

from collections import defaultdict


EXCLUSIONS = {"flwrenn/rally": {"pnpm-lock.yaml"}, "flwrenn/spore": set()}


def coverage(merge_base, commits, reviews, files, excluded, verified_skip):
    chain = [merge_base, *commits]
    rank = {sha: i for i, sha in enumerate(chain)}
    if not commits or len(rank) != len(chain) or not excluded <= {"pnpm-lock.yaml"}:
        raise ValueError("invalid review history or exclusions")

    edges = defaultdict(list)
    for review in reviews:
        if review.start in rank and rank[review.start] < rank.get(review.end, -1):
            edges[review.start].append(review)

    reached = {merge_base}
    head = commits[-1]
    anchor = merge_base
    for sha in chain:
        if sha not in reached:
            if not excluded or (sha not in edges and sha != head):
                continue
            delta = files(anchor, sha)
            if not delta or not delta <= excluded or not verified_skip(sha):
                continue
            if sha == head:
                return "excluded"
        anchor = sha
        for review in edges[sha]:
            required = files(sha, review.end) - excluded
            if required and review.covers(required):
                reached.add(review.end)
    return "covered" if head in reached else "incomplete"
