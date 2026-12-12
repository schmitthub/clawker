---
title: "clawker worktree prune"
---

## clawker worktree prune

Remove stale worktree entries from the registry

### Synopsis

Removes worktree entries from the project registry when the worktree
directory, git metadata, or branch no longer exists. When the directory is
gone, the git metadata of the worktree is removed too, so the branch can be
used for a new worktree. A worktree locked with 'git worktree lock' is
skipped: its entry and its git metadata stay.

This can happen when:
- Native 'git worktree remove' was used (bypasses clawker registry)
- 'clawker worktree remove' failed partway through
- Manual deletion of worktree directory

Use 'clawker worktree list' to see which entries are stale before pruning.

```
clawker worktree prune [flags]
```

### Examples

```
  # Preview what would be pruned
  clawker worktree prune --dry-run

  # Remove all stale worktree entries
  clawker worktree prune
```

### Options

```
      --dry-run[=true|false]   Show what would be pruned without removing
  -h, --help[=true|false]      help for prune
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker worktree](clawker_worktree) - Manage git worktrees for isolated branch development
