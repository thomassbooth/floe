#!/bin/sh
# Checks every model in specs/ and that each does what the first line of its
# .cfg says: "Expect: holds", or "Expect: breaks RULE" for one that leaves out a
# fix or shows that the model gets somewhere. A model that breaks nothing where it
# should is as wrong as one that fails.
#
# JAVA is the java to run, and TLA2TOOLS_JAR the model checker.
set -eu
cd "$(dirname "$0")/.."

java=${JAVA:-java}
jar=${TLA2TOOLS_JAR:-${XDG_CACHE_HOME:-$HOME/.cache}/tlaplus/tla2tools.jar}

# On a Mac without Java there is a java that only says so.
"$java" -version >/dev/null 2>&1 || {
	echo "make specs needs Java 11 or newer, and there is none. Install it, or set JAVA to one." >&2
	exit 1
}
[ -f "$jar" ] || {
	echo "make specs needs tla2tools.jar from https://github.com/tlaplus/tlaplus/releases," >&2
	echo "at $jar or where TLA2TOOLS_JAR says." >&2
	exit 1
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 130' INT TERM
failed=0
for cfg in specs/*.cfg; do
	name=$(basename "$cfg" .cfg)
	# TripFixed.cfg is of Trip.tla: the longest name that it begins with.
	spec=
	for tla in specs/*.tla; do
		module=$(basename "$tla" .tla)
		case $name in "$module"*) [ ${#module} -le ${#spec} ] || spec=$module ;; esac
	done
	want=$(sed -n '1s/^\\\* Expect: //p' "$cfg")
	if [ -z "$spec" ] || [ -z "$want" ]; then
		echo "$cfg: no model of that name, or its first line is not \"\\* Expect: holds\" or \"\\* Expect: breaks RULE\"" >&2
		failed=1
		continue
	fi
	code=0
	"$java" -XX:+UseParallelGC -cp "$jar" tlc2.TLC -workers auto -metadir "$tmp/$name" -noGenerateSpecTE \
		-config "$cfg" "specs/$spec.tla" >"$tmp/$name.log" 2>&1 || code=$?
	broken=$(sed -n 's/^Error: Invariant \(.*\) is violated.*/\1/p' "$tmp/$name.log" | head -n 1)
	if [ "$code" -eq 0 ]; then
		got=holds
	elif [ "$code" -eq 12 ] && [ -n "$broken" ]; then
		got="breaks $broken"
	else
		got="fails with code $code"
	fi
	if [ "$got" = "$want" ]; then
		echo "ok    $name $got"
		continue
	fi
	failed=1
	echo "FAIL  $name $got, but its first line expects: $want"
	tail -n 40 "$tmp/$name.log"
done
exit "$failed"
