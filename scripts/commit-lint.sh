#!/bin/sh
# Checks commit messages against the format in CONTRIBUTING.md. Rally has the same script with its own scopes.
#   scripts/commit-lint.sh --file <message-file>   one message, as the commit-msg hook passes it
#   scripts/commit-lint.sh <revision-range>         every commit in the range, as CI runs it
set -eu

pattern='^(feat|fix|test|docs|refactor|perf|style|build|ci|chore)(\([a-z0-9][a-z0-9_-]*\))?!?: (\[security\] )?[a-z]'
failed=0

check() { # <label> <subject> <second line>
	case $2 in 'Revert "'*) return ;; esac # Git and GitHub write this title, and a revert can be urgent
	problem=
	length=$(($(printf %s "$2" | wc -m))) # ${#2} counts bytes in the shell that CI uses
	if ! printf '%s\n' "$2" | grep -Eq "$pattern"; then
		problem="needs 'type(scope): subject' with a lowercase subject and scope; types: feat fix test docs refactor perf style build ci chore"
	elif [ "$length" -gt 72 ]; then
		problem="subject is $length characters, the limit is 72"
	elif [ -n "$3" ]; then
		problem="leave a blank line between the subject and the body"
	fi
	if [ -n "$problem" ]; then
		echo "$1: $problem" >&2
		echo "    $2" >&2
		failed=1
	fi
}

if [ "${1-}" = --file ]; then
	lines=$(sed -e '/^# ------------------------ >8 ------------------------$/,$d' -e '/^#/d' "$2")
	subject=$(printf '%s\n' "$lines" | sed -n 1p)
	case $subject in
	'fixup! '* | 'squash! '* | 'amend! '*) exit 0 ;; # folded away by the autosquash rebase before pushing
	esac
	check "commit message" "$subject" "$(printf '%s\n' "$lines" | sed -n 2p)"
else
	range=${1:?usage: commit-lint.sh --file <message-file> | <revision-range>}
	merges=$(git rev-list --merges "$range" --)
	commits=$(git rev-list --no-merges "$range" --)
	for sha in $merges; do
		echo "$(git log -1 --format='%h %s' "$sha"): merge commits do not land; rebase onto main instead" >&2
		failed=1
	done
	for sha in $commits; do
		check "$(git rev-parse --short "$sha")" "$(git log -1 --format=%s "$sha")" "$(git log -1 --format=%B "$sha" | sed -n 2p)"
	done
fi

exit $failed
