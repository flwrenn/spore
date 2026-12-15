import base64
import json
import unittest
from unittest.mock import Mock

from github_data import GitHub
from report import report
from test_evidence import AT, BOT, CLEAN, END, START
from test_report import REVISION, RUN


MIDDLE = "c" * 40
FIRST = dict(CLEAN, body=CLEAN["body"].replace(END, MIDDLE))
LATEST = dict(CLEAN, body=CLEAN["body"].replace(START, MIDDLE))
REPO = {"full_name": "flwrenn/rally"}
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
        receipt = ["flwrenn/rally", 1, AT, START, MIDDLE, ["a.py", "docs/two words.md"]]
        message = "CodeRabbit-v1 " + base64.b64encode(json.dumps(receipt).encode()).decode()
        self.annotations = [{"annotation_level": "notice", "message": message}]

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
        self.assertTrue(report(self.api)[0])
        self.api.reports.return_value = [LATEST]
        self.assertTrue(report(self.api)[0])
        self.annotations = []
        self.assertFalse(report(self.api)[0])
