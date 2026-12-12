// Package git provides Git repository operations, including worktree management.
//
// This is a Tier 1 (Leaf) package:
//   - It imports ONLY stdlib and go-git packages
//   - It does NOT import any internal packages
//   - Directory/layout concerns are provided by caller interfaces
//
// The package follows the Facade pattern with domain-specific sub-managers:
//   - GitManager is the top-level facade owning the repository
//   - WorktreeManager handles linked worktree operations
//
// Dependency Inversion: GitManager defines WorktreeDirProvider, implemented by
// callers so this package stays independent of external config/layout concerns.
package git

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	gogit "github.com/go-git/go-git/v6"
	gogitconfig "github.com/go-git/go-git/v6/config"
	"github.com/go-git/go-git/v6/plumbing"
	gogitstorer "github.com/go-git/go-git/v6/plumbing/storer"
)

var (
	// ErrNotRepository is returned when the path is not inside a git repository.
	ErrNotRepository = errors.New("not a git repository")

	// ErrBranchNotFound is returned when a branch ref does not exist.
	ErrBranchNotFound = errors.New("branch not found")

	// ErrBranchNotMerged is returned when a branch has commits not reachable from HEAD.
	ErrBranchNotMerged = errors.New("branch not fully merged")

	// ErrIsCurrentBranch is returned when attempting to delete the currently checked-out branch.
	ErrIsCurrentBranch = errors.New("cannot delete the currently checked out branch")

	// ErrBranchAlreadyExists is returned when creating a branch that already exists.
	ErrBranchAlreadyExists = errors.New("branch already exists")

	// ErrAmbiguousRemoteBranch is returned when a branch name matches remote-tracking
	// refs in more than one remote and checkout.defaultRemote does not disambiguate.
	ErrAmbiguousRemoteBranch = errors.New("branch matches multiple remotes")

	// ErrExplicitRemoteRef is returned when a worktree branch name is itself an
	// explicit remote-tracking ref (e.g. "origin/foo" where the ref exists).
	// Native git would detach HEAD there, which clawker's branch-keyed worktrees
	// do not support; the caller is steered to the bare name or colon-base form.
	ErrExplicitRemoteRef = errors.New("branch name is a remote-tracking ref")

	// ErrBranchAlreadyCheckedOut is returned when a worktree is requested for a
	// branch that is already checked out elsewhere (the repo root checkout or
	// another linked worktree). Native `git worktree add` refuses this; go-git's
	// experimental worktree package does not, so SetupWorktree enforces it.
	ErrBranchAlreadyCheckedOut = errors.New("branch is already checked out in another worktree")

	// ErrGitdirNotRegularFile is returned when the gitdir pointer of a
	// worktree is not a small regular file.
	ErrGitdirNotRegularFile = errors.New("worktree gitdir pointer is not a small regular file")
)

// maxGitdirPointerSize is the largest gitdir pointer that is read: one path.
const maxGitdirPointerSize = 8192

// GitManager is the top-level facade for git operations.
// It owns the repository handle and provides access to domain-specific sub-managers.
type GitManager struct {
	repo     *gogit.Repository
	repoRoot string

	worktrees    *WorktreeManager
	worktreeErr  error     // cached error from worktree manager initialization
	worktreeOnce sync.Once // ensures single initialization of worktree manager
}

// NewGitManager opens the git repository containing the given path.
// It walks up the directory tree to find the repository root.
//
// Returns ErrNotRepository (wrapped) if path is not inside a git repository.
func NewGitManager(path string) (*GitManager, error) {
	// PlainOpenWithOptions with DetectDotGit walks up to find the repo
	repo, err := gogit.PlainOpenWithOptions(path, &gogit.PlainOpenOptions{
		DetectDotGit: true,
	})
	if err != nil {
		if errors.Is(err, gogit.ErrRepositoryNotExists) {
			return nil, fmt.Errorf("%w: %s", ErrNotRepository, path)
		}
		return nil, fmt.Errorf("opening repository at %s: %w", path, err)
	}

	// Get the repository root from the worktree filesystem
	wt, err := repo.Worktree()
	if err != nil {
		return nil, fmt.Errorf("getting worktree: %w", err)
	}
	repoRoot := wt.Filesystem().Root()

	return &GitManager{
		repo:     repo,
		repoRoot: repoRoot,
	}, nil
}

