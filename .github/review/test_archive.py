import subprocess
import unittest
from unittest.mock import Mock

from archive import capture
from github_data import GitHub
from report import report
from test_evidence import BOT, CLEAN, END, START
from test_report import FILTER_SKIP, REVISION, RUN


MIDDLE = "c" * 40
FIRST = dict(CLEAN, body=CLEAN["body"].replace(END, MIDDLE))
LATEST = dict(CLEAN, body=CLEAN["body"].replace(START, MIDDLE))
REPO = {"full_name": "flwrenn/rally"}
EVENT = {
    "action": "edited", "sender": BOT, "repository": REPO, "comment": FIRST,
    "issue": {"number": 1, "pull_request": {"url": "https://api.github.com/repos/flwrenn/rally/pulls/1"}},
}
WORKFLOW = {
    "id": 40, "event": "issue_comment", "head_branch": "main", "head_sha": START,
    "status": "completed", "conclusion": "success", "actor": BOT, "repository": REPO,
    "head_repository": REPO, "path": ".github/workflows/review-evidence.yml",
    "display_title": "CodeRabbit evidence for PR 1",
}
JOB = {
    "run_id": 40, "head_sha": START, "name": "Archive CodeRabbit evidence",
    "status": "completed", "conclusion": "success",
    "check_run_url": "https://api.github.com/repos/flwrenn/rally/check-runs/51",
}


