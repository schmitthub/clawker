---
title: "clawker volume inspect"
---

## clawker volume inspect

Display detailed information on one or more volumes

### Synopsis

Returns low-level information about clawker volumes.

Outputs detailed volume information in JSON format.

```
clawker volume inspect VOLUME [VOLUME...] [flags]
```

### Examples

```
  # Inspect a volume
  clawker volume inspect clawker.myapp.dev-workspace

  # Inspect multiple volumes
  clawker volume inspect clawker.myapp.dev-workspace clawker.myapp.dev-claude.config
```

### Options

```
  -h, --help[=true|false]   help for inspect
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker volume](clawker_volume) - Manage volumes