// NewGitManagerWithRepo creates a GitManager from an existing go-git Repository.
// This is primarily used for testing with in-memory repositories.
// The repoRoot parameter should be the logical root directory (can be a fake path for testing).
func NewGitManagerWithRepo(repo *gogit.Repository, repoRoot string) *GitManager {
	return &GitManager{
		repo:     repo,
		repoRoot: repoRoot,
	}
}

// Repository returns the underlying go-git Repository.
// Use this for operations not covered by the sub-managers.
func (g *GitManager) Repository() *gogit.Repository {
	return g.repo
}

// RepoRoot returns the root directory of the git repository.
func (g *GitManager) RepoRoot() string {
	return g.repoRoot
}

// GitDir returns the absolute path to the .git directory.
// Returns empty string if the storer is not filesystem-backed (e.g., in-memory repos).
func (g *GitManager) GitDir() string {
	fss, ok := g.repo.Storer.(gogitstorer.FilesystemStorer)
	if !ok {
		return ""
	}
	return fss.Filesystem().Root()
}

// IsWorktreeLocked checks if a worktree has a lock file (.git/worktrees/<slug>/locked).
// Locked worktrees are protected from pruning per git convention.
// Returns (locked, error). Error is non-nil for unexpected filesystem errors
// (permissions, etc.) — callers should not assume absence on error.
func (g *GitManager) IsWorktreeLocked(slug string) (bool, error) {
	gitDir := g.GitDir()
	if gitDir == "" {
		return false, nil // in-memory repo, no lock possible
	}
	lockPath := filepath.Join(gitDir, "worktrees", slug, "locked")
	_, err := os.Stat(lockPath)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, fmt.Errorf("checking lock file %s: %w", lockPath, err)
}

// Worktrees returns the WorktreeManager for linked worktree operations.
// The manager is lazily initialized on first access.
// Returns an error if the repository's storage doesn't support worktrees.
func (g *GitManager) Worktrees() (*WorktreeManager, error) {
	g.worktreeOnce.Do(func() {
		g.worktrees, g.worktreeErr = newWorktreeManager(g.repo, g.repo.Storer)
	})
	return g.worktrees, g.worktreeErr
}

// === High-level orchestration methods ===
// These methods coordinate with WorktreeDirProvider to manage both
// git worktree metadata and filesystem directories.

// SetupWorktree creates or gets a worktree for the given branch.
// It orchestrates: directory creation (via provider) + git worktree add.
//
// When the branch does not exist locally, SetupWorktree mirrors native
// `git worktree add` branch resolution:
//   - base != "": create the branch at base. If base is a remote-tracking branch
//     (e.g. "origin/foo"), the new branch is also set up to track it (git's
//     --track default for a remote-tracking start point).
//   - base == "": if a remote-tracking ref matching branch exists in exactly one
//     remote (the "dwim" rule), branch from that remote tip and configure upstream
//     tracking. Otherwise create a new local branch from HEAD.
//
// Parameters:
//   - dirs: Provider for worktree directory management
//   - branch: Branch name to check out (created if doesn't exist)
//   - base: Base ref to create branch from (empty string uses HEAD or a matching
//     remote-tracking branch)
//   - noTrack: suppress upstream tracking config even when the branch is derived
//     from a remote-tracking ref (parity with `git worktree add --no-track`)
//
// Returns the worktree path ready for mounting.
func (g *GitManager) SetupWorktree(dirs WorktreeDirProvider, branch, base string, noTrack bool) (string, error) {
	// Before the provider makes a directory, so that a failure here leaves none.
	wt, err := g.Worktrees()
	if err != nil {
		return "", fmt.Errorf("initializing worktree manager: %w", err)
	}

	// Get or create caller-managed worktree directory
	wtPath, created, err := dirs.GetOrCreateWorktreeDir(branch)
	if err != nil {
		return "", fmt.Errorf("creating worktree directory: %w", err)
	}

	entries, err := os.ReadDir(wtPath)
	if err != nil {
		err = fmt.Errorf("reading worktree directory: %w", err)
		// A directory that this call made is empty and is removed. A
		// directory that existed before stays: it is not known to be empty,
		// and it can be an existing worktree with work of the user.
		if !created {
			return "", err
		}
		if delErr := dirs.DeleteWorktreeDir(branch); delErr != nil {
			err = errors.Join(err, fmt.Errorf("removing worktree directory: %w", delErr))
		}
		return "", err
	}

	if len(entries) > 0 {
		// Worktree exists (directory has files), verify it's valid and return
		if _, openErr := wt.Open(wtPath); openErr != nil {
			return "", fmt.Errorf("worktree directory exists but is invalid: %w", openErr)
		}
		return wtPath, nil
	}

	// The directory is empty, so this call owns it. Remove it when the
	// creation fails, or each failed attempt leaves an empty directory.
	createErr := g.createWorktree(wt, wtPath, branch, base, noTrack)
	if createErr == nil {
		return wtPath, nil
	}
	if delErr := dirs.DeleteWorktreeDir(branch); delErr != nil {
		createErr = errors.Join(createErr, fmt.Errorf("removing worktree directory: %w", delErr))
	}
	return "", createErr
}

