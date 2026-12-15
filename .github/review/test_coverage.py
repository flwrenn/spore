import unittest

from coverage_policy import coverage
from evidence import Review


LOCK = {"pnpm-lock.yaml"}
CODE = {"app.go"}


def span(start, end, paths=CODE):
    return Review(start, end, frozenset(paths), "2026-01-01T00:00:00Z")


def verdict(reviews, deltas=None, skips=(), excluded=LOCK):
    def files(start, end):
        return (deltas or {}).get((start, end), CODE)

    return coverage("base", ["a", "b", "head"], reviews, files, excluded, skips.__contains__)


class CoverageTest(unittest.TestCase):
    def test_full_or_contiguous_incremental_reviews(self):
        for reports in ([span("base", "head")],
                        [span("b", "head"), span("base", "a"), span("a", "b")]):
            self.assertEqual(verdict(reports), "covered")

    def test_no_union_across_revisions_or_partial_selections(self):
        for reports in ([span("base", "a"), span("b", "head")],
                        [span("base", "old"), span("old", "head")],
                        [span("a", "head"), span("a", "base")]):
            self.assertEqual(verdict(reports), "incomplete")
        rename = {("base", "head"): {"old.go", "app.go"}}
        reports = [span("base", "head"), span("base", "head", {"old.go"})]
        self.assertEqual(verdict(reports, rename), "incomplete")

    def test_exclusion_requires_a_specific_skip_and_no_uncovered_code(self):
        lock_tail = {("b", "head"): LOCK}
        self.assertEqual(verdict([], lock_tail, ["head"]), "incomplete")
        self.assertEqual(verdict([span("base", "b")], lock_tail), "incomplete")
        self.assertEqual(verdict([span("base", "b")], lock_tail, ["head"]), "excluded")
        for paths in ({"nested/pnpm-lock.yaml"}, LOCK | CODE, set()):
            self.assertEqual(verdict([], {("base", "head"): paths}, ["head"]), "incomplete")

    def test_only_rally_excludes_the_root_lockfile(self):
        lock_only = {("base", "head"): LOCK}
        self.assertEqual(verdict([], lock_only, ["head"]), "excluded")
        self.assertEqual(verdict([], lock_only, ["head"], set()), "incomplete")

    def test_mixed_review_must_include_the_lockfile(self):
        mixed = {("base", "head"): CODE | LOCK}
        self.assertEqual(verdict([span("base", "head")], mixed), "incomplete")
        self.assertEqual(verdict([span("base", "head", CODE | LOCK)], mixed), "covered")

    def test_lockfile_between_two_reviewed_ranges(self):
        reports = [span("base", "a"), span("b", "head")]
        lock = {("a", "b"): LOCK}
        self.assertEqual(verdict(reports, lock), "incomplete")
        self.assertEqual(verdict(reports, lock, ["b"]), "covered")
