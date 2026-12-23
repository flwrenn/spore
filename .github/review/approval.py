"""Say whether a PR head has the review it needs before it merges. Never write to the forge.

GitHub decides which approvals and objections stand. An objection to this head always counts, however old it is, and so
does a report that CodeRabbit left files out of any commit, because its next review reads only what changed since. An
approval doesn't say which target it is for, so a head that CodeRabbit started to review before its target or history
changed needs a push. The owner's panel stands in only when CodeRabbit was asked and has never finished a review of this
head, or approved it but left files out.
"""

import argparse
import json
import re
import subprocess
import sys
from collections import namedtuple
from datetime import datetime, timedelta, timezone
from enum import Enum
from urllib.parse import urlsplit


class Answer(Enum):
    """Each value is the next step for whoever wants to merge."""

    APPROVED = "Merge if its author asked."
    PANEL_COUNTS = "Merge if its author asked, without waiting for CodeRabbit."
    NEEDS_PANEL = "Run the panel on this head, then check again."
    OWNER_DECIDES = "Stop and let the owner decide."
    FINDINGS = "Resolve what is open. If nothing is open, ask the owner."
    WAITING = "Check again in a few minutes."
    NOT_ASKED = "Request CodeRabbit in the format of step 4 of the guide."
    BLOCKED = "Do not merge."


QUERY = """query($owner: String!, $name: String!, $number: Int!) { repository(owner: $owner, name: $name) {
  nameWithOwner pullRequest(number: $number) {
    state isDraft headRefOid baseRefName reviewDecision author { __typename login }
    latestOpinionatedReviews(first: 100) { pageInfo { hasNextPage } nodes {
      state submittedAt author { __typename login } commit { oid } } } } } }"""
# Each of these can change the diff after a review.
RESETS = {"base_ref_changed", "automatic_base_change_succeeded", "base_ref_force_pushed", "head_ref_force_pushed"}
NOTICE = re.compile(r"<!-- approval_notice_start -->(.*?)<!-- approval_notice_end -->", re.DOTALL)
LEFT_OUT = re.compile(r'^[> ]*\* `[^`\n]+` is excluded by `|Files skipped from |"pathFiltersExcludedFiles":true'
                      r'|Review completed with incomplete coverage|Review coverage is incomplete'
                      r'|Path filters excluded ', re.MULTILINE)
REQUESTS = ("@coderabbitai review", "@coderabbitai full review")
WITHHELD = "CodeRabbit withheld its approval of"
# Minutes. All of 64 past reviews started within three minutes of their request, and 63 within one.
START, FINISH = 3, 30

Pull = namedtuple("Pull", "repo head target author state draft decision verdicts")
Verdict = namedtuple("Verdict", "by state head at")


class GitHub:
    def __init__(self, repo, number):
        self.repo, self.number = repo, number

    def call(self, *args):
        command = ["gh", "api", "--hostname", "github.com", *args]
        return json.loads(subprocess.check_output(command, timeout=60, stderr=subprocess.PIPE))

    def pages(self, path):
        return self.call("--method", "GET", "--paginate", "--slurp", f"repos/{self.repo}/{path}")

    def items(self, path):
        return [item for page in self.pages(f"{path}?per_page=100") for item in page]

    def pull(self):
        owner, _, name = self.repo.partition("/")
        repo = self.call("graphql", "-f", f"owner={owner}", "-f", f"name={name}", "-F", f"number={self.number}",
                         "-f", f"query={QUERY}")["data"]["repository"]
        pr = repo["pullRequest"]
        reviews = pr["latestOpinionatedReviews"]
        if reviews["pageInfo"]["hasNextPage"]:
            raise ValueError("More reviewers than one page holds.")
        verdicts = tuple(Verdict((node["author"]["__typename"], node["author"]["login"]), node["state"],
                                 (node["commit"] or {}).get("oid"), node["submittedAt"])
                         for node in reviews["nodes"] if node["author"])
        author = pr["author"] or {}
        return Pull(repo["nameWithOwner"], pr["headRefOid"], pr["baseRefName"],
                    author["login"] if author.get("__typename") == "User" else None,
                    pr["state"], pr["isDraft"], pr["reviewDecision"], verdicts)

    def posts(self):
        return self.items(f"pulls/{self.number}/reviews"), self.items(f"issues/{self.number}/comments")

    def reset_at(self):
        return max((event["created_at"] for event in self.items(f"issues/{self.number}/timeline")
                    if event["event"] in RESETS), default="")

    def runs(self, sha):
        runs = [run for page in self.pages(f"commits/{sha}/check-runs?filter=all&per_page=100")
                for run in page["check_runs"] if run["app"]["id"] == 347564 and run["name"] == "CodeRabbit"
                and run["started_at"] and not self.for_another_pr(run)]
        return sorted(runs, key=lambda run: (run["started_at"], run["id"]))

    def for_another_pr(self, run):
        # Two PRs can share a head. A failed run links to CodeRabbit's home page and names no PR.
        path = urlsplit(run["details_url"] or "").path
        return path.startswith("/change-stack/") and path != f"/change-stack/{self.repo}/pull/{self.number}"


