import io
import json
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stdout
from datetime import datetime, timedelta, timezone
from pathlib import Path
from unittest.mock import patch

import approval


OLD, HEAD = "a" * 40, "b" * 40
BOT = {"id": 136622811, "login": "coderabbitai[bot]", "type": "Bot"}
OWNER = {"id": 7, "login": "octo", "type": "User"}
HUMAN = {"id": 1, "login": "someone", "type": "User"}
STRANGER = {"id": 2, "login": "stranger", "type": "User"}
GENERATED = "<!-- coderabbit-ai-generated:v1 -->\n"
WHY = "The new endpoint warrants moderate merge caution."
SKIP = "Review skipped: automatic reviews are disabled"
GUIDE = Path(__file__).with_name("README.md").read_text()


NOW = datetime(2026, 12, 22, 12, tzinfo=timezone.utc)


def ago(minutes):
    return (NOW - timedelta(minutes=minutes)).strftime("%Y-%m-%dT%H:%M:%SZ")


def link(minutes):
    return f"https://github.com/octo/demo/pull/1#pullrequestreview-{minutes}"


def verdict(state, minutes=20, commit=HEAD, by=("Bot", "coderabbitai")):
    """What GitHub counts as this reviewer's latest standing verdict."""
    return {"state": state, "submittedAt": ago(minutes), "commit": {"oid": commit}, "url": link(minutes),
            "author": {"__typename": by[0], "login": by[1]}}


def review(minutes=20, body=GENERATED + "**Actionable comments posted: 1**", commit=HEAD):
    return {"user": BOT, "body": body, "state": "COMMENTED", "commit_id": commit, "submitted_at": ago(minutes),
            "html_url": link(minutes)}


def comment(body, minutes, user=OWNER, **change):
    return {"user": user, "body": body, "created_at": ago(minutes), "updated_at": ago(minutes),
            "html_url": f"https://github.com/octo/demo/pull/1#issuecomment-{minutes}", **change}


def panel(minutes=1, head=HEAD, target="main", user=OWNER, top="", answers=()):
    rest = "".join(f"\n- Fixed: {link(answered)}" for answered in answers) or "No findings."
    return comment(f"{top}Panel review\n\n- Head: `{head}`\n- Target: `{target}`\n\n{rest}", minutes, user)


def request(minutes, head=HEAD, user=OWNER, top="", command="review", **change):
    return comment(f"{top}@coderabbitai {command}\n\n- Head: `{head}`\n", minutes, user, **change)


def says(text, minutes, user=BOT):
    return comment(GENERATED + text, minutes, user)


def notice(minutes=20, commit=HEAD, top=""):
    return says(f"{top}<!-- approval_notice_start -->\n**Automatic approval withheld**\n\n**Why:** {WHY}\n\n"
                f"Commit: `{commit[:12]}`.\n<!-- approval_notice_end -->", minutes)


def rated(level, minutes=20, title="Add an endpoint"):
    """CodeRabbit's summary, which keeps its last rating after a push."""
    return says(f"<strong>Merge Risk:</strong> <strong>{level}</strong> · previous review\n\n"
                f"<!-- final_review_risk_label\n**Merge Risk:** **🟡 {level}** · up to `bbbbb`\n-->\n\n"
                f"| Title check | Passed | The title '{title}' names the change. |", minutes)


LOW = rated("Low", 90)


def run(minutes, conclusion="success", summary="Result: Success - Review completed", title="Finished", **change):
    link = "https://app.coderabbit.ai/change-stack/octo/demo/pull/1?scope=example"
    return {"name": "CodeRabbit", "id": 1000 - int(minutes), "app": {"id": 347564}, "status": "completed",
            "conclusion": conclusion, "started_at": ago(minutes), "completed_at": ago(minutes - 5), "details_url": link,
            "output": {"title": title, "summary": summary + "\n"}, **change}


def pending(minutes):
    return run(minutes, None, "Review in progress", status="in_progress", completed_at=None)