// createWorktree makes the git worktree for branch in the empty directory
// wtPath. It does not remove wtPath on failure; SetupWorktree owns that.
func (g *GitManager) createWorktree(wt *WorktreeManager, wtPath, branch, base string, noTrack bool) error {
	// Use directory basename as worktree name (filesystem-safe path returned by GetOrCreateWorktreeDir).
	// Branch names like "a/foo" have slashes that go-git rejects in worktree names,
	// but the directory basename contains no slashes. This matches native git behavior.
	wtName := filepath.Base(wtPath)

	reusable, err := reuseOrClearGitMetadata(wt, wtPath, wtName)
	if err != nil || reusable {
		return err
	}

	branchExists, err := g.BranchExists(branch)
	if err != nil {
		return fmt.Errorf("checking if branch exists: %w", err)
	}
	if branchExists {
		return g.addWorktreeForExistingBranch(wt, wtPath, wtName, branch)
	}
	return g.addWorktreeForNewBranch(wt, wtPath, wtName, branch, base, noTrack)
}

// reuseOrClearGitMetadata handles git metadata that is already registered for
// wtName. This can happen if someone manually deletes the worktree directory
// but the git metadata in .git/worktrees/ remains. It returns true when the
// metadata is a valid worktree at wtPath (idempotent reuse). Orphaned metadata
// is removed so that a fresh worktree can be created.
func reuseOrClearGitMetadata(wt *WorktreeManager, wtPath, wtName string) (bool, error) {
	exists, err := wt.Exists(wtName)
	if err != nil {
		return false, fmt.Errorf("checking existing worktree: %w", err)
	}
	if !exists {
		return false, nil
	}
	if _, openErr := wt.Open(wtPath); openErr == nil {
		return true, nil
	}
	if err = wt.Remove(wtName); err != nil {
		return false, fmt.Errorf("git worktree %q exists but is orphaned, failed to clean: %w", wtName, err)
	}
	return false, nil
}

// addWorktreeForExistingBranch checks out an existing branch in a new worktree.
func (g *GitManager) addWorktreeForExistingBranch(wt *WorktreeManager, wtPath, wtName, branch string) error {
	// Refuse if the branch is already checked out elsewhere (root or another
	// worktree). go-git would happily create a second checkout of one branch;
	// a commit in either then slides the other's HEAD onto content it never
	// materialized. Mirror native `git worktree add`'s interlock.
	loc, inUse, err := g.findBranchCheckout(branch)
	if err != nil {
		return fmt.Errorf("checking branch checkout state: %w", err)
	}
	if inUse {
		return fmt.Errorf("%w: %q is checked out at %s", ErrBranchAlreadyCheckedOut, branch, loc)
	}

	// Branch exists - check it out without creating a new one
	err = wt.AddWithExistingBranch(wtPath, wtName, plumbing.NewBranchReferenceName(branch))
	if err != nil {
		return g.undoWorktreeAdd(fmt.Errorf("creating git worktree for existing branch: %w", err), wt, wtName)
	}
	return nil
}

// undoWorktreeAdd removes what a failed add left in the repository: the git
// metadata of wtName when it exists (an add that fails early writes none), and
// each given branch ref. It returns cause, with cleanup failures joined to it.
func (g *GitManager) undoWorktreeAdd(
	cause error,
	wt *WorktreeManager,
	wtName string,
	refs ...plumbing.ReferenceName,
) error {
	errs := []error{cause}
	exists, err := wt.Exists(wtName)
	switch {
	case err != nil:
		errs = append(errs, fmt.Errorf("checking git worktree metadata: %w", err))
	case exists:
		if err = wt.Remove(wtName); err != nil {
			errs = append(errs, fmt.Errorf("removing git worktree metadata: %w", err))
		}
	}
	for _, ref := range refs {
		if err = g.repo.Storer.RemoveReference(ref); err != nil {
			errs = append(errs, fmt.Errorf("removing branch ref %s: %w", ref.Short(), err))
		}
	}
	return errors.Join(errs...)
}

