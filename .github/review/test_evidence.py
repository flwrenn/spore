import unittest

from evidence import Review, parse_review


START, END = "a" * 40, "b" * 40
AT = "2026-03-04T06:07:08Z"
BOT = {"id": 136622811, "login": "coderabbitai[bot]", "type": "Bot"}
GENERATED = "<!-- coderabbit-ai-generated:v1 -->\n"
REPORT = f"""Reviewing files that changed from the base of the PR and between {START} and {END}.

<summary>Files selected for processing: 2</summary>
<dl><dd><br>
* `a.py`
* `docs/two words.md`

</dd></dl>
"""
FORMAL = dict(user=BOT, body=GENERATED + REPORT, state="COMMENTED", commit_id=END, submitted_at=AT)
CLEAN = dict(
    user=BOT,
    performed_via_github_app={"id": 347564},
    updated_at=AT,
    body=GENERATED + f"""
<!-- final_review_risk_coverage:{{"sourceCommitId":"{END}","coveredCommitId":"{END}","kind":"reviewed"}} -->
<!-- recent_review_start -->
{REPORT}
<!-- recent_review_end -->""",
)


class EvidenceTest(unittest.TestCase):
    def test_formal_review_and_clean_walkthrough(self):
        expected = Review(START, END, frozenset({"a.py", "docs/two words.md"}), AT)
        self.assertEqual(parse_review(FORMAL), expected)
        self.assertEqual(parse_review(CLEAN), expected)

    def test_only_the_expected_bot_and_app_count(self):
        for field, value in (("id", 1), ("login", "similar[bot]"), ("type", "User")):
            with self.subTest(field=field):
                self.assertIsNone(parse_review(dict(CLEAN, user={**BOT, field: value})))
        self.assertIsNone(parse_review(dict(CLEAN, performed_via_github_app={"id": 1})))

    def test_mismatched_or_incomplete_formal_review(self):
        for change in (dict(commit_id=START), dict(state="PENDING"), dict(submitted_at=None)):
            self.assertIsNone(parse_review({**FORMAL, **change}))
        for body in (REPORT + REPORT, REPORT.replace(START, START[:7]),
                     REPORT.replace("processing: 2", "processing: 3"),
                     REPORT.replace("docs/two words.md", "a.py")):
            self.assertIsNone(parse_review(dict(FORMAL, body=GENERATED + body)))

    def test_unverified_walkthroughs(self):
        for old, new in (("reviewed", "skipped"), (END, START), ("recent_review_start", ""),
                         ("coderabbit-ai-generated", "quote")):
            with self.subTest(old=old):
                self.assertIsNone(parse_review(dict(CLEAN, body=CLEAN["body"].replace(old, new, 1))))
        skip = "<!-- This is an auto-generated comment: skip review by coderabbit.ai -->"
        self.assertIsNone(parse_review(dict(CLEAN, body=CLEAN["body"] + skip)))