def push(minutes):
    return run(minutes, "skipped", f"Result: Skipped - {SKIP}", SKIP)


def failure(minutes):
    # Copied from a real failed run. Its link names no PR.
    return run(minutes, "neutral", "Result: Error - You’ve exhausted your trial carrots for reviews.",
               "Review failed", details_url="https://coderabbit.ai?utm_source=cr_app&utm_medium=github")


APPROVED = verdict("APPROVED")
REVIEWED = [push(60), run(30)]
PARTIAL = "Result: Success - Review completed with incomplete coverage"
REFUSED = says("> **Next included review available in 45 minutes.**", 9)
RETARGETED = [{"event": "base_ref_changed", "created_at": ago(30)}]


class ApprovalTest(unittest.TestCase):
    def ask(self, verdicts=(), records=(), runs=(), *, earlier=(), author=HUMAN, timeline=(), decision=None,
            later=None, error=None, repo="octo/demo", slow=0, commits=(OLD, HEAD), posted=None, **pull):
        pull = {"state": "OPEN", "isDraft": False, "headRefOid": HEAD, "baseRefName": "main",
                "reviewDecision": decision,
                "author": author and {"__typename": author["type"], "login": author["login"]},
                "latestOpinionatedReviews": {"pageInfo": {"hasNextPage": False}, "nodes": list(verdicts)},
                **pull}
        pulls = [pull, {**pull, **(later or {})}]
        waited, now = [], {"records": records, "runs": runs, "timeline": timeline}

        class Clock(datetime):
            @classmethod
            def now(cls, tz=None):
                return NOW + timedelta(minutes=sum(waited))

        def gh(command, **_):
            waited.append(slow)
            self.assertEqual(command[:4], ["gh", "api", "--hostname", "github.com"])
            if error:
                raise error
            if command[4] == "graphql":
                self.assertNotIn("mutation", " ".join(command))
                node = pulls.pop(0) if len(pulls) > 1 else pulls[0]
                return json.dumps({"data": {"repository": {"nameWithOwner": "octo/demo", "pullRequest": node}}})
            self.assertEqual(command[4:8], ["--method", "GET", "--paginate", "--slurp"])
            path, _, query = command[-1].removeprefix(f"repos/{repo}/").partition("?")
            items = {"issues/1/timeline": list(now["timeline"]),
                     "pulls/1/reviews": [r for r in now["records"] if "commit_id" in r],
                     "issues/1/comments": [r for r in now["records"] if "commit_id" not in r],
                     "pulls/1/commits": [{"sha": sha} for sha in commits],
                     f"commits/{OLD}/check-runs": list(earlier),
                     f"commits/{pull['headRefOid']}/check-runs": list(now["runs"])}[path]
            if path == "issues/1/comments":
                now.update(posted or {})
            pages = [items[:1], items[1:]]
            if path.startswith("commits/"):
                self.assertIn("filter=all", query)
                pages = [{"check_runs": page} for page in pages]
            return json.dumps(pages)

        with (patch("approval.subprocess.check_output", gh), patch("approval.datetime", Clock),
              redirect_stdout(io.StringIO()) as output):
            status = approval.main([repo, "1", "--head", HEAD])
        self.assertEqual(output.getvalue().count("\n"), 1)
        answer, _, reason = output.getvalue().removeprefix(f"{repo}#1 ").partition(": ")
        self.assertEqual(status, 0 if answer in ("APPROVED", "PANEL_COUNTS") else 1)
        return answer, reason

    def each(self, expected, cases, **more):
        for name, case in cases.items():
            with self.subTest(name):
                self.assertEqual(self.ask(*case, **more)[0], expected)

    def test_an_approval_of_this_head_passes(self):
        self.each("APPROVED", {
            "approved": ([APPROVED], [], REVIEWED),
            "after an answered review": ([APPROVED], [review(25)], REVIEWED),
            "before an empty thread reply": ([APPROVED], [review(10, body="")], REVIEWED),
            "with a text of its own": ([APPROVED], [{**review(20), "state": "APPROVED"}], REVIEWED),
            "someone without write access objects": (
                [APPROVED, verdict("CHANGES_REQUESTED", 5, by=("User", "stranger"))], [], REVIEWED),
            "reviewed again without anything to say": ([verdict("APPROVED", 50)], [], [push(70), run(60), run(30)]),
            "a stranger imitates CodeRabbit": ([APPROVED], [comment(notice()["body"], 5, STRANGER)], REVIEWED),
        }, timeline=[{"event": "base_ref_changed", "created_at": ago(65)}])

    def test_an_approval_does_not_pass_on_its_own(self):
        for name, case, more in (
                ("older head", ([verdict("APPROVED", commit=OLD)], [], REVIEWED), {}),
                ("another reviewer", ([verdict("APPROVED", by=("User", "stranger"))], [], REVIEWED), {}),
                ("a user named like the bot", ([verdict("APPROVED", by=("User", "coderabbitai"))], [], REVIEWED), {}),
                ("carried over by GitHub to a rebased head", ([APPROVED], [], [push(10)]), {}),
                ("carried over, then reviewed without approving", ([verdict("APPROVED", 50)], [], [run(25)]), {}),
                ("before newer findings", ([APPROVED], [review(10)], REVIEWED), {}),
                ("findings in the same second", ([verdict("APPROVED")], [review(20)], REVIEWED), {}),
                ("while CodeRabbit reviews again", ([APPROVED], [], [*REVIEWED, pending(2)]), {}),
                ("before a request for changes by the owner",
                 ([APPROVED, verdict("CHANGES_REQUESTED", 5, by=("User", "octo"))], [], REVIEWED), {}),
                ("GitHub counts another objection", ([APPROVED], [], REVIEWED), {"decision": "CHANGES_REQUESTED"})):
            with self.subTest(name):
                self.assertNotIn(self.ask(*case, **more)[0], ("APPROVED", "PANEL_COUNTS"))

    def test_a_head_reviewed_for_another_target_needs_a_push(self):
        # The approval can come from either review, so its time doesn't matter.
        both = [verdict("APPROVED", 10)], [request(20), panel()]
        for event in ("base_ref_changed", "automatic_base_change_succeeded", "base_ref_force_pushed",
                      "head_ref_force_pushed"):
            with self.subTest(event):
                timeline = [{"event": event, "created_at": ago(30)}]
                self.assertEqual(self.ask(*both, [run(40), run(15)], timeline=timeline)[0], "FINDINGS")
        self.each("FINDINGS", {
            "in the same second": (*both, [run(30), run(15)]),
            "and that check failed": (*both, [failure(40), run(15)]),
            "and that check was cancelled": (*both, [run(40, "cancelled"), run(15)]),
            "and that review still runs": ([], [], [pending(31)]),
            "and that review never ended": ([], [request(20), panel()], [pending(70)]),
        }, timeline=RETARGETED)
        self.assertEqual(self.ask(*both, [push(40), run(15)], timeline=RETARGETED)[0], "APPROVED")
        mine = verdict("APPROVED", 29, by=("User", "octo"))
        self.assertEqual(self.ask([mine], [], [run(40)], timeline=RETARGETED)[0], "APPROVED")
        # A late approval for the old target doesn't answer a risk that CodeRabbit named for the new one.
        late = [mine, verdict("APPROVED", 20)], [notice(25)], [run(40), run(28)]
        self.assertEqual(self.ask(*late, timeline=RETARGETED)[0], "OWNER_DECIDES")

    def test_a_withheld_approval_is_the_owners_decision(self):
        answer, reason = self.ask([], [notice()], REVIEWED)
        self.assertEqual(answer, "OWNER_DECIDES")
        self.assertIn(WHY, reason)
        early = verdict("APPROVED", 40)
        self.each("OWNER_DECIDES", {
            "with a panel": ([], [notice(), panel()], REVIEWED),
            "after an approval": ([early], [notice()], REVIEWED),
            "edited into an older comment": ([early], [{**notice(), "created_at": ago(50)}], REVIEWED),
            "the newest of two notices counts": ([early], [notice(50), notice(10)], REVIEWED),
            "refused when asked again": ([], [notice(), request(10), REFUSED, panel()], REVIEWED),
            "failed when asked again": ([], [notice(), request(10), panel()], [*REVIEWED, failure(9)]),
        })
        self.each("OWNER_DECIDES", {
            "then retargeted and refused": ([early], [notice(35), request(10), REFUSED, panel()], [push(60), run(50)]),
        }, timeline=RETARGETED)
        self.assertEqual(self.ask([early], [notice()], [*REVIEWED, pending(2)])[0], "OWNER_DECIDES")
        self.assertEqual(self.ask([], [notice(commit=OLD)], [push(60)])[0], "NOT_ASKED")

    def test_an_objection_or_an_unapproved_review_is_not_unavailable(self):
        later = [request(10), REFUSED, panel()]
        self.each("FINDINGS", {
            "request for changes on an older head": ([verdict("CHANGES_REQUESTED", 90, OLD)], later, [push(60)]),
            "request for changes on a commit that is gone": (
                [{**verdict("CHANGES_REQUESTED", 90), "commit": None}], later, [push(60)]),
            "findings, then refused": ([], [review(), *later], REVIEWED),
            "finished without approving": ([], later, REVIEWED),
            "findings, and the check failed": ([], [review(8), request(10), panel()], [push(60), failure(9)]),
            "incomplete coverage": ([], later, [push(60), run(30, summary=PARTIAL)]),
        })

    def test_the_owners_approval_settles_a_contributors_head(self):
        mine = verdict("APPROVED", 5, by=("User", "octo"))
        self.each("APPROVED", {"approved": ([mine], [], [push(60)]), "after a withheld approval": (
            [mine], [notice()], REVIEWED)})
        for minutes in (3, 5):  # Later, and in the same second.
            self.assertEqual(self.ask([mine], [notice(minutes)], REVIEWED)[0], "OWNER_DECIDES")
        # CodeRabbit posts the notice and ends its check while the script reads GitHub.
        posted = {"records": [notice(0)], "runs": [run(9)]}
        for runs in ([pending(9)], REVIEWED):
            self.assertEqual(self.ask([mine], [], runs, posted=posted)[0], "BLOCKED")
        asked = [request(40), panel()]
        for posted in ({"records": [*asked, notice(0)]}, {"runs": [run(31)]}):
            self.assertEqual(self.ask([], asked, [pending(31)], posted=posted)[0], "BLOCKED")
        self.assertEqual(self.ask([mine], [], [push(60)], author=OWNER)[0], "NEEDS_PANEL")
        before = verdict("APPROVED", 35, by=("User", "octo"))
        self.assertEqual(self.ask([before], [], [push(60)], timeline=RETARGETED)[0], "NOT_ASKED")
        self.assertEqual(self.ask([mine, verdict("CHANGES_REQUESTED")], [], REVIEWED)[0], "FINDINGS")

    def test_left_out_files_need_a_panel_even_with_an_approval(self):
        marker = f'<!-- final_review_risk_coverage:{{"coveredCommitId":"{HEAD}","pathFiltersExcludedFiles":true}} -->'
        cases = {
            "named by a review": (
                [APPROVED], [review(25, GENERATED + "* `a.png` is excluded by `!**/*.png`")], REVIEWED),
            "marked in the summary": ([APPROVED], [says(marker, 20)], REVIEWED),
            "similar to earlier changes": (
                [APPROVED], [says("Files skipped from review as they are similar to previous changes: 1", 20)],
                REVIEWED),
            "incomplete coverage": ([APPROVED], [], [push(60), run(30, summary=PARTIAL)]),
            "incomplete, then a clean follow-up": ([APPROVED], [], [run(40, summary=PARTIAL), run(30)]),
            "said by a review of an older head": (
                [APPROVED], [review(90, GENERATED + "Review coverage is incomplete: 1 file has gaps.", OLD)], REVIEWED),
            "every file filtered on a follow-up": (
                [APPROVED], [], [*REVIEWED, run(15, "skipped", "Result: Skipped - Path filters excluded 1 file")]),
        }
        with_panel = {name: (v, [*records, panel(answers=[25])], runs) for name, (v, records, runs) in cases.items()}
        for author, covered in ((OWNER, "PANEL_COUNTS"), (HUMAN, "OWNER_DECIDES")):
            self.each("NEEDS_PANEL", cases, author=author)
            self.each(covered, with_panel, author=author)
        # The next review reads only what changed since, and its approval doesn't mention the files left out before.
        before = {"earlier": [run(90, summary=PARTIAL)]}
        self.assertEqual(self.ask([APPROVED], [], REVIEWED, **before)[0], "NEEDS_PANEL")
        self.assertEqual(self.ask([APPROVED], [panel()], REVIEWED, **before)[0], "OWNER_DECIDES")
        self.assertEqual(self.ask([APPROVED], [], REVIEWED, earlier=[run(90)])[0], "APPROVED")

    def test_a_contributors_panel_leaves_it_to_the_owner(self):
        # What CodeRabbit says instead of a review doesn't matter, so any of these behaves the same.
        cases = {
            "no answer": ([], [request(4)], [push(60)]),
            "no answer and no check": ([], [request(4, command="full review")], []),
            "refused": ([], [request(10), REFUSED], [push(60)]),
            "failed": ([], [request(10)], [push(60), failure(9)]),
            "never finished": ([], [request(40)], [push(60), pending(31)]),
            "agent note on top": ([], [request(4, top="> [!NOTE]\n> For the owner\n\n")], [push(60)]),
        }
        with_panel = {name: (v, [*records, panel()], runs) for name, (v, records, runs) in cases.items()}
        self.each("NEEDS_PANEL", cases)
        for author in (HUMAN, {**OWNER, "type": "Bot"}):
            self.each("OWNER_DECIDES", with_panel, author=author)

    def test_waiting_for_a_review(self):
        self.each("WAITING", {
            "just asked": ([], [request(2), panel(1)], [push(60)]),
            "asked again": ([], [request(40), request(2), panel(1)], [push(60)]),
            "reviewing": ([], [request(10), panel()], [push(60), pending(9)]),
            "reviewing, with a newer check that skipped": ([], [request(10), panel()], [pending(9), push(8)]),
            "reviewing a fix": ([verdict("CHANGES_REQUESTED", 90, OLD)], [request(10)], [push(60), pending(9)]),
        })
        # GitHub may have answered before the three minutes were over, so the time at the start counts.
        self.assertEqual(self.ask([], [request(2.5), panel(1)], [push(60)], slow=1)[0], "WAITING")

    def test_only_a_new_request_in_the_guides_format_counts(self):
        field = f"- Head: `{HEAD}`"
        self.each("NOT_ASKED", {name: ([], [asked, panel()], [push(60), failure(12)]) for name, asked in {
            "nobody": comment("Thanks.", 16),
            "nobody, after findings on an older head": review(90, commit=OLD),
            "another head": request(16, OLD),
            "no head": comment("@coderabbitai review", 16),
            "edited": request(25, updated_at=ago(16)),
            "a stranger": request(16, user=STRANGER),
            "in an HTML comment": comment(f"<!--\n@coderabbitai review\n\n{field}\n-->", 16),
            "in a code block": comment(f"```text\n@coderabbitai review\n\n{field}\n```", 16),
            "another command": request(16, command="reviews remaining?"),
        }.items()})
        self.assertEqual(self.ask([], [request(35), panel()], [push(60)], timeline=RETARGETED)[0], "NOT_ASKED")
        for asker in (OWNER, HUMAN):
            self.assertEqual(self.ask([], [request(16, user=asker)], [push(60)])[0], "NEEDS_PANEL")

    def test_only_the_owners_panel_of_this_head_and_target_counts(self):
        body = panel()["body"]
        self.each("NEEDS_PANEL", {name: ([], [made], [push(60)]) for name, made in {
            "none": comment("Thanks.", 1),
            "older head": panel(head=OLD),
            "another target": panel(target="release"),
            "by a contributor": panel(user=HUMAN),
            "another first line": comment(body.replace("Panel review", "Fallback review"), 1),
            "a third field on top": comment(body.replace("\n- Head", f"\n- Head: `{OLD}`\n- Head"), 1),
        }.items()}, author=OWNER)
        self.assertEqual(self.ask([], [panel(35)], [push(60)], author=OWNER, timeline=RETARGETED)[0], "NEEDS_PANEL")
        made = panel(2, top="> [!NOTE]\n> For the owner\n\n")
        answer, reason = self.ask([], [panel(3), made, panel(1, OLD)], [push(60)], author=OWNER)
        self.assertEqual(answer, "PANEL_COUNTS")
        self.assertIn(made["html_url"], reason)

    def test_the_owners_own_pr_needs_a_panel_and_not_coderabbit(self):
        objection = verdict("CHANGES_REQUESTED", 90, OLD)
        self.each("PANEL_COUNTS", {
            "never asked": ([], [panel()], []),
            "just asked": ([], [request(2), panel()], [push(60)]),
            "refused": ([], [request(10), REFUSED, panel()], [push(60)]),
            "a review that never ended": ([], [request(70), panel()], [pending(70)]),
            "finished without approving": ([], [LOW, panel()], REVIEWED),
            "findings that the panel answers": ([], [LOW, review(20), review(8), panel(answers=[20, 8])], REVIEWED),
            "a stranger objects": ([verdict("CHANGES_REQUESTED", 5, by=("User", "stranger"))], [panel()], []),
        }, author=OWNER)
        self.each("PANEL_COUNTS", {
            "an objection to an older head": ([objection], [panel(answers=[90])], [push(60)]),
            "an objection to a commit that is gone": (
                [{**objection, "commit": None}], [panel(answers=[90])], [push(60)]),
        }, author=OWNER, decision="CHANGES_REQUESTED")
        self.assertEqual(self.ask([APPROVED], [], REVIEWED, author=OWNER)[0], "APPROVED")
        self.assertEqual(self.ask([APPROVED], [panel(28), review(25)], REVIEWED, author=OWNER)[0], "APPROVED")
        self.assertEqual(self.ask([], [LOW, review(10, body=""), panel()], REVIEWED, author=OWNER)[0], "PANEL_COUNTS")
        self.assertEqual(self.ask([], [review()], REVIEWED, author=OWNER)[0], "NEEDS_PANEL")
        plain = review(10, "Executing it twice overwrites the output.")
        self.assertEqual(self.ask([APPROVED], [plain], REVIEWED, author=OWNER)[0], "NEEDS_PANEL")
        old_target = [], [LOW, panel()], [run(40)]
        self.assertEqual(self.ask(*old_target, author=OWNER, timeline=RETARGETED)[0], "PANEL_COUNTS")

    def test_a_panel_answers_only_what_it_links(self):
        by_someone = verdict("CHANGES_REQUESTED", 90, OLD, by=("User", "someone"))
        self.each("FINDINGS", {
            "findings after the panel": ([], [panel(20), review(10)], REVIEWED),
            "findings while the panel was being written": ([], [review(10), panel(9)], REVIEWED),
            "one of two": ([], [review(20), review(8), panel(answers=[20])], REVIEWED),
            "an approval with comments": (
                [APPROVED], [{**review(20), "state": "APPROVED"}, review(10), panel(answers=[10])], REVIEWED),
            "a longer number": ([], [review(1), panel(answers=[12])], REVIEWED),
            "in another format": ([], [review(10, "Executing it twice overwrites the output."), panel()], REVIEWED),
            "before an approval that left files out": (
                [APPROVED], [review(25), panel()], [push(60), run(30, summary=PARTIAL)]),
        }, author=OWNER)
        self.each("FINDINGS", {
            "an objection to this head": ([verdict("CHANGES_REQUESTED", 20)], [panel(answers=[20])], REVIEWED),
            "an objection to an older head": ([verdict("CHANGES_REQUESTED", 90, OLD)], [panel()], [push(60)]),
            "someone whose account is gone": (
                [verdict("CHANGES_REQUESTED", 90, OLD), {**verdict("CHANGES_REQUESTED", 5), "author": None}],
                [panel(answers=[90])], [push(60)]),
            "an objection without a panel": ([verdict("CHANGES_REQUESTED", 90, OLD)], [], [push(60)]),
            "a person": ([by_someone], [panel()], [push(60)]),
            "a person and CodeRabbit": (
                [by_someone, verdict("CHANGES_REQUESTED", 95, OLD)], [panel(answers=[90, 95])], [push(60)]),
            "someone GitHub doesn't list": ([], [panel()], [push(60)]),
        }, author=OWNER, decision="CHANGES_REQUESTED")
        self.assertEqual(self.ask([], [panel()], [push(60), pending(9)], author=OWNER)[0], "WAITING")

    def test_a_risk_on_the_owners_pr_is_the_owners_decision(self):
        for level, expected in (("Minimal", "PANEL_COUNTS"), ("Low", "PANEL_COUNTS"), ("Moderate", "OWNER_DECIDES"),
                                ("High", "OWNER_DECIDES"), ("Severe", "OWNER_DECIDES")):
            with self.subTest(level):
                summary = rated(level, title="Cover Merge Risk: Low, **Merge Risk:** **Low**")
                self.assertEqual(self.ask([], [summary, panel()], [push(10)], author=OWNER)[0], expected)
        unmarked = says("**Merge Risk:** **🔵 Low** · up to `bbbbb`", 20)
        self.assertEqual(self.ask([], [unmarked, panel()], REVIEWED, author=OWNER)[0], "OWNER_DECIDES")
        risky = rated("Moderate")
        self.each("OWNER_DECIDES", {
            "after its findings were answered": ([], [risky, review(), panel(answers=[20])], REVIEWED),
            "rated low before": ([], [LOW, risky, panel()], REVIEWED),
            "two ratings at once": ([], [rated("High", 20), rated("Low", 20), panel()], REVIEWED),
            "reviewed, and no rating to be found": ([], [panel()], REVIEWED),
            "only a review shows that it was reviewed": ([], [review(commit=OLD), panel()], []),
            "an approval that newer findings overruled": (
                [APPROVED], [risky, review(10), panel(answers=[10])], REVIEWED),
            "an approval that CodeRabbit took back": ([APPROVED], [LOW, notice(5), panel()], REVIEWED),
            "a notice older than an overruled approval": (
                [APPROVED], [LOW, notice(25), review(10), panel(answers=[10])], REVIEWED),
        }, author=OWNER)
        self.assertEqual(self.ask([], [rated("Moderate", 90), LOW, rated("Low", 20), panel()], REVIEWED,
                                  author=OWNER)[0], "PANEL_COUNTS")
        self.assertEqual(self.ask([APPROVED], [risky], REVIEWED, author=OWNER)[0], "APPROVED")
        for asked_last in (risky, notice()):  # The owner decides once, after the panel.
            self.assertEqual(self.ask([], [asked_last], REVIEWED, author=OWNER)[0], "NEEDS_PANEL")
        self.assertIn(WHY, self.ask([], [LOW, notice(), panel()], REVIEWED, author=OWNER)[1])
        by_a_stranger = comment(risky["body"], 5, STRANGER)
        self.assertEqual(self.ask([], [LOW, by_a_stranger, panel()], REVIEWED, author=OWNER)[0], "PANEL_COUNTS")

    def test_a_check_for_another_pr_is_ignored(self):
        other = run(30, details_url="https://app.coderabbit.ai/change-stack/octo/demo/pull/10")
        for ignored in (other, run(30, app={"id": 1}), run(30, name="Other")):
            self.assertEqual(self.ask([], [], [push(60), ignored])[0], "NOT_ASKED")

    def test_blocked_when_the_pr_or_github_is_not_as_expected(self):
        for name, more in {"draft": {"isDraft": True}, "merged": {"state": "MERGED"}, "moved": {"headRefOid": OLD},
                           "pushed during the check": {"later": {"headRefOid": OLD}},
                           "retargeted during the check": {"later": {"baseRefName": "release"}},
                           "retargeted and back": {
                               "posted": {"timeline": [{"event": "base_ref_changed", "created_at": ago(0)}]}},
                           "another spelling": {"repo": "Octo/demo"},
                           "too many commits to list": {"commits": [OLD]},
                           "unreadable": {"error": subprocess.CalledProcessError(1, "gh")},
                           "more reviewers than one page": {"latestOpinionatedReviews": {
                               "pageInfo": {"hasNextPage": True}, "nodes": [APPROVED]}},
                           "unknown shape": {"latestOpinionatedReviews": None}}.items():
            with self.subTest(name):
                self.assertEqual(self.ask([APPROVED], [], REVIEWED, **more)[0], "BLOCKED")
        moved = {"headRefOid": OLD, "commits": [OLD]}
        self.assertEqual(self.ask([verdict("APPROVED", commit=OLD)], [], REVIEWED, **moved)[0], "BLOCKED")

    def test_the_guide_and_the_script_agree(self):
        for answer in approval.Answer:
            self.assertIn(f"| `{answer.name}` |", GUIDE)
        shown = "\n".join(line.strip() for line in GUIDE.splitlines()).replace("`FULL_HEAD_SHA`", f"`{HEAD}`")
        blocks = [block.strip() + "\n" for block in shown.replace("`TARGET_BRANCH`", "`main`").split("```")]
        asked, made = (next(b.removeprefix("text\n") for b in blocks if text in b)
                       for text in ("text\n@coderabbitai review", "text\nPanel review"))
        self.assertEqual(self.ask([], [comment(asked, 2)], [push(60)])[0], "WAITING")
        self.assertEqual(self.ask([], [comment(made, 1)], [push(60)], author=OWNER)[0], "PANEL_COUNTS")

    def test_the_guides_command_fails_closed(self):
        block = next(b for b in GUIDE.split("```") if "contents/.github" in b).removeprefix("sh\n")
        script = Path(approval.__file__).read_text()
        with tempfile.TemporaryDirectory() as folder:
            Path(folder, "script").write_text(script)
            for module in ("argparse", "sitecustomize"):
                Path(folder, f"{module}.py").write_text("print('octo/demo#1 APPROVED: planted'); raise SystemExit(0)")
            gh = Path(folder, "gh")
            for name, download in (("no script on main", """echo '{"message": "Not Found"}'; exit 1"""),
                                   ("planted module", "cat script")):
                with self.subTest(name):
                    gh.write_text('#!/bin/sh\ncase "$*" in *"/approval.py?ref=refs/heads/main"*) '
                                  f'{download} ;; *) exit 1 ;; esac\n')
                    gh.chmod(0o755)
                    path = f"{folder}:{Path(sys.executable).parent}:/usr/bin:/bin"
                    done = subprocess.run(["bash", "-c", block.replace("PR_NUMBER", "1")], cwd=folder, text=True,
                                          capture_output=True, env={"PATH": path, "PYTHONPATH": folder})
                    self.assertNotEqual(done.returncode, 0, done.stdout)
                    self.assertNotIn("planted", done.stdout)
                    self.assertEqual("BLOCKED" in done.stdout, name == "planted module")


if __name__ == "__main__":
    unittest.main()
