package project_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v6"
	gogitconfig "github.com/go-git/go-git/v6/config"
	"github.com/go-git/go-git/v6/plumbing/object"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/schmitthub/clawker/internal/config"
	configmocks "github.com/schmitthub/clawker/internal/config/mocks"
	"github.com/schmitthub/clawker/internal/consts"
	"github.com/schmitthub/clawker/internal/git"
	"github.com/schmitthub/clawker/internal/git/gittest"
	"github.com/schmitthub/clawker/internal/logger"
	"github.com/schmitthub/clawker/internal/project"
	projectmocks "github.com/schmitthub/clawker/internal/project/mocks"
	"github.com/schmitthub/clawker/internal/testenv"
)

// newTestRegistry constructs a registry over the isolated data dir that the
// test environment points the CLAWKER_*_DIR env vars at.
//
//nolint:ireturn // returns the project.Registry domain interface by design — its impl stays package-private
func newTestRegistry(t *testing.T) project.Registry {
	t.Helper()
	reg, err := project.NewRegistry()
	require.NoError(t, err)
	return reg
}

// debugDirs walks a directory tree, logs every entry, and prints file contents inline.
func debugDirs(t *testing.T, label, root string) {
	t.Helper()
	t.Logf("=== %s: %s ===", label, root)
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			t.Logf("  [walk error] %s: %v", path, err)
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if rel == "." {
			return nil
		}
		if info.IsDir() {
			t.Logf("  d %s/", rel)
			return nil
		}
		t.Logf("  f %s (%d bytes)", rel, info.Size())
		if info.Size() > 0 && info.Size() < 4096 {
			data, readErr := os.ReadFile(path)
			if readErr == nil {
				t.Logf("    contents:\n%s", string(data))
			}
		}
		return nil
	})
}

