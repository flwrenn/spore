import unittest
from dataclasses import replace
from unittest.mock import Mock

from github_data import GitHub, Revision
from report import report
from test_evidence import AT, CLEAN, END, FORMAL, START


REVISION = Revision(END, "main", START, False)
RUN = {
    "name": "CodeRabbit", "id": 10, "head_sha": END,
    "app": {"id": 347564}, "status": "completed", "conclusion": "success",
    "details_url": "https://app.coderabbit.ai/change-stack/flwrenn/rally/pull/1?scope=example",
    "started_at": "2026-03-04T06:06:00Z", "completed_at": "2026-03-04T06:08:00Z",
    "output": {"title": "Finished", "summary": "Result: Success - Review completed\n"},
}


class ReportTest(unittest.TestCase):
    def setUp(self):
        self.api = GitHub("flwrenn/rally", 1)
        self.api.revision = Mock(return_value=REVISION)
        self.api.reset_at = Mock(return_value="")
        self.api.get = Mock(return_value=[{"check_runs": [RUN]}])
        self.api.history = Mock(return_value=(START, [END]))
        self.api.files = Mock(return_value={"a.py", "docs/two words.md"})
        self.api.reports = Mock(return_value=[CLEAN])

    def test_completed_check_needs_matching_pr_and_current_bot_evidence(self):
        for records in ([CLEAN], [FORMAL]):
            self.api.reports.return_value = records
            self.assertTrue(report(self.api)[0])
        self.api.reports.return_value = []
        self.assertFalse(report(self.api)[0])

    def test_skip_quota_wrong_app_wrong_pr_and_stale_review_are_not_passes(self):
        for change in (dict(conclusion="skipped"), dict(conclusion="neutral"),
                       dict(app={"id": 1}), dict(head_sha=START), dict(status="in_progress"),
                       dict(details_url=RUN["details_url"].replace("pull/1", "pull/10")),
                       dict(output={"title": "Finished", "summary": "Review rate limited"})):
            with self.subTest(change=change):
                self.api.get.return_value = [{"check_runs": [{**RUN, **change}]}]
                self.assertFalse(report(self.api)[0])

    def test_even_a_lockfile_only_change_needs_a_path_skip(self):
        self.api.files.return_value = {"pnpm-lock.yaml"}
        self.api.reports.return_value = []
        for reason, expected in (("No files to review", True), ("Review paused", False),
                                 ("Too many files to review", False), ("Review skipped", False)):
            output = {"title": reason, "summary": f"Result: Skipped - {reason}\n"}
            skip = dict(RUN, conclusion="skipped", output=output)
            self.api.get.return_value = [{"check_runs": [skip]}]
            self.assertEqual(report(self.api)[0], expected)
        for summary in (None, "Result: Skipped - Review rate limited\n"):
            output = {"title": "No files to review", "summary": summary}
            skip = dict(RUN, conclusion="skipped", output=output)
            self.api.get.return_value = [{"check_runs": [skip]}]
            self.assertFalse(report(self.api)[0])

    def test_retarget_or_rewrite_invalidates_an_earlier_run(self):
        self.api.reset_at.return_value = AT
        self.assertFalse(report(self.api)[0])
        self.api.reset_at.return_value = ""
        self.assertFalse(report(self.api, expected_target="old")[0])
        self.assertFalse(report(self.api, expected_head=START)[0])

    def test_reject_change_during_evaluation(self):
        self.api.revision.side_effect = [REVISION, replace(REVISION, target="topic")]
        self.assertFalse(report(self.api)[0])

    def test_truncated_compare_is_not_evidence(self):
        api = GitHub("flwrenn/rally", 1)
        api.get = Mock(return_value={"files": [{}] * 300})
        with self.assertRaises(ValueError):
            api.files(START, END)
