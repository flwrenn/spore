import json
import re
import subprocess
from dataclasses import dataclass
from functools import cache
from urllib.parse import quote, urlsplit


REPO = "flwrenn/spore"


@dataclass(frozen=True)
class Revision:
    head: str
    target: str
    base: str
    draft: bool


class UnverifiableRange(ValueError):
    pass


class GitHub:
    def __init__(self, repo: str, number: int):
        if repo != REPO:
            raise ValueError(f"this verifier checks only {REPO}")
        self.repo = repo
        self.number = number

    def get(self, path, *, pages=False):
        command = ["gh", "api", "--hostname", "github.com", "--method", "GET"]
        if pages:
            command.extend(["--paginate", "--slurp"])
        command.append(f"repos/{self.repo}/{path}")
        return json.loads(subprocess.check_output(command, timeout=60, stderr=subprocess.PIPE))

    def revision(self):
        pr = self.get(f"pulls/{self.number}")
        target = pr["base"]["ref"]
        if pr["state"] == "closed":
            base = pr["base"]["sha"]
        else:
            ref = self.get(f"git/ref/heads/{quote(target)}")
            tip = ref.get("object") or {}
            base = tip.get("sha")
            if (ref.get("ref") != f"refs/heads/{target}" or tip.get("type") != "commit"
                    or not re.fullmatch(r"[0-9a-f]{40}", base or "")):
                raise ValueError("could not verify the current target commit")
        return Revision(pr["head"]["sha"], target, base, pr["draft"])

    def items(self, path):
        for page in self.get(f"{path}?per_page=100", pages=True):
            yield from page

    def reset_at(self):
        resets = {"base_ref_changed", "head_ref_force_pushed"}
        return max((event["created_at"] for event in self.items(f"issues/{self.number}/timeline")
                    if event["event"] in resets), default="")

    def reports(self):
        yield from self.items(f"pulls/{self.number}/reviews")
        yield from self.comments()

    def comments(self):
        return self.items(f"issues/{self.number}/comments")

    def can_write(self, login, user_id):
        if login == self.repo.partition("/")[0]:
            return True
        try:
            result = self.get(f"collaborators/{quote(login, safe='')}/permission")
        except (OSError, subprocess.SubprocessError, ValueError):
            return False
        return (isinstance(result, dict) and result.get("permission") in ("write", "admin")
                and isinstance(result.get("user"), dict) and result["user"].get("id") == user_id)

    def runs(self, sha):
        path = f"commits/{sha}/check-runs?filter=all&per_page=100"
        for page in self.get(path, pages=True):
            for run in page["check_runs"]:
                if (run["app"]["id"] == 347564 and run["name"] == "CodeRabbit"
                        and run["head_sha"] == sha and self.for_this_pr(run)):
                    yield run

    def for_this_pr(self, run):
        # The PR list can be empty, including for successful no-findings reviews.
        link = urlsplit(run.get("details_url") or "")
        return (link.scheme == "https" and link.netloc == "app.coderabbit.ai"
                and link.path == f"/change-stack/{self.repo}/pull/{self.number}")

    @cache
    def compare(self, base, head):
        return self.get(f"compare/{base}...{head}")

    def complete_comparison(self, base, head):
        result = self.compare(base, head)
        if len(result["files"]) >= 300:
            raise UnverifiableRange("the comparison may have truncated files")
        return result

    def history(self, revision):
        diff = self.complete_comparison(revision.base, revision.head)
        commits = [item["sha"] for item in diff["commits"]]
        if len(commits) != diff["ahead_by"] or not commits or commits[-1] != revision.head:
            raise UnverifiableRange("incomplete PR history")
        return diff["merge_base_commit"]["sha"], commits

    def is_target_range(self, start, end, target, merge_base):
        if start != target and self.compare(start, target)["merge_base_commit"]["sha"] != start:
            return False
        return self.compare(start, end)["merge_base_commit"]["sha"] == merge_base

    def files(self, start, end):
        diff = self.complete_comparison(start, end)
        if diff["merge_base_commit"]["sha"] != start:
            raise UnverifiableRange("review range is not ancestral")
        paths = set()
        for item in diff["files"]:
            paths.add(item["filename"])
            if item["status"] == "renamed":
                paths.add(item["previous_filename"])
        return paths