func TestProjectManager_FullLifecycle(t *testing.T) {
	t.Run("register then add worktree", func(t *testing.T) {
		cfg := configmocks.NewIsolatedTestConfig(t)
		root := os.Getenv(cfg.TestRepoDirEnvVar())
		resolvedRoot, err := filepath.EvalSymlinks(root)
		require.NoError(t, err)

		// Debug: show env vars and directory layout
		t.Logf("CLAWKER_CONFIG_DIR = %s", os.Getenv(cfg.ConfigDirEnvVar()))
		t.Logf("CLAWKER_DATA_DIR   = %s", os.Getenv(cfg.DataDirEnvVar()))
		t.Logf("CLAWKER_STATE_DIR  = %s", os.Getenv(cfg.StateDirEnvVar()))
		t.Logf("CLAWKER_TEST_REPO_DIR = %s", root)
		t.Logf("resolvedRoot       = %s", resolvedRoot)
		t.Logf("config.ConfigDir() = %s", config.ConfigDir())
		t.Logf("config.DataDir()   = %s", config.DataDir())
		t.Logf("config.StateDir()  = %s", config.StateDir())
		wtDir, wtErr := consts.WorktreesSubdir()
		t.Logf("cfg.WorktreesSubdir() = %s (err=%v)", wtDir, wtErr)

		base := filepath.Dir(os.Getenv(cfg.ConfigDirEnvVar())) // parent of config/
		debugDirs(t, "initial temp layout", base)

		// In-memory git repo — memfs storer, osfs worktree checkout (cross-FS).
		inMemGit := gittest.NewInMemoryGitManager(t, resolvedRoot)
		factory := func(_ string) (*git.GitManager, error) {
			return inMemGit.GitManager, nil
		}

		mgr, err := project.NewProjectManager(logger.Nop(), factory, cfg.ProjectName(), newTestRegistry(t))
		require.NoError(t, err)
		ctx := context.Background()

		// Register
		proj, err := mgr.Register(ctx, "my-app", resolvedRoot)
		require.NoError(t, err)
		assert.Equal(t, "my-app", proj.Name())

		t.Log("\n--- after Register ---")
		debugDirs(t, "post-register layout", base)

		// chdir so Registry.CurrentRoot() resolves against the registry
		oldWd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(resolvedRoot))
		t.Cleanup(func() { _ = os.Chdir(oldWd) })
		t.Logf("cwd changed to: %s", resolvedRoot)

		// Add worktree
		state, err := proj.AddWorktree(ctx, "feature/test-branch", "")
		require.NoError(t, err)
		assert.Equal(t, "feature/test-branch", state.Branch)
		assert.NotEmpty(t, state.Path)
		assert.True(t, state.ExistsInGit)
		assert.True(t, state.ExistsInRegistry)

		t.Log("\n--- after AddWorktree ---")
		t.Logf("state.Branch         = %s", state.Branch)
		t.Logf("state.Path           = %s", state.Path)
		t.Logf("state.ExistsInGit    = %v", state.ExistsInGit)
		t.Logf("state.ExistsInRegistry = %v", state.ExistsInRegistry)
		debugDirs(t, "post-worktree layout", base)

		// Worktree directory exists on disk
		_, err = os.Stat(state.Path)
		assert.NoError(t, err, "worktree directory should exist on disk")
		if err == nil {
			debugDirs(t, "worktree checkout contents", state.Path)
		}

		// Record reflects the worktree
		record, err := proj.Record()
		require.NoError(t, err)
		t.Logf("record.Name = %s, record.Root = %s", record.Name, record.Root)
		t.Logf("record.Worktrees = %+v", record.Worktrees)
		assert.Equal(t, "my-app", record.Name)
		require.Contains(t, record.Worktrees, "feature/test-branch")
		assert.Equal(t, state.Path, record.Worktrees["feature/test-branch"].Path)
	})

	t.Run("remove worktree preserves branch", func(t *testing.T) {
		cfg := configmocks.NewIsolatedTestConfig(t)
		root := os.Getenv(cfg.TestRepoDirEnvVar())
		resolvedRoot, err := filepath.EvalSymlinks(root)
		require.NoError(t, err)

		inMemGit := gittest.NewInMemoryGitManager(t, resolvedRoot)
		factory := func(_ string) (*git.GitManager, error) {
			return inMemGit.GitManager, nil
		}

		mgr, err := project.NewProjectManager(logger.Nop(), factory, cfg.ProjectName(), newTestRegistry(t))
		require.NoError(t, err)
		ctx := context.Background()

		proj, err := mgr.Register(ctx, "my-app", resolvedRoot)
		require.NoError(t, err)

		oldWd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(resolvedRoot))
		t.Cleanup(func() { _ = os.Chdir(oldWd) })

		state, err := proj.AddWorktree(ctx, "feature/keep-branch", "")
		require.NoError(t, err)

		// Remove worktree WITHOUT deleting branch
		err = proj.RemoveWorktree(ctx, "feature/keep-branch", false)
		require.NoError(t, err)

		// Worktree directory gone
		_, err = os.Stat(state.Path)
		assert.True(t, os.IsNotExist(err), "worktree directory should be removed")

		// Record no longer contains worktree
		record, err := proj.Record()
		require.NoError(t, err)
		assert.Empty(t, record.Worktrees)

		// Branch still exists in git
		exists, err := inMemGit.GitManager.BranchExists("feature/keep-branch")
		require.NoError(t, err)
		assert.True(t, exists, "branch should survive worktree removal")
	})

	t.Run("remove worktree with delete-branch", func(t *testing.T) {
		cfg := configmocks.NewIsolatedTestConfig(t)
		root := os.Getenv(cfg.TestRepoDirEnvVar())
		resolvedRoot, err := filepath.EvalSymlinks(root)
		require.NoError(t, err)

		inMemGit := gittest.NewInMemoryGitManager(t, resolvedRoot)
		factory := func(_ string) (*git.GitManager, error) {
			return inMemGit.GitManager, nil
		}

		mgr, err := project.NewProjectManager(logger.Nop(), factory, cfg.ProjectName(), newTestRegistry(t))
		require.NoError(t, err)
		ctx := context.Background()

		proj, err := mgr.Register(ctx, "my-app", resolvedRoot)
		require.NoError(t, err)

		oldWd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(resolvedRoot))
		t.Cleanup(func() { _ = os.Chdir(oldWd) })

		state, err := proj.AddWorktree(ctx, "feature/delete-me", "")
		require.NoError(t, err)

		// Remove worktree AND delete branch
		err = proj.RemoveWorktree(ctx, "feature/delete-me", true)
		require.NoError(t, err)

		// Worktree directory gone
		_, err = os.Stat(state.Path)
		assert.True(t, os.IsNotExist(err), "worktree directory should be removed")

		// Record no longer contains worktree
		record, err := proj.Record()
		require.NoError(t, err)
		assert.Empty(t, record.Worktrees)

		// Branch deleted from git
		exists, err := inMemGit.GitManager.BranchExists("feature/delete-me")
		require.NoError(t, err)
		assert.False(t, exists, "branch should be deleted")
	})

	t.Run("duplicate worktree errors then remove project preserves worktree dir", func(t *testing.T) {
		cfg := configmocks.NewIsolatedTestConfig(t)
		root := os.Getenv(cfg.TestRepoDirEnvVar())
		resolvedRoot, err := filepath.EvalSymlinks(root)
		require.NoError(t, err)

		inMemGit := gittest.NewInMemoryGitManager(t, resolvedRoot)
		factory := func(_ string) (*git.GitManager, error) {
			return inMemGit.GitManager, nil
		}

		mgr, err := project.NewProjectManager(logger.Nop(), factory, cfg.ProjectName(), newTestRegistry(t))
		require.NoError(t, err)
		ctx := context.Background()

		proj, err := mgr.Register(ctx, "my-app", resolvedRoot)
		require.NoError(t, err)

		oldWd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(resolvedRoot))
		t.Cleanup(func() { _ = os.Chdir(oldWd) })

		// Create first worktree
		state1, err := proj.AddWorktree(ctx, "feature/dup-test", "")
		require.NoError(t, err)
		assert.NotEmpty(t, state1.Path)

		// Second AddWorktree with same branch — should error
		_, err = proj.AddWorktree(ctx, "feature/dup-test", "")
		require.Error(t, err, "duplicate worktree should be rejected")

		// Original worktree dir still exists
		_, err = os.Stat(state1.Path)
		require.NoError(t, err, "worktree directory should exist")

		// Remove the project (registry-only removal)
		err = mgr.Remove(ctx, resolvedRoot)
		require.NoError(t, err)

		// Project is gone from registry
		_, err = mgr.Get(ctx, resolvedRoot)
		assert.ErrorIs(t, err, project.ErrProjectNotFound)

		// But the worktree directory still exists on disk
		_, err = os.Stat(state1.Path)
		assert.NoError(t, err, "worktree directory should survive project removal")
	})

	t.Run("add worktree checks out existing branch", func(t *testing.T) {
		cfg := configmocks.NewIsolatedTestConfig(t)
		root := os.Getenv(cfg.TestRepoDirEnvVar())
		resolvedRoot, err := filepath.EvalSymlinks(root)
		require.NoError(t, err)

		inMemGit := gittest.NewInMemoryGitManager(t, resolvedRoot)
		factory := func(_ string) (*git.GitManager, error) {
			return inMemGit.GitManager, nil
		}

		mgr, err := project.NewProjectManager(logger.Nop(), factory, cfg.ProjectName(), newTestRegistry(t))
		require.NoError(t, err)
		ctx := context.Background()

		proj, err := mgr.Register(ctx, "my-app", resolvedRoot)
		require.NoError(t, err)

		oldWd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(resolvedRoot))
		t.Cleanup(func() { _ = os.Chdir(oldWd) })

		// Pre-create the branch at HEAD — simulates a branch that exists
		// but isn't checked out in any worktree.
		require.NoError(t, inMemGit.CreateBranch("feature/existing", ""))

		exists, err := inMemGit.BranchExists("feature/existing")
		require.NoError(t, err)
		require.True(t, exists, "branch should exist before AddWorktree")

		// AddWorktree should check out the existing branch, not fail
		state, err := proj.AddWorktree(ctx, "feature/existing", "")
		require.NoError(t, err)
		assert.Equal(t, "feature/existing", state.Branch)
		assert.NotEmpty(t, state.Path)
		assert.True(t, state.ExistsInGit)
		assert.True(t, state.ExistsInRegistry)

		// Worktree directory exists on disk
		_, err = os.Stat(state.Path)
		assert.NoError(t, err, "worktree directory should exist")

		// Registry recorded the worktree
		record, err := proj.Record()
		require.NoError(t, err)
		require.Contains(t, record.Worktrees, "feature/existing")
		assert.Equal(t, state.Path, record.Worktrees["feature/existing"].Path)
	})

	t.Run("add worktree rejects branch already in a worktree", func(t *testing.T) {
		cfg := configmocks.NewIsolatedTestConfig(t)
		root := os.Getenv(cfg.TestRepoDirEnvVar())
		resolvedRoot, err := filepath.EvalSymlinks(root)
		require.NoError(t, err)

		inMemGit := gittest.NewInMemoryGitManager(t, resolvedRoot)
		factory := func(_ string) (*git.GitManager, error) {
			return inMemGit.GitManager, nil
		}

		mgr, err := project.NewProjectManager(logger.Nop(), factory, cfg.ProjectName(), newTestRegistry(t))
		require.NoError(t, err)
		ctx := context.Background()

		proj, err := mgr.Register(ctx, "my-app", resolvedRoot)
		require.NoError(t, err)

		oldWd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(resolvedRoot))
		t.Cleanup(func() { _ = os.Chdir(oldWd) })

		// Create a worktree for a branch
		state, err := proj.AddWorktree(ctx, "feature/locked", "")
		require.NoError(t, err)
		assert.NotEmpty(t, state.Path)

		// Try to add another worktree for the same branch — registry rejects it
		_, err = proj.AddWorktree(ctx, "feature/locked", "")
		require.Error(t, err)
		assert.ErrorIs(t, err, project.ErrWorktreeExists,
			"should reject duplicate worktree for same branch")

		// Original worktree should be unaffected
		_, err = os.Stat(state.Path)
		assert.NoError(t, err, "original worktree directory should survive duplicate rejection")
	})

	t.Run("list worktrees reports unhealthy statuses", func(t *testing.T) {
		cfg := configmocks.NewIsolatedTestConfig(t)
		root := os.Getenv(cfg.TestRepoDirEnvVar())
		resolvedRoot, err := filepath.EvalSymlinks(root)
		require.NoError(t, err)

		inMemGit := gittest.NewInMemoryGitManager(t, resolvedRoot)
		factory := func(_ string) (*git.GitManager, error) {
			return inMemGit.GitManager, nil
		}

		mgr, err := project.NewProjectManager(logger.Nop(), factory, cfg.ProjectName(), newTestRegistry(t))
		require.NoError(t, err)
		ctx := context.Background()

		proj, err := mgr.Register(ctx, "my-app", resolvedRoot)
		require.NoError(t, err)

		oldWd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(resolvedRoot))
		t.Cleanup(func() { _ = os.Chdir(oldWd) })

		// --- Create healthy worktree that should survive prune ---
		_, err = proj.AddWorktree(ctx, "feature/healthy", "")
		require.NoError(t, err)

		states, err := proj.ListWorktrees(ctx)
		require.NoError(t, err)
		require.Len(t, states, 1)
		assert.Equal(t, "feature/healthy", states[0].Branch)
		assert.Equal(t, project.WorktreeHealthy, states[0].Status)

		// --- Create worktree 1, verify both show up healthy ---
		state1, err := proj.AddWorktree(ctx, "feature/dir-deleted", "")
		require.NoError(t, err)

		states, err = proj.ListWorktrees(ctx)
		require.NoError(t, err)
		require.Len(t, states, 2)
		for _, s := range states {
			assert.Equal(t, project.WorktreeHealthy, s.Status,
				"worktree %s should be healthy", s.Branch)
		}

		// --- Create worktree 2, verify all three show up healthy ---
		_, err = proj.AddWorktree(ctx, "feature/branch-deleted", "")
		require.NoError(t, err)

		states, err = proj.ListWorktrees(ctx)
		require.NoError(t, err)
		require.Len(t, states, 3)
		for _, s := range states {
			assert.Equal(t, project.WorktreeHealthy, s.Status,
				"worktree %s should be healthy before sabotage", s.Branch)
		}

		// --- Sabotage 1: delete worktree directory directly ---
		require.NoError(t, os.RemoveAll(state1.Path))

		// List after sabotage 1: dir-deleted unhealthy, others healthy
		states, err = proj.ListWorktrees(ctx)
		require.NoError(t, err)
		require.Len(t, states, 3)

		stateMap := map[string]project.WorktreeState{}
		for _, s := range states {
			stateMap[s.Branch] = s
		}

		assert.NotEqual(t, project.WorktreeHealthy, stateMap["feature/dir-deleted"].Status,
			"worktree with deleted directory should not be healthy")
		assert.Equal(t, project.WorktreeHealthy, stateMap["feature/branch-deleted"].Status,
			"worktree with intact branch should still be healthy")
		assert.Equal(t, project.WorktreeHealthy, stateMap["feature/healthy"].Status,
			"healthy worktree should still be healthy")

		// --- Sabotage 2: delete branch directly via git ---
		require.NoError(t, inMemGit.GitManager.DeleteBranch("feature/branch-deleted"))

		// List after sabotage 2: both sabotaged unhealthy, healthy still healthy
		states, err = proj.ListWorktrees(ctx)
		require.NoError(t, err)
		require.Len(t, states, 3)

		stateMap = map[string]project.WorktreeState{}
		for _, s := range states {
			stateMap[s.Branch] = s
		}

		assert.NotEqual(t, project.WorktreeHealthy, stateMap["feature/dir-deleted"].Status,
			"worktree with deleted directory should not be healthy")
		assert.NotEqual(t, project.WorktreeHealthy, stateMap["feature/branch-deleted"].Status,
			"worktree with deleted branch should not be healthy")
		assert.Equal(t, project.WorktreeHealthy, stateMap["feature/healthy"].Status,
			"healthy worktree should still be healthy")

		// --- Prune stale entries ---
		pruneResult, err := proj.PruneStaleWorktrees(ctx, false)
		require.NoError(t, err)
		t.Logf("pruneResult: Prunable=%v Removed=%v Failed=%v",
			pruneResult.Prunable, pruneResult.Removed, pruneResult.Failed)

		// --- After prune, only the healthy worktree should remain ---
		states, err = proj.ListWorktrees(ctx)
		require.NoError(t, err)
		require.Len(t, states, 1, "only healthy worktree should survive prune")
		assert.Equal(t, "feature/healthy", states[0].Branch)
		assert.Equal(t, project.WorktreeHealthy, states[0].Status)
	})

	t.Run("list worktrees detects dotgit_missing status", func(t *testing.T) {
		cfg := configmocks.NewIsolatedTestConfig(t)
		root := os.Getenv(cfg.TestRepoDirEnvVar())
		resolvedRoot, err := filepath.EvalSymlinks(root)
		require.NoError(t, err)

		inMemGit := gittest.NewInMemoryGitManager(t, resolvedRoot)
		factory := func(_ string) (*git.GitManager, error) {
			return inMemGit.GitManager, nil
		}

		mgr, err := project.NewProjectManager(logger.Nop(), factory, cfg.ProjectName(), newTestRegistry(t))
		require.NoError(t, err)
		ctx := context.Background()

		proj, err := mgr.Register(ctx, "dotgit-test", resolvedRoot)
		require.NoError(t, err)

		oldWd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(resolvedRoot))
		t.Cleanup(func() { _ = os.Chdir(oldWd) })

		state, err := proj.AddWorktree(ctx, "feature/dotgit-check", "")
		require.NoError(t, err)
		require.Equal(t, project.WorktreeHealthy, state.Status)

		// Sabotage: remove the .git file from the worktree directory
		dotGitPath := filepath.Join(state.Path, ".git")
		require.NoError(t, os.Remove(dotGitPath))

		states, err := proj.ListWorktrees(ctx)
		require.NoError(t, err)
		require.Len(t, states, 1)
		assert.Equal(t, project.WorktreeDotGitMissing, states[0].Status,
			"worktree with deleted .git file should be dotgit_missing")
	})

	t.Run("list worktrees detects git_metadata_missing status", func(t *testing.T) {
		cfg := configmocks.NewIsolatedTestConfig(t)
		root := os.Getenv(cfg.TestRepoDirEnvVar())
		resolvedRoot, err := filepath.EvalSymlinks(root)
		require.NoError(t, err)

		inMemGit := gittest.NewInMemoryGitManager(t, resolvedRoot)
		factory := func(_ string) (*git.GitManager, error) {
			return inMemGit.GitManager, nil
		}

		mgr, err := project.NewProjectManager(logger.Nop(), factory, cfg.ProjectName(), newTestRegistry(t))
		require.NoError(t, err)
		ctx := context.Background()

		proj, err := mgr.Register(ctx, "metadata-test", resolvedRoot)
		require.NoError(t, err)

		oldWd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(resolvedRoot))
		t.Cleanup(func() { _ = os.Chdir(oldWd) })

		state, err := proj.AddWorktree(ctx, "feature/metadata-check", "")
		require.NoError(t, err)
		require.Equal(t, project.WorktreeHealthy, state.Status)

		// Sabotage: remove git worktree metadata via worktree manager
		wtMgr, err := inMemGit.GitManager.Worktrees()
		require.NoError(t, err)
		slug := filepath.Base(state.Path)
		require.NoError(t, wtMgr.Remove(slug))

		states, err := proj.ListWorktrees(ctx)
		require.NoError(t, err)
		require.Len(t, states, 1)
		assert.Equal(t, project.WorktreeGitMetadataMissing, states[0].Status,
			"worktree with removed git metadata should be git_metadata_missing")
	})

	t.Run("prune skips locked worktrees", func(t *testing.T) {
		cfg := configmocks.NewIsolatedTestConfig(t)

		// Create a real on-disk git repo with an initial commit
		repoDir := t.TempDir()
		repo, err := gogit.PlainInit(repoDir, false)
		require.NoError(t, err)
		// go-git refuses to commit when the global git config sets
		// commit.gpgSign and no signer plugin is registered. Set it off in
		// the repository so that the test does not depend on the machine.
		repoCfg, err := repo.Config()
		require.NoError(t, err)
		repoCfg.Commit.GpgSign = gogitconfig.OptBoolFalse
		require.NoError(t, repo.SetConfig(repoCfg))
		wt, err := repo.Worktree()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("# Test\n"), 0o644))
		_, err = wt.Add("README.md")
		require.NoError(t, err)
		_, err = wt.Commit("initial", &gogit.CommitOptions{
			Author: &object.Signature{Name: "test", Email: "t@t.com", When: time.Now()},
		})
		require.NoError(t, err)

		gitMgr := git.NewGitManagerWithRepo(repo, repoDir)
		factory := func(_ string) (*git.GitManager, error) {
			return gitMgr, nil
		}

		mgr, err := project.NewProjectManager(logger.Nop(), factory, cfg.ProjectName(), newTestRegistry(t))
		require.NoError(t, err)
		ctx := context.Background()

		proj, err := mgr.Register(ctx, "lock-test", repoDir)
		require.NoError(t, err)

		oldWd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(repoDir))
		t.Cleanup(func() { _ = os.Chdir(oldWd) })

		state, err := proj.AddWorktree(ctx, "feature/locked", "")
		require.NoError(t, err)

		// Sabotage: delete directory to make it stale
		require.NoError(t, os.RemoveAll(state.Path))

		// Lock the worktree
		slug := filepath.Base(state.Path)
		gitDir := gitMgr.GitDir()
		require.NotEmpty(t, gitDir, "GitDir() should return a path for filesystem repos")
		lockDir := filepath.Join(gitDir, "worktrees", slug)
		require.NoError(t, os.MkdirAll(lockDir, 0o755))
		lockPath := filepath.Join(lockDir, "locked")
		require.NoError(t, os.WriteFile(lockPath, []byte("locked by test"), 0o644))

		// Prune should skip the locked worktree
		pruneResult, err := proj.PruneStaleWorktrees(ctx, false)
		require.NoError(t, err)
		assert.Empty(t, pruneResult.Prunable, "locked worktree should not be prunable")
		assert.Empty(t, pruneResult.Removed, "locked worktree should not be removed")
		assert.Contains(t, pruneResult.Locked, "feature/locked",
			"locked worktree should appear in Locked list")

		// Verify ListWorktrees shows it as locked
		states, err := proj.ListWorktrees(ctx)
		require.NoError(t, err)
		require.Len(t, states, 1)
		assert.True(t, states[0].IsLocked, "worktree should be marked as locked")
	})

	t.Run("prune lets the branch be added again after its directory was deleted", func(t *testing.T) {
		cfg := configmocks.NewIsolatedTestConfig(t)
		root := os.Getenv(cfg.TestRepoDirEnvVar())
		resolvedRoot, err := filepath.EvalSymlinks(root)
		require.NoError(t, err)

		inMemGit := gittest.NewInMemoryGitManager(t, resolvedRoot)
		factory := func(_ string) (*git.GitManager, error) {
			return inMemGit.GitManager, nil
		}

		mgr, err := project.NewProjectManager(logger.Nop(), factory, cfg.ProjectName(), newTestRegistry(t))
		require.NoError(t, err)
		ctx := context.Background()

		proj, err := mgr.Register(ctx, "prune-readd", resolvedRoot)
		require.NoError(t, err)

		t.Chdir(resolvedRoot)

		state, err := proj.AddWorktree(ctx, "feature/readd", "")
		require.NoError(t, err)

		// The user deletes the directory; git keeps its metadata for the worktree.
		require.NoError(t, os.RemoveAll(state.Path))

		pruneResult, err := proj.PruneStaleWorktrees(ctx, false)
		require.NoError(t, err)
		require.Equal(t, []string{"feature/readd"}, pruneResult.Removed)
		require.Empty(t, pruneResult.Failed)

		wtMgr, err := inMemGit.Worktrees()
		require.NoError(t, err)
		metadataExists, err := wtMgr.Exists(filepath.Base(state.Path))
		require.NoError(t, err)
		assert.False(t, metadataExists, "prune must remove the git metadata of a worktree whose directory is gone")

		readded, err := proj.AddWorktree(ctx, "feature/readd", "")
		require.NoError(t, err, "the branch must be free for a new worktree after prune")
		assert.Equal(t, project.WorktreeHealthy, readded.Status)
	})

	t.Run("prune keeps the git metadata of a worktree that git moved", func(t *testing.T) {
		cfg := configmocks.NewIsolatedTestConfig(t)

		repoDir := t.TempDir()
		repo, err := gogit.PlainInit(repoDir, false)
		require.NoError(t, err)
		repoCfg, err := repo.Config()
		require.NoError(t, err)
		repoCfg.Commit.GpgSign = gogitconfig.OptBoolFalse
		require.NoError(t, repo.SetConfig(repoCfg))
		wt, err := repo.Worktree()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("# Test\n"), 0o644))
		_, err = wt.Add("README.md")
		require.NoError(t, err)
		_, err = wt.Commit("initial", &gogit.CommitOptions{
			All:               false,
			AllowEmptyCommits: false,
			Author:            &object.Signature{Name: "test", Email: "t@t.com", When: time.Now()},
			Committer:         nil,
			Parents:           nil,
			Signer:            nil,
			Amend:             false,
		})
		require.NoError(t, err)

		gitMgr := git.NewGitManagerWithRepo(repo, repoDir)
		factory := func(_ string) (*git.GitManager, error) {
			return gitMgr, nil
		}

		mgr, err := project.NewProjectManager(logger.Nop(), factory, cfg.ProjectName(), newTestRegistry(t))
		require.NoError(t, err)
		ctx := context.Background()

		proj, err := mgr.Register(ctx, "move-test", repoDir)
		require.NoError(t, err)

		t.Chdir(repoDir)

		// A worktree that git did not move: its directory is deleted, prune
		// removes the metadata on disk, and the branch is free again.
		deleted, err := proj.AddWorktree(ctx, "feature/deleted", "")
		require.NoError(t, err)
		require.NoError(t, os.RemoveAll(deleted.Path))
		deletedResult, err := proj.PruneStaleWorktrees(ctx, false)
		require.NoError(t, err)
		require.Empty(t, deletedResult.Failed)
		require.Equal(t, []string{"feature/deleted"}, deletedResult.Removed)
		require.NoDirExists(t, filepath.Join(gitMgr.GitDir(), "worktrees", filepath.Base(deleted.Path)),
			"prune must remove the git metadata of a worktree whose directory is gone")
		readded, err := proj.AddWorktree(ctx, "feature/deleted", "")
		require.NoError(t, err, "the branch must be free for a new worktree after prune")
		assert.Equal(t, project.WorktreeHealthy, readded.Status)

		state, err := proj.AddWorktree(ctx, "feature/moved", "")
		require.NoError(t, err)

		// Do what `git worktree move` does: the checkout goes to a new path,
		// the metadata keeps its name, and its gitdir file points to the new
		// path. The registry still holds the old path.
		slug := filepath.Base(state.Path)
		movedPath := filepath.Join(t.TempDir(), "moved")
		require.NoError(t, os.Rename(state.Path, movedPath))
		gitdirFile := filepath.Join(gitMgr.GitDir(), "worktrees", slug, "gitdir")
		require.FileExists(t, gitdirFile)
		require.NoError(t, os.WriteFile(gitdirFile, []byte(filepath.Join(movedPath, ".git")+"\n"), 0o644))

		pruneResult, err := proj.PruneStaleWorktrees(ctx, false)
		require.NoError(t, err)
		require.Empty(t, pruneResult.Failed)
		assert.Equal(t, []string{"feature/moved"}, pruneResult.Removed, "the stale registry entry is dropped")

		wtMgr, err := gitMgr.Worktrees()
		require.NoError(t, err)
		metadataExists, err := wtMgr.Exists(slug)
		require.NoError(t, err)
		assert.True(t, metadataExists, "prune must keep the git metadata that the moved checkout uses")
	})

	t.Run("rejects duplicate root", func(t *testing.T) {
		mgr := projectmocks.NewTestProjectManager(t, nil)
		ctx := context.Background()
		root := t.TempDir()

		_, err := mgr.Register(ctx, "first", root)
		require.NoError(t, err)

		_, err = mgr.Register(ctx, "second", root)
		assert.ErrorIs(t, err, project.ErrProjectExists)
	})

	t.Run("persists across List calls", func(t *testing.T) {
		mgr := projectmocks.NewTestProjectManager(t, nil)
		ctx := context.Background()

		root := t.TempDir()
		_, err := mgr.Register(ctx, "persisted", root)
		require.NoError(t, err)

		entries, err := mgr.List(ctx)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, "persisted", entries[0].Name)
		assert.Equal(t, root, entries[0].Root)
	})
}