class ArchiveTest(unittest.TestCase):
    def setUp(self):
        self.api = GitHub("flwrenn/rally", 1)
        self.api.revision = Mock(return_value=REVISION)
        self.api.reset_at = Mock(return_value="")
        self.api.history = Mock(return_value=(START, [MIDDLE, END]))
        self.api.files = Mock(return_value={"a.py", "docs/two words.md"})
        self.api.reports = Mock(return_value=[LATEST])
        self.api.get = self.get
        self.checks = [RUN, dict(RUN, head_sha=MIDDLE)]
        self.workflow, self.job = WORKFLOW, JOB
        self.annotations = [{"annotation_level": "notice", "message": capture(EVENT)}]

    def get(self, path, *, pages=False):
        if path.startswith("commits/"):
            return [{"check_runs": self.checks}]
        if path.startswith("actions/runs?"):
            return {"workflow_runs": [self.workflow]}
        if path.startswith("actions/runs/40/jobs"):
            return {"jobs": [self.job], "total_count": 1}
        if path.startswith("check-runs/51/annotations"):
            return self.annotations
        self.fail(path)

    def test_edited_walkthrough_retains_earlier_clean_review(self):
        self.api.reports.return_value = [FIRST, LATEST]
        self.api.get = Mock(wraps=self.get)
        self.assertTrue(report(self.api)[0])
        self.assertFalse(any(c.args[0].startswith("actions/") for c in self.api.get.call_args_list))
        self.api.reports.return_value = [LATEST]
        self.assertTrue(report(self.api)[0])
        self.annotations = []
        self.assertFalse(report(self.api)[0])

    def test_live_only_never_reads_the_archive(self):
        self.api.get = Mock(wraps=self.get)
        ok, reason = report(self.api, live_only=True)
        self.assertFalse(ok)
        self.assertIn("local", reason)
        self.api.reports.return_value = [FIRST, LATEST]
        self.assertTrue(report(self.api, live_only=True)[0])
        self.assertFalse(any(c.args[0].startswith("actions/") for c in self.api.get.call_args_list))

    def test_archive_only_requires_an_exact_match_even_when_the_live_review_passes(self):
        self.api.reports.return_value = [CLEAN]
        self.annotations[0]["message"] = capture(dict(EVENT, comment=CLEAN))
        self.api.files.return_value = {"a.py"}
        self.assertTrue(report(self.api)[0])
        self.assertTrue(report(self.api, live_only=True)[0])
        ok, reason = report(self.api, archive_only=True)
        self.assertFalse(ok)
        self.assertIn("Archived review evidence is incomplete", reason)

        self.api.reports.side_effect = AssertionError("Unexpected live report lookup")
        self.api.files.return_value.add("docs/two words.md")
        self.assertTrue(report(self.api, archive_only=True)[0])

    def test_archived_mixed_review_must_include_the_lockfile(self):
        mixed = {"a.py", "docs/two words.md", "pnpm-lock.yaml"}
        self.api.files.side_effect = lambda a, b: mixed if b == MIDDLE else {"a.py"}
        self.assertFalse(report(self.api)[0])
        body = FIRST["body"].replace("processing: 2", "processing: 3")
        body = body.replace("* `a.py`", "* `a.py`\n* `pnpm-lock.yaml`")
        self.annotations[0]["message"] = capture(dict(EVENT, comment=dict(FIRST, body=body)))
        self.assertTrue(report(self.api)[0])

    def test_large_review_survives_the_runner_notice_limit_and_still_checks_every_path(self):
        paths = {f"packages/engine/src/scenarios/training-week-{n}.py" for n in range(100)}
        listing = "\n".join(f"* `{path}`" for path in sorted(paths, reverse=True))
        body = FIRST["body"].replace("processing: 2", f"processing: {len(paths)}")
        body = body.replace("* `a.py`\n* `docs/two words.md`", listing)
        message = capture(dict(EVENT, comment=dict(FIRST, body=body)))
        self.assertLessEqual(len(message), 4096)
        self.annotations[0]["message"] = message
        self.api.files.side_effect = lambda a, b: paths if b == MIDDLE else {"a.py"}
        self.assertTrue(report(self.api)[0])
        paths.pop()
        paths.add("unreviewed.py")
        self.assertFalse(report(self.api)[0])

    def test_only_a_completed_bot_update_on_a_pull_request_is_archived(self):
        pending = "<!-- This is an auto-generated comment: review in progress by coderabbit.ai -->"
        skipped = FIRST["body"].replace("<!-- recent_review_end -->", "Files skipped<!-- recent_review_end -->")
        for change in (dict(sender={"id": 9}), dict(issue={"number": 1}), dict(action="deleted"),
                       dict(comment=dict(FIRST, user={"id": 9})), dict(comment=dict(FIRST, body=skipped)),
                       dict(comment=dict(FIRST, body=FIRST["body"] + pending))):
            self.assertIsNone(capture(dict(EVENT, **change)))

    def test_match_can_be_on_a_later_page(self):
        def pages(path, **kwargs):
            if path.startswith("actions/runs?") and path.endswith("&page=1"):
                return {"workflow_runs": [dict(WORKFLOW, display_title="Other PR")] * 100}
            return self.get(path, **kwargs)

        self.api.get = pages
        self.assertTrue(report(self.api)[0])

    def test_archive_stops_as_soon_as_the_review_chain_is_complete(self):
        def get(path, **kwargs):
            if path.startswith("actions/runs?"):
                return {"workflow_runs": [WORKFLOW, dict(WORKFLOW, id=41)]}
            return self.get(path, **kwargs)

        self.api.get = get
        self.assertTrue(report(self.api)[0])

    def test_failed_archive_lookup_cannot_supply_or_prevent_coverage(self):
        def get(path, **kwargs):
            if path.startswith("actions/runs?"):
                return {"workflow_runs": [dict(WORKFLOW, id=41), WORKFLOW]}
            if path == "actions/runs/41/jobs":
                raise subprocess.TimeoutExpired("gh", 60)
            return self.get(path, **kwargs)

        self.api.get = get
        self.assertTrue(report(self.api)[0])
        self.annotations = []
        ok, reason = report(self.api)
        self.assertFalse(ok)
        self.assertIn("Retry", reason)

    def test_only_the_default_branch_collector_and_its_job_are_trusted(self):
        for change in (dict(actor={"id": 9}), dict(path=".github/workflows/review-coverage.yml"),
                       dict(display_title="CodeRabbit evidence for PR 2"), dict(head_branch="topic"),
                       dict(event="pull_request"), dict(head_repository={"full_name": "other/repo"}),
                       dict(conclusion="failure")):
            self.workflow = dict(WORKFLOW, **change)
            self.assertFalse(report(self.api)[0])
        self.workflow = WORKFLOW
        for change in (dict(run_id=39), dict(head_sha=END), dict(name="Other job"),
                       dict(conclusion="skipped"), dict(check_run_url="https://example.com/check-runs/51")):
            self.job = dict(JOB, **change)
            self.assertFalse(report(self.api)[0])

    def test_damaged_foreign_or_incomplete_notices_cannot_restore_coverage(self):
        for message in (
            "CodeRabbit-v1 %%%", "CodeRabbit-v2 future",
            capture(dict(EVENT, issue=dict(EVENT["issue"], number=2))),
            capture(dict(EVENT, repository={"full_name": "flwrenn/spore"})),
            capture(dict(EVENT, comment=dict(FIRST, updated_at="2026-03-04T06:09:00Z"))),
            capture(dict(EVENT, comment=dict(FIRST, body=FIRST["body"].replace("a.py", "b.py")))),
        ):
            self.annotations[0]["message"] = message
            self.assertFalse(report(self.api)[0])

    def test_reset_or_unverified_check_invalidates_archived_evidence(self):
        original = self.checks[1]
        for change in (dict(app={"id": 42}), dict(conclusion="neutral"),
                       dict(status="in_progress", completed_at=None), dict(head_sha=START)):
            self.checks[1] = dict(original, **change)
            self.assertFalse(report(self.api)[0])
        self.checks[1] = dict(original, started_at="2026-03-04T06:00:00Z")
        self.assertTrue(report(self.api)[0])
        self.api.reset_at.return_value = "2026-03-04T06:05:00Z"
        self.assertFalse(report(self.api)[0])

    def test_archived_skip_needs_matching_path_filter_check_and_lockfile_diff(self):
        skip = dict(CLEAN, body=FILTER_SKIP.replace(END, MIDDLE))
        self.annotations[0]["message"] = capture(dict(EVENT, comment=skip))
        title = "Path filters excluded 1 file from this review"
        self.checks[1] = dict(self.checks[1], conclusion="skipped",
                              output={"title": title, "summary": f"Result: Skipped - {title}"})
        self.assertFalse(report(self.api)[0])
        self.api.files.side_effect = lambda a, b: {"pnpm-lock.yaml"} if b == MIDDLE else {"a.py"}
        self.assertTrue(report(self.api)[0])
        self.checks[1]["output"]["title"] = "No files to review"
        self.assertFalse(report(self.api)[0])
