#!/bin/sh
# Compare the speed of the floe in this directory with that of another commit,
# by default origin/main. Fails if this one is slower.
set -eu

base=${1:-origin/main}
commit=$(git rev-parse --verify --quiet "$base^{commit}") || {
	echo "bench: no such commit: $base" >&2
	exit 1
}

dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
trap 'exit 1' HUP INT TERM

mkdir "$dir/src"
git archive "$commit" | tar -x -C "$dir/src"
(cd "$dir/src" && go build -o "$dir/floe" ./cmd/floe)

echo "Before: $(git log -1 --format='%h %s' "$commit")"
echo "After:  this directory"
echo "Takes about a minute. Leave the machine alone meanwhile."
failed=0
FLOE_BENCH_BASE="$dir/floe" go test -count=1 -v -run '^TestBench$' ./e2e >"$dir/log" 2>&1 || failed=1
if grep -q '^Median of' "$dir/log"; then
	sed -n '/^Median of/,/^---/p' "$dir/log" | sed '$d'
else
	cat "$dir/log"
fi
exit "$failed"