func TestList(t *testing.T) {
	t.Run("empty registry", func(t *testing.T) {
		mgr := projectmocks.NewTestProjectManager(t, nil)
		ctx := context.Background()

		entries, err := mgr.List(ctx)
		require.NoError(t, err)
		assert.Empty(t, entries)
	})

	t.Run("multiple projects", func(t *testing.T) {
		mgr := projectmocks.NewTestProjectManager(t, nil)
		ctx := context.Background()

		rootA := t.TempDir()
		rootB := t.TempDir()

		_, err := mgr.Register(ctx, "alpha", rootA)
		require.NoError(t, err)
		_, err = mgr.Register(ctx, "beta", rootB)
		require.NoError(t, err)

		entries, err := mgr.List(ctx)
		require.NoError(t, err)
		assert.Len(t, entries, 2)
	})

	t.Run("returned entries do not alias registry state", func(t *testing.T) {
		mgr := projectmocks.NewTestProjectManager(t, nil)
		ctx := context.Background()
		root := t.TempDir()

		_, err := mgr.Register(ctx, "alias-test", root)
		require.NoError(t, err)
		_, err = mgr.Update(ctx, project.ProjectEntry{
			Name: "alias-test",
			Root: root,
			Worktrees: map[string]project.WorktreeEntry{
				"main": {Path: filepath.Join(root, "wt"), Branch: "main"},
			},
		})
		require.NoError(t, err)

		entries, err := mgr.List(ctx)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		require.Contains(t, entries[0].Worktrees, "main")

		// Mutate the returned map — the registry must not observe it.
		entries[0].Worktrees["rogue"] = project.WorktreeEntry{Path: "/rogue", Branch: "rogue"}

		again, err := mgr.List(ctx)
		require.NoError(t, err)
		require.Len(t, again, 1)
		assert.NotContains(t, again[0].Worktrees, "rogue")
		assert.Contains(t, again[0].Worktrees, "main")
	})
}

