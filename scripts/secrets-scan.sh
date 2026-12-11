#!/bin/sh
# Looks for key-shaped strings and for the actual secret values from .env anywhere in the tree that would be committed.
# Skips .env itself, the data and cache folders, node_modules and build output. Exit 1 on any hit.
cd "$(dirname "$0")/.." || exit 2
EXCL='--exclude-dir=.data --exclude-dir=.cache --exclude-dir=node_modules --exclude-dir=dist --exclude-dir=test-results --exclude-dir=playwright-report --exclude=.env --exclude=package-lock.json --exclude=go.sum'
fail=0
# shape of well-known keys: Google API key, OpenAI/Anthropic style, private key blocks, AWS access key id, bearer-looking JWTs
if grep -rnE $EXCL 'AIza[0-9A-Za-z_-]{35}|sk-[A-Za-z0-9_-]{20,}|-----BEGIN [A-Z ]*PRIVATE KEY-----|AKIA[0-9A-Z]{16}|eyJ[A-Za-z0-9_-]{15,}\.eyJ[A-Za-z0-9_-]{15,}\.' . ; then fail=1; fi
# the real values from .env (only values of 8+ characters, so "postgres"-style defaults do not match everything)
if [ -f .env ]; then
  for k in LLM_API_KEY JWT_SECRET POSTGRES_PASSWORD; do
    v=$(grep -E "^$k=" .env | head -1 | cut -d= -f2-)
    [ "${#v}" -ge 8 ] || continue
    hits=$(grep -rnlF $EXCL -e "$v" .)
    if [ -n "$hits" ]; then echo "[$k value] found in: $hits"; fail=1; fi
  done
fi
if [ $fail = 0 ]; then echo "secrets scan: nothing found"; else echo "secrets scan: FOUND something above" >&2; exit 1; fi
