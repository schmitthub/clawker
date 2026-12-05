---
title: "clawker volume"
---

## clawker volume

Manage volumes

### Synopsis

Manage clawker volumes.

Clawker uses volumes to persist workspace data (in snapshot mode),
configuration, and command history between container runs.

### Examples

```
  # List clawker volumes
  clawker volume ls

  # Remove a volume
  clawker volume rm clawker.myapp.dev-workspace

  # Inspect a volume
  clawker volume inspect clawker.myapp.dev-workspace
```

### Subcommands

* [clawker volume create](clawker_volume_create) - Create a volume
* [clawker volume inspect](clawker_volume_inspect) - Display detailed information on one or more volumes
* [clawker volume list](clawker_volume_list) - List volumes
* [clawker volume prune](clawker_volume_prune) - Remove unused agent volumes
* [clawker volume remove](clawker_volume_remove) - Remove one or more volumes

### Options

```
  -h, --help[=true|false]   help for volume
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker](clawker) - Run coding agents in secure Docker containers with clawker