func TestGet(t *testing.T) {
	t.Run("returns registered project", func(t *testing.T) {
		mgr := projectmocks.NewTestProjectManager(t, nil)
		ctx := context.Background()
		root := t.TempDir()

		_, err := mgr.Register(ctx, "my-app", root)
		require.NoError(t, err)

		proj, err := mgr.Get(ctx, root)
		require.NoError(t, err)
		assert.Equal(t, "my-app", proj.Name())
		assert.Equal(t, root, proj.RepoPath())
	})

	t.Run("error for unknown root", func(t *testing.T) {
		mgr := projectmocks.NewTestProjectManager(t, nil)
		ctx := context.Background()

		_, err := mgr.Get(ctx, "/nonexistent/path")
		assert.ErrorIs(t, err, project.ErrProjectNotFound)
	})
}

func TestRemove(t *testing.T) {
	t.Run("removes registered project", func(t *testing.T) {
		mgr := projectmocks.NewTestProjectManager(t, nil)
		ctx := context.Background()
		root := t.TempDir()

		_, err := mgr.Register(ctx, "doomed", root)
		require.NoError(t, err)

		err = mgr.Remove(ctx, root)
		require.NoError(t, err)

		entries, err := mgr.List(ctx)
		require.NoError(t, err)
		assert.Empty(t, entries)
	})

	t.Run("error for unknown root", func(t *testing.T) {
		mgr := projectmocks.NewTestProjectManager(t, nil)
		ctx := context.Background()

		err := mgr.Remove(ctx, "/nonexistent/path")
		assert.ErrorIs(t, err, project.ErrProjectNotFound)
	})

	t.Run("other projects survive removal", func(t *testing.T) {
		mgr := projectmocks.NewTestProjectManager(t, nil)
		ctx := context.Background()
		rootA := t.TempDir()
		rootB := t.TempDir()

		_, err := mgr.Register(ctx, "keep", rootA)
		require.NoError(t, err)
		_, err = mgr.Register(ctx, "remove", rootB)
		require.NoError(t, err)

		err = mgr.Remove(ctx, rootB)
		require.NoError(t, err)

		entries, err := mgr.List(ctx)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, "keep", entries[0].Name)
	})
}

