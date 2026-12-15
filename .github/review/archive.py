import base64
import hashlib
import json
import os
import re
from dataclasses import dataclass
from itertools import islice
from pathlib import Path

from coverage_policy import EXCLUSIONS
from evidence import LockSkip, Review, is_bot, parse_evidence, valid_time


PREFIX = "CodeRabbit-v1 "
WORKFLOW = ".github/workflows/review-evidence.yml"


def path_digest(paths):
    return hashlib.sha256(json.dumps(sorted(paths), separators=(",", ":")).encode()).hexdigest()


@dataclass(frozen=True)
class ArchivedReview:
    start: str
    end: str
    digest: str
    at: str

    def covers(self, required):
        return self.digest == path_digest(required)


def capture(event):
    issue, comment = event["issue"], event["comment"]
    repo = event["repository"]["full_name"]
    if (repo not in EXCLUSIONS or event["action"] not in ("created", "edited") or not issue.get("pull_request")
            or not is_bot(event.get("sender")) or "commit_id" in comment):
        return None
    record = parse_evidence(comment, repo)
    if not record:
        return None
    start = digest = None
    if isinstance(record, Review):
        start = record.start
        digest = path_digest(record.paths - EXCLUSIONS[repo])
    data = [repo, issue["number"], record.at, start, record.end, digest]
    return PREFIX + base64.b64encode(json.dumps(data, separators=(",", ":")).encode()).decode()


def decode(message, api):
    try:
        data = json.loads(base64.b64decode(message.removeprefix(PREFIX), validate=True))
    except (ValueError, RecursionError):
        return None
    if not isinstance(data, list) or len(data) != 6:
        return None
    repo, number, at, start, end, digest = data
    if (repo != api.repo or type(number) is not int or number != api.number
            or not valid_time(at) or not isinstance(end, str) or not re.fullmatch("[0-9a-f]{40}", end)):
        return None
    if start is None and digest is None and repo == "flwrenn/rally":
        return LockSkip(end, at)
    if (not isinstance(start, str) or not re.fullmatch("[0-9a-f]{40}", start) or start == end
            or not isinstance(digest, str) or not re.fullmatch("[0-9a-f]{64}", digest)):
        return None
    return ArchivedReview(start, end, digest, at)


def matching_runs(api, get):
    query = "actions/runs?event=issue_comment&branch=main&status=success&per_page=100"
    for page in range(1, 11):
        result = get(f"{query}&page={page}")
        if not isinstance(result, dict):
            return
        runs = result["workflow_runs"]
        for run in runs:
            if (run["path"] == WORKFLOW and run["event"] == "issue_comment" and run["head_branch"] == "main"
                    and run["status"] == "completed" and run["conclusion"] == "success"
                    and run["repository"]["full_name"] == api.repo
                    and (run.get("head_repository") or {}).get("full_name") == api.repo
                    and run["display_title"] == f"CodeRabbit evidence for PR {api.number}"
                    and is_bot(run.get("actor"))):
                yield run
        if len(runs) < 100:
            return


def archived(api, get):
    for run in islice(matching_runs(api, get), 25):
        result = get(f"actions/runs/{run['id']}/jobs")
        if result is None or result["total_count"] != 1 or len(result["jobs"]) != 1:
            continue
        job = result["jobs"][0]
        if (job["run_id"] != run["id"] or job["head_sha"] != run["head_sha"]
                or job["name"] != "Archive CodeRabbit evidence"
                or job["status"] != "completed" or job["conclusion"] != "success"):
            continue
        url = f"https://api.github.com/repos/{api.repo}/check-runs/"
        match = re.fullmatch(re.escape(url) + r"([1-9][0-9]*)", job.get("check_run_url") or "")
        if not match:
            continue
        annotations = get(f"check-runs/{match[1]}/annotations?per_page=100")
        if annotations is None:
            continue
        notices = [a["message"] for a in annotations if a["annotation_level"] == "notice"
                   and a["message"].startswith(PREFIX)]
        if len(notices) == 1 and (record := decode(notices[0], api)):
            yield record


if __name__ == "__main__":
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text())
    if message := capture(event):
        print(f"::notice::{message}")
