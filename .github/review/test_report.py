import subprocess
import unittest
from dataclasses import replace
from unittest.mock import Mock, call, patch

from github_data import GitHub, Revision
from report import report
from test_evidence import AT, CLEAN, END, FORMAL, GENERATED, START


REVISION = Revision(END, "main", START, False)
FILTER_SKIP = GENERATED + f"""
<!-- This is an auto-generated comment: skip review by coderabbit.ai -->
> Review was skipped due to path filters
> <summary><strong>Files ignored due to path filters: 1</strong></summary>
> * `go.sum` is excluded by `!**/go.sum`
> - **Commit**: [{END[:7]}](<https://github.com/flwrenn/spore/commit/{END}>)
<!-- end of auto-generated comment: skip review by coderabbit.ai -->"""
RUN = {
    "name": "CodeRabbit", "id": 10, "head_sha": END,
    "app": {"id": 347564}, "status": "completed", "conclusion": "success",
    "details_url": "https://app.coderabbit.ai/change-stack/flwrenn/spore/pull/1?scope=example",
    "started_at": "2026-03-04T06:06:00Z", "completed_at": "2026-03-04T06:08:00Z",
    "output": {"title": "Finished", "summary": "Result: Success - Review completed\n"},
}
AUTO_TITLE = "Review skipped: automatic reviews are disabled"
AUTO_SKIP = dict(RUN, id=9, conclusion="skipped", started_at="2026-03-04T06:04:00Z",
                 completed_at="2026-03-04T06:05:00Z",
                 output={"title": AUTO_TITLE, "summary": f"Result: Skipped - {AUTO_TITLE}\n"})
PENDING = dict(RUN, status="in_progress", conclusion=None, completed_at=None)
OWNER = {"type": "User", "login": "flwrenn", "id": 1}
FALLBACK = dict(id=73, user=OWNER, created_at=AT, body=f"""Fallback review

- Head: `{END}`
- Target: `main`
- Merge base: `{START}`

::warning::Do not print this comment.""")