func TestUpdate(t *testing.T) {
	t.Run("updates project name", func(t *testing.T) {
		mgr := projectmocks.NewTestProjectManager(t, nil)
		ctx := context.Background()
		root := t.TempDir()

		_, err := mgr.Register(ctx, "old-name", root)
		require.NoError(t, err)

		updated, err := mgr.Update(ctx, project.ProjectEntry{
			Name: "new-name",
			Root: root,
		})
		require.NoError(t, err)
		assert.Equal(t, "new-name", updated.Name())

		got, err := mgr.Get(ctx, root)
		require.NoError(t, err)
		assert.Equal(t, "new-name", got.Name())
	})

	t.Run("error for unregistered project", func(t *testing.T) {
		mgr := projectmocks.NewTestProjectManager(t, nil)
		ctx := context.Background()

		_, err := mgr.Update(ctx, project.ProjectEntry{
			Name: "ghost",
			Root: "/nonexistent",
		})
		assert.ErrorIs(t, err, project.ErrProjectNotFound)
		assert.ErrorIs(t, err, project.ErrProjectNotRegistered)
	})

	t.Run("rename carries worktrees forward across a registry reopen", func(t *testing.T) {
		env := testenv.New(t)
		reg := env.Registry(t)
		root := t.TempDir()
		worktreePath := filepath.Join(root, "wt-feature")

		_, err := reg.Register("old-name", root)
		require.NoError(t, err)
		require.NoError(t, reg.RegisterWorktree(root, "feature", worktreePath))

		// A nil worktree map is the carry-forward contract.
		_, err = reg.Update(project.ProjectEntry{Name: "new-name", Root: root, Worktrees: nil})
		require.NoError(t, err)

		entry, ok, err := env.Registry(t).ProjectByRoot(root)
		require.NoError(t, err)
		require.True(t, ok)
		assert.Equal(t, "new-name", entry.Name)
		require.Contains(t, entry.Worktrees, "feature")
		assert.Equal(t, worktreePath, entry.Worktrees["feature"].Path)
	})

	t.Run("empty worktree map wipes recorded worktrees", func(t *testing.T) {
		env := testenv.New(t)
		reg := env.Registry(t)
		root := t.TempDir()

		_, err := reg.Register("app", root)
		require.NoError(t, err)
		require.NoError(t, reg.RegisterWorktree(root, "feature", filepath.Join(root, "wt-feature")))

		_, err = reg.Update(project.ProjectEntry{
			Name:      "app",
			Root:      root,
			Worktrees: map[string]project.WorktreeEntry{},
		})
		require.NoError(t, err)

		entry, ok, err := env.Registry(t).ProjectByRoot(root)
		require.NoError(t, err)
		require.True(t, ok)
		assert.Empty(t, entry.Worktrees)
	})

	t.Run("relative root is persisted absolute", func(t *testing.T) {
		env := testenv.New(t)
		reg := env.Registry(t)
		root := filepath.Join(env.Dirs.Base, "repo")
		require.NoError(t, os.MkdirAll(root, 0o755))

		_, err := reg.Register("app", root)
		require.NoError(t, err)

		t.Chdir(env.Dirs.Base)
		_, err = reg.Update(project.ProjectEntry{Name: "renamed", Root: "repo", Worktrees: nil})
		require.NoError(t, err)

		entries, err := env.Registry(t).Projects()
		require.NoError(t, err)
		require.Len(t, entries, 1)
		assert.Equal(t, "renamed", entries[0].Name)
		assert.Equal(t, root, entries[0].Root)
	})

	t.Run("worktree branch is normalized to its map key", func(t *testing.T) {
		env := testenv.New(t)
		reg := env.Registry(t)
		root := t.TempDir()

		_, err := reg.Register("app", root)
		require.NoError(t, err)

		_, err = reg.Update(project.ProjectEntry{
			Name: "app",
			Root: root,
			Worktrees: map[string]project.WorktreeEntry{
				"main": {Path: filepath.Join(root, "wt-main"), Branch: "feature"},
			},
		})
		require.NoError(t, err)

		entry, ok, err := env.Registry(t).ProjectByRoot(root)
		require.NoError(t, err)
		require.True(t, ok)
		require.Contains(t, entry.Worktrees, "main")
		assert.Equal(t, "main", entry.Worktrees["main"].Branch)
	})
}

