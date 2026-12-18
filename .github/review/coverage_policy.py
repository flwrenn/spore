"""Only verified, contiguous review ranges can connect the PR base to its head."""

from collections import defaultdict


def coverage(merge_base, commits, reviews, files):
    chain = [merge_base, *commits]
    rank = {sha: i for i, sha in enumerate(chain)}
    if not commits or len(rank) != len(chain):
        raise ValueError("invalid review history")

    edges = defaultdict(list)
    for review in reviews:
        if review.start in rank and rank[review.start] < rank.get(review.end, -1):
            edges[review.start].append(review)

    reached = {merge_base}
    for sha in chain:
        if sha not in reached:
            continue
        for review in edges[sha]:
            required = files(sha, review.end)
            if required and review.covers(required):
                reached.add(review.end)
    return commits[-1] in reached
