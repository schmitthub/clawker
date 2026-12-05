---
title: "clawker volume remove"
---

## clawker volume remove

Remove one or more volumes

### Synopsis

Removes one or more clawker-managed volumes.

Only removes volumes that are not currently in use by any container.
Use --force to remove volumes that may be in use (dangerous).

Note: Only clawker-managed volumes can be removed with this command.

```
clawker volume remove VOLUME [VOLUME...] [flags]
```

### Aliases

`remove`, `rm`

### Examples

```
  # Remove a volume
  clawker volume remove clawker.myapp.dev-workspace

  # Remove multiple volumes
  clawker volume rm clawker.myapp.dev-workspace clawker.myapp.dev-claude.config

  # Force remove a volume
  clawker volume remove --force clawker.myapp.dev-workspace
```

### Options

```
  -f, --force[=true|false]   Force removal of volumes
  -h, --help[=true|false]    help for remove
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker volume](clawker_volume) - Manage volumes