// addWorktreeForNewBranch creates branch and checks it out in a new worktree.
func (g *GitManager) addWorktreeForNewBranch(
	wt *WorktreeManager,
	wtPath, wtName, branch, base string,
	noTrack bool,
) error {
	if base == "" {
		if err := g.rejectExplicitRemoteRef(branch); err != nil {
			return err
		}
	}

	baseCommit, upRemote, upRemoteBranch, err := g.resolveNewBranchStart(branch, base)
	if err != nil {
		return err
	}

	branchRef := plumbing.NewBranchReferenceName(branch)
	if err = wt.AddWithNewBranch(wtPath, wtName, branchRef, baseCommit); err != nil {
		// Clean up git metadata on failure. AddWithNewBranch writes the branch
		// ref into the shared store before checking out, so a mid-way failure
		// can strand it — wt.Remove only drops worktree metadata, never branch
		// refs. Remove the ref too.
		return g.undoWorktreeAdd(fmt.Errorf("creating git worktree: %w", err), wt, wtName, branchRef)
	}

	if upRemote == "" || noTrack {
		return nil
	}
	if err = g.SetBranchUpstream(branch, upRemote, upRemoteBranch); err != nil {
		// The branch ref created by AddWithNewBranch outlives wt.Remove;
		// drop it too, or a retry would take the branch-exists path and
		// silently skip tracking (the original failure would be masked).
		return g.undoWorktreeAdd(fmt.Errorf("configuring upstream for %q: %w", branch, err), wt, wtName, branchRef)
	}
	return nil
}

// rejectExplicitRemoteRef rejects an explicit remote-tracking ref used as the
// branch name (e.g. "origin/foo" when refs/remotes/origin/foo exists). Native
// git detaches HEAD there; clawker's branch-keyed worktrees do not support
// detached HEAD, so steer the user to the bare name (which dwim-tracks the
// remote) rather than silently creating a literal "origin/foo" local branch.
// It fires only when the ref actually exists; a genuine lookup error must
// surface, not be read as "ref absent".
func (g *GitManager) rejectExplicitRemoteRef(branch string) error {
	remote, remoteBranch, ok := g.splitRemoteBranch(branch)
	if !ok {
		return nil
	}
	_, refErr := g.repo.Reference(plumbing.NewRemoteReferenceName(remote, remoteBranch), true)
	switch {
	case refErr == nil:
		return fmt.Errorf(
			"%w: %q; use %q to create a worktree that tracks it",
			ErrExplicitRemoteRef, branch, remoteBranch)
	case errors.Is(refErr, plumbing.ErrReferenceNotFound):
		// Genuinely absent — normal branch creation.
		return nil
	default:
		return fmt.Errorf("checking remote-tracking ref %s/%s: %w", remote, remoteBranch, refErr)
	}
}

// resolveNewBranchStart resolves the commit a new branch starts at and the
// remote-tracking branch it tracks. A zero commit means HEAD. An empty remote
// means no upstream.
func (g *GitManager) resolveNewBranchStart(branch, base string) (plumbing.Hash, string, string, error) {
	if base != "" {
		hash, err := g.repo.ResolveRevision(plumbing.Revision(base))
		if err != nil {
			return plumbing.ZeroHash, "", "", fmt.Errorf("resolving base %q: %w", base, err)
		}
		// git's --track default: a remote-tracking start point becomes upstream.
		if remote, remoteBranch, ok := g.splitRemoteBranch(base); ok {
			return *hash, remote, remoteBranch, nil
		}
		return *hash, "", "", nil
	}

	// No base: consult remote-tracking refs (the dwim rule) before
	// falling back to HEAD, matching native `git worktree add`.
	remote, hash, found, err := g.ResolveRemoteTrackingBranch(branch)
	if err != nil {
		return plumbing.ZeroHash, "", "", err
	}
	if !found {
		return plumbing.ZeroHash, "", "", nil
	}
	return hash, remote, branch, nil
}