def before(now, minutes):
    return (now - timedelta(minutes=minutes)).strftime("%Y-%m-%dT%H:%M:%SZ")


def bot_body(record):
    genuine, body = (record["user"] or {}).get("id") == 136622811, record["body"] or ""
    return body.replace("\r\n", "\n") if genuine and body.startswith("<!-- coderabbit-ai-generated:v1 -->") else ""


def text_of(comment):
    """The comment below any quoted note, which agents put on top to say who they are."""
    lines = [line.rstrip() for line in (comment["body"] or "").splitlines()]
    while lines and (not lines[0] or lines[0].startswith(">")):
        lines.pop(0)
    return "\n".join(lines).strip()


def written_by(comment, logins):
    user = comment["user"] or {}
    return user.get("type") == "User" and user.get("login") in logins


def withheld(comments, head=""):
    """When CodeRabbit last withheld its approval of this head, or of any head if none is given, and why."""
    found = []
    for comment in comments:
        for notice in NOTICE.findall(bot_body(comment)):
            why = re.search(r"^\*\*Why:\*\* (.+)$", notice, re.MULTILINE)
            commit = re.search(r"^Commit: `([0-9a-f]{7,40})`\.$", notice, re.MULTILINE)
            named = commit and (not head or head.startswith(commit[1]))
            if "**Automatic approval withheld**" in notice and why and named:
                found.append((comment["updated_at"], why[1]))
    return max(found, default=("", ""))


