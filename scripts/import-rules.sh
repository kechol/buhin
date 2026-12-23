#!/bin/sh
# Convert a webappanalyzer checkout into rules/imported/ and rules/categories.yaml,
# record the source commit in NOTICE, rebuild the embedded pack (spec §6.6, §6.7) and
# regenerate docs/rule-reference.md, which lists the categories.
# Usage: scripts/import-rules.sh <webappanalyzer-checkout>
# Exits with 0 and changes nothing else when the conversion is unchanged.
set -eu
src=${1:?usage: scripts/import-rules.sh <webappanalyzer-checkout>}
commit=$(git -C "$src" rev-parse HEAD)
date=$(git -C "$src" log -1 --format=%cs)

go run ./cmd/buhin rules import --from wappalyzer "$src" --out rules/imported --commit "$commit"

if [ -z "$(git status --porcelain -- rules/imported rules/categories.yaml)" ]; then
	echo "imported rules unchanged at $commit"
	exit 0
fi

tmp=$(mktemp)
awk -v line="  Source commit: $commit ($date)" '
	/^  Source commit: / { print line; next }
	{ print }
' NOTICE >"$tmp"
cat "$tmp" >NOTICE
rm -f "$tmp"

# The build also fails when a patch in rules/patches/ no longer applies.
go run ./cmd/buhin rules build rules --out rules/pack.json.gz
go test ./cmd/buhin -run TestRuleReference -update
echo "imported rules updated to $commit ($date)"
