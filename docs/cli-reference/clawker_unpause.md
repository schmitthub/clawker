---
title: "clawker unpause"
---

## clawker unpause

Unpause all processes within one or more containers

### Synopsis

Unpauses all processes within one or more paused clawker containers.

When --agent is provided, the container names are resolved as clawker.`<project>`.`<agent>`
using the project resolved from the current directory.

Container names can be:
  - Full name: clawker.myproject.myagent
  - Container ID: abc123...

```
clawker unpause [OPTIONS] CONTAINER [CONTAINER...] [flags]
```

### Examples

```
  # Unpause a container using agent name
  clawker container unpause --agent dev

  # Unpause a container by full name
  clawker container unpause clawker.myapp.dev

  # Unpause multiple containers
  clawker container unpause clawker.myapp.dev clawker.myapp.writer
```

### Options

```
      --agent[=true|false]   Treat arguments as agent names (resolves to clawker.<project>.<agent>)
  -h, --help[=true|false]    help for unpause
```

### Options inherited from parent commands

```
  -D, --debug[=true|false]   Enable debug logging
```

### See also

* [clawker](clawker) - Run coding agents in secure Docker containers with clawker
