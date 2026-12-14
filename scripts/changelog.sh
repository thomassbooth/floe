#!/bin/sh
# Writes CHANGELOG.md from the notes of every published GitHub release,
# newest first. The release workflow runs it after each release and commits
# the result, so the file is never edited by hand. Needs gh, signed in, and
# jq. Usage: scripts/changelog.sh [file]
set -eu

out=${1:-CHANGELOG.md}
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT

# Each release's notes become one section. The notes' own "What's Changed"
# heading and "Full Changelog" link add nothing here, and their other
# second-level headings, such as "New Contributors", move down a level to
# sit under the release.
gh api --paginate --slurp 'repos/{owner}/{repo}/releases' | jq -r '
  [.[][] | select(.draft | not)]
  | sort_by(.published_at) | reverse
  | "# Changelog\n\nWhat changed in each release of floe. This file is generated from the\nGitHub release notes; do not edit it by hand.\n",
    (.[] | "## [\(.tag_name)](\(.html_url)) - \(.published_at[:10])\n\n" + (
      (.body // "")
      | gsub("\r"; "")
      | split("\n")
      | map(select(test("^## What.s Changed\\s*$|^\\*\\*Full Changelog\\*\\*") | not))
      | map(if startswith("## ") then "#" + . else . end)
      | join("\n")
      | gsub("^\\s+|\\s+$"; "")
      | if . == "" then "No notes." else . end
    ) + "\n")
' > "$tmp"
mv "$tmp" "$out"
trap - EXIT
