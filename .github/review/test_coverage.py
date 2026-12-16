import unittest

from coverage_policy import coverage
from evidence import Review


LOCK = {"go.sum"}
CODE = {"app.go"}


def span(start, end, paths=CODE):
    return Review(start, end, frozenset(paths), "2026-01-01T00:00:00Z")


def covered(reviews, deltas=None):
    def files(start, end):
        return (deltas or {}).get((start, end), CODE)

    return coverage("base", ["a", "b", "head"], reviews, files)


class CoverageTest(unittest.TestCase):
    def test_full_or_contiguous_incremental_reviews(self):
        for reports in ([span("base", "head")],
                        [span("b", "head"), span("base", "a"), span("a", "b")]):
            self.assertTrue(covered(reports))

    def test_no_union_across_revisions_or_partial_selections(self):
        for reports in ([span("base", "a"), span("b", "head")],
                        [span("base", "old"), span("old", "head")],
                        [span("a", "head"), span("a", "base")]):
            self.assertFalse(covered(reports))
        rename = {("base", "head"): {"old.go", "app.go"}}
        reports = [span("base", "head"), span("base", "head", {"old.go"})]
        self.assertFalse(covered(reports, rename))

    def test_mixed_review_must_include_the_lockfile(self):
        mixed = {("base", "head"): CODE | LOCK}
        self.assertFalse(covered([span("base", "head")], mixed))
        self.assertTrue(covered([span("base", "head", CODE | LOCK)], mixed))