// RemoveWorktree removes a worktree (both git metadata and directory).
//
// Parameters:
//   - dirs: Provider for worktree directory management
//   - branch: Branch/worktree name to remove
func (g *GitManager) RemoveWorktree(dirs WorktreeDirProvider, branch string) error {
	// 1. Get worktree directory path (also verifies it exists)
	wtPath, err := dirs.GetWorktreeDir(branch)
	if err != nil {
		return fmt.Errorf("looking up worktree: %w", err)
	}

	// 2. Remove git worktree metadata
	wt, err := g.Worktrees()
	if err != nil {
		return fmt.Errorf("initializing worktree manager: %w", err)
	}
	// Use directory basename as worktree name (matches SetupWorktree behavior).
	// The worktree was registered with the directory basename, not the branch name.
	wtName := filepath.Base(wtPath)
	if err := wt.Remove(wtName); err != nil {
		return fmt.Errorf("removing git worktree: %w", err)
	}

	// 3. Delete worktree directory
	if err := dirs.DeleteWorktreeDir(branch); err != nil {
		return fmt.Errorf("deleting worktree directory: %w", err)
	}

	return nil
}

// ListWorktrees returns information about all linked worktrees.
// Worktrees that have errors reading their info will have the Error field set.
//
// Parameters:
//   - entries: Worktree directory entries from the provider (name, slug, path)
//
// The function matches entries to git worktree metadata by slug (which matches
// the go-git worktree name). Entries without corresponding git metadata are
// included with an error, as are entries that can't be opened.
func (g *GitManager) ListWorktrees(entries []WorktreeDirEntry) ([]WorktreeInfo, error) {
	wt, err := g.Worktrees()
	if err != nil {
		return nil, fmt.Errorf("initializing worktree manager: %w", err)
	}

	// Build a map of slug -> entry for quick lookup
	entryBySlug := make(map[string]WorktreeDirEntry, len(entries))
	for _, e := range entries {
		entryBySlug[e.Slug] = e
	}

	// Get worktree names from go-git (these are slugs)
	names, err := wt.List()
	if err != nil {
		return nil, fmt.Errorf("listing worktrees: %w", err)
	}

	// Track which slugs we've seen from git
	seenSlugs := make(map[string]bool, len(names))

	var infos []WorktreeInfo
	for _, slug := range names {
		seenSlugs[slug] = true
		entry, ok := entryBySlug[slug]
		if !ok {
			// Orphaned git worktree - no matching directory entry
			infos = append(infos, WorktreeInfo{
				Name:  slug,
				Slug:  slug,
				Error: fmt.Errorf("worktree %q has git metadata but no directory entry (orphaned)", slug),
			})
			continue
		}

		info := WorktreeInfo{
			Name: entry.Name, // Use original name (with slashes), not slug
			Slug: entry.Slug,
			Path: entry.Path,
		}

		// Try to get HEAD info - capture errors
		wtRepo, err := wt.Open(entry.Path)
		if err != nil {
			info.Error = fmt.Errorf("opening worktree: %w", err)
		} else {
			head, err := wtRepo.Head()
			if err != nil {
				info.Error = fmt.Errorf("getting HEAD: %w", err)
			} else {
				info.Head = head.Hash()
				info.Branch = head.Name().Short()
				info.IsDetached = head.Name() == plumbing.HEAD
			}
		}

		infos = append(infos, info)
	}

	// Second pass: find orphaned directories (entries without git metadata)
	for _, entry := range entries {
		if seenSlugs[entry.Slug] {
			continue
		}
		// Orphaned directory - has caller entry but no git metadata
		infos = append(infos, WorktreeInfo{
			Name:  entry.Name,
			Slug:  entry.Slug,
			Path:  entry.Path,
			Error: fmt.Errorf("worktree %q has directory but no git metadata (orphaned)", entry.Name),
		})
	}

	return infos, nil
}

// GetCurrentBranch returns the current branch name of the repository.
// Returns empty string and no error for detached HEAD state.
func (g *GitManager) GetCurrentBranch() (string, error) {
	head, err := g.repo.Head()
	if err != nil {
		return "", fmt.Errorf("getting HEAD: %w", err)
	}

	if head.Name() == plumbing.HEAD {
		// Detached HEAD
		return "", nil
	}

	return head.Name().Short(), nil
}