def decide(pull, reset, reviews, comments, runs, earlier, now):
    head, owner = pull.head, pull.repo.partition("/")[0]
    bot, person = ("Bot", "coderabbitai"), ("User", owner)
    approvals = {by: at for by, state, commit, at in pull.verdicts if state == "APPROVED" and commit == head}
    # An approval doesn't say which target it is for, and it can arrive after its check ended, however that ended.
    outdated = any(run["started_at"] <= reset and run["conclusion"] != "skipped" for run in runs)
    approved = "" if outdated else approvals.get(bot, "")
    mine = approvals.get(person, "")
    accepted = mine if mine > reset and pull.author != owner else ""

    refused_at, why = withheld(comments, head)
    if refused_at and refused_at >= max(approved, accepted):
        return Answer.OWNER_DECIDES, f"{WITHHELD} this head. {why}"
    if outdated and not accepted:
        return Answer.FINDINGS, "CodeRabbit began to review this head before its target or history changed. Push first."
    if any(run["status"] != "completed" and run["started_at"] > before(now, FINISH) for run in runs):
        return Answer.WAITING, "CodeRabbit is still reviewing this head."
    objectors = [by[1] for by, state, *_ in pull.verdicts if state == "CHANGES_REQUESTED" and by in (bot, person)]
    if objectors or pull.decision == "CHANGES_REQUESTED":
        return Answer.FINDINGS, f"A request for changes by {objectors[0] if objectors else 'a reviewer'} still stands."
    if accepted:
        return Answer.APPROVED, f"The owner approved head {head}."

    title = f"Panel review\n\n- Head: `{head}`\n- Target: `{pull.target}`\n\n"
    panel = next((c["html_url"] for c in reversed(comments) if written_by(c, {owner}) and c["created_at"] > reset
                  and f"{text_of(c)}\n\n".startswith(title)), None)
    finished = [run["started_at"] for run in runs if run["conclusion"] == "success"]
    published = [r["submitted_at"] for r in reviews
                 if bot_body(r) and r["commit_id"] == head and r["state"] != "APPROVED"]
    valid = any(started < approved for started in finished)
    if any(at >= approved for at in published) if valid else published or finished:
        return Answer.FINDINGS, "CodeRabbit reviewed this head, and no approval that still counts came after."
    if valid:
        said = "\n".join([*map(bot_body, [*reviews, *comments]),
                          *(run["output"]["summary"] or "" for run in [*earlier, *runs])])
        if not LEFT_OUT.search(said):
            return Answer.APPROVED, f"CodeRabbit approved head {head}."
        reason = "CodeRabbit approved this head but says that it left files out."
    else:
        # An edited comment says nothing about when CodeRabbit was asked.
        asked = max((c["created_at"] for c in comments if written_by(c, {owner, pull.author})
                     and c["updated_at"] == c["created_at"] > reset
                     and text_of(c) in [f"{request}\n\n- Head: `{head}`" for request in REQUESTS]), default=None)
        if not asked:
            return Answer.NOT_ASKED, "Nobody has asked CodeRabbit to review this head."
        if asked > before(now, START):
            return Answer.WAITING, f"CodeRabbit was asked at {asked} and has {START} minutes to start."
        reason = f"CodeRabbit was asked at {asked} and has not reviewed this head."
        # CodeRabbit deletes its notice at the next push. The guide has the agent post this script's line, which stays.
        posted = [c for c in comments if written_by(c, {owner}) and f"OWNER_DECIDES: {WITHHELD}" in text_of(c)]
        if panel and (posted or withheld(comments)[0]):
            return Answer.OWNER_DECIDES, f"{WITHHELD} an earlier head and has not reviewed this one."
    if not panel:
        return Answer.NEEDS_PANEL, reason
    if pull.author != owner:
        return Answer.OWNER_DECIDES, f"{reason} Panel review {panel} covers it, but the owner did not open this PR."
    return Answer.PANEL_COUNTS, f"{reason} Panel review {panel} covers it."


def check(api, expected_head):
    now = datetime.now(timezone.utc)  # Before any request, so a review that starts during this check isn't missed.
    pull = api.pull()
    if pull.repo != api.repo:  # Links and the owner's login are compared exactly.
        return Answer.BLOCKED, f"GitHub calls this repository {pull.repo}. Use that name."
    if pull.state != "OPEN":
        return Answer.BLOCKED, "This PR is closed or merged."
    if pull.draft:
        return Answer.BLOCKED, "This PR is a draft."
    if pull.head != expected_head:
        return Answer.BLOCKED, f"The PR head is now {pull.head}."
    reset = api.reset_at()
    runs, posts = api.runs(pull.head), api.posts()
    commits = [commit["sha"] for commit in api.items(f"pulls/{api.number}/commits")]
    if pull.head not in commits:  # GitHub lists 250 at most.
        return Answer.BLOCKED, "GitHub did not list every commit of this PR."
    earlier = [run for sha in commits if sha != pull.head for run in api.runs(sha)]
    answer = decide(pull, reset, *posts, runs, earlier, now)
    if (api.pull(), api.reset_at(), api.runs(pull.head), api.posts()) != (pull, reset, runs, posts):
        return Answer.BLOCKED, "The PR changed during this check."
    return answer


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("repo", metavar="OWNER/REPO")
    parser.add_argument("number", type=int)
    parser.add_argument("--head", required=True, help="full commit ID you want to merge")
    args = parser.parse_args(argv)
    try:
        answer, reason = check(GitHub(args.repo, args.number), args.head)
    except Exception:  # Data in a shape that this script does not know must never pass.
        answer, reason = Answer.BLOCKED, "Could not read complete GitHub evidence. Check API access and retry."
    print(f"{args.repo}#{args.number} {answer.name}: {reason} {answer.value}")
    return 0 if answer in (Answer.APPROVED, Answer.PANEL_COUNTS) else 1


if __name__ == "__main__":
    sys.exit(main())
