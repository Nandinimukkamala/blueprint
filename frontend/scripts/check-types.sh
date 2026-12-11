#!/bin/sh
# Fails when src/api/schema.ts is not what openapi.yaml generates (run `npm run types` to refresh).
set -e
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
npx openapi-typescript ../backend/internal/httpapi/openapi.yaml -o "$tmp" >/dev/null
diff -q "$tmp" src/api/schema.ts >/dev/null || { echo "src/api/schema.ts is out of date: run npm run types" >&2; exit 1; }
