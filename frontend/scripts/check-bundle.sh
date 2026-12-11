#!/bin/sh
# Fails when the entry chunk (dist/assets/index-*.js, built first) is more than 10% over scripts/bundle-baseline.txt.
# Re-record the baseline (and say why in specs/DECISIONS.md) only when growth is intended.
set -e
base=$(cat scripts/bundle-baseline.txt)
size=$(cat dist/assets/index-*.js | wc -c)
limit=$((base * 110 / 100))
echo "entry chunk: $size B (baseline $base, limit $limit)"
[ "$size" -le "$limit" ] || { echo "entry chunk grew more than 10% over the baseline" >&2; exit 1; }
