import subprocess
import unittest
from dataclasses import replace
from unittest.mock import Mock

from github_data import GitHub, Revision
from report import report
from test_evidence import AT, CLEAN, END, FORMAL, GENERATED, START


REVISION = Revision(END, "main", START, False)
FILTER_SKIP = GENERATED + f"""
<!-- This is an auto-generated comment: skip review by coderabbit.ai -->
> Review was skipped due to path filters
> <summary><strong>Files ignored due to path filters: 1</strong></summary>
> * `pnpm-lock.yaml` is excluded by `!**/pnpm-lock.yaml`
> - **Commit**: [{END[:7]}](<https://github.com/flwrenn/rally/commit/{END}>)
<!-- end of auto-generated comment: skip review by coderabbit.ai -->"""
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

    def test_incomplete_review_stays_blocked_even_if_the_check_is_green(self):
        output = {
            "title": "Finished",
            "summary": "Result: Success - Review completed with incomplete coverage\n",
        }
        self.api.get.return_value = [{"check_runs": [dict(RUN, output=output)]}]
        ok, reason = report(self.api)
        self.assertFalse(ok)
        self.assertIn("incomplete coverage", reason)

    def test_even_a_lockfile_only_change_needs_a_path_skip(self):
        self.api.files.return_value = {"pnpm-lock.yaml"}
        self.api.reports.return_value = []
        for reason in ("No files to review", "Review paused", "Too many files to review", "Review skipped"):
            output = {"title": reason, "summary": f"Result: Skipped - {reason}\n"}
            skip = dict(RUN, conclusion="skipped", output=output)
            self.api.get.return_value = [{"check_runs": [skip]}]
            self.assertFalse(report(self.api)[0])

    def test_only_a_matching_bot_exclusion_can_explain_a_path_filter_check(self):
        self.api.files.return_value = {"pnpm-lock.yaml"}
        reason = "Path filters excluded 1 file from this review"
        output = {"title": reason, "summary": f"Result: Skipped - {reason}\n"}
        skip = dict(RUN, conclusion="skipped", output=output)
        self.api.get.return_value = [{"check_runs": [skip]}]
        comment = dict(CLEAN, body=FILTER_SKIP)
        self.api.reports.return_value = [comment]
        self.assertTrue(report(self.api)[0])
        for records in ([], [dict(comment, user={"id": 1})],
                        [dict(comment, body=FILTER_SKIP.replace(END, START))],
                        [dict(comment, body=FILTER_SKIP.replace("pnpm-", "nested/pnpm-"))]):
            self.api.reports.return_value = records
            self.assertFalse(report(self.api)[0])
        self.api.reports.return_value = [comment]
        output["summary"] = "Result: Skipped - Review rate limited\n"
        self.assertFalse(report(self.api)[0])

    def test_files_selected_but_explicitly_skipped_do_not_count(self):
        skipped = """
<summary>Files skipped from review as they are similar to previous changes: 1</summary>
<dl><dd><br>
* a.py

</dd></dl>"""
        self.api.reports.return_value = [dict(FORMAL, body=FORMAL["body"] + skipped)]
        self.assertFalse(report(self.api)[0])

    def test_full_review_can_name_the_target_tip_after_the_branches_diverge(self):
        merge_base = "c" * 40
        self.api.history.return_value = (merge_base, [END])
        self.api.compare = Mock(return_value={"merge_base_commit": {"sha": merge_base}})
        self.assertTrue(report(self.api)[0])
        self.api.files.assert_called_once_with(merge_base, END)
        self.api.files.return_value.add("unreviewed.go")
        self.assertFalse(report(self.api)[0])
        self.api.files.return_value.remove("unreviewed.go")
        self.api.revision.return_value = replace(REVISION, base="d" * 40)
        self.assertFalse(report(self.api)[0])
        self.api.compare.side_effect = lambda a, b: {
            "merge_base_commit": {"sha": merge_base if b == END else START}
        }
        self.assertTrue(report(self.api)[0])

    def test_old_report_cannot_block_a_full_review_after_a_large_target_update(self):
        old_target, target, previous = "c" * 40, "d" * 40, "e" * 40
        self.api.revision.return_value = replace(REVISION, base=target)
        self.api.history.return_value = START, [previous, END]
        self.api.runs = lambda sha: [dict(RUN, head_sha=sha)]
        old = dict(FORMAL, commit_id=previous,
                   body=FORMAL["body"].replace(START, old_target).replace(END, previous))
        current = dict(CLEAN, body=CLEAN["body"].replace(START, target))
        self.api.reports.return_value = [old, current]
        self.api.get = {
            f"compare/{old_target}...{target}": {"merge_base_commit": {"sha": old_target}, "files": [{}] * 300},
            f"compare/{old_target}...{previous}": {"merge_base_commit": {"sha": START}, "files": []},
            f"compare/{target}...{END}": {"merge_base_commit": {"sha": START}, "files": []},
        }.__getitem__
        self.assertTrue(report(self.api)[0])

    def test_truncated_review_range_cannot_block_or_replace_a_full_review(self):
        previous = "e" * 40
        self.api.history.return_value = START, [previous, END]
        self.api.runs = lambda sha: [dict(RUN, head_sha=sha)]
        old = dict(FORMAL, commit_id=previous, body=FORMAL["body"].replace(END, previous))
        incremental = dict(CLEAN, body=CLEAN["body"].replace(START, previous))
        del self.api.files
        self.api.compare = lambda start, end: {
            "merge_base_commit": {"sha": start},
            "files": [{}] * 300 if end == previous else [{"filename": "a.py", "status": "modified"}],
        }
        for records in ([old, CLEAN], [CLEAN, old]):
            self.api.reports.return_value = records
            self.assertTrue(report(self.api)[0])
        self.api.reports.return_value = [old, incremental]
        self.assertFalse(report(self.api)[0])

    def test_historical_lookup_failures_discard_only_the_affected_review(self):
        previous, later, target = "e" * 40, "f" * 40, "c" * 40
        self.api.history.return_value = START, [previous, later, END]
        old = dict(FORMAL, commit_id=previous,
                   body=FORMAL["body"].replace(START, target).replace(END, previous))
        incremental = dict(CLEAN, body=CLEAN["body"].replace(START, previous))
        through_later = dict(FORMAL, commit_id=later, body=FORMAL["body"].replace(END, later))
        after_later = dict(CLEAN, body=CLEAN["body"].replace(START, later))

        def runs(sha):
            if failure == "check" and sha == previous:
                raise subprocess.CalledProcessError(1, "gh")
            return [dict(RUN, head_sha=sha)]

        def files(start, end):
            if failure == "files" and end == previous:
                raise subprocess.TimeoutExpired("gh", 60)
            return {"a.py"}

        self.api.runs, self.api.files = runs, files
        for failure in ("check", "target", "files"):
            with self.subTest(failure=failure):
                self.api.is_target_range = Mock(return_value=True)
                if failure == "target":
                    self.api.is_target_range.side_effect = subprocess.CalledProcessError(1, "gh")
                for records in ([old, CLEAN], [CLEAN, old]):
                    self.api.reports.return_value = records
                    self.assertTrue(report(self.api)[0])
                self.api.reports.return_value = [old, through_later, after_later]
                self.assertTrue(report(self.api)[0])
                self.api.reports.return_value = [old, incremental]
                ok, reason = report(self.api)
                self.assertFalse(ok)
                self.assertIn("GitHub", reason)

    def test_retarget_or_rewrite_invalidates_an_earlier_run(self):
        self.api.reset_at.return_value = AT
        self.assertFalse(report(self.api)[0])
        self.api.reset_at.return_value = ""
        self.assertFalse(report(self.api, expected_target="old")[0])
        self.assertFalse(report(self.api, expected_head=START)[0])

    def test_reject_change_during_evaluation(self):
        for change in (dict(target="topic"), dict(base="c" * 40), dict(head="d" * 40)):
            self.api.revision.side_effect = [REVISION, replace(REVISION, **change)]
            self.assertFalse(report(self.api)[0])

    def test_pass_identifies_both_commits_and_refuses_a_stale_target_tip(self):
        ok, reason = report(self.api, expected_target_sha=START)
        self.assertTrue(ok)
        self.assertIn(START, reason)
        self.assertIn(END, reason)
        self.assertFalse(report(self.api, expected_target_sha="c" * 40)[0])

    def test_revision_tracks_a_moving_target_while_the_pr_is_open(self):
        api = GitHub("flwrenn/spore", 26)
        pr = {"state": "open", "draft": False, "head": {"sha": END},
              "base": {"ref": "stack/layer#2", "sha": START}}
        ref = {"ref": "refs/heads/stack/layer#2", "object": {"type": "commit"}}
        api.get = {"pulls/26": pr, "git/ref/heads/stack/layer%232": ref}.__getitem__
        for tip in ("c" * 40, "d" * 40):
            ref["object"]["sha"] = tip
            self.assertEqual(api.revision().base, tip)
        pr["state"] = "closed"
        self.assertEqual(api.revision().base, START)

    def test_truncated_compare_is_not_evidence(self):
        api = GitHub("flwrenn/rally", 1)
        api.get = Mock(return_value={"files": [{}] * 300})
        with self.assertRaises(ValueError):
            api.files(START, END)