// findBranchCheckout reports the filesystem path of an existing checkout (the
// repo root or a linked worktree) that currently has `branch` as its HEAD,
// mirroring the interlock native `git worktree add` enforces. It returns
// ("", false, nil) when the branch is checked out nowhere. Detached worktrees
// never collide (no branch). In-memory repos have no on-disk worktree metadata,
// so only the root checkout is consulted.
func (g *GitManager) findBranchCheckout(branch string) (string, bool, error) {
	// Root checkout (the main worktree).
	current, err := g.GetCurrentBranch()
	if err != nil {
		return "", false, fmt.Errorf("resolving current branch: %w", err)
	}
	if current == branch {
		return g.RepoRoot(), true, nil
	}

	gitDir := g.GitDir()
	if gitDir == "" {
		return "", false, nil // in-memory repo: no linked-worktree metadata
	}
	wt, err := g.Worktrees()
	if err != nil {
		return "", false, fmt.Errorf("initializing worktree manager: %w", err)
	}
	slugs, err := wt.List()
	if err != nil {
		return "", false, fmt.Errorf("listing worktrees: %w", err)
	}

	want := plumbing.NewBranchReferenceName(branch)
	for _, slug := range slugs {
		headPath := filepath.Join(gitDir, "worktrees", slug, "HEAD")
		data, err := os.ReadFile(headPath)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue // racing prune / partial metadata, not our collision
			}
			return "", false, fmt.Errorf("reading worktree HEAD %s: %w", headPath, err)
		}
		// A worktree on a branch records "ref: refs/heads/<branch>"; a detached
		// worktree records a bare hash and never collides.
		const symPrefix = "ref: "
		line := strings.TrimSpace(string(data))
		if !strings.HasPrefix(line, symPrefix) {
			continue
		}
		if plumbing.ReferenceName(strings.TrimPrefix(line, symPrefix)) != want {
			continue
		}
		return g.worktreePathFromSlug(gitDir, slug), true, nil
	}
	return "", false, nil
}

// WorktreeCheckoutDir returns the checkout directory that the git metadata of
// the worktree slug points to (.git/worktrees/<slug>/gitdir holds
// "<checkout>/.git"). After `git worktree move`, this is the new directory,
// while the metadata keeps its name. It returns "" when the repository is not
// filesystem-backed or the metadata has no gitdir file.
func (g *GitManager) WorktreeCheckoutDir(slug string) (string, error) {
	gitDir := g.GitDir()
	if gitDir == "" {
		return "", nil // in-memory repo, no gitdir file
	}
	metadataDir := filepath.Join(gitDir, "worktrees", slug)
	pointer := filepath.Join(metadataDir, "gitdir")
	// An agent container can write the git metadata. The pointer is read only
	// when it is a small regular file: a named pipe would block the read.
	info, err := os.Lstat(pointer)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading gitdir of worktree %q: %w", slug, err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxGitdirPointerSize {
		return "", fmt.Errorf("worktree %q: %w", slug, ErrGitdirNotRegularFile)
	}
	data, err := os.ReadFile(pointer)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading gitdir of worktree %q: %w", slug, err)
	}
	dotGit := strings.TrimSpace(string(data))
	if dotGit == "" {
		return "", nil
	}
	if !filepath.IsAbs(dotGit) {
		dotGit = filepath.Join(metadataDir, dotGit)
	}
	return filepath.Dir(dotGit), nil
}

// worktreePathFromSlug resolves a linked worktree's checkout directory from its
// gitdir pointer (best-effort, for the conflict message). The gitdir file holds
// "<worktree>/.git"; its parent is the checkout. Falls back to the slug when the
// pointer is unreadable — the collision is real regardless of the label.
func (g *GitManager) worktreePathFromSlug(gitDir, slug string) string {
	data, err := os.ReadFile(filepath.Join(gitDir, "worktrees", slug, "gitdir"))
	if err != nil {
		return slug
	}
	return filepath.Dir(strings.TrimSpace(string(data)))
}

// ResolveRef resolves a reference (branch, tag, commit) to a commit hash.
func (g *GitManager) ResolveRef(ref string) (plumbing.Hash, error) {
	hash, err := g.repo.ResolveRevision(plumbing.Revision(ref))
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("resolving %q: %w", ref, err)
	}
	return *hash, nil
}

// CreateBranch creates a new branch pointing at the given base ref.
// If base is empty, the branch is created from HEAD.
// Returns ErrBranchAlreadyExists if the branch already exists.
func (g *GitManager) CreateBranch(branch, base string) error {
	exists, err := g.BranchExists(branch)
	if err != nil {
		return err
	}
	if exists {
		return ErrBranchAlreadyExists
	}

	var hash plumbing.Hash
	if base != "" {
		hash, err = g.ResolveRef(base)
		if err != nil {
			return err
		}
	} else {
		head, err := g.repo.Head()
		if err != nil {
			return fmt.Errorf("resolving HEAD: %w", err)
		}
		hash = head.Hash()
	}

	ref := plumbing.NewHashReference(plumbing.NewBranchReferenceName(branch), hash)
	if err := g.repo.Storer.SetReference(ref); err != nil {
		return fmt.Errorf("creating branch %q: %w", branch, err)
	}
	return nil
}