class ReportTest(unittest.TestCase):
    def setUp(self):
        self.api = GitHub("flwrenn/spore", 1)
        self.api.revision = Mock(return_value=REVISION)
        self.api.reset_at = Mock(return_value="")
        self.api.get = Mock(return_value=[{"check_runs": [RUN]}])
        self.api.history = Mock(return_value=(START, [END]))
        self.api.compare = Mock(return_value={"merge_base_commit": {"sha": START}})
        self.api.files = Mock(return_value={"a.py", "docs/two words.md"})
        self.api.reports = Mock(return_value=[CLEAN])
        self.api.comments = Mock(return_value=[])

    @patch("report.time.sleep")
    @patch("builtins.print")
    def test_wait_for_requested_review_after_automatic_skip(self, progress, sleep):
        self.api.runs = Mock(side_effect=[[AUTO_SKIP], [AUTO_SKIP, PENDING], [AUTO_SKIP, RUN]])
        ok, reason = report(self.api, wait=60)
        self.assertTrue(ok, reason)
        self.assertEqual(sleep.call_count, 2)
        self.assertIn("start", progress.call_args_list[0].args[0])
        self.assertIn("finish", progress.call_args_list[1].args[0])

    @patch("report.time.sleep")
    def test_manual_review_required_after_rewrite_needs_a_full_review(self, sleep):
        title = "Review skipped: manual review required for this OSS repository"
        skip = dict(AUTO_SKIP, output={"title": title, "summary": f"Result: Skipped - {title}\n"})
        self.api.runs = Mock(return_value=[skip])
        self.api.reset_at.return_value = "2026-03-04T06:03:00Z"
        ok, reason = report(self.api)
        self.assertFalse(ok)
        self.assertIn("@coderabbitai full review", reason)
        self.assertIn("@coderabbitai review", reason)
        self.api.runs = Mock(side_effect=[[skip], [RUN]])
        self.assertTrue(report(self.api, wait=60)[0])
        sleep.assert_called_once()

    @patch("report.time")
    def test_missing_skipped_and_pending_share_one_deadline(self, clock):
        clock.monotonic.side_effect = [0, 0, 20, 25]
        skip = dict(AUTO_SKIP, output={"title": "Review skipped", "summary": "Result: Skipped - Review skipped"})
        self.api.runs = Mock(side_effect=[[], [skip], [PENDING]])
        ok, reason = report(self.api, wait=25)
        self.assertFalse(ok)
        self.assertIn("in progress", reason)
        self.assertEqual(clock.sleep.call_args_list, [call(20), call(5)])

    @patch("report.time.sleep")
    def test_local_verification_never_waits(self, sleep):
        for runs, guidance in (([], "@coderabbitai review"), ([AUTO_SKIP], "@coderabbitai review"),
                               ([PENDING], "in progress")):
            with self.subTest(guidance=guidance):
                self.api.runs = Mock(return_value=runs)
                ok, reason = report(self.api)
                self.assertFalse(ok)
                self.assertIn(guidance, reason)
        sleep.assert_not_called()

    @patch("report.time.sleep")
    def test_unavailable_or_failed_review_gives_fallback_steps_without_waiting(self, sleep):
        for conclusion, title, summary, guidance in (
            ("neutral", "Review rate limited", "Result: Skipped - Review rate limited", "stated wait"),
            ("skipped", "Review limit reached", "Result: Skipped - Review limit reached", "stated wait"),
            ("failure", "Error", "", "failed check"),
            ("neutral", "Review failed", "Result: Error - Review failed", "failed check"),
        ):
            with self.subTest(title=title):
                run = dict(RUN, conclusion=conclusion, output={"title": title, "summary": summary})
                self.api.runs = Mock(side_effect=[[run]])
                ok, reason = report(self.api, wait=60)
                self.assertFalse(ok)
                self.assertIn("fallback review", reason)
                self.assertIn(guidance, reason)
        sleep.assert_not_called()

    @patch("report.time.sleep")
    def test_waiting_cannot_replace_coverage_or_the_final_revision_checks(self, sleep):
        self.api.files.return_value.add("unreviewed.go")
        self.api.runs = Mock(side_effect=[[AUTO_SKIP], [RUN]])
        ok, reason = report(self.api, wait=60)
        self.assertFalse(ok)
        self.assertIn("incomplete", reason)
        self.assertNotIn("fallback", reason)
        self.api.files.return_value.remove("unreviewed.go")
        self.api.runs = Mock(side_effect=[[PENDING], [RUN]])
        self.api.reset_at.side_effect = ["", AT]
        self.assertFalse(report(self.api, wait=60)[0])

    def test_owner_fallback_is_advisory_only_even_with_a_green_check(self):
        self.api.revision.return_value = replace(REVISION, base="c" * 40)
        self.api.comments.return_value = [FALLBACK]
        self.api.reports.return_value = [FALLBACK]
        for runs in ([], [AUTO_SKIP], [RUN]):
            with self.subTest(runs=runs):
                self.api.runs = Mock(return_value=runs)
                ok, reason = report(self.api)
                self.assertFalse(ok)
                self.assertIn("\n\nAdvisory", reason)
                self.assertIn("Fallback review", reason)
                self.assertIn("https://github.com/flwrenn/spore/pull/1#issuecomment-73", reason)
                self.assertIn("does not authorize a merge", reason)
                self.assertNotIn("::warning::", reason)
        self.api.reports.return_value = [FALLBACK, CLEAN]
        self.assertTrue(report(self.api)[0])
        self.api.compare.assert_called_with("c" * 40, END)

    def test_fallback_requires_the_exact_revision_and_an_unambiguous_comment(self):
        self.api.runs = Mock(return_value=[])
        for old, new in (("main", "main-next"), ("main", "Main"), ("main", "parent/main"),
                         (END, END[:7]), (START, START + "0"), ("Fallback review", "> Fallback review"),
                         ("- Head:", f"- Head: {START}\n- Head:")):
            with self.subTest(new=new):
                self.api.comments.return_value = [dict(FALLBACK, body=FALLBACK["body"].replace(old, new))]
                self.assertNotIn("Advisory", report(self.api)[1])
        self.api.revision.return_value = replace(REVISION, target="stack/layer#2")
        self.api.comments.return_value = [dict(FALLBACK, body=FALLBACK["body"].replace("main", "stack/layer#2"))]
        self.assertIn("Advisory", report(self.api)[1])

    def test_findings_after_fallback_fields_can_mention_the_target(self):
        self.api.runs = Mock(return_value=[AUTO_SKIP])
        body = FALLBACK["body"] + "\nFindings\n- Target: corrected a stale README link."
        self.api.comments.return_value = [dict(FALLBACK, body=body)]
        ok, reason = report(self.api)
        self.assertFalse(ok)
        self.assertIn("issuecomment-73", reason)

    def test_edit_cannot_revalidate_a_fallback_after_reset_or_branch_change(self):
        self.api.runs = Mock(return_value=[])
        self.api.comments.return_value = [dict(FALLBACK, updated_at=RUN["completed_at"])]
        self.api.reset_at.return_value = AT
        self.assertNotIn("Advisory", report(self.api)[1])
        self.api.reset_at.side_effect = ["", AT]
        self.assertNotIn("Advisory", report(self.api)[1])
        self.api.revision.side_effect = [REVISION, replace(REVISION, base="c" * 40)]
        self.api.reset_at.side_effect = None
        self.api.reset_at.return_value = ""
        self.assertNotIn("Advisory", report(self.api)[1])

    def test_fallback_writer_needs_verified_access_to_this_repository(self):
        writer = dict(OWNER, login="writer", id=2)
        self.api.runs = Mock(return_value=[])
        body = f"Fallback review\r\nHead SHA: {END}\r\nTarget branch: main\r\nMerge base SHA: {START}"
        self.api.comments.return_value = [dict(FALLBACK, user=writer, body=body, author_association="COLLABORATOR")]
        self.api.get.return_value = {"permission": "write", "user": writer}
        ok, reason = report(self.api)
        self.assertFalse(ok)
        self.assertIn("Advisory", reason)
        self.api.get.assert_called_once_with("collaborators/writer/permission")
        self.api.get.return_value = {"permission": "read", "user": writer}
        self.assertNotIn("Advisory", report(self.api)[1])

    def test_unverified_writers_cannot_supply_a_fallback_or_change_bot_proof(self):
        self.api.runs = Mock(return_value=[AUTO_SKIP])
        self.api.get.side_effect = [{"permission": "read"}, {"permission": "write", "user": OWNER},
                                    subprocess.CalledProcessError(1, "gh")]
        comments = [dict(FALLBACK, user=dict(OWNER, login=f"writer{i}", id=i), author_association="OWNER")
                    for i in range(2, 5)]
        self.api.comments.return_value = comments + [dict(FALLBACK, commit_id=END)]
        ok, reason = report(self.api)
        self.assertFalse(ok)
        self.assertNotIn("Advisory", reason)
        self.assertEqual(self.api.get.call_count, 3)

        self.api.runs.return_value = [RUN]
        self.api.reports.return_value = comments + [CLEAN]
        ok, reason = report(self.api)
        self.assertTrue(ok)
        self.assertNotIn("Advisory", reason)

    def test_archive_only_skips_live_fallback_notices(self):
        self.api.runs = Mock(return_value=[AUTO_SKIP])
        self.api.comments.side_effect = AssertionError("Unexpected live comment lookup")
        self.assertFalse(report(self.api, archive_only=True)[0])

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
        self.assertNotIn("fallback", reason)

    def test_no_skipped_review_passes_even_for_a_lockfile_only_change(self):
        self.api.files.return_value = {"go.sum"}
        self.api.reports.return_value = [dict(CLEAN, body=FILTER_SKIP)]
        for reason in ("No files to review", "Review paused", "Too many files to review", "Review skipped",
                       "Path filters excluded 1 file from this review"):
            output = {"title": reason, "summary": f"Result: Skipped - {reason}\n"}
            skip = dict(RUN, conclusion="skipped", output=output)
            self.api.get.return_value = [{"check_runs": [skip]}]
            ok, message = report(self.api)
            self.assertFalse(ok)
            self.assertNotIn("fallback", message)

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
        ok, reason = report(self.api)
        self.assertFalse(ok)
        self.assertIn("full review", reason)
        self.assertNotIn("fallback", reason)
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
        api = GitHub("flwrenn/spore", 1)
        api.get = Mock(return_value={"files": [{}] * 300})
        with self.assertRaises(ValueError):
            api.files(START, END)

    def test_truncated_comparison_still_identifies_fallback_merge_base(self):
        del self.api.history
        self.api.comments.return_value = [FALLBACK]
        self.api.reports.return_value = [FALLBACK, CLEAN]
        files = {"files": [{}] * 300}
        history = {"files": [{}], "ahead_by": 251, "commits": [{"sha": END}] * 250}
        for run, diff in ((AUTO_SKIP, files), (RUN, files), (RUN, history)):
            with self.subTest(conclusion=run["conclusion"], paths=len(diff["files"])):
                self.api.compare.return_value = {"merge_base_commit": {"sha": START}, **diff}
                self.api.runs = Mock(return_value=[run])
                ok, reason = report(self.api)
                self.assertFalse(ok)
                self.assertIn("issuecomment-73", reason)


class RepositoryTest(unittest.TestCase):
    def test_only_this_repository_can_be_checked(self):
        with self.assertRaises(ValueError):
            GitHub("someone/elsewhere", 1)