// TestRegistryWriteGuards asserts every registry write verb rejects the values
// it cannot persist meaningfully, and that a rejected write leaves the
// persisted registry untouched.
func TestRegistryWriteGuards(t *testing.T) {
	cases := []struct {
		name   string
		call   func(reg project.Registry, registeredRoot string) error
		wantIs error
	}{
		{
			name: "register rejects empty root",
			call: func(reg project.Registry, _ string) error {
				_, err := reg.Register("ghost", "")
				return err
			},
			wantIs: nil,
		},
		{
			name: "register rejects empty display name",
			call: func(reg project.Registry, _ string) error {
				_, err := reg.Register("", "/unregistered/root")
				return err
			},
			wantIs: nil,
		},
		{
			name: "register worktree rejects empty path",
			call: func(reg project.Registry, registeredRoot string) error {
				return reg.RegisterWorktree(registeredRoot, "feature", "")
			},
			wantIs: nil,
		},
		{
			name: "register worktree rejects empty branch",
			call: func(reg project.Registry, registeredRoot string) error {
				return reg.RegisterWorktree(registeredRoot, "", "/wt/feature")
			},
			wantIs: nil,
		},
		{
			name: "register worktree reports an unregistered root",
			call: func(reg project.Registry, _ string) error {
				return reg.RegisterWorktree("/unregistered/root", "feature", "/wt/feature")
			},
			wantIs: project.ErrProjectNotRegistered,
		},
		{
			name: "unregister worktree reports an unregistered root",
			call: func(reg project.Registry, _ string) error {
				return reg.UnregisterWorktree("/unregistered/root", "feature")
			},
			wantIs: project.ErrProjectNotRegistered,
		},
		{
			name: "remove reports an unregistered root",
			call: func(reg project.Registry, _ string) error {
				return reg.RemoveByRoot("/unregistered/root")
			},
			wantIs: project.ErrProjectNotRegistered,
		},
		{
			name: "update rejects empty root",
			call: func(reg project.Registry, _ string) error {
				_, err := reg.Update(project.ProjectEntry{Name: "ghost", Root: "", Worktrees: nil})
				return err
			},
			wantIs: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := testenv.New(t)
			reg := env.Registry(t)
			registeredRoot := t.TempDir()
			_, err := reg.Register("app", registeredRoot)
			require.NoError(t, err)

			err = tc.call(reg, registeredRoot)
			require.Error(t, err)
			if tc.wantIs != nil {
				require.ErrorIs(t, err, tc.wantIs)
				// Every not-registered condition also satisfies the umbrella.
				require.ErrorIs(t, err, project.ErrProjectNotFound)
			}

			entries, err := env.Registry(t).Projects()
			require.NoError(t, err)
			require.Len(t, entries, 1)
			assert.Equal(t, "app", entries[0].Name)
			assert.Equal(t, registeredRoot, entries[0].Root)
			assert.Empty(t, entries[0].Worktrees)
		})
	}
}
