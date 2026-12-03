#!/usr/bin/env bash
# Checks the `shared` part in .github/workflows/detect.yml against the Go
# import graph. The control plane and clawkerd parts must not import, directly
# or through another package, a package of the `cli` part: such a package
# belongs in `shared`, or a change to it runs only the CLI tests.
#
# Usage: scripts/check-ci-shared.sh   (needs bash, go, python3; the go:embed
# binaries and bpf2go bindings must be built, as for the unit tests)
set -euo pipefail
cd "$(dirname "$0")/.."

module=$(go list -m)

# Directories of the `shared` part: its `go` filter key in detect.yml.
shared=$(python3 - <<'EOF'
import re
s = open(".github/workflows/detect.yml").read()
i = s.index("      - name: Part shared\n")
block = s[i:s.index("            files:\n", i)]
print("\n".join(re.findall(r"- '([^']+)/\*\*/\*\.go'", block)))
EOF
)
[ -n "$shared" ] || { echo "no directories found for the shared part in detect.yml" >&2; exit 1; }

# Packages of the daemon parts (GO_PATTERNS of controlplane and clawkerd).
daemons="./controlplane/... ./internal/controlplane/... ./internal/dnsbpf/... ./cmd/clawkercp/...
  ./cmd/coredns-clawker/... ./cmd/bpffs-delegate/... ./cmd/idmap-mount/...
  ./clawkerd/... ./internal/clawkerd/... ./cmd/clawkerd/..."

# First-party packages they build and test with, outside their own parts
# and outside `api` (a part of its own that lists them as dependents).
# shellcheck disable=SC2086 # the patterns are separate words
deps=$(go list -deps -test $daemons \
  | sed -n "s|^$module/||p" | sed 's| \[.*||' | grep -v '\.test$' | sort -u \
  | grep -vE '^(controlplane|clawkerd|api|cmd)(/|$)|^internal/(controlplane|dnsbpf|clawkerd)(/|$)' || true)

fail=0
while read -r pkg; do
  [ -n "$pkg" ] || continue
  ok=false
  while read -r dir; do
    case "$pkg/" in "$dir"/*) ok=true; break ;; esac
  done <<<"$shared"
  if [ "$ok" = false ]; then
    echo "FAIL: a daemon part imports $pkg, which is not in the shared part of detect.yml"
    fail=1
  fi
done <<<"$deps"

# A shared directory that no daemon part imports is CLI-only: it would run
# the daemon tests for nothing.
while read -r dir; do
  if ! grep -qE "^$dir(/|$)" <<<"$deps"; then
    echo "FAIL: $dir is in the shared part of detect.yml, but no daemon part imports it"
    fail=1
  fi
done <<<"$shared"

[ "$fail" -eq 0 ] && echo "ok   shared part matches the import graph ($(wc -l <<<"$shared") directories)"
exit "$fail"
