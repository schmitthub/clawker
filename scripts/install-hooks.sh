#!/usr/bin/env bash
#
# install-hooks.sh — Install prek git hooks for all CI quality gates.
#
# Usage: bash scripts/install-hooks.sh
#
set -euo pipefail

# ── Verify git repo ──────────────────────────────────────────────────────────
REPO_ROOT=$(git rev-parse --show-toplevel 2>/dev/null) || {
    echo "Error: not inside a git repository." >&2
    exit 1
}

# ── Check mise is installed ──────────────────────────────────────────────────
# mise.toml sets the version of prek and of each tool that a hook runs.
if ! command -v mise >/dev/null 2>&1; then
    echo "Error: mise is not installed." >&2
    echo "" >&2
    echo "Install with one of:" >&2
    echo "  brew install mise" >&2
    echo "  curl https://mise.run | sh" >&2
    exit 1
fi

# ── Install hooks ────────────────────────────────────────────────────────────
cd "$REPO_ROOT"
mise install
# --force replaces any hook script left behind by another manager (pre-commit).
mise exec -- prek install --force

echo ""
echo "prek hooks installed. They will run automatically on 'git commit'."
echo ""
echo "Useful commands:"
echo "  mise exec -- prek run --all-files            Run all hooks against entire repo"
echo "  mise exec -- prek run gitleaks --all-files   Run a single hook"
echo "  make pre-commit                 Alias for run --all-files"
echo "  git commit --no-verify          Skip hooks (emergency only)"
