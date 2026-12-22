"""Extract a CodeRabbit review range."""

import json
import re
from dataclasses import dataclass
from datetime import datetime


@dataclass(frozen=True)
class Review:
    start: str
    end: str
    paths: frozenset[str]
    at: str

    def covers(self, required):
        return required <= self.paths


RANGE = re.compile(
    r"^Reviewing files that changed from the base of the PR and between "
    r"([0-9a-f]{40}) and ([0-9a-f]{40})\.$", re.MULTILINE
)
FILES = re.compile(
    r"Files selected for processing: ([0-9]+)(?:</strong>)?</summary>\s*"
    r"<dl>\s*<dd>\s*<br>\s*((?:\* `[^`\n]+`\n)+)\s*</dd>"
)


def _walkthrough(body: str) -> tuple[str, str] | None:
    if "auto-generated comment: skip review by coderabbit.ai" in body:
        return None
    start, end = "<!-- recent_review_start -->", "<!-- recent_review_end -->"
    if body.count(start) != 1 or body.count(end) != 1:
        return None
    coverage = re.findall(r"^<!-- final_review_risk_coverage:(.+) -->$", body, re.MULTILINE)
    if len(coverage) != 1:
        return None
    try:
        marker = json.loads(coverage[0])
    except (ValueError, RecursionError):
        return None
    if not isinstance(marker, dict) or marker.get("kind") != "reviewed":
        return None
    commit = marker.get("coveredCommitId")
    if not isinstance(commit, str) or marker.get("sourceCommitId") != commit:
        return None
    return body.partition(end)[0].partition(start)[2], commit


def is_bot(user):
    return (isinstance(user, dict) and user.get("id") == 136622811
            and user.get("login") == "coderabbitai[bot]" and user.get("type") == "Bot")


def _bot_body(record: dict) -> str | None:
    if not isinstance(record, dict) or not is_bot(record.get("user")):
        return None
    app = record.get("performed_via_github_app")
    if app is not None and (not isinstance(app, dict) or app.get("id") != 347564):
        return None
    body = record.get("body")
    if (not isinstance(body, str) or not body.startswith("<!-- coderabbit-ai-generated:v1 -->")
            or "<!-- This is an auto-generated comment: review in progress by coderabbit.ai -->" in body):
        return None
    return body.replace("\r\n", "\n")


def valid_time(at):
    if not isinstance(at, str) or len(at) != 20:
        return False
    try:
        datetime.strptime(at, "%Y-%m-%dT%H:%M:%SZ")
    except ValueError:
        return False
    return True


@dataclass(frozen=True)
class FallbackReview:
    comment_id: int
    head: str
    target: str
    merge_base: str
    login: str
    user_id: int


def parse_fallback(comment, reset) -> FallbackReview | None:
    if not isinstance(comment, dict) or "commit_id" in comment or type(comment.get("id")) is not int:
        return None
    created = comment.get("created_at")
    body = comment.get("body")
    if (not isinstance(body, str) or body.partition("\n")[0].rstrip() != "Fallback review"
            or not valid_time(created) or created <= reset):
        return None
    user = comment.get("user")
    if (not isinstance(user, dict) or user.get("type") != "User" or type(user.get("id")) is not int
            or not isinstance(user.get("login"), str) or not user["login"]):
        return None
    aliases = {"head sha": "head", "target branch": "target", "merge base sha": "merge base"}
    fields = {}
    for line in body.splitlines():
        if fields and not line.strip():
            break
        name, _, value = line.lstrip(" -*\t").partition(":")
        name = name.lower()
        name = aliases.get(name, name)
        if name not in ("head", "target", "merge base"):
            continue
        if name in fields:
            return None
        value = value.strip()
        fields[name] = value[1:-1] if value.startswith("`") and value.endswith("`") else value
    if len(fields) != 3:
        return None
    return FallbackReview(comment["id"], fields["head"], fields["target"], fields["merge base"],
                          user["login"], user["id"])


def parse_review(record: dict) -> Review | None:
    body = _bot_body(record)
    if not body:
        return None
    if "commit_id" in record:
        if record.get("state") not in ("COMMENTED", "APPROVED", "CHANGES_REQUESTED"):
            return None
        expected, at = record["commit_id"], record.get("submitted_at")
    else:
        recent = _walkthrough(body)
        if not recent:
            return None
        body, expected = recent
        at = record.get("updated_at")

    ranges = list(RANGE.finditer(body))
    if len(ranges) != 1 or body.count("Files selected for processing:") != 1:
        return None
    if "Files skipped" in body:
        return None
    start, end = ranges[0].groups()
    selected = FILES.search(body, ranges[0].end())
    if not selected or start == end or end != expected:
        return None
    paths = [line[3:-1] for line in selected[2].rstrip("\n").split("\n")]
    if str(len(paths)) != selected[1] or len(paths) != len(set(paths)):
        return None
    if not valid_time(at):
        return None
    return Review(start, end, frozenset(paths), at)
