package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrNotInProject is returned when the current working directory is not within
// any registered project root. Callers branch on errors.Is(err, ErrNotInProject)
// to degrade gracefully (e.g. default to empty ignore patterns, disable walk-up).
var ErrNotInProject = errors.New("current directory is not within a configured project root")

// resolveRootPath normalizes a path for project-root identity comparison:
// absolute, then symlink-resolved (e.g. macOS /var → /private/var) — the same
// resolution the registry facade applies when answering "is this root mine?".
// EvalSymlinks fails on paths that do not exist (a registered root may have
// been deleted from disk); fall back to the cleaned absolute path deliberately
// so stale entries still compare by their recorded form.
func resolveRootPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = filepath.Clean(path)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return abs
	}
	return resolved
}

// deepestAncestorRoot picks the registered root that is the deepest ancestor of
// resolvedCwd, all comparisons in symlink-resolved space. It returns the
// resolved-space root, resolvedCwd's path relative to it, and whether any entry
// matched at all.
func deepestAncestorRoot(entries []ProjectEntry, resolvedCwd string) (string, string, bool) {
	var bestMatch, bestRel string
	found := false
	for _, p := range entries {
		// Skip blank roots: resolveRootPath would anchor them at the process
		// working directory via filepath.Abs and spuriously match everything.
		if strings.TrimSpace(p.Root) == "" {
			continue
		}
		root := resolveRootPath(p.Root)
		rel, relErr := filepath.Rel(root, resolvedCwd)
		if relErr != nil {
			continue
		}
		// rel escaping the root ("..", "../x") means resolvedCwd is outside it;
		// "." (root == cwd) and any forward path are ancestors.
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if !found || len(root) > len(bestMatch) {
			bestMatch, bestRel, found = root, rel, true
		}
	}
	return bestMatch, bestRel, found
}

// ResolveRoot reads the project registry and returns the deepest registered
// project root that is an ancestor of cwd. cwd is cleaned and
// symlink-normalized here, so callers may pass it as-is. Callers pass the
// result to config.NewConfig to bound project-config walk-up.
//
// A missing or empty registry yields no match. cwd and each registered root
// are compared via resolveRootPath so a root registered through a symlink
// matches its real path (and vice versa). The returned root is always
// expressed in cwd's own path form — a string-ancestor of the cwd the caller
// navigates from — so it stays a valid walk-up anchor even when os.Getwd
// reports a logical, symlinked path (e.g. macOS /tmp). Returns
// ErrNotInProject when cwd is not within any registered project root,
// including when a depth-changing symlink leaves the logical cwd with no
// project ancestor in its own path form.
func (r *registryImpl) ResolveRoot(cwd string) (string, error) {
	cwd = filepath.Clean(cwd)

	entries, err := r.Projects()
	if err != nil {
		return "", err
	}

	// A recorded worktree is part of its project, but its directory is not
	// below the project root. For a cwd inside it, the worktree directory is
	// the root.
	for _, p := range entries {
		for _, wt := range p.Worktrees {
			var asRoot ProjectEntry
			asRoot.Root = wt.Path
			entries = append(entries, asRoot)
		}
	}

	bestMatch, bestRel, found := deepestAncestorRoot(entries, resolveRootPath(cwd))
	if !found {
		return "", ErrNotInProject
	}
	if bestRel == "." {
		return cwd, nil
	}

	// Map the resolved-space match back into cwd's own path form by stripping
	// rel's components, so the returned anchor is an ancestor of the cwd the
	// caller navigates from.
	derived := cwd
	for range strings.Split(bestRel, string(filepath.Separator)) {
		derived = filepath.Dir(derived)
	}
	// An intra-tree directory symlink can change component depth between the
	// logical and resolved forms; verify the derived anchor still resolves to
	// the matched root. When it does not, the contract — a root expressed in
	// cwd's own path form that is a string-ancestor of cwd — cannot be met:
	// returning the resolved-space match would hand callers an anchor that is
	// not an ancestor of their logical cwd and breaks config walk-up. Through
	// a depth-changing symlink the logical cwd's ancestry genuinely does not
	// contain the project tree, so "not in a project" is the honest answer
	// (matching what plain string comparison of the logical paths would say).
	if resolveRootPath(derived) == bestMatch {
		return derived, nil
	}
	return "", ErrNotInProject
}

// CurrentRoot resolves the project root for the current working directory.
// Returns ErrNotInProject (via ResolveRoot) when CWD is not within any
// registered project root, so callers can branch on
// errors.Is(err, ErrNotInProject) without masking real errors.
func (r *registryImpl) CurrentRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("project: getting current working directory: %w", err)
	}
	return r.ResolveRoot(cwd)
}

// indexOfWorktree returns the index of the entry that records a worktree at
// path, or -1.
func indexOfWorktree(entries []ProjectEntry, path string) int {
	resolved := resolveRootPath(path)
	for i, entry := range entries {
		for _, wt := range entry.Worktrees {
			if strings.TrimSpace(wt.Path) != "" && resolveRootPath(wt.Path) == resolved {
				return i
			}
		}
	}
	return -1
}

// MainRoot returns the root of the project that owns checkout. checkout is a
// result of ResolveRoot: a registered root, or the directory of a recorded
// worktree. A registered root is returned as given. For a worktree, the
// result is the root of its project: the project files (clawker.yaml, the
// ignore file, the .git directory) are there, not in the worktree. A
// directory that is a registered root and also a recorded worktree is a root.
// An empty or unknown checkout is returned as given.
func MainRoot(reg Registry, checkout string) (string, error) {
	if checkout == "" {
		return "", nil
	}
	entries, err := reg.Projects()
	if err != nil {
		return "", fmt.Errorf("reading project registry: %w", err)
	}
	if indexOfRoot(entries, checkout) >= 0 {
		return checkout, nil
	}
	if i := indexOfWorktree(entries, checkout); i >= 0 {
		return entries[i].Root, nil
	}
	return checkout, nil
}
