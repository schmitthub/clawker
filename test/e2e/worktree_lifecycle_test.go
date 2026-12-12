package e2e_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/schmitthub/clawker/internal/config"
	"github.com/schmitthub/clawker/internal/docker"
	"github.com/schmitthub/clawker/internal/git"
	"github.com/schmitthub/clawker/internal/project"
	"github.com/schmitthub/clawker/test/e2e/harness"
)

// worktreePath returns the recorded directory of the worktree for branch in
// the single registered project.
func worktreePath(t *testing.T, branch string) string {
	t.Helper()
	reg, err := project.NewRegistry()
	require.NoError(t, err)
	entries, err := reg.Projects()
	require.NoError(t, err)
	require.Len(t, entries, 1)
	wt, ok := entries[0].Worktrees[branch]
	require.True(t, ok, "worktree %q must be in the registry", branch)
	return wt.Path
}

// TestWorktreeLifecycle_E2E drives the worktree commands on the host: add,
// list, prune, and remove. No container starts.
func TestWorktreeLifecycle_E2E(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary required for worktree fixture setup")
	}

	h := &harness.Harness{
		T: t,
		Opts: &harness.FactoryOptions{
			Config:              config.NewConfig,
			Client:              docker.NewClient,
			ProjectManager:      project.NewProjectManager,
			GitManager:          git.NewGitManager,
			HostProxy:           nil,
			SocketBridge:        nil,
			UseRealControlPlane: false,
			UseRealAdminClient:  false,
		},
		Cleanup: nil,
	}
	setup := h.NewIsolatedFS(&harness.FSOptions{ProjectDir: "wt-lifecycle"})

	gitInDir(t, setup.ProjectDir, "init", "-b", "main")
	gitInDir(t, setup.ProjectDir, "config", "user.email", "e2e@clawker.test")
	gitInDir(t, setup.ProjectDir, "config", "user.name", "clawker e2e")
	gitInDir(t, setup.ProjectDir, "config", "commit.gpgsign", "false")
	require.NoError(t, os.WriteFile(filepath.Join(setup.ProjectDir, "README.md"), []byte("worktree e2e\n"), 0o644))
	gitInDir(t, setup.ProjectDir, "add", "README.md")
	gitInDir(t, setup.ProjectDir, "commit", "-m", "init")

	initRes := h.Run("project", "init", "wt-lifecycle", "--yes", "--preset", "Bare")
	require.NoError(t, initRes.Err, "init failed\nstdout: %s\nstderr: %s",
		initRes.Stdout, initRes.Stderr)

	addRes := h.Run("worktree", "add", "feature/a")
	require.NoError(t, addRes.Err, "worktree add failed\nstdout: %s\nstderr: %s",
		addRes.Stdout, addRes.Stderr)
	firstPath := worktreePath(t, "feature/a")
	require.DirExists(t, firstPath)
	worktreesRoot := filepath.Dir(firstPath)

	// An add that fails must not leave a directory.
	dupRes := h.Run("worktree", "add", "feature/a")
	require.ErrorIs(t, dupRes.Err, project.ErrWorktreeExists)
	badBaseRes := h.Run("worktree", "add", "feature/b", "--base", "no/such-ref")
	require.Error(t, badBaseRes.Err, "an unknown base must be rejected\nstdout: %s", badBaseRes.Stdout)
	inUseRes := h.Run("worktree", "add", "main")
	require.ErrorIs(t, inUseRes.Err, git.ErrBranchAlreadyCheckedOut)
	dirs, err := os.ReadDir(worktreesRoot)
	require.NoError(t, err)
	require.Len(t, dirs, 1, "failed adds must not leave directories in %s", worktreesRoot)

	// The user deletes the directory. The entry is stale, and prune removes it.
	require.NoError(t, os.RemoveAll(firstPath))
	listRes := h.Run("worktree", "list")
	require.NoError(t, listRes.Err, "worktree list failed\nstdout: %s\nstderr: %s",
		listRes.Stdout, listRes.Stderr)
	assert.Contains(t, listRes.Stdout, string(project.WorktreeRegistryOnly))

	pruneRes := h.Run("worktree", "prune")
	require.NoError(t, pruneRes.Err, "worktree prune failed\nstdout: %s\nstderr: %s",
		pruneRes.Stdout, pruneRes.Stderr)
	assert.Contains(t, pruneRes.Stdout, "feature/a")

	// After prune the branch is free: a new worktree for it is healthy.
	readdRes := h.Run("worktree", "add", "feature/a")
	require.NoError(t, readdRes.Err, "worktree add after prune failed\nstdout: %s\nstderr: %s",
		readdRes.Stdout, readdRes.Stderr)
	secondPath := worktreePath(t, "feature/a")
	require.DirExists(t, secondPath)
	listRes = h.Run("worktree", "list")
	require.NoError(t, listRes.Err, "worktree list failed\nstdout: %s\nstderr: %s",
		listRes.Stdout, listRes.Stderr)
	assert.Contains(t, listRes.Stdout, string(project.WorktreeHealthy))
	assert.NotContains(t, listRes.Stdout, string(project.WorktreeRegistryOnly))

	removeRes := h.Run("worktree", "remove", "--delete-branch", "feature/a")
	require.NoError(t, removeRes.Err, "worktree remove failed\nstdout: %s\nstderr: %s",
		removeRes.Stdout, removeRes.Stderr)
	require.NoDirExists(t, secondPath)
	dirs, err = os.ReadDir(worktreesRoot)
	require.NoError(t, err)
	assert.Empty(t, dirs, "remove must leave no worktree directory")
}