// BranchExists checks if a branch exists in the repository.
func (g *GitManager) BranchExists(branch string) (bool, error) {
	branchRef := plumbing.NewBranchReferenceName(branch)
	_, err := g.repo.Reference(branchRef, true)
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("checking branch %q: %w", branch, err)
	}
	return true, nil
}

// ResolveRemoteTrackingBranch looks for a remote-tracking ref matching branch
// across all configured remotes — the "dwim" rule native `git worktree add` uses
// when a branch name is not a local head.
//
// It returns the remote name and tip hash when exactly one remote has
// refs/remotes/<remote>/<branch>. When multiple remotes match, checkout.defaultRemote
// disambiguates; absent that, it returns ErrAmbiguousRemoteBranch naming the
// candidates. When no remote has the branch, it returns found=false with a nil
// error so callers fall back to creating a new local branch from HEAD — exactly
// as native git does.
func (g *GitManager) ResolveRemoteTrackingBranch(branch string) (remote string, hash plumbing.Hash, found bool, err error) {
	cfg, err := g.config()
	if err != nil {
		return "", plumbing.ZeroHash, false, fmt.Errorf("listing remotes: %w", err)
	}

	hashes := make(map[string]plumbing.Hash)
	var matched []string
	for name := range cfg.Remotes {
		ref, refErr := g.repo.Reference(plumbing.NewRemoteReferenceName(name, branch), true)
		if refErr != nil {
			if errors.Is(refErr, plumbing.ErrReferenceNotFound) {
				continue
			}
			return "", plumbing.ZeroHash, false, fmt.Errorf("resolving remote-tracking branch %s/%s: %w", name, branch, refErr)
		}
		matched = append(matched, name)
		hashes[name] = ref.Hash()
	}

	switch len(matched) {
	case 0:
		return "", plumbing.ZeroHash, false, nil
	case 1:
		return matched[0], hashes[matched[0]], true, nil
	default:
		def, defErr := g.checkoutDefaultRemote()
		if defErr != nil {
			return "", plumbing.ZeroHash, false, defErr
		}
		if def != "" {
			if h, ok := hashes[def]; ok {
				return def, h, true, nil
			}
		}
		sort.Strings(matched)
		return "", plumbing.ZeroHash, false, fmt.Errorf(
			"%w: branch %q exists in remotes [%s]; set checkout.defaultRemote to disambiguate",
			ErrAmbiguousRemoteBranch, branch, strings.Join(matched, ", "))
	}
}

// SetBranchUpstream writes tracking config so localBranch tracks
// <remote>/<remoteBranch> (branch.<localBranch>.remote / .merge), matching
// `git branch --set-upstream-to`. remoteBranch is the branch name on the remote,
// which may differ from localBranch (e.g. `mybranch` tracking `origin/foo`).
//
// Like git, this is an upsert: a pre-existing branch.<localBranch> config
// section (e.g. left behind by a plumbing-level branch deletion, or user-set
// keys such as branch.<name>.rebase for a branch that doesn't exist yet) is
// updated in place, preserving its unrelated keys, rather than rejected.
// config.Branch retains unknown keys in its raw subsection, so only
// remote/merge change.
func (g *GitManager) SetBranchUpstream(localBranch, remote, remoteBranch string) error {
	cfg, err := g.config()
	if err != nil {
		return fmt.Errorf("reading config to update tracking for %q: %w", localBranch, err)
	}
	b, ok := cfg.Branches[localBranch]
	if !ok {
		b = &gogitconfig.Branch{Name: localBranch}
		cfg.Branches[localBranch] = b
	}
	b.Remote = remote
	b.Merge = plumbing.NewBranchReferenceName(remoteBranch)
	if err := g.repo.SetConfig(cfg); err != nil {
		return fmt.Errorf("writing tracking config for %q: %w", localBranch, err)
	}
	return nil
}

// config returns the repository config without the phantom remote that go-git
// makes from the bare [remote] section. go-git reads keys such as
// remote.pushDefault as a remote with an empty name, and its config validation
// then rejects every write. Git has no such remote. The bare section's keys
// stay in cfg.Raw, so a write keeps them.
func (g *GitManager) config() (*gogitconfig.Config, error) {
	cfg, err := g.repo.Config()
	if err != nil {
		return nil, fmt.Errorf("reading repository config: %w", err)
	}
	delete(cfg.Remotes, "")
	return cfg, nil
}

