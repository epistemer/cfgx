#!/bin/sh
# Rewrites ../store-v0.3.1.json: a store written by cfgx v0.3.1, the last
# release with JSON records (format 1), as raw bucket contents. Needs git
# and Go; run it from anywhere.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'git -C "$here" worktree remove --force "$tmp/v" 2>/dev/null; rm -rf "$tmp"' EXIT
git -C "$here" worktree add --detach "$tmp/v" v0.3.1
cp "$here/dump_test.go.txt" "$tmp/v/store/dump_test.go"
(cd "$tmp/v" && DUMP_OUT="$here/../store-v0.3.1.json" go test ./store -run '^TestDumpV1$' -count=1)
