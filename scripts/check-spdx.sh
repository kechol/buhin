#!/bin/sh
# Every Go source file must start with the SPDX identifier (spec §11.3).
set -eu
missing=$(git ls-files '*.go' | while read -r f; do
	head -n 1 "$f" | grep -q '^// SPDX-License-Identifier: GPL-3.0-only$' || echo "$f"
done)
if [ -n "$missing" ]; then
	echo "missing SPDX identifier:" >&2
	echo "$missing" >&2
	exit 1
fi