// splitRemoteBranch splits a ref like "origin/feature/foo" into its remote
// ("origin") and branch ("feature/foo") parts when the leading segment names a
// configured remote. Returns ok=false when the leading segment is not a remote
// (so a local branch base like "feature/foo" is never mistaken for a remote ref).
func (g *GitManager) splitRemoteBranch(ref string) (remote, branch string, ok bool) {
	idx := strings.IndexByte(ref, '/')
	if idx <= 0 || idx == len(ref)-1 {
		return "", "", false
	}
	candidate := ref[:idx]
	if _, err := g.repo.Remote(candidate); err != nil {
		return "", "", false
	}
	return candidate, ref[idx+1:], true
}

// checkoutDefaultRemote returns the checkout.defaultRemote config value (empty
// string when the option is unset). A config-read failure is a real fault, not
// "unset", so it is surfaced rather than collapsed into an empty value — the
// caller must not mistake an unreadable config for an absent disambiguator.
func (g *GitManager) checkoutDefaultRemote() (string, error) {
	cfg, err := g.repo.Config()
	if err != nil {
		return "", fmt.Errorf("reading repository config: %w", err)
	}
	return cfg.Raw.Section("checkout").Option("defaultRemote"), nil
}

// DeleteBranch deletes a branch ref and its config (equivalent to `git branch -d`).
// Returns ErrIsCurrentBranch if the branch is the currently checked-out branch.
// Returns ErrBranchNotMerged if the branch has unmerged commits relative to HEAD.
// Returns ErrBranchNotFound if the branch doesn't exist.
func (g *GitManager) DeleteBranch(branch string) error {
	branchRef := plumbing.NewBranchReferenceName(branch)

	// 1. Resolve branch ref
	ref, err := g.repo.Reference(branchRef, true)
	if err != nil {
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return ErrBranchNotFound
		}
		return fmt.Errorf("resolving branch %q: %w", branch, err)
	}

	// 2. Safety check: refuse to delete the currently checked-out branch
	currentBranch, err := g.GetCurrentBranch()
	if err != nil {
		return fmt.Errorf("checking current branch: %w", err)
	}
	if currentBranch == branch {
		return ErrIsCurrentBranch
	}

	// 3. Safety check: is branch merged into HEAD? (like git branch -d)
	head, err := g.repo.Head()
	if err != nil {
		return fmt.Errorf("resolving HEAD: %w", err)
	}

	branchCommit, err := g.repo.CommitObject(ref.Hash())
	if err != nil {
		return fmt.Errorf("resolving branch commit: %w", err)
	}

	headCommit, err := g.repo.CommitObject(head.Hash())
	if err != nil {
		return fmt.Errorf("resolving HEAD commit: %w", err)
	}

	isMerged, err := branchCommit.IsAncestor(headCommit)
	if err != nil {
		return fmt.Errorf("checking merge status: %w", err)
	}
	if !isMerged {
		return ErrBranchNotMerged
	}

	// 4. Delete the ref (the actual branch pointer)
	if err := g.repo.Storer.RemoveReference(branchRef); err != nil {
		return fmt.Errorf("deleting branch ref: %w", err)
	}

	// 5. Delete the config (tracking info) — may not exist for non-tracking branches
	cfg, err := g.config()
	if err != nil {
		return fmt.Errorf("branch ref deleted but config cleanup failed: %w", err)
	}
	if _, ok := cfg.Branches[branch]; !ok {
		return nil
	}
	delete(cfg.Branches, branch)
	if err = g.repo.SetConfig(cfg); err != nil {
		return fmt.Errorf("branch ref deleted but config cleanup failed: %w", err)
	}

	return nil
}

// IsInsideWorktree checks if the given path is inside a git worktree
// (not the main repository worktree).
func IsInsideWorktree(path string) (bool, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false, fmt.Errorf("getting absolute path: %w", err)
	}

	// Walk up looking for .git file (not directory)
	current := absPath
	for {
		gitPath := filepath.Join(current, ".git")
		info, err := os.Stat(gitPath)
		if err == nil {
			// .git exists - if it's a file, we're in a worktree
			// (worktrees have a .git file pointing to main repo)
			return !info.IsDir(), nil
		}
		if !os.IsNotExist(err) {
			return false, fmt.Errorf("checking %s: %w", gitPath, err)
		}

		parent := filepath.Dir(current)
		if parent == current {
			// Reached filesystem root without finding .git
			return false, nil
		}
		current = parent
	}
}
